package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// controlTestJob puts a job straight into the state, past every check of the tools.
func controlTestJob(g *Gateway, id, device, owner, op, session string, request any) *Job {
	b, _ := json.Marshal(request)
	path, _ := json.Marshal(ControlJobSummary{Session: session})
	j := &Job{ID: id, DeviceID: device, Owner: owner, CloudSubject: owner, Operation: op, Path: string(path),
		Data: base64.StdEncoding.EncodeToString(b), Timeout: 30, Status: "queued", Created: time.Now().UTC()}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.state.Jobs[id] = j
	return j
}

func TestControlSyncNeedsTheDevice(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	for _, x := range []struct {
		name string
		body any
		head []string
		want int
	}{
		{"no token", a.report("ask"), []string{"Authorization", ""}, 401},
		{"wrong token", a.report("ask"), []string{"Authorization", "Bearer x"}, 401},
		{"browser", a.report("ask"), []string{"Origin", nabuOrigin}, 403},
		{"no JSON", []byte("{"), nil, 400},
		{"too large", []byte(`{"reason":"` + strings.Repeat("x", controlSyncBody) + `"}`), nil, 413},
		{"unknown fields of a newer device", []byte(`{"mode":"ask","tomorrow":{"a":1}}`), nil, 200},
	} {
		if code, b, _ := a.call(pathAgentControlSync, x.body, x.head...); code != x.want {
			t.Errorf("%s: %d %s", x.name, code, b)
		}
	}
	if code, _, _ := a.call(pathAgentControlSync, []byte("{"), "Authorization", "Bearer x"); code != 401 {
		t.Errorf("a stranger must hear 401 before the body is looked at, got %d", code)
	}
}

func TestControlSyncStoresAndAnswers(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", "")
	in := a.report(controlModeUnattended)
	in.Caps = append(in.Caps, "root", "allow_exec")
	in.Reason, in.Apps = "a\nb\u202e", []string{"notepad", "", strings.Repeat("y", 100)}
	start := time.Now()
	sig, code := a.sync(in)
	if code != 200 || !sig.Enabled || sig.Vision || sig.RetryAfter != 15 || len(sig.Stop)+len(sig.CancelJobs)+len(sig.Ack) != 0 {
		t.Fatalf("%d %+v", code, sig)
	}
	if time.Since(start) >= controlSyncHold {
		t.Fatal("a device with nothing pending must be answered at once")
	}
	c := g.state.Devices["pc"].Control
	if c.Mode != controlModeUnattended || slices.Contains(c.Caps, "root") || len(c.Caps) != 6 || c.Reason != "a b" || len(c.Apps) != 2 || len(c.Apps[1]) != 64 || c.Version != "9.9" {
		t.Fatalf("%+v", c)
	}
	t.Setenv(envNabuGateKey, controlTestKey)
	if sig, _ = a.sync(in); !sig.Vision {
		t.Fatal("vision is not announced")
	}
}

func TestControlSyncHoldEndsWithStop(t *testing.T) {
	g := controlTestGateway(t)
	controlSyncHold = 60 * time.Second
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	id := a.session("alice")
	state := a.report(controlModeAsk)
	state.Lease = &ControlLeaseState{SessionID: id, Mode: controlModeAsk, SecondsLeft: 800}
	got := make(chan ControlSignal, 1)
	before := time.Now()
	g.mu.Lock()
	g.state.ControlSessions[id].Synced = before.Add(-time.Minute)
	g.mu.Unlock()
	go func() { s, _ := a.sync(state); got <- s }()
	controlTestUntil(t, g, "the held sync", func() bool { return !g.state.ControlSessions[id].Synced.Before(before) })
	select {
	case s := <-got:
		t.Fatalf("a quiet sync was not held: %+v", s)
	default:
	}
	controlTestTool(g, "alice", toolControlSession, map[string]any{"action": "stop", "device_id": "pc"})
	if s := <-got; len(s.Stop) != 1 || s.Stop[0] != id || s.RetryAfter != 0 {
		t.Fatalf("%+v", s)
	}
	// The answer may be lost with the connection: as long as the device reports the lease, it is told again.
	if s, _ := a.sync(state); len(s.Stop) != 1 || s.Stop[0] != id {
		t.Fatalf("the stop was not repeated: %+v", s)
	}
}

func TestControlSyncIgnoresForeignSessions(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	b := startFakeAgent(t, g, "other", "alice", "windows", controlModeAsk)
	c := startFakeAgent(t, g, "bobs", "bob", "windows", controlModeAsk)
	live := a.session("alice")
	controlTestJob(g, "task", "pc", "alice", opControlTask, live, ControlTaskRequest{}).Status = "running"
	waiting := &ControlSession{ID: "waiting", DeviceID: "pc", Owner: "alice", Status: "requested", Minutes: 15, JobID: "ask", Requested: time.Now()}
	controlTestJob(g, "ask", "pc", "alice", opControlSession, "waiting", ControlSessionRequest{})
	g.mu.Lock()
	g.state.ControlSessions["waiting"] = waiting
	// A session of this very device, but of the owner it had before.
	g.state.ControlSessions["old"] = &ControlSession{ID: "old", DeviceID: "other", Owner: "carol", Status: "requested", Minutes: 15, JobID: "ask", Requested: time.Now()}
	before, _ := json.Marshal(g.state.ControlSessions[live])
	g.mu.Unlock()
	controlSyncHold = 10 * time.Millisecond
	for _, x := range []*fakeAgent{b, c} {
		for _, id := range []string{live, "waiting", "old", "no-such-session"} {
			in := x.report(controlModeAsk)
			in.Lease, in.Pending = &ControlLeaseState{SessionID: id, SecondsLeft: 9000}, id
			in.Ended = []ControlEnded{{SessionID: id, Reason: "stopped_on_device"}}
			in.Task = &ControlTaskProgress{JobID: "task", State: "act", Step: 7, Detail: "foreign"}
			sig, code := x.sync(in)
			if code != 200 || len(sig.CancelJobs) != 0 || len(sig.Ack) != 1 {
				t.Errorf("%s about %s: %d %+v", x.id, id, code, sig)
			}
		}
	}
	after, _ := json.Marshal(g.state.ControlSessions[live])
	if string(before) != string(after) || waiting.Status != "requested" {
		t.Fatalf("another device changed a session:\n%s\n%s\n%+v", before, after, waiting)
	}
	if v := g.hub().tasks["task"]; v != nil {
		t.Fatalf("another device reported on a task: %+v", v.p)
	}
	if len(g.state.ControlSessions) != 3 {
		t.Fatal("a report created a session")
	}
}

func TestControlSyncCannotExtendSession(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	id := a.session("alice")
	s := g.state.ControlSessions[id]
	expires := s.Expires
	controlSyncHold = 10 * time.Millisecond
	in := a.report(controlModeAsk)
	in.Lease = &ControlLeaseState{SessionID: id, Mode: controlModeUnattended, SecondsLeft: 36000}
	a.sync(in)
	if !s.Expires.Equal(expires) || s.Mode != controlModeAsk {
		t.Fatalf("expires moved from %v to %v, mode %s", expires, s.Expires, s.Mode)
	}
	in.Lease.SecondsLeft = 60 // the clock of the device ran faster: shorter is taken
	a.sync(in)
	if left := time.Until(s.Expires); left > time.Minute {
		t.Fatal("a shorter lease was not taken over", left)
	}
	// An ended session stays ended, whatever the device says.
	controlTestTool(g, "alice", toolControlSession, map[string]any{"action": "stop", "device_id": "pc"})
	a.sync(in)
	if s.Status != "ended" {
		t.Fatal("a report revived an ended session")
	}
}

func TestControlDispatchNeedsLiveSession(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	step := ControlStepRequest{SessionID: "ghost", DeviceID: "pc", Kind: "screenshot"}
	none := func(why string) {
		t.Helper()
		// Straight into the handler: it is over when the call returns, so it cannot take a later job.
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		r := httptest.NewRequest("POST", "/v1/agent/poll", nil).WithContext(ctx)
		r.Header.Set("X-Device-ID", a.id)
		r.Header.Set("Authorization", "Bearer "+a.auth)
		w := httptest.NewRecorder()
		g.routes().ServeHTTP(w, r)
		if w.Code != 200 || w.Body.Len() != 0 {
			t.Fatalf("%s: the poll answered %d %s", why, w.Code, w.Body.String())
		}
	}
	controlTestJob(g, "ghost-step", "pc", "alice", opControlStep, "ghost", step)
	controlTestJob(g, "ghost-task", "pc", "alice", opControlTask, "ghost", ControlTaskRequest{})
	controlTestJob(g, "ghost-session", "pc", "alice", opControlSession, "ghost", ControlSessionRequest{})
	none("no session")
	g.mu.Lock()
	g.state.Jobs = map[string]*Job{}
	g.mu.Unlock()

	id := a.session("alice")
	s, d := g.state.ControlSessions[id], g.state.Devices["pc"]
	j := controlTestJob(g, "step", "pc", "alice", opControlStep, id, step)
	good, control := *s, *d.Control
	for _, x := range []struct {
		why string
		set func()
	}{
		{"another session", func() { j.Path = `{"session":"ghost"}` }},
		{"another owner", func() { j.Owner = "bob" }},
		{"another caller", func() { j.CloudSubject = "bob" }},
		{"device sold", func() { d.Owner = "bob" }},
		{"ended", func() { s.Status = "ended" }},
		{"expired", func() { s.Expires = time.Now() }},
		{"stale mirror", func() { s.Synced = time.Now().Add(-controlMirrorTTL) }},
		{"mode off", func() { d.Control.Mode = controlModeOff }},
		{"stale step", func() { j.Created = time.Now().Add(-controlStepDispatchTTL) }},
	} {
		g.mu.Lock()
		c := control
		*s, d.Control, d.Owner = good, &c, "alice"
		j.Path, j.Owner, j.CloudSubject, j.Created = `{"session":"`+id+`"}`, "alice", "alice", time.Now()
		if !g.controlDispatchAllowed(d, j) {
			t.Fatalf("before %q: the good step is refused", x.why)
		}
		x.set()
		if g.controlDispatchAllowed(d, j) {
			t.Errorf("%s: allowed", x.why)
		}
		g.mu.Unlock()
		none(x.why)
	}
	t.Setenv(envCloudControl, "")
	if g.controlDispatchAllowed(d, j) {
		t.Error("allowed while control is off")
	}
	if !g.controlDispatchAllowed(d, &Job{Operation: "ping"}) {
		t.Error("a job of another kind must pass")
	}
}

func TestControlTextClearedOnCancelAndExpiry(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	a.session("alice")
	old := controlStepDispatchTTL
	t.Cleanup(func() { controlStepDispatchTTL = old })
	controlSyncWait = 10 * time.Millisecond
	typed := func(text string) (id, data string) {
		t.Helper()
		r := controlTestTool(g, "alice", toolComputer, map[string]any{"device_id": "pc", "action": "type", "text": text})
		id, _ = r.text["request_id"].(string)
		if r.text["status"] != "running" || g.state.Jobs[id] == nil {
			t.Fatal(r.raw)
		}
		data = g.state.Jobs[id].Data
		if !strings.Contains(controlTestFile(t, g), data) {
			t.Fatal("the test needs the payload on disk first")
		}
		return id, data
	}
	id, data := typed("cancelled words")
	if w := controlTestWeb(g, "bob", "POST", "/v1/workspace/jobs/"+id+"/cancel", nil); w.Code != 404 {
		t.Fatal("another account cancelled", w.Code)
	}
	if w := controlTestWeb(g, "alice", "POST", "/v1/workspace/jobs/"+id+"/cancel", nil); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	a.sync(a.report(controlModeAsk))
	if j := g.state.Jobs[id]; j.Status != "cancelled" || j.Data != "" || strings.Contains(controlTestFile(t, g), data) {
		t.Fatalf("after a cancel: %+v", j)
	}
	id, data = typed("expired words")
	controlStepDispatchTTL = 0
	a.sync(a.report(controlModeAsk))
	if j := g.state.Jobs[id]; j.Status != "expired" || j.Data != "" || strings.Contains(controlTestFile(t, g), data) {
		t.Fatalf("after the time: %+v", j)
	}
	if r := controlTestTool(g, "alice", "request_result", map[string]any{"id": id}); r.code() != "timeout" {
		t.Fatal(r.raw)
	}
}

func TestControlSweepKeepsTheStateSmall(t *testing.T) {
	g := controlTestGateway(t)
	startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	now := time.Now().UTC()
	g.mu.Lock()
	defer g.mu.Unlock()
	g.state.ControlSessions = map[string]*ControlSession{}
	for i := 0; i < 230; i++ {
		id := "x" + time.Duration(i).String()
		g.state.Jobs[id] = &Job{ID: id, DeviceID: "pc", Owner: "alice", Operation: opControlStep, Status: "completed", Created: now.Add(time.Duration(i) * time.Second)}
		g.state.ControlSessions[id] = &ControlSession{ID: id, DeviceID: "pc", Owner: "alice", Status: "ended", Requested: now.Add(time.Duration(i) * time.Second), Ended: now}
	}
	g.state.Jobs["keep"] = &Job{ID: "keep", DeviceID: "pc", Owner: "alice", Operation: "open_url", Status: "completed"}
	g.state.ControlSessions["old"] = &ControlSession{ID: "old", DeviceID: "pc", Owner: "bob", Status: "ended", Ended: now.Add(-31 * 24 * time.Hour)}
	g.controlSweep(now)
	if len(g.state.Jobs) != 201 || g.state.Jobs["keep"] == nil || g.state.Jobs["x0s"] != nil || len(g.state.ControlSessions) != 200 {
		t.Fatal(len(g.state.Jobs), len(g.state.ControlSessions))
	}
}

func TestControlFrameBudget(t *testing.T) {
	g := controlTestGateway(t)
	now := time.Now()
	g.mu.Lock()
	defer g.mu.Unlock()
	h := g.hub()
	big := make([]byte, controlFrameBudget/4)
	for i, id := range []string{"a", "b", "c"} {
		h.frames[id] = &controlFrame{jpeg: big, expires: now.Add(controlFrameTTL + time.Duration(i-10)*time.Second)}
	}
	h.tasks["t"] = &controlTaskView{frame: big, frameAt: now.Add(-time.Minute)}
	g.controlKeepFrame("new", &controlFrame{jpeg: big}, now)
	if h.tasks["t"].frame != nil || len(h.frames) != 4 {
		t.Fatal("the oldest picture must go first")
	}
	g.controlKeepFrame("newer", &controlFrame{jpeg: big}, now)
	if h.frames["a"] != nil || h.frames["newer"] == nil || h.frames["new"] == nil {
		t.Fatal("wrong picture dropped")
	}
	g.controlMakeRoom(0, now.Add(controlFrameTTL))
	if len(h.frames) != 0 {
		t.Fatal("pictures outlive their time")
	}
}

func TestControlResultIsChecked(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	a.session("alice")
	png := []byte("\x89PNG\r\n\x1a\n")
	for _, x := range []struct {
		name string
		bend func(q ControlStepRequest, r *Result)
	}{
		{"wrong hash", func(_ ControlStepRequest, r *Result) { r.SHA256 = strings.Repeat("0", 64) }},
		{"no JPEG", func(q ControlStepRequest, r *Result) {
			*r = controlTestResult(ControlStepResult{SessionID: q.SessionID, OK: true}, png)
		}},
		{"too wide", func(q ControlStepRequest, r *Result) {
			*r = controlTestResult(ControlStepResult{SessionID: q.SessionID, OK: true}, controlTestJPEG(t, controlEdgeHigh+1, 10))
		}},
		{"another size than reported", func(q ControlStepRequest, r *Result) {
			*r = controlTestResult(ControlStepResult{SessionID: q.SessionID, OK: true, Frame: &ControlFrameRef{W: 1280, H: 720}}, controlTestJPEG(t, 640, 360))
		}},
		{"another session", func(q ControlStepRequest, r *Result) { r.Stdout = `{"session_id":"x","ok":true}` }},
		{"too much text", func(q ControlStepRequest, r *Result) { r.Stdout += strings.Repeat(" ", controlStdoutMax) }},
		{"free text beside the result", func(q ControlStepRequest, r *Result) { r.Stderr = "hello" }},
	} {
		reply := make(chan controlTestReply, 1)
		go func() {
			reply <- controlTestTool(g, "alice", toolComputer, map[string]any{"device_id": "pc", "action": "screenshot"})
		}()
		var q ControlStepRequest
		j := a.next(opControlStep, &q)
		r := controlTestStep(t, q)
		x.bend(q, &r)
		if code := a.result(j.ID, r); code != 400 {
			t.Errorf("%s: %d", x.name, code)
		}
		// The caller is told at once, and the device, which repeats an upload, is told to stop.
		if got := <-reply; got.code() != "adapter_error" || len(got.image) != 0 {
			t.Errorf("%s: %s", x.name, got.raw)
		}
		if code := a.result(j.ID, r); code != 200 {
			t.Errorf("%s, repeated: %d", x.name, code)
		}
	}
	// The stub of a device without control answers with stderr and exit code 1: that is a refusal.
	reply := make(chan controlTestReply, 1)
	go func() {
		reply <- controlTestTool(g, "alice", toolComputer, map[string]any{"device_id": "pc", "action": "screenshot"})
	}()
	var q ControlStepRequest
	j := a.next(opControlStep, &q)
	if code := a.result(j.ID, Result{ExitCode: 1, Error: "something else", Stderr: "secret path"}); code != 200 {
		t.Error(code)
	}
	if got := <-reply; got.code() != "adapter_error" || strings.Contains(controlTestFile(t, g), "secret path") {
		t.Error(got.raw)
	}
	if code, _, _ := a.call("/v1/agent/result/none", Result{}); code != http.StatusNotFound {
		t.Error(code)
	}
}
