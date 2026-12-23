package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// computer_task on the device: the pilot loop inside a control session. The
// model picks the actions, so everything it asks for goes through the session
// like a single step: live lease, bar, local log.

const controlLeaseFrameBytes = 300 << 10 // of one progress picture

// The gateway takes one progress picture per 1.5 s. Tests shorten this.
var controlLeaseFrameEvery = 1600 * time.Millisecond

func (rt *controlRuntime) execTask(ctx context.Context, j *Job, cfg Config) Result {
	begun := time.Now()
	var q ControlTaskRequest
	refuse := func(code, message string) Result {
		_ = rt.note(ControlAuditEntry{Event: "refused", Session: controlCleanText(q.SessionID, 128), Job: j.ID, Action: opControlTask, Result: "refused", Reason: code})
		return controlLeaseResult(1, code, ControlTaskResult{SessionID: q.SessionID, Status: "failed", Summary: message, Code: code}, nil)
	}
	e := controlLeaseDecode(j, &q)
	if q.MaxSteps == 0 {
		q.MaxSteps = controlTaskDefaultSteps
	}
	switch {
	case e != nil:
	case q.DeviceID != rt.cfg.DeviceID:
		e = errors.New("the task is for another device")
	case strings.TrimSpace(q.Goal) == "" || !utf8.ValidString(q.Goal) || utf8.RuneCountInString(q.Goal) > controlGoalMax:
		e = errors.New("the goal is empty or too long")
	case q.MaxSteps < 1 || q.MaxSteps > controlTaskMaxSteps:
		e = errors.New("max_steps is out of range")
	}
	if e != nil {
		return refuse("invalid_arguments", e.Error())
	}
	l, code := rt.authorize(q.SessionID)
	if code != "" {
		return refuse(code, "there is no live control session with this id")
	}
	rt.mu.Lock()
	limit, conf := min(l.left(), controlTaskMaxSeconds*time.Second), rt.conf.Task
	rt.mu.Unlock()
	if j.Timeout > 0 {
		limit = min(limit, time.Duration(j.Timeout)*time.Second)
	}
	o := pilotOptions{Task: q.Goal, Tier: pilotOnline, Online: q.Vision, MaxSteps: q.MaxSteps, Settle: controlLeasePace, Out: io.Discard}
	if q.Vision {
		o.Gate = pilotEndpoint{URL: strings.TrimRight(cfg.Server, "/") + pathAgentVision + url.PathEscape(cfg.DeviceID), Key: cfg.Token}
	}
	if conf != nil && conf.LocalURL != "" {
		// The owner named the model server, so the hardware is not probed for a tier.
		o.Tier = Tier{Name: "local", Model: cmp.Or(conf.LocalModel, "local"), Local: true}
		o.Local = pilotEndpoint{URL: conf.LocalURL, Model: conf.LocalModel, Dialect: conf.LocalDialect}
		switch conf.LocalDialect { // the names "pilot run" takes
		case "":
			o.Local.Dialect = "guiowl"
		case "nabu":
			o.Local.Dialect = ""
		}
	} else if !q.Vision {
		return refuse("unsupported", "this computer has no local model and the server offers none")
	}
	if conf != nil && conf.Record { // the owner collects trajectories; they hold screenshots and typed text
		if root, e := os.UserConfigDir(); e == nil {
			o.LogDir = filepath.Join(root, "NabuCommander", "pilot", time.Now().UTC().Format("20060102-150405"))
		}
	}
	if rt.note(ControlAuditEntry{Event: "task_started", Session: l.id, Job: j.ID, Client: l.client, Goal: controlCleanText(q.Goal, controlGoalMax)}) != nil {
		return refuse("audit_error", errControlLeaseAudit.Error())
	}

	c, done := rt.job(ctx, l, j.ID, limit)
	defer done()
	d := &controlLeaseDesktop{rt: rt, l: l, job: j.ID, display: q.Display, stop: done}
	o.HUD = controlTaskHUD{d: d, ctx: c}
	cfg.AllowExec, cfg.AllowedExecutables = false, nil // a remote goal never runs a command, whatever the device allows
	rt.progress(l, ControlTaskProgress{JobID: j.ID, State: "think", MaxSteps: q.MaxSteps}, true)
	text, e := runPilotLoop(c, d, cfg, o)

	r := ControlTaskResult{SessionID: l.id, Seconds: int(time.Since(begun).Seconds())}
	exit := 0
	kind, summary, _ := strings.Cut(text, ": ")
	switch {
	case e == nil && kind == "done":
		r.Status, r.Summary = "done", summary
	case e == nil && kind == "ask":
		r.Status, r.Summary = "needs_input", summary
	case l.ctx.Err() == nil && c.Err() == nil && e != nil && strings.HasPrefix(e.Error(), "step limit reached"):
		r.Status, r.Code, r.Summary = "step_limit", "limit_reached", e.Error()
	default:
		if e == nil {
			e = errors.New("the task ended without a result")
		}
		if d.unlogged {
			e = errControlLeaseAudit
		}
		if errors.Is(e, errControlLeaseBar) {
			rt.end(l, l.stopped("indicator_lost"), "session_ended", true)
		}
		exit, r.Status = 2, "failed"
		if r.Code, r.Summary = rt.failure(c, l, e); r.Code != "timeout" && r.Code != "audit_error" && c.Err() != nil {
			r.Status = "stopped"
		}
		rt.release()
	}
	r.Summary = controlCleanText(r.Summary, 1500)
	r.Steps = d.count()
	var shot *controlLeaseShot
	if l.ctx.Err() == nil { // after a stop nobody looks at the screen any more
		last, cancel := rt.job(ctx, l, "", controlLeaseInput)
		_ = rt.touch(last, l, func() (e error) {
			shot, e = rt.shoot(last, l, d.shown(), "")
			return e
		})
		cancel()
	}
	if l.ctx.Err() != nil {
		shot = nil
	}
	if shot != nil {
		r.Frame = &shot.ref
	}
	d.uploads.Wait()
	rt.mu.Lock()
	if rt.task != nil && rt.task.JobID == j.ID {
		rt.task = nil
	}
	rt.mu.Unlock()
	_ = rt.note(ControlAuditEntry{Event: "task_ended", Session: l.id, Job: j.ID, Seq: r.Steps, Result: r.Status, Reason: r.Code})
	return controlLeaseResult(exit, map[bool]string{true: r.Code}[exit != 0], r, shot)
}

// progress puts the state of a task into the next sync. now sends it at once,
// unless the last answer of the gateway is already old: every change cuts a
// held call short, and a call has to get through before the session counts as
// having lost the gateway.
func (rt *controlRuntime) progress(l *controlLease, p ControlTaskProgress, now bool) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if l.over {
		return
	}
	if rt.task != nil && rt.task.JobID == p.JobID {
		p.FrameSeq = max(p.FrameSeq, rt.task.FrameSeq)
	}
	p.Updated = time.Now().UTC()
	rt.task = &p
	if now && time.Since(rt.synced) < (controlMirrorTTL-controlSyncHold)*3/4 {
		rt.poke()
	}
}

// controlTaskHUD hears from the pilot loop what it is doing and passes it on:
// to the bar on the screen and to the gateway.
type controlTaskHUD struct {
	d   *controlLeaseDesktop
	ctx context.Context
}

// Shown makes the loop pause before each action, so the person at the computer
// can read the bar and press Stop.
func (h controlTaskHUD) Shown() bool { return true }

func (h controlTaskHUD) Notify(m hudMsg) {
	state := map[string]string{"think": "think", "act": "act", "done": "done", "ask": "done", "error": "think"}[m.State]
	switch {
	case state == "": // among them "hide": nothing takes the bar away during a session
		return
	case m.State == "error":
		m.Detail = "" // it can quote the answer of the model, and with it a text to type
	case m.Kind == "type":
		m.Detail = "" // the text itself is shown and sent nowhere
	case m.Kind == "open_url":
		m.Detail = controlLeaseHost(m.Detail)
	case m.Kind == "shell":
		m.Detail = "" // never runs
	case m.Kind == "wait":
		state = "wait"
	}
	m.Detail = controlCleanText(m.Detail, 60)
	rt := h.d.rt
	_ = rt.touch(h.ctx, h.d.l, func() error { return h.d.bar(m) })
	rt.progress(h.d.l, ControlTaskProgress{JobID: h.d.job, State: state, Step: m.Step, MaxSteps: m.Max, Action: m.Kind, Detail: m.Detail, Tier: m.Tier}, true)
}

// controlLeaseHost keeps the site of an address. The rest can hold anything.
func controlLeaseHost(address string) string {
	if u, e := url.Parse(address); e == nil {
		return u.Hostname()
	}
	return ""
}

// controlLeaseDesktop is the screen, mouse and keyboard the pilot loop gets:
// one display, inside one session.
type controlLeaseDesktop struct {
	rt      *controlRuntime
	l       *controlLease
	job     string
	display *int
	stop    func() // ends the task, not the session
	uploads sync.WaitGroup

	mu      sync.Mutex // guards the rest
	steps   int
	shot    *controlLeaseShot
	sending bool
	sent    time.Time
	last    hudMsg
	lost    bool // the bar was gone when it should have named an action

	unlogged bool // an action was refused because the log failed; read after the loop
}

func (d *controlLeaseDesktop) count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.steps
}

// shown is the display of the last screenshot, or the one asked for.
func (d *controlLeaseDesktop) shown() *int {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.shot != nil {
		return &d.shot.screen.Index
	}
	return d.display
}

// bar names the action on the bar. Only inside touch.
func (d *controlLeaseDesktop) bar(m hudMsg) error {
	e := d.rt.banner(d.l, m)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.last, d.lost = m, e != nil
	return e
}

func (d *controlLeaseDesktop) Screenshot(ctx context.Context) ([]byte, error) {
	var shot *controlLeaseShot
	var img image.Image
	e := d.rt.touch(ctx, d.l, func() (e error) {
		d.mu.Lock()
		m, lost := d.last, d.lost
		d.mu.Unlock()
		if lost {
			return errControlLeaseBar
		}
		if m.State != "" { // nothing is looked at while the bar is gone
			if e = d.bar(m); e != nil {
				return e
			}
		}
		if shot, img, e = d.rt.capture(ctx, d.l, d.shown(), ""); e != nil {
			return e
		}
		d.mu.Lock()
		d.shot = shot
		d.mu.Unlock()
		return nil
	})
	if e != nil {
		return nil, e
	}
	small := controlScale(img, controlEdgeNormal)
	d.upload(ctx, shot, small)
	var b bytes.Buffer
	e = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, small)
	return b.Bytes(), e
}

// upload sends the picture to whoever watches the task, in the background and
// not more often than the gateway takes them.
func (d *controlLeaseDesktop) upload(ctx context.Context, shot *controlLeaseShot, img image.Image) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.sending || time.Since(d.sent) < controlLeaseFrameEvery {
		return
	}
	d.sending, d.sent = true, time.Now()
	d.uploads.Go(func() {
		b := shot.jpeg
		for edge := 1024; len(b) > controlLeaseFrameBytes && edge >= 256; edge = edge * 3 / 4 {
			if next, _, _, e := encodeControlFrame(controlScale(img, edge), ""); e == nil {
				b = next
			}
		}
		e := errors.New("too large")
		if len(b) <= controlLeaseFrameBytes {
			e = d.rt.client.call(ctx, "POST", pathAgentControlFrame+url.PathEscape(d.job), map[string]any{"jpeg_base64": base64.StdEncoding.EncodeToString(b), "seq": shot.ref.Seq}, nil)
		}
		d.mu.Lock()
		d.sending = false
		d.mu.Unlock()
		if e == nil {
			d.rt.mu.Lock()
			if t := d.rt.task; t != nil && t.JobID == d.job {
				next := *t
				next.FrameSeq = shot.ref.Seq
				d.rt.task = &next
			}
			d.rt.mu.Unlock()
		}
	})
}

// Do carries out one action of the model.
func (d *controlLeaseDesktop) Do(ctx context.Context, a Action) error {
	if e := validateAction(&a); e != nil {
		return e
	}
	d.mu.Lock()
	shot := d.shot
	d.mu.Unlock()
	if shot == nil {
		return errors.New("no screenshot yet")
	}
	entry := ControlAuditEntry{Event: "task_step", Session: d.l.id, Job: d.job, Action: a.Kind, TextLen: utf8.RuneCountInString(a.Text), Keys: controlCleanText(controlKeysLogged(strings.Join(a.Keys, "+")), controlKeysMax)}
	screen := screenRect{X: shot.screen.X, Y: shot.screen.Y, W: shot.screen.W, H: shot.screen.H}
	in := ControlInput{Kind: a.Kind, Display: shot.screen.Index}
	if a.X != nil && a.Y != nil {
		in.X, in.Y = relToScreen(screen, *a.X, *a.Y)
		entry.X, entry.Y, entry.Display = &in.X, &in.Y, &in.Display
	}
	own := false
	switch a.Kind {
	case "click":
		in.Button, in.Count = a.Button, min(a.Count, 2)
	case "move":
	case "drag":
		in.X2, in.Y2 = relToScreen(screen, *a.X2, *a.Y2)
		entry.X2, entry.Y2 = &in.X2, &in.Y2
	case "scroll":
		in.DY = a.DY
	case "type":
		in.Text = a.Text
	case "key":
		var e error
		if in.Mods, in.Key, e = normalizeKeys(a.Keys); e != nil {
			return e
		}
	case "open_app":
		own, entry.Reason = true, controlCleanText(a.Name, 200)
	case "open_url":
		own, entry.Reason = true, controlLeaseHost(a.URL)
	default: // shell above all
		return errors.New(a.Kind + " is not possible in a control session")
	}
	e := d.rt.touch(ctx, d.l, func() error {
		m := hudMsg{State: "act", Kind: a.Kind}
		if a.Kind == "type" {
			m.Detail = controlLeaseTyped(entry.TextLen)
		} else {
			d.mu.Lock()
			if d.last.Kind == a.Kind {
				m = d.last
			}
			d.mu.Unlock()
		}
		if e := d.bar(m); e != nil {
			return e
		}
		d.rt.mu.Lock()
		d.l.steps++
		entry.Seq = d.l.steps
		d.rt.mu.Unlock()
		if d.rt.note(entry) != nil {
			d.unlogged = true
			d.stop() // no line, no action, so there is no point in going on
			return errControlLeaseAudit
		}
		if e := ctx.Err(); e != nil {
			return e // it ended while the bar and the log were written
		}
		d.mu.Lock()
		d.steps++
		d.mu.Unlock()
		if own {
			return d.rt.desk.Do(ctx, a)
		}
		return d.rt.desk.Input(ctx, in)
	})
	if e != nil {
		d.rt.release()
		if errors.Is(e, errControlLeaseBar) {
			d.rt.end(d.l, d.l.stopped("indicator_lost"), "session_ended", true)
		}
	}
	return e
}
