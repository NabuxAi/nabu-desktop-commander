package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// The device half of remote control. A session ("lease") lives only in the
// memory of this process. It begins with approval at this computer, needs the
// bar with its Stop button and stop key on the screen the whole time, and ends
// on Stop, expiry, a mode change, a lost bar, a lost gateway or the end of the
// agent. The gateway can end a session; nothing it sends can begin or lengthen
// one.

type controlRuntimeKey struct{} // context key of the *controlRuntime that agent() passes to execute()

// Tests shorten these.
var (
	controlLeaseWatch  = 3 * time.Second         // how often the configuration and the clock are looked at
	controlLeaseSettle = 350 * time.Millisecond  // between an input and its screenshot
	controlLeasePace   = 800 * time.Millisecond  // the same inside a task
	controlLeaseInput  = 20 * time.Second        // longest step
	controlLeaseHands  = 1500 * time.Millisecond // how long an ending session and a running step wait for each other
	controlLeaseRetry  = 300 * time.Second       // next sync after the gateway said it has no control
)

// controlRuntime owns the lease, the consent prompt, the indicator, the audit log and the sync
// loop of one agent process.
type controlRuntime struct {
	path   string // configuration file
	cfg    Config // as the agent was started
	host   string
	client *Client
	desk   ControlDesktop
	ctx    context.Context
	cancel context.CancelFunc
	loops  sync.WaitGroup
	once   sync.Once

	syncing sync.Mutex // one sync call at a time
	probing sync.Mutex // one look at the capabilities at a time
	loading sync.Mutex // one look at the configuration at a time, so the newest counts

	auditMu sync.Mutex
	audit   *controlAudit

	mu       sync.Mutex // guards everything below, and the changing fields of the lease
	closed   bool
	conf     ControlConfig
	mode     string // what counts, not always what the file says
	why      string // why the mode counts as off, for the owner
	fileMode string // the last mode the file allowed; "" before the first look
	blocked  bool   // the mode was raised during a session: off until the agent restarts
	probe    ControlProbe
	displays []ControlDisplay
	probed   time.Time
	lease    *controlLease // waiting for approval, live, or just ending
	last     ControlEnded
	ended    []ControlEnded // not yet acknowledged by the gateway
	task     *ControlTaskProgress
	jobs     map[string]func() // running control jobs: what cancels them
	dropped  map[string]bool   // stopped or cancelled by the gateway before they started here
	refusals []time.Time       // prompts that were declined or not answered
	quiet    time.Time         // no prompt before this time
	synced   time.Time         // last answer of the gateway
	failures int               // syncs in a row without an answer
	disabled bool              // the gateway has no control feature
	changed  chan struct{}     // closed and replaced when the gateway has to hear something new
}

type controlLease struct {
	id, mode, client string
	ui               ControlUI
	ctx              context.Context // ends with the session; its cause is a controlLeaseEnd
	cancel           context.CancelCauseFunc
	hands            chan struct{} // held by whoever looks at or touches the screen
	done             chan struct{} // closed when the session has left no trace on the screen

	// Guarded by controlRuntime.mu.
	live, over, shown, told bool
	answered                bool // the session request has its answer
	started, expires        time.Time
	timer                   *time.Timer
	steps, frames           int
	caps                    []string
	hotkey                  string
	shot                    *controlLeaseShot // what the caller saw last; clicks refer to it
	marker                  *os.File          // held for the whole session, see controlLeaseMarkerTake
}

// controlLeaseShot is one screenshot as the caller gets it.
type controlLeaseShot struct {
	screen ControlDisplay
	ref    ControlFrameRef
	jpeg   []byte
}

// controlLeaseEnd is why a session ended, one of controlEndReasons or, for a
// session that never became live, of controlErrorCodes.
type controlLeaseEnd string

func (e controlLeaseEnd) Error() string { return string(e) }

// ended is the reason the session ended, or "" while it has not.
func (l *controlLease) ended() string {
	if l.ctx.Err() == nil {
		return ""
	}
	var why controlLeaseEnd
	if errors.As(context.Cause(l.ctx), &why) {
		return string(why)
	}
	return "agent_exit"
}

// left is the time to the end of a live session. The clock on the wall counts
// too: a computer that slept does not get the time back.
func (l *controlLease) left() time.Duration {
	return min(time.Until(l.expires), l.expires.Round(0).Sub(time.Now().Round(0)))
}

// stopped says what ended the session at this computer, or otherwise where the
// bar does not say.
func (l *controlLease) stopped(otherwise string) string {
	if r, ok := l.ui.(controlStopReasoner); ok {
		switch r.StopReason() {
		case "indicator_lost":
			return "indicator_lost"
		case "button", "hotkey":
			return "stopped_on_device"
		}
	}
	return otherwise
}

// controlLeaseCode is what a caller hears about a session that ended.
func controlLeaseCode(reason string) string {
	switch reason {
	case "stopped_by_owner", "stopped_on_device", "agent_exit", "indicator_lost":
		return "stopped"
	case "control_disabled":
		return "control_off"
	case "device_offline":
		return "offline"
	}
	if slices.Contains(controlErrorCodes, reason) {
		return reason
	}
	return "no_session"
}

// startControlRuntime never returns nil. With control.mode off it answers every session request
// with control_off and only reports the mode and what this device could do.
func startControlRuntime(ctx context.Context, cfgPath string, cfg Config, c *Client) *controlRuntime {
	if abs, e := filepath.Abs(cfgPath); e == nil {
		cfgPath = abs
	}
	rt := &controlRuntime{path: cfgPath, cfg: cfg, client: c, desk: controlDesktopFactory(), mode: controlModeOff,
		jobs: map[string]func(){}, dropped: map[string]bool{}, changed: make(chan struct{})}
	rt.host, _ = os.Hostname()
	rt.ctx, rt.cancel = context.WithCancel(ctx)
	controlLeaseMarkerClear() // no session outlives its process
	rt.reload()
	rt.loops.Go(rt.syncLoop)
	rt.loops.Go(rt.watchLoop)
	context.AfterFunc(ctx, rt.close)
	return rt
}

// close ends the lease (reason agent_exit), hides the indicator, releases all input. Idempotent.
func (rt *controlRuntime) close() {
	rt.once.Do(func() {
		rt.mu.Lock()
		rt.closed = true
		rt.mu.Unlock()
		rt.revokeAny("agent_exit")
		rt.cancel()
		rt.loops.Wait()
		rt.mu.Lock()
		tell := len(rt.ended) > 0 && !rt.disabled
		rt.mu.Unlock()
		if tell {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			rt.sync(ctx)
		}
	})
}

// ---- Mode ----

// reload reads the configuration file and reports whether the session of this
// moment has to end because of what it says: a session lasts only as long as the
// mode it began in. A lower mode ends it too, because "ask" means that somebody
// here approved it, and nobody did when it began unattended.
func (rt *controlRuntime) reload() (end bool) {
	rt.loading.Lock()
	defer rt.loading.Unlock()
	mode, why := controlModeOff, ""
	conf := ControlConfig{Mode: controlModeOff}
	if cfg, e := controlCLIRead(rt.path); e != nil {
		why = "the agent configuration file cannot be read"
	} else {
		conf = controlCLISettings(cfg)
		// What the running agent was started with counts as well as what the file says now.
		why = cmp.Or(controlConfigExposed(rt.path, cfg), controlConfigExposed(rt.path, rt.cfg), controlUnconfirmedWhy(cfg))
		if why == "" {
			mode = conf.Mode
		}
	}
	rt.mu.Lock()
	old, l := rt.fileMode, rt.lease
	raised := l != nil && !rt.blocked && controlLeaseRank(conf.Mode) > controlLeaseRank(l.mode)
	if raised {
		rt.blocked = true
	}
	rt.fileMode, rt.conf = mode, conf
	if rt.blocked {
		mode, why = controlModeOff, "the mode was raised during a control session; restart the agent and switch control on again"
	}
	unconfirmed := why == controlUnconfirmed && rt.why != why
	if rt.mode != mode || rt.why != why {
		rt.mode, rt.why, rt.probed = mode, why, time.Time{}
		rt.poke()
	}
	now := rt.fileMode
	rt.mu.Unlock()
	if raised {
		// Whoever has the session wrote that. It must not count after a restart either.
		log.Print("control: the mode was raised during a session; control is off now")
		reason := "was " + old + "; raised during a control session, so control was switched off"
		if e := errors.Join(controlConfirm(rt.cfg.DeviceID, controlModeOff), saveControlMode(rt.path, controlModeOff, time.Now())); e != nil {
			log.Printf("control: switching off: %v", e)
			reason = "was " + old + "; raised during a control session, counts as off until the agent restarts"
		}
		_ = rt.note(ControlAuditEntry{Event: "mode_changed", Mode: conf.Mode, Result: "refused", Reason: reason})
	} else if unconfirmed {
		_ = rt.note(ControlAuditEntry{Event: "mode_changed", Mode: conf.Mode, Result: "refused", Reason: "counts as off: " + why})
	} else if old != "" && old != now {
		_ = rt.note(ControlAuditEntry{Event: "mode_changed", Mode: now, Result: "ok", Reason: strings.TrimSuffix("was "+old+"; "+why, "; ")})
	}
	return l != nil && mode != l.mode
}

// watchLoop ends a session that nothing else would end in time.
func (rt *controlRuntime) watchLoop() {
	tick := time.NewTicker(controlLeaseWatch)
	defer tick.Stop()
	for {
		select {
		case <-rt.ctx.Done():
			return
		case <-tick.C:
		}
		if rt.reload() {
			rt.revokeAny("control_disabled")
		}
		rt.mu.Lock()
		l, reason := rt.lease, ""
		if l != nil && !l.over {
			heard := l.started
			if rt.synced.After(heard) {
				heard = rt.synced
			}
			switch {
			case l.live && l.left() <= 0:
				reason = "expired"
			case time.Since(heard) > controlMirrorTTL || time.Now().Round(0).Sub(heard.Round(0)) > controlMirrorTTL:
				reason = "device_offline"
			}
		}
		rt.mu.Unlock()
		if reason != "" {
			rt.revokeAny(reason)
		}
	}
}

// note writes a line to the local log. A caller that is about to act does not
// act when it fails.
func (rt *controlRuntime) note(e ControlAuditEntry) (err error) {
	rt.auditMu.Lock()
	if rt.audit == nil {
		rt.audit, err = openControlAudit(rt.cfg.DeviceID)
	}
	a := rt.audit
	if err != nil {
		rt.audit = nil
	}
	rt.auditMu.Unlock()
	if err == nil {
		err = a.append(e)
	}
	if err != nil {
		log.Printf("control: the local log cannot be written: %v", err)
	}
	return err
}

// ---- The end of a session ----

// revoke ends the session with this id.
func (rt *controlRuntime) revoke(sessionID, reason string) {
	rt.mu.Lock()
	l := rt.lease
	rt.mu.Unlock()
	if l != nil && l.id == sessionID {
		rt.end(l, reason, "session_ended", true)
	}
}

// revokeAny ends the session of this moment, whatever its id.
func (rt *controlRuntime) revokeAny(reason string) {
	rt.mu.Lock()
	l := rt.lease
	rt.mu.Unlock()
	if l != nil {
		rt.end(l, reason, "session_ended", true)
	}
}

// end is the only way out of a session. The order matters: nothing new starts,
// held keys and buttons are lifted, a running step gets a moment to return, and
// only then the bar goes away. tell puts the end into the next sync; an end that
// the job result reports itself does not need it. Must not be called by whoever
// holds l.hands.
func (rt *controlRuntime) end(l *controlLease, reason, event string, tell bool) {
	rt.mu.Lock()
	if l.over || rt.lease != l {
		rt.mu.Unlock()
		<-l.done
		return
	}
	l.over = true
	used := 0
	if l.live {
		used = int(time.Since(l.started).Seconds())
	}
	rt.last = ControlEnded{SessionID: l.id, Reason: reason, Steps: l.steps, Seconds: used}
	if tell {
		rt.ended = append(rt.ended, rt.last)
		rt.ended = rt.ended[max(0, len(rt.ended)-16):]
	}
	last, shown := rt.last, l.shown
	if l.timer != nil {
		l.timer.Stop()
	}
	rt.task = nil
	rt.poke()
	rt.mu.Unlock()

	l.cancel(controlLeaseEnd(reason))
	if shown {
		rt.release()
		select {
		case l.hands <- struct{}{}: // kept for good
		case <-time.After(controlLeaseHands):
		}
		rt.release()
		l.ui.Hide()
	}
	rt.reload() // a mode raised in the last seconds of a session is still noticed
	log.Printf("control session %s ended: %s", l.id, reason)
	_ = rt.note(ControlAuditEntry{Event: event, Session: l.id, Seq: last.Steps, Client: l.client, Mode: l.mode, Reason: reason})
	rt.mu.Lock()
	if l.marker != nil {
		controlLockRemove(l.marker)
	}
	rt.lease = nil
	rt.mu.Unlock()
	close(l.done)
}

// release lifts every key and button that may still be held down.
func (rt *controlRuntime) release() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if e := rt.desk.ReleaseAll(ctx); e != nil {
		log.Printf("control: release keys and buttons: %v", e)
	}
}

// ---- Sync with the gateway ----

// poke makes the sync loop speak at once. rt.mu is held.
func (rt *controlRuntime) poke() {
	close(rt.changed)
	rt.changed = make(chan struct{})
}

func (rt *controlRuntime) syncLoop() {
	for rt.ctx.Err() == nil {
		wait, changed := rt.sync(rt.ctx)
		t := time.NewTimer(wait)
		select {
		case <-rt.ctx.Done():
		case <-changed:
		case <-t.C:
		}
		t.Stop()
	}
}

// sync sends the state once and does what the answer asks for. It returns how
// long to wait before the next call and a channel that closes when the state
// has changed since this one was sent. A change also cuts a held call short.
func (rt *controlRuntime) sync(parent context.Context) (time.Duration, <-chan struct{}) {
	rt.syncing.Lock()
	defer rt.syncing.Unlock()
	rt.look(parent)
	state, changed := rt.state()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	go func() {
		select {
		case <-changed:
			cancel()
		case <-ctx.Done():
		}
	}()
	var sig ControlSignal
	e := rt.client.call(ctx, "POST", pathAgentControlSync, state, &sig)
	switch {
	case e == nil && sig.Enabled:
		return rt.obey(sig), changed
	case e == nil || strings.HasPrefix(e.Error(), "HTTP 404:"):
		rt.mu.Lock()
		rt.disabled, rt.failures = true, 0
		rt.mu.Unlock()
		rt.revokeAny("control_disabled")
		return controlLeaseRetry, changed
	case strings.HasPrefix(e.Error(), "HTTP 401:"):
		rt.revokeAny("device_offline")
		return controlLeaseRetry, changed
	}
	select {
	case <-changed:
		return 0, changed
	default:
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.failures == 0 && parent.Err() == nil {
		log.Printf("control sync: %v", e)
	}
	rt.failures++
	longest := time.Minute
	if rt.lease != nil {
		longest = 5 * time.Second
	}
	return min(longest, time.Second<<min(rt.failures-1, 10)), changed
}

// state is what the gateway hears.
func (rt *controlRuntime) state() (ControlAgentState, <-chan struct{}) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	s := ControlAgentState{Version: version, Mode: rt.mode, Caps: rt.capabilities(), Reason: cmp.Or(rt.why, rt.probe.Reason), Ended: slices.Clone(rt.ended)}
	if rt.mode != controlModeOff {
		s.Displays = rt.displays
	}
	if l := rt.lease; l != nil && !l.over {
		// The gateway answers its caller as soon as it hears of the lease. Reported
		// before the result of the request, that answer would lack the first
		// screenshot; "pending" stops just as well.
		if l.live && l.answered {
			s.Lease = &ControlLeaseState{SessionID: l.id, Mode: l.mode, SecondsLeft: max(0, int(l.left().Seconds())), Steps: l.steps}
		} else {
			s.Pending = l.id
		}
	}
	if rt.task != nil {
		task := *rt.task
		s.Task = &task
	}
	return s, rt.changed
}

// obey carries out what the gateway may ask for: end a session, cancel a job.
// Everything else in an answer is ignored.
func (rt *controlRuntime) obey(sig ControlSignal) (wait time.Duration) {
	rt.mu.Lock()
	rt.synced, rt.failures, rt.disabled = time.Now(), 0, false
	rt.ended = slices.DeleteFunc(rt.ended, func(e ControlEnded) bool { return slices.Contains(sig.Ack, e.SessionID) })
	var cancel []func()
	for _, id := range sig.CancelJobs {
		if f := rt.jobs[id]; f != nil {
			cancel = append(cancel, f)
		} else {
			rt.drop(id)
		}
	}
	stop := false
	for _, id := range sig.Stop {
		if rt.lease != nil && rt.lease.id == id {
			stop = true
		} else {
			rt.drop(id)
		}
	}
	rt.mu.Unlock()
	for _, f := range cancel {
		f()
	}
	if stop {
		rt.revokeAny("stopped_by_owner")
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	switch {
	case rt.lease != nil:
		return 200 * time.Millisecond // the gateway holds the call; this only guards against one that does not
	case len(rt.ended) > 0:
		return 5 * time.Second
	case sig.RetryAfter > 0:
		return min(time.Duration(sig.RetryAfter)*time.Second, controlLeaseRetry)
	}
	return 15 * time.Second
}

// drop remembers a session or job that was ended before it started here.
// rt.mu is held.
func (rt *controlRuntime) drop(id string) {
	if len(rt.dropped) >= 256 {
		clear(rt.dropped)
	}
	rt.dropped[id] = true
}

// look refreshes what the device can do. Not during a session: asking which
// stop key is free would disturb the one in use.
func (rt *controlRuntime) look(ctx context.Context) {
	rt.probing.Lock()
	defer rt.probing.Unlock()
	rt.mu.Lock()
	every := time.Minute
	if rt.mode == controlModeOff {
		every = 10 * time.Minute
	}
	skip := rt.closed || rt.lease != nil || !rt.probed.IsZero() && time.Since(rt.probed) < every
	rt.mu.Unlock()
	if skip {
		return
	}
	p := rt.desk.Probe(ctx)
	ds, _ := rt.desk.Displays(ctx)
	rt.mu.Lock()
	rt.probe, rt.displays, rt.probed = p, ds[:min(len(ds), 16)], time.Now()
	rt.mu.Unlock()
}

// capabilities is the last probe plus the one thing the configuration adds.
// rt.mu is held.
func (rt *controlRuntime) capabilities() []string {
	caps := slices.Clone(rt.probe.Caps)
	if len(caps) > 0 && rt.conf.Task != nil && rt.conf.Task.LocalURL != "" {
		caps = append(caps, "task_local")
	}
	return caps
}

// ---- Jobs ----

// executeControl runs one control job. The runtime comes from ctx (controlRuntimeKey). Without a
// runtime in ctx the answer stays exactly the one below, for good: TestW0ContractInert pins it.
func executeControl(ctx context.Context, j *Job, cfg Config) Result {
	rt, _ := ctx.Value(controlRuntimeKey{}).(*controlRuntime)
	if rt == nil {
		return Result{ExitCode: 2, Error: "unsupported", Stderr: "control is not available in this build"}
	}
	switch j.Operation {
	case opControlSession:
		return rt.execSession(ctx, j)
	case opControlStep:
		return rt.execStep(ctx, j)
	case opControlTask:
		return rt.execTask(ctx, j, cfg)
	}
	return Result{ExitCode: 1, Error: "invalid_arguments"}
}

// controlLeaseDecode reads the request of a job, strictly.
func controlLeaseDecode(j *Job, q any) error {
	raw, e := base64.StdEncoding.DecodeString(j.Data)
	if e != nil || pilotDecode(raw, q) != nil {
		return errors.New("the request cannot be read")
	}
	return nil
}

// controlLeaseResult packs an answer the way the gateway expects it.
func controlLeaseResult(exit int, code string, answer any, shot *controlLeaseShot) Result {
	b, _ := json.Marshal(answer)
	r := Result{ExitCode: exit, Error: code, Stdout: string(b)}
	if shot != nil {
		sum := sha256.Sum256(shot.jpeg)
		r.Data, r.SHA256 = base64.StdEncoding.EncodeToString(shot.jpeg), hex.EncodeToString(sum[:])
	}
	return r
}

// execSession answers a request for a session: checks, approval at this
// computer (mode ask), the bar, and only then a live lease.
func (rt *controlRuntime) execSession(ctx context.Context, j *Job) Result {
	var q ControlSessionRequest
	bad := controlLeaseDecode(j, &q) != nil || q.SessionID == "" || q.SessionID != controlCleanText(q.SessionID, 128) || q.DeviceID != rt.cfg.DeviceID
	client, purpose := controlCleanText(q.Client, 80), controlCleanText(q.Purpose, controlPurposeMax)
	refuse := func(code, why string) Result {
		_ = rt.note(ControlAuditEntry{Event: "refused", Session: controlCleanText(q.SessionID, 128), Job: j.ID, Client: client, Action: opControlSession, Result: "refused", Reason: code})
		return controlLeaseResult(1, code, ControlSessionGrant{SessionID: q.SessionID, Reason: why}, nil)
	}
	if bad {
		return refuse("invalid_arguments", "the session request is not valid for this device")
	}
	if rt.reload() {
		rt.revokeAny("control_disabled")
	}
	rt.mu.Lock()
	mode, why, disabled, old := rt.mode, rt.why, rt.disabled, rt.lease
	rt.mu.Unlock()
	if mode == controlModeOff {
		return refuse("control_off", cmp.Or(why, "remote control is switched off on this computer"))
	}
	if disabled { // it was a while ago: ask again before anybody is bothered
		rt.sync(ctx)
		rt.mu.Lock()
		disabled = rt.disabled
		rt.mu.Unlock()
		if disabled {
			return refuse("control_off", "the server has remote control switched off")
		}
	}
	if old != nil && old.ctx.Err() != nil {
		select { // the last session is just leaving the screen
		case <-old.done:
		case <-ctx.Done():
		}
	}

	now := time.Now()
	l := &controlLease{id: q.SessionID, mode: mode, client: client, started: now, hands: make(chan struct{}, 1), done: make(chan struct{})}
	l.ctx, l.cancel = context.WithCancelCause(rt.ctx)
	rt.mu.Lock()
	code := ""
	switch {
	case rt.lease != nil:
		code, why = "busy", "another control session is waiting for approval or live on this computer"
	case rt.closed || rt.dropped[q.SessionID] || rt.dropped[j.ID]:
		code, why = "stopped", "the session was stopped before it began"
	case rt.mode != mode:
		code, why = "control_off", "the control mode changed just now; try again"
	case mode == controlModeAsk && now.Before(rt.quiet):
		code, why = "limit_reached", "several requests were declined or not answered at this computer; try again later"
	default:
		rt.lease = l
		rt.poke() // the caller hears that it is pending, and from now on a Stop comes through at once
		rt.jobs[j.ID] = func() { rt.end(l, "stopped_by_owner", "session_ended", true) }
	}
	conf := rt.conf
	rt.mu.Unlock()
	if code != "" {
		l.cancel(nil)
		return refuse(code, why)
	}
	defer func() {
		rt.mu.Lock()
		delete(rt.jobs, j.ID)
		l.answered = true
		rt.mu.Unlock()
	}()
	defer context.AfterFunc(ctx, func() { rt.end(l, "agent_exit", "session_ended", true) })()

	// From here on every way out ends the lease.
	over := func() Result {
		reason := l.ended()
		<-l.done
		return controlLeaseResult(1, controlLeaseCode(reason), ControlSessionGrant{SessionID: l.id, Reason: reason}, nil)
	}
	fail := func(exit int, code, why string) Result {
		if l.ctx.Err() != nil {
			return over()
		}
		rt.end(l, code, "session_denied", false)
		if reason := l.ended(); reason != code { // something else ended it first
			return over()
		}
		return controlLeaseResult(exit, code, ControlSessionGrant{SessionID: l.id, Mode: mode, Reason: why}, nil)
	}

	rt.probing.Lock() // a look that began before the lease; new ones are skipped now
	p := rt.desk.Probe(l.ctx)
	rt.probing.Unlock()
	if !slices.Contains(p.Caps, "screenshot") || !slices.Contains(p.Caps, "mouse") && !slices.Contains(p.Caps, "keyboard") {
		return fail(1, "unsupported", cmp.Or(controlCleanText(p.Reason, 500), "this computer cannot be controlled"))
	}
	l.ui = controlUIFactory(conf.StopHotkey)
	if bar, hotkey, why := l.ui.Available(); !bar || !hotkey {
		missing := "the control bar"
		if bar {
			missing = "the stop key"
		} else if !hotkey {
			missing = "the control bar and the stop key"
		}
		return fail(1, "no_indicator", strings.TrimSuffix(missing+" cannot be provided on this computer: "+controlCleanText(why, 500), ": "))
	}
	if e := rt.mark(l); errors.Is(e, errControlLocked) { // another account, or a second agent
		return fail(1, "busy", "another control session is waiting for approval or live on this computer")
	} else if e != nil {
		return fail(2, "audit_error", "the session marker cannot be written on this computer")
	}
	if l.ctx.Err() != nil { // nobody is asked about a session that has been stopped
		return over()
	}
	if e := rt.note(ControlAuditEntry{Event: "session_requested", Session: l.id, Job: j.ID, Client: client, Mode: mode, Goal: purpose}); e != nil {
		return fail(2, "audit_error", "the control log cannot be written on this computer")
	}
	minutes := q.Minutes
	if minutes < 1 {
		minutes = controlDefaultMinutes
	}
	minutes = min(minutes, conf.MaxMinutes, controlMaxMinutes)

	if mode == controlModeAsk {
		if code, why := rt.ask(l, ControlPrompt{Client: client, Purpose: purpose, Device: controlCleanText(rt.host, 80), Minutes: minutes, Timeout: controlConsentWait}); code != "" {
			return fail(1, code, why)
		}
	}
	if rt.reload() { // the person may have switched control off in the meantime
		rt.revokeAny("control_disabled")
	}
	if l.ctx.Err() != nil {
		return over()
	}

	// The bar comes first, then the lease. Show can take a while, and that time counts.
	expires := time.Now().Add(time.Duration(minutes) * time.Minute)
	if e := l.ui.Show(ControlBanner{Client: client, Hotkey: conf.StopHotkey, Expires: expires}); e != nil {
		return fail(1, "no_indicator", "the control bar cannot be shown: "+controlCleanText(e.Error(), 500))
	}
	hotkey := ""
	if h, ok := l.ui.(interface{ HotkeyLabel() string }); ok {
		hotkey = controlCleanText(h.HotkeyLabel(), 60)
	}
	stopped := l.ui.Stopped()
	rt.mu.Lock()
	l.shown, l.hotkey, l.caps = true, hotkey, slices.Clone(p.Caps)
	gone := l.over
	rt.mu.Unlock()
	if gone { // it ended while the bar came up, so nobody else takes the bar down
		l.ui.Hide()
		return over()
	}
	if hotkey == "" || stopped == nil {
		return fail(1, "no_indicator", "no stop key could be registered on this computer")
	}
	go func() {
		select {
		case <-stopped:
			rt.end(l, l.stopped("stopped_on_device"), "session_ended", true)
		case <-l.ctx.Done():
		}
	}()
	if e := rt.mark(l); e != nil { // its age counts from here
		return fail(2, "audit_error", "the session marker cannot be written on this computer")
	}
	if e := rt.note(ControlAuditEntry{Event: "session_granted", Session: l.id, Job: j.ID, Client: client, Mode: mode, Keys: hotkey, Goal: purpose}); e != nil {
		return fail(2, "audit_error", "the control log cannot be written on this computer")
	}
	rt.mu.Lock()
	if !l.over {
		l.live, l.started, l.expires = true, time.Now(), expires
		l.timer = time.AfterFunc(time.Until(expires), func() { rt.end(l, "expired", "session_ended", true) })
		rt.probe = p // no poke: the next sync reports the lease, after the result of this job
	}
	caps := rt.capabilities()
	rt.mu.Unlock()
	if l.ctx.Err() != nil {
		return over()
	}
	log.Printf("control session %s started for %s, %d minutes, mode %s", l.id, cmp.Or(client, "an unnamed program"), minutes, mode)

	g := ControlSessionGrant{SessionID: l.id, Granted: true, Mode: mode, Caps: caps, Hotkey: hotkey}
	g.Displays, _ = rt.desk.Displays(l.ctx)
	var shot *controlLeaseShot
	if q.FirstShot {
		c, done := rt.job(ctx, l, "", controlLeaseInput)
		e := rt.touch(c, l, func() (e error) {
			shot, e = rt.shoot(c, l, nil, "")
			return e
		})
		done()
		if e != nil {
			g.Reason = "no first screenshot: " + controlCleanText(e.Error(), 300)
		} else {
			g.Frame = &shot.ref
		}
	}
	if l.ctx.Err() != nil {
		return over()
	}
	rt.mu.Lock()
	g.ExpiresIn = max(0, int(l.left().Seconds()))
	rt.mu.Unlock()
	return controlLeaseResult(0, "", g, shot)
}

// mark writes the marker that keeps the control command from raising the mode.
// Not once the session is over: end has removed the marker, or is about to.
func (rt *controlRuntime) mark(l *controlLease) error {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if l.over {
		return nil
	}
	if l.marker != nil {
		return controlLeaseMarkerTouch(l.marker)
	}
	f, e := controlLeaseMarkerTake()
	l.marker = f
	return e
}

// ask puts the question to the person at this computer. Only a clear yes while
// the request is still wanted counts.
func (rt *controlRuntime) ask(l *controlLease, p ControlPrompt) (code, why string) {
	ctx, cancel := context.WithTimeout(l.ctx, controlConsentWait)
	defer cancel()
	yes, e := l.ui.Ask(ctx, p)
	rt.mu.Lock()
	defer rt.mu.Unlock()
	switch {
	case l.ctx.Err() != nil: // taken back while the question was on the screen; counts too, or it could be asked for ever
		code = "stopped"
	case yes && e == nil && ctx.Err() == nil:
		rt.refusals = nil
		return "", ""
	case errors.Is(e, context.DeadlineExceeded) || ctx.Err() != nil:
		code, why = "consent_timeout", "consent_timeout"
	case e != nil:
		code, why = "denied", "nobody could be asked at this computer: "+controlCleanText(e.Error(), 500)
	default:
		code, why = "denied", "denied"
	}
	now := time.Now()
	rt.refusals = slices.DeleteFunc(rt.refusals, func(t time.Time) bool { return now.Sub(t) > controlDenyWindow })
	if rt.refusals = append(rt.refusals, now); len(rt.refusals) >= controlDenyLimit {
		rt.refusals, rt.quiet = nil, now.Add(controlDenyWindow)
	}
	return code, why
}

// authorize returns the live session with this id, or why there is none. Every
// step and task passes here, whatever the gateway believes.
func (rt *controlRuntime) authorize(sessionID string) (*controlLease, string) {
	rt.mu.Lock()
	l, last := rt.lease, rt.last
	switch {
	case sessionID == "":
		l = nil
	case l != nil && l.id == sessionID && !l.over:
		if !l.live {
			rt.mu.Unlock()
			return nil, "pending_consent"
		}
		if l.left() > 0 {
			rt.mu.Unlock()
			return l, ""
		}
		rt.mu.Unlock()
		rt.end(l, "expired", "session_ended", true)
		return nil, "expired"
	}
	rt.mu.Unlock()
	if sessionID != "" && last.SessionID == sessionID {
		return nil, controlLeaseCode(last.Reason)
	}
	return nil, "no_session"
}

// job is the context of one job inside a session: it ends with the session,
// with the job's own context, when the gateway cancels the job, and after d.
func (rt *controlRuntime) job(parent context.Context, l *controlLease, id string, d time.Duration) (ctx context.Context, done func()) {
	ctx, cancel := context.WithTimeout(l.ctx, d)
	unlink := context.AfterFunc(parent, cancel)
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if id != "" {
		if rt.dropped[id] {
			cancel()
		}
		rt.jobs[id] = cancel
	}
	return ctx, func() {
		unlink()
		cancel()
		rt.mu.Lock()
		delete(rt.jobs, id)
		rt.mu.Unlock()
	}
}

var (
	errControlLeaseBar   = errors.New("the control bar is no longer on the screen")
	errControlLeaseAudit = errors.New("the control log cannot be written on this computer")
)

// touch runs f, which looks at or acts on the screen, while the session is
// live. An ending session waits for it before it takes the bar down.
func (rt *controlRuntime) touch(ctx context.Context, l *controlLease, f func() error) error {
	select {
	case l.hands <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	e := ctx.Err()
	if e == nil {
		e = f()
	}
	<-l.hands
	if e != nil && ctx.Err() == nil && (errors.Is(e, context.Canceled) || l.stopped("") != "") {
		// Stop cuts a running input short by itself, and the session ends a moment
		// later. The caller has to hear of the Stop, not of a failed input.
		select {
		case <-ctx.Done():
		case <-time.After(controlLeaseHands):
		}
	}
	return e
}

// banner names the action on the bar. It is also the check that the bar is
// still there. Only inside touch: a late call would bring back a bar that has
// just gone.
func (rt *controlRuntime) banner(l *controlLease, m hudMsg) error {
	rt.mu.Lock()
	b := ControlBanner{Client: l.client, Detail: hudLine(m, indicatorLang("")), Hotkey: l.hotkey, Expires: l.expires}
	rt.mu.Unlock()
	if l.ui.Show(b) != nil {
		return errControlLeaseBar
	}
	return nil
}

// shoot takes the screenshot of one display and keeps it as the one that later
// clicks refer to. nil means the display of the last one, at first the primary.
func (rt *controlRuntime) shoot(ctx context.Context, l *controlLease, display *int, detail string) (*controlLeaseShot, error) {
	shot, _, e := rt.capture(ctx, l, display, detail)
	return shot, e
}

// capture is shoot plus the picture before it was encoded.
func (rt *controlRuntime) capture(ctx context.Context, l *controlLease, display *int, detail string) (*controlLeaseShot, image.Image, error) {
	rt.mu.Lock()
	if display == nil && l.shot != nil {
		display = &l.shot.screen.Index
	}
	rt.mu.Unlock()
	if display == nil {
		ds, e := rt.desk.Displays(ctx)
		if e != nil {
			return nil, nil, e
		}
		if len(ds) == 0 {
			return nil, nil, errors.New("no display found")
		}
		display = &ds[max(0, slices.IndexFunc(ds, func(d ControlDisplay) bool { return d.Primary }))].Index
	}
	img, d, e := rt.desk.Capture(ctx, *display)
	if e != nil {
		return nil, nil, e
	}
	b, w, h, e := encodeControlFrame(img, detail)
	if e != nil {
		return nil, nil, e
	}
	if e = ctx.Err(); e != nil {
		return nil, nil, e // it was taken at the last moment, but the session is over
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	l.frames++
	l.shot = &controlLeaseShot{screen: d, jpeg: b, ref: ControlFrameRef{Seq: l.frames, Display: d.Index, W: w, H: h,
		ScreenW: cmp.Or(d.PxW, d.W), ScreenH: cmp.Or(d.PxH, d.H), MIME: "image/jpeg", Bytes: len(b)}}
	return l.shot, img, nil
}

// controlLeaseStep is one step after every check, in input units.
type controlLeaseStep struct {
	in      ControlInput // Kind "" for a screenshot or a wait
	wait    time.Duration
	display *int // which display the screenshot after it shows; nil: the same as before
	hud     hudMsg
	entry   ControlAuditEntry
}

// plan turns a valid request into input for this device, or says why not.
func (rt *controlRuntime) plan(ctx context.Context, l *controlLease, q *ControlStepRequest) (s controlLeaseStep, code string, e error) {
	rt.mu.Lock()
	shot, caps := l.shot, l.caps
	rt.mu.Unlock()
	need := map[string]string{"screenshot": "screenshot", "wait": "screenshot", "type": "keyboard", "key": "keyboard"}[q.Kind]
	if need = cmp.Or(need, "mouse"); !slices.Contains(caps, need) {
		return s, "unsupported", errors.New("this computer offers no " + need + " control")
	}
	ds, e := rt.desk.Displays(ctx)
	if e != nil {
		return s, "adapter_error", e
	}
	find := func(index int) *ControlDisplay {
		if i := slices.IndexFunc(ds, func(d ControlDisplay) bool { return d.Index == index }); i >= 0 {
			return &ds[i]
		}
		return nil
	}
	s.entry = ControlAuditEntry{Event: "action", Action: q.Kind, Keys: controlKeysLogged(q.Keys), TextLen: utf8.RuneCountInString(q.Text)}
	s.hud = hudMsg{State: "act", Kind: q.Kind}
	switch q.Kind {
	case "screenshot":
		if q.Display != nil && find(*q.Display) == nil {
			return s, "invalid_arguments", errors.New("there is no such display")
		}
		s.display, s.entry.Display = q.Display, q.Display
		return s, "", nil
	case "wait":
		s.wait = time.Duration(q.MS) * time.Millisecond
		return s, "", nil
	case "type":
		if !slices.Contains(caps, "unicode_text") && strings.IndexFunc(q.Text, func(r rune) bool { return r >= utf8.RuneSelf }) >= 0 {
			return s, "unsupported", errors.New("this computer takes only plain English letters, digits and signs")
		}
		s.in = ControlInput{Kind: "type", Text: q.Text}
		s.hud.Detail = controlLeaseTyped(s.entry.TextLen)
		return s, "", nil
	case "key":
		mods, key, e := normalizeKeys([]string{q.Keys})
		if e != nil {
			return s, "invalid_arguments", e
		}
		s.in = ControlInput{Kind: "key", Key: key, Mods: mods}
		s.hud.Detail = strings.Join(chordKeys(mods, key), " + ")
		return s, "", nil
	}

	// The rest points at the last screenshot.
	if shot == nil {
		return s, "stale_frame", errors.New("take a screenshot first: coordinates are pixels of the last one")
	}
	d := find(shot.screen.Index)
	if d == nil || d.X != shot.screen.X || d.Y != shot.screen.Y || d.W != shot.screen.W || d.H != shot.screen.H {
		return s, "stale_frame", errors.New("the display has changed since the last screenshot; use the new one")
	}
	s.in = ControlInput{Kind: "click", Button: "left", Count: 1, Display: d.Index}
	s.entry.Display = &d.Index
	if s.in.X, s.in.Y, e = controlPoint(*q.X, *q.Y, shot.ref.W, shot.ref.H, *d); e != nil {
		return s, "invalid_arguments", e
	}
	s.entry.X, s.entry.Y = &s.in.X, &s.in.Y
	s.hud.Kind = "click"
	switch q.Kind {
	case "double_click":
		s.in.Count, s.hud.Detail = 2, "double click"
	case "right_click":
		s.in.Button, s.hud.Detail = "right", "right click"
	case "move":
		s.in.Kind, s.hud.Kind = "move", "move"
	case "drag":
		s.in.Kind, s.hud.Kind = "drag", "drag"
		if s.in.X2, s.in.Y2, e = controlPoint(*q.ToX, *q.ToY, shot.ref.W, shot.ref.H, *d); e != nil {
			return s, "invalid_arguments", e
		}
		s.entry.X2, s.entry.Y2 = &s.in.X2, &s.in.Y2
	case "scroll":
		n := cmp.Or(q.Amount, 3)
		s.in.Kind, s.hud.Kind, s.hud.Detail = "scroll", "scroll", q.Direction
		switch q.Direction {
		case "up":
			s.in.DY = -n
		case "down":
			s.in.DY = n
		case "left":
			s.in.DX = -n
		case "right":
			s.in.DX = n
		}
	}
	return s, "", nil
}

// controlLeaseTyped describes typing without the text.
func controlLeaseTyped(n int) string {
	if indicatorLang("") == "fa" {
		return persianDigits(fmt.Sprint(n)) + " نویسه"
	}
	return fmt.Sprintf("%d characters", n)
}

// execStep carries out one step and returns the screen after it.
func (rt *controlRuntime) execStep(ctx context.Context, j *Job) Result {
	begun := time.Now()
	var q ControlStepRequest
	var l *controlLease
	var shot *controlLeaseShot
	answer := func(exit int, code, message string) Result {
		r := ControlStepResult{SessionID: q.SessionID, Kind: controlCleanText(q.Kind, 32), OK: code == "", Code: code, Message: message, ElapsedMS: int(time.Since(begun).Milliseconds())}
		if l != nil && l.ctx.Err() == nil {
			rt.mu.Lock()
			r.SecondsLeft = max(0, int(l.left().Seconds()))
			if shot != nil && !l.told && !l.ui.ExcludedFromCapture() {
				l.told = true
				r.Message = strings.TrimSpace(r.Message + ` The bar "AI is controlling this computer" in the picture is the control indicator. Clicking its Stop button ends the session.`)
			}
			rt.mu.Unlock()
		} else {
			shot = nil
		}
		if shot != nil {
			r.Frame = &shot.ref
		}
		return controlLeaseResult(exit, code, r, shot)
	}
	refuse := func(code, message string) Result {
		_ = rt.note(ControlAuditEntry{Event: "refused", Session: controlCleanText(q.SessionID, 128), Job: j.ID, Action: controlCleanText(q.Kind, 32), Result: "refused", Reason: code})
		return answer(1, code, message)
	}
	e := controlLeaseDecode(j, &q)
	if e == nil {
		e = validateControlStep(runtime.GOOS, &q) // again, whatever the gateway checked
	}
	if e == nil && q.DeviceID != rt.cfg.DeviceID {
		e = errors.New("the step is for another device")
	}
	if e != nil {
		return refuse("invalid_arguments", e.Error())
	}
	var code string
	if l, code = rt.authorize(q.SessionID); code != "" {
		return refuse(code, "there is no live control session with this id")
	}
	c, done := rt.job(ctx, l, j.ID, controlLeaseInput)
	defer done()
	s, code, e := rt.plan(c, l, &q)
	if code == "stale_frame" { // the caller needs a new picture anyway
		_ = rt.touch(c, l, func() (e error) {
			shot, e = rt.shoot(c, l, nil, q.Detail)
			if e != nil {
				rt.mu.Lock()
				l.shot = nil // that display is gone: back to the primary one
				rt.mu.Unlock()
				shot, e = rt.shoot(c, l, nil, q.Detail)
			}
			return e
		})
	}
	if code != "" && c.Err() == nil {
		return refuse(code, controlCleanText(e.Error(), 300))
	}
	rt.mu.Lock()
	l.steps++
	s.entry.Session, s.entry.Seq, s.entry.Job = l.id, l.steps, j.ID
	rt.mu.Unlock()
	acted := false
	e = rt.touch(c, l, func() (e error) {
		if e = rt.banner(l, s.hud); e != nil {
			return e
		}
		if rt.note(s.entry) != nil {
			return errControlLeaseAudit
		}
		if s.in.Kind != "" {
			if e = c.Err(); e != nil {
				return e // it ended while the bar and the log were written
			}
			if e = rt.desk.Input(c, s.in); e != nil {
				return e
			}
			if s.in.Kind != "move" {
				s.wait = controlLeaseSettle
			}
		}
		if s.wait > 0 {
			if e = sleepCtx(c, s.wait); e != nil {
				return e
			}
		}
		acted = true
		shot, e = rt.shoot(c, l, s.display, q.Detail)
		return e
	})
	if e == nil {
		return answer(0, "", "")
	}
	rt.release()
	if errors.Is(e, errControlLeaseBar) {
		rt.end(l, l.stopped("indicator_lost"), "session_ended", true)
	}
	code, message := rt.failure(c, l, e)
	if code == "adapter_error" {
		if acted {
			message = "the action was carried out, but there is no screenshot of the result: " + message
		} else {
			_ = rt.touch(c, l, func() (e error) {
				shot, e = rt.shoot(c, l, s.display, q.Detail)
				return e
			})
		}
	}
	_ = rt.note(ControlAuditEntry{Event: "action", Session: l.id, Seq: s.entry.Seq, Job: j.ID, Action: q.Kind, Result: map[bool]string{true: "stopped", false: "failed"}[l.ctx.Err() != nil], Reason: code})
	return answer(2, code, message)
}

// failure names what ended a step or task early.
func (rt *controlRuntime) failure(ctx context.Context, l *controlLease, e error) (code, message string) {
	switch {
	case l.ctx.Err() != nil:
		return controlLeaseCode(l.ended()), "the control session has ended (" + l.ended() + ")"
	case errors.Is(e, errControlLeaseAudit):
		return "audit_error", e.Error()
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return "timeout", "the time for this was not enough"
	case ctx.Err() != nil:
		return "stopped", "this was cancelled"
	}
	return "adapter_error", controlCleanText(e.Error(), 300)
}
