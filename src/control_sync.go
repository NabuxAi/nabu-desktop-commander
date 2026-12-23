package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image/jpeg"
	"net/http"
	"slices"
	"time"
)

// The gateway side of the control wire: what the device reports (sync), when a job may leave the
// queue (dispatch), what a result may contain, and the sweep that keeps old payloads out of the
// state file.

const (
	controlSyncBody    = 64 << 10        // bytes of a sync request
	controlStdoutMax   = 16 << 10        // bytes of Result.Stdout of a control job
	controlIdleSync    = 15              // retry_after of a device with nothing pending, seconds
	controlSessionJob  = 90              // Job.Timeout of a control_session: the prompt waits 60 s
	controlGrantGrace  = 5 * time.Second // a sync may still miss a lease this young
	controlTellAgain   = time.Second     // the same stop or cancel is repeated at most this often
	controlStepsKept   = 200             // finished control_step jobs per device
	controlEndedKept   = 200             // ended sessions per owner
	controlEndedMaxAge = 30 * 24 * time.Hour
)

// controlHub is the in-memory side of control (Gateway.control): waiters, frames, signals, task
// views, rate windows. Nothing in it reaches the state file. Guarded by g.mu.
type controlHub struct {
	changed chan struct{}               // closed and replaced when a control job, session or task moved
	frames  map[string]*controlFrame    // job id -> screenshot of a finished job
	tasks   map[string]*controlTaskView // job id -> progress of a control_task
	cancels map[string][]string         // device id -> running tasks cancelled since its last sync
	told    map[string]time.Time        // device id "/" id -> when that stop or cancel was last sent
	plans   map[string]controlPlanEntry // owner -> plan
	rates   map[string]*controlRateWindow
	vision  map[string]bool // device ids with a vision call in flight
	dirty   bool            // counters changed since the last save
	saved   time.Time
}

// controlFrame is one screenshot, held in memory only.
type controlFrame struct {
	owner, device string
	jpeg          []byte
	ref           ControlFrameRef
	expires       time.Time
}

// hub returns the lazily created hub. Call with g.mu held.
func (g *Gateway) hub() *controlHub {
	if g.control == nil {
		g.control = &controlHub{changed: make(chan struct{}), frames: map[string]*controlFrame{},
			tasks: map[string]*controlTaskView{}, cancels: map[string][]string{}, told: map[string]time.Time{},
			plans: map[string]controlPlanEntry{}, rates: map[string]*controlRateWindow{}, vision: map[string]bool{}}
	}
	return g.control
}

// controlChanged wakes everybody who waits for a job, a session or a task. g.mu held.
func (g *Gateway) controlChanged() {
	h := g.hub()
	close(h.changed)
	h.changed = make(chan struct{})
}

// controlWakePoll does the same and lets the held polls look at the queue again. g.mu held.
func (g *Gateway) controlWakePoll() {
	g.controlChanged()
	if g.notify != nil {
		g.signal()
	}
}

// controlWait calls done with g.mu held until it is true, ctx ends or d has passed. It listens to
// g.notify as well, because the generic cancel route only signals there. Call without g.mu.
func (g *Gateway) controlWait(ctx context.Context, d time.Duration, done func() bool) bool {
	deadline := time.NewTimer(d)
	defer deadline.Stop()
	for {
		g.mu.Lock()
		if done() {
			g.mu.Unlock()
			return true
		}
		changed, queue := g.hub().changed, g.notify
		g.mu.Unlock()
		select {
		case <-ctx.Done():
			return false
		case <-deadline.C:
			return false
		case <-changed:
		case <-queue:
		}
	}
}

// awaitJob waits until job id is finished, ctx ends or d passes. Call without g.mu.
func (g *Gateway) awaitJob(ctx context.Context, id string, d time.Duration) bool {
	return g.controlWait(ctx, d, func() bool { return !controlJobOpen(g.state.Jobs[id]) })
}

func controlJobOpen(j *Job) bool { return j != nil && (j.Status == "queued" || j.Status == "running") }

// controlJobSummary reads Job.Path. A job that carries something else gets an empty summary.
func controlJobSummary(j *Job) (s ControlJobSummary) {
	if json.Unmarshal([]byte(j.Path), &s) != nil {
		return ControlJobSummary{}
	}
	return s
}

// controlQueueTTL is how long a control job may wait for the device.
func controlQueueTTL(j *Job) time.Duration {
	if j.Operation == opControlStep {
		return controlStepDispatchTTL
	}
	return controlSessionDispatchTTL
}

// liveControlSession returns the device's active, unexpired, recently synced session, or nil. g.mu held.
func (g *Gateway) liveControlSession(d *Device, now time.Time) *ControlSession {
	if !controlEnabled() || d == nil || d.Owner == "" || !cloudOnline(d) || !controlModeOn(d) {
		return nil
	}
	for _, s := range g.state.ControlSessions {
		if s.DeviceID == d.ID && s.Owner == d.Owner && s.Status == "active" && now.Before(s.Expires) && now.Sub(s.Synced) < controlMirrorTTL {
			return s
		}
	}
	return nil
}

func controlModeOn(d *Device) bool {
	return d.Control != nil && (d.Control.Mode == controlModeAsk || d.Control.Mode == controlModeUnattended)
}

// controlDispatchAllowed is one term of the poll predicate (g.mu held). It stays true for every job
// that is not a control job. For a control job it repeats, at the moment the job would leave the
// queue, what the enqueue checked: the owner, the local mode, the live session and the age.
func (g *Gateway) controlDispatchAllowed(d *Device, j *Job) bool {
	if !isControlOperation(j.Operation) {
		return true
	}
	now := time.Now()
	if !controlEnabled() || d == nil || d.Owner == "" || j.DeviceID != d.ID || j.Owner != d.Owner || j.CloudSubject != j.Owner ||
		now.Sub(j.Created) >= controlQueueTTL(j) {
		return false
	}
	id := controlJobSummary(j).Session
	if j.Operation == opControlSession {
		s := g.controlOwnSession(d, id)
		return controlModeOn(d) && now.Sub(d.Control.Synced) < controlMirrorTTL && s != nil && s.Status != "ended" && s.JobID == j.ID
	}
	s := g.liveControlSession(d, now)
	return s != nil && s.ID == id
}

// controlOwnSession is the session id names, if it belongs to this device and its present owner. g.mu held.
func (g *Gateway) controlOwnSession(d *Device, id string) *ControlSession {
	s := g.state.ControlSessions[id]
	if s == nil || d == nil || s.DeviceID != d.ID || s.Owner != d.Owner || s.Owner == "" {
		return nil
	}
	return s
}

// prepareControlResult validates the result of a control job and moves its image out of in
// (in.Data and in.SHA256 are empty afterwards). (nil, nil) for every other job.
// Called by result() with g.mu held, before the job record changes.
//
// A result that breaks the rules is answered with 400. The agent repeats an upload until it is told
// that the job is recorded or gone, so the job is closed here as failed: the repeated upload then
// ends with "already recorded", and the waiting caller hears about it at once.
func (g *Gateway) prepareControlResult(j *Job, in *Result) (*controlFrame, error) {
	if !isControlOperation(j.Operation) {
		return nil, nil
	}
	f, e := controlResultFrame(j, in)
	if e != nil {
		j.Result, j.Data = &Result{ExitCode: 2, Error: "adapter_error"}, ""
		j.Status, j.Finished = "failed", time.Now().UTC()
		g.finishControlJob(j, nil)
		_ = g.controlSave()
		return nil, e
	}
	if f != nil {
		f.owner, f.device = j.Owner, j.DeviceID
	}
	return f, nil
}

func controlResultFrame(j *Job, in *Result) (*controlFrame, error) {
	refused := in.ExitCode != 0 || in.Error != ""
	if len(in.Stdout) > controlStdoutMax {
		return nil, errors.New("control result is too long")
	}
	if in.Stderr != "" && !refused {
		return nil, errors.New("a control result has no stderr")
	}
	in.Stderr = "" // of a refusal: free text of the device, which has no place in the history
	var head struct {
		SessionID string           `json:"session_id"`
		Frame     *ControlFrameRef `json:"frame"`
	}
	if e := json.Unmarshal([]byte(in.Stdout), &head); e != nil || head.SessionID != controlJobSummary(j).Session {
		if !refused {
			return nil, errors.New("control result does not belong to this session")
		}
		in.Stdout = ""
	}
	if refused && !slices.Contains(controlErrorCodes, in.Error) {
		in.Error = "adapter_error"
	}
	data, sum := in.Data, in.SHA256
	in.Data, in.SHA256 = "", ""
	if data == "" {
		return nil, nil
	}
	if len(data) > base64.StdEncoding.EncodedLen(controlBytesHigh) {
		return nil, errors.New("control image is too large")
	}
	img, e := base64.StdEncoding.DecodeString(data)
	if e != nil {
		return nil, errors.New("control image is not base64")
	}
	if h := sha256.Sum256(img); !equal(sum, hex.EncodeToString(h[:])) {
		return nil, errors.New("control image hash does not match")
	}
	cfg, e := jpeg.DecodeConfig(bytes.NewReader(img))
	if e != nil || len(img) > controlBytesHigh || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > controlEdgeHigh || cfg.Height > controlEdgeHigh {
		return nil, errors.New("control image must be a JPEG of at most 1568 pixels")
	}
	f := &controlFrame{jpeg: img}
	if head.Frame != nil {
		f.ref = *head.Frame
		// Clicks are pixels of this picture and the device maps them with the size it reports here.
		if f.ref.W != cfg.Width || f.ref.H != cfg.Height {
			return nil, errors.New("control image size differs from the reported size")
		}
	}
	f.ref.W, f.ref.H, f.ref.MIME, f.ref.Bytes = cfg.Width, cfg.Height, "image/jpeg", len(img)
	return f, nil
}

// finishControlJob stores the frame, updates the session mirror and wakes waiters.
// Called by result() with g.mu held, after the state was persisted. f may be nil.
func (g *Gateway) finishControlJob(j *Job, f *controlFrame) {
	if !isControlOperation(j.Operation) {
		return
	}
	now := time.Now().UTC()
	if f != nil {
		g.controlKeepFrame(j.ID, f, now)
	}
	if j.Operation == opControlSession {
		g.controlApplyGrant(j, now)
	}
	g.controlWakePoll() // a task that waited for this session may leave the queue now
}

// controlKeepFrame keeps a screenshot for controlFrameTTL. g.mu held.
func (g *Gateway) controlKeepFrame(id string, f *controlFrame, now time.Time) {
	g.controlMakeRoom(len(f.jpeg), now)
	f.expires = now.Add(controlFrameTTL)
	g.hub().frames[id] = f
	time.AfterFunc(controlFrameTTL+time.Second, func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.controlMakeRoom(0, time.Now())
	})
}

// controlMakeRoom drops expired pictures and then the oldest ones until n more bytes fit into
// controlFrameBudget. A new picture is never refused for lack of room: only the newest one of a
// device is of use to a caller. g.mu held.
func (g *Gateway) controlMakeRoom(n int, now time.Time) {
	h := g.hub()
	for id, f := range h.frames {
		if !now.Before(f.expires) {
			delete(h.frames, id)
		} else {
			n += len(f.jpeg)
		}
	}
	for _, v := range h.tasks {
		if now.Sub(v.frameAt) >= controlFrameTTL {
			v.frame = nil
		}
		n += len(v.frame)
	}
	for n > controlFrameBudget {
		var oldest time.Time
		var drop func()
		size := 0
		for id, f := range h.frames {
			if at := f.expires.Add(-controlFrameTTL); drop == nil || at.Before(oldest) {
				oldest, size, drop = at, len(f.jpeg), func() { delete(h.frames, id) }
			}
		}
		for _, v := range h.tasks {
			if len(v.frame) > 0 && (drop == nil || v.frameAt.Before(oldest)) {
				oldest, size, drop = v.frameAt, len(v.frame), func() { v.frame = nil }
			}
		}
		if drop == nil {
			return
		}
		drop()
		n -= size
	}
}

// controlStateLoaded runs once after the state file was read: every mirrored session that is not
// ended becomes ended with reason "device_offline", and Data of unfinished control jobs is cleared.
func (g *Gateway) controlStateLoaded() {
	now, changed := time.Now().UTC(), false
	for _, j := range g.state.Jobs {
		if isControlOperation(j.Operation) && controlJobOpen(j) {
			j.Status, j.Finished, j.Data = "expired", now, ""
			changed = true
		}
	}
	for _, s := range g.state.ControlSessions {
		if s.Status != "ended" {
			g.endControlSession(s, "device_offline")
		}
	}
	g.controlSweep(now)
	if changed {
		_ = g.controlSave()
	}
}

// controlSweep keeps the control part of the state honest and small. It runs when the state was
// loaded, at the start of every sync and before every enqueue; g.mu held.
func (g *Gateway) controlSweep(now time.Time) {
	changed := false
	steps := map[string][]*Job{}
	for _, j := range g.state.Jobs {
		if !isControlOperation(j.Operation) {
			continue
		}
		over := now.Sub(j.Started) - time.Duration(j.Timeout)*time.Second // past its own time limit, when running
		if (j.Status == "queued" && now.Sub(j.Created) >= controlQueueTTL(j)) || (j.Status == "running" && over >= time.Hour) {
			j.Status, j.Finished, changed = "expired", now.UTC(), true
		}
		if !controlJobOpen(j) && now.Sub(j.Created) >= controlEndedMaxAge {
			delete(g.state.Jobs, j.ID)
			changed = true
			continue
		}
		if j.Data != "" && (!controlJobOpen(j) || (j.Status == "running" && over >= time.Minute)) {
			j.Data, changed = "", true
		}
		if j.Operation == opControlStep && !controlJobOpen(j) {
			steps[j.DeviceID] = append(steps[j.DeviceID], j)
		}
	}
	h := g.hub()
	for _, list := range steps {
		if len(list) > controlStepsKept {
			slices.SortFunc(list, func(a, b *Job) int { return b.Created.Compare(a.Created) })
			for _, j := range list[controlStepsKept:] {
				delete(g.state.Jobs, j.ID)
				delete(h.frames, j.ID)
			}
			changed = true
		}
	}
	ended := map[string][]*ControlSession{}
	for _, s := range g.state.ControlSessions {
		if s.Status != "ended" {
			if status, reason := g.controlSessionState(s, now); status == "ended" {
				g.endControlSession(s, reason)
				changed = true
			}
			continue
		}
		ended[s.Owner] = append(ended[s.Owner], s)
	}
	for _, list := range ended {
		slices.SortFunc(list, func(a, b *ControlSession) int { return b.Requested.Compare(a.Requested) })
		for i, s := range list {
			if i >= controlEndedKept || now.Sub(s.Ended) >= controlEndedMaxAge {
				delete(g.state.ControlSessions, s.ID)
				changed = true
			}
		}
	}
	for id, v := range h.tasks {
		if !controlJobOpen(g.state.Jobs[id]) && now.Sub(v.touched) >= controlFrameTTL {
			delete(h.tasks, id)
		}
	}
	for k, at := range h.told {
		if now.Sub(at) >= time.Minute {
			delete(h.told, k)
		}
	}
	for k, w := range h.rates {
		if now.Sub(w.start) >= time.Minute {
			delete(h.rates, k)
		}
	}
	for k, p := range h.plans {
		if now.Sub(p.until) >= 24*time.Hour { // an old answer still counts while the billing service is away
			delete(h.plans, k)
		}
	}
	if changed || (h.dirty && now.Sub(h.saved) >= 30*time.Second) {
		_ = g.controlSave()
	}
}

// controlOff answers 404 while control is disabled.
func controlOff(w http.ResponseWriter) bool {
	if controlEnabled() {
		return false
	}
	fail(w, 404, "control disabled")
	return true
}

// controlSync takes the device's own account of its control state and answers with what the owner
// wants stopped. The answer cannot switch control on, start a session or lengthen one.
func (g *Gateway) controlSync(w http.ResponseWriter, r *http.Request) {
	if controlOff(w) {
		return
	}
	if r.Header.Get("Origin") != "" {
		fail(w, 403, "Unsupported origin")
		return
	}
	g.mu.Lock()
	known := g.authDevice(r) != nil
	g.mu.Unlock()
	if !known {
		fail(w, 401, "unauthorized")
		return
	}
	var in ControlAgentState
	if e := json.NewDecoder(http.MaxBytesReader(w, r.Body, controlSyncBody)).Decode(&in); e != nil {
		if tooBig := new(http.MaxBytesError); errors.As(e, &tooBig) {
			fail(w, 413, "control state is too large")
			return
		}
		fail(w, 400, "invalid JSON")
		return
	}
	g.mu.Lock()
	d := g.authDevice(r)
	if d == nil {
		g.mu.Unlock()
		fail(w, 401, "unauthorized")
		return
	}
	device := d.ID
	ack := g.controlReport(d, &in, time.Now().UTC())
	g.mu.Unlock()

	hold := time.Duration(0)
	if in.Lease != nil || in.Pending != "" {
		hold = controlSyncHold
	}
	deadline := time.NewTimer(hold)
	defer deadline.Stop()
	for over := hold == 0; ; {
		g.mu.Lock()
		out, again := g.controlSignalFor(device, &in, time.Now())
		changed, queue := g.hub().changed, g.notify
		g.mu.Unlock()
		if out.Ack = ack; over || len(out.Stop)+len(out.CancelJobs)+len(out.Ack) > 0 {
			if hold == 0 {
				out.RetryAfter = controlIdleSync
			}
			write(w, 200, out)
			return
		}
		var repeat <-chan time.Time
		if again > 0 {
			repeat = time.After(again)
		}
		select {
		case <-r.Context().Done():
			return
		case <-deadline.C:
			over = true
		case <-changed:
		case <-queue:
		case <-repeat:
		}
	}
}

// controlReport stores what the device says about itself. It believes a device only about sessions
// and tasks of that device and its present owner; every other id changes nothing. g.mu held.
func (g *Gateway) controlReport(d *Device, in *ControlAgentState, now time.Time) (ack []string) {
	g.controlSweep(now)
	wasLive := g.liveControlSession(d, now)
	c := &DeviceControl{Mode: in.Mode, Reason: controlCleanText(in.Reason, 200), Version: controlCleanText(in.Version, 40), Synced: now}
	if c.Mode != controlModeAsk && c.Mode != controlModeUnattended {
		c.Mode = controlModeOff
	}
	for _, name := range controlCapNames {
		if slices.Contains(in.Caps, name) {
			c.Caps = append(c.Caps, name)
		}
	}
	c.Displays = in.Displays[:min(len(in.Displays), 16)]
	for _, app := range in.Apps[:min(len(in.Apps), 64)] {
		if app = controlCleanText(app, 64); app != "" {
			c.Apps = append(c.Apps, app)
		}
	}
	fresh := d.Control != nil && now.Sub(d.Control.Synced) < controlMirrorTTL && d.Control.Mode == c.Mode
	d.Control = c

	for _, e := range in.Ended[:min(len(in.Ended), 32)] {
		if e.SessionID == "" || len(e.SessionID) > 128 {
			continue
		}
		// Acknowledged whoever it belongs to, so that the device stops repeating it. The answer is the
		// same for an unknown and for a foreign id.
		ack = append(ack, e.SessionID)
		if s := g.controlOwnSession(d, e.SessionID); s != nil {
			g.endControlSession(s, e.Reason)
		}
	}
	lease := ""
	if in.Lease != nil {
		lease = in.Lease.SessionID
		if s := g.controlOwnSession(d, lease); s != nil && s.Status != "ended" {
			g.controlConfirm(s, in.Lease, now)
		}
	}
	for _, s := range g.state.ControlSessions {
		if s.DeviceID == d.ID && s.Status == "active" && s.ID != lease && now.Sub(s.Granted) > controlGrantGrace {
			g.endControlSession(s, "agent_exit") // the lease lives only in the memory of the device
		}
	}
	if s := g.controlOwnSession(d, in.Pending); s != nil && s.Status == "requested" {
		s.Status = "pending_consent"
		g.controlChanged()
	}
	if in.Task != nil {
		g.controlTaskProgress(d, in.Task, now)
	}
	if !fresh || g.liveControlSession(d, now) != wasLive {
		g.controlWakePoll()
	}
	return ack
}

// controlConfirm records that the device holds this lease. It can only shorten the session. g.mu held.
func (g *Gateway) controlConfirm(s *ControlSession, l *ControlLeaseState, now time.Time) {
	left := now.Add(time.Duration(max(0, min(l.SecondsLeft, s.Minutes*60))) * time.Second)
	first := s.Status != "active"
	if first {
		s.Status, s.Granted, s.Expires = "active", now, left
		if l.Mode == controlModeAsk || l.Mode == controlModeUnattended {
			s.Mode = l.Mode
		}
	}
	if left.Before(s.Expires) {
		s.Expires = left
	}
	s.Synced = now
	if first {
		g.controlChanged()
		_ = g.controlSave()
	}
}

// controlSignalFor says what the device has to stop, judged by what it reported and by the state
// now. A stop is repeated as long as the device still reports the lease, so an answer that got lost
// on a dead connection does no harm; the same id is sent at most once per controlTellAgain, and
// again says how long until then. g.mu held.
func (g *Gateway) controlSignalFor(device string, in *ControlAgentState, now time.Time) (out ControlSignal, again time.Duration) {
	h, d := g.hub(), g.state.Devices[device]
	out = ControlSignal{Enabled: true, Vision: nabuGateEnabled()}
	due := func(list *[]string, id string) {
		if id == "" || len(id) > 128 || slices.Contains(*list, id) {
			return
		}
		key := device + "/" + id
		if at, ok := h.told[key]; ok && now.Sub(at) < controlTellAgain {
			again = controlTellAgain - now.Sub(at)
			return
		}
		h.told[key] = now
		*list = append(*list, id)
	}
	reported := []string{in.Pending}
	if in.Lease != nil {
		reported = append(reported, in.Lease.SessionID)
	}
	for _, id := range reported {
		if s := g.controlOwnSession(d, id); s == nil || s.Status == "ended" {
			due(&out.Stop, id)
		}
	}
	for _, id := range h.cancels[device] {
		h.told[device+"/"+id] = now
		out.CancelJobs = append(out.CancelJobs, id)
	}
	delete(h.cancels, device)
	if in.Task != nil && in.Task.State != "done" {
		if j := g.state.Jobs[in.Task.JobID]; j != nil && j.DeviceID == device && j.Operation == opControlTask && (j.Status == "cancelled" || j.Status == "expired") {
			due(&out.CancelJobs, j.ID)
		}
	}
	return out, again
}
