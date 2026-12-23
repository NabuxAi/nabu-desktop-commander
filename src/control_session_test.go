package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func controlTestStart(g *Gateway, owner, device string, more ...any) chan controlTestReply {
	args := map[string]any{"action": "start", "device_id": device, "purpose": "test"}
	for i := 0; i+1 < len(more); i += 2 {
		args[more[i].(string)] = more[i+1]
	}
	out := make(chan controlTestReply, 1)
	go func() { out <- controlTestTool(g, owner, toolControlSession, args) }()
	return out
}

func TestControlSessionRefusals(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	d := g.state.Devices["pc"]
	start := map[string]any{"action": "start", "device_id": "pc"}
	good := *d.Control
	for _, x := range []struct {
		code string
		set  func()
	}{
		{"offline", func() { d.LastSeen = time.Now().Add(-time.Minute) }},
		{"unsupported", func() { d.Control = nil }},
		{"offline", func() { d.Control.Synced = time.Now().Add(-controlMirrorTTL) }},
		{"control_off", func() { d.Control.Mode, d.Control.Caps, d.Control.Reason = controlModeOff, nil, "allow_exec is on" }},
		{"unsupported", func() { d.Control.Caps = []string{"mouse"} }},
	} {
		c := good
		d.Control, d.LastSeen = &c, time.Now()
		x.set()
		r := controlTestTool(g, "alice", toolControlSession, start)
		if !r.isError || r.code() != x.code || r.text["message"] == "" || r.text["next"] == "" {
			t.Errorf("want %s, got %s", x.code, r.raw)
		}
		if x.code == "control_off" && !strings.Contains(r.raw, "allow_exec is on") {
			t.Errorf("the reason of the device is missing: %s", r.raw)
		}
	}
	d.Control = &good
	for _, args := range []map[string]any{{"action": "start"}, {"device_id": "pc"}, {"action": "extend", "device_id": "pc"}, {"action": "start", "device_id": "pc", "minutes": 61},
		{"action": "start", "device_id": "pc", "minutes": 0}, {"action": "start", "device_id": "pc", "mode": "unattended"}} {
		if r := controlTestTool(g, "alice", toolControlSession, args); r.code() != "invalid_arguments" {
			t.Errorf("%v: %s", args, r.raw)
		}
	}
	if len(g.state.Jobs) != 0 || len(g.state.ControlSessions) != 0 {
		t.Fatal("a refusal left something in the state")
	}
	// A phone without the touch capability is refused as unsupported, whatever it allows (L5).
	p := startFakeAgent(t, g, "phone", "alice", "android", "")
	p.sync(ControlAgentState{Mode: controlModeAsk, Caps: []string{"screenshot"}})
	if r := controlTestTool(g, "alice", toolPhone, map[string]any{"device_id": "phone", "action": "screenshot"}); r.code() != "unsupported" {
		t.Error(r.raw)
	}
	_ = a
}

func TestControlSessionAskGrantAndDeny(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	reply := controlTestStart(g, "alice", "pc")
	var q ControlSessionRequest
	j := a.next(opControlSession, &q)
	if q.DeviceID != "pc" || q.Minutes != 15 || q.Client != "oauth:client-1" || !q.FirstShot || j.Timeout != 90 || j.Owner != "alice" || j.CloudSubject != "alice" {
		t.Fatalf("request %+v job %+v", q, j)
	}
	// The device says that it waits for a person; status shows it at once to somebody who waits.
	state := a.report(controlModeAsk)
	state.Pending = q.SessionID
	go a.sync(state)
	controlTestUntil(t, g, "pending_consent", func() bool { return g.state.ControlSessions[q.SessionID].Status == "pending_consent" })
	controlSyncWait = 50 * time.Millisecond
	if r := controlTestTool(g, "alice", toolControlSession, map[string]any{"action": "status", "device_id": "pc"}); r.isError || r.text["status"] != "pending_consent" ||
		!strings.Contains(r.text["next"].(string), "Tell the user to approve") {
		t.Fatal(r.raw)
	}
	if r := controlTestTool(g, "alice", toolComputer, map[string]any{"action": "screenshot", "device_id": "pc"}); r.code() != "pending_consent" {
		t.Fatal(r.raw)
	}
	controlSyncWait = 20 * time.Second
	if code := a.result(j.ID, a.grant(q)); code != 200 {
		t.Fatal(code)
	}
	r := <-reply
	if r.isError || r.text["status"] != "active" || r.text["session_id"] != q.SessionID || r.text["mode"] != "ask" || r.text["stop_hotkey"] != "Ctrl+Alt+Shift+Esc" || len(r.image) == 0 {
		t.Fatal(r.raw)
	}
	if left := r.text["seconds_left"].(float64); left < 600 || left > 900 {
		t.Fatal("seconds_left", left)
	}
	if g.state.ControlSessions[q.SessionID].Client != "oauth:client-1" {
		t.Fatal("client label")
	}
	if r = controlTestTool(g, "alice", toolControlSession, map[string]any{"action": "stop", "device_id": "pc"}); r.isError || r.text["status"] != "ended" || r.text["reason"] != "stopped_by_owner" {
		t.Fatal(r.raw)
	}

	for _, x := range []struct{ code, reason string }{{"denied", "denied"}, {"consent_timeout", "consent_timeout"}, {"no_indicator", "indicator_lost"}, {"control_off", "control_disabled"}, {"limit_reached", "agent_exit"}} {
		reply = controlTestStart(g, "alice", "pc")
		j = a.next(opControlSession, &q)
		res := controlTestResult(ControlSessionGrant{SessionID: q.SessionID, Reason: "said the device"}, nil)
		res.ExitCode, res.Error = 1, x.code
		if code := a.result(j.ID, res); code != 200 {
			t.Fatal(code)
		}
		if r = <-reply; !r.isError || r.code() != x.code || r.text["status"] != "ended" || r.text["reason"] != x.reason || r.text["next"] != controlGateNext[x.code] || r.text["message"] != "said the device" {
			t.Errorf("%s: %s", x.code, r.raw)
		}
		if s := g.state.ControlSessions[q.SessionID]; s.Status != "ended" || s.Reason != x.reason {
			t.Errorf("%s: mirror %+v", x.code, s)
		}
	}
	if r = controlTestTool(g, "alice", toolComputer, map[string]any{"action": "screenshot", "device_id": "pc"}); r.code() != "no_session" {
		t.Fatal(r.raw)
	}
}

func TestControlSessionMinutesClamped(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	old := controlPlanLookup
	t.Cleanup(func() { controlPlanLookup = old })
	for i, x := range []struct {
		plan, limit string
		ask, want   int
	}{{"free", "", 60, 15}, {"free", "", 5, 5}, {"pro", "", 60, 60}, {"pro", "", 0, 15}, {"pro", "20", 60, 20}, {"pro", "99", 60, 60}, {"unknown", "", 60, 15}} {
		controlPlanLookup = func(_ *http.Request, _ string) string { return x.plan }
		t.Setenv(envControlMaxMinutes, x.limit)
		g.mu.Lock()
		g.hub().plans = map[string]controlPlanEntry{}
		g.mu.Unlock()
		var more []any
		if x.ask > 0 {
			more = []any{"minutes", x.ask}
		}
		reply := controlTestStart(g, "alice", "pc", more...)
		var q ControlSessionRequest
		j := a.next(opControlSession, &q)
		if q.Minutes != x.want {
			t.Errorf("case %d: %d minutes, want %d", i, q.Minutes, x.want)
		}
		// A device that claims more time than it was asked for changes nothing.
		grant := a.grant(q)
		grant.Stdout = strings.Replace(grant.Stdout, `"expires_in":`, `"expires_in":9`, 1)
		a.result(j.ID, grant)
		if r := <-reply; r.text["seconds_left"].(float64) > float64(x.want*60) {
			t.Errorf("case %d: %s", i, r.raw)
		}
		controlTestTool(g, "alice", toolControlSession, map[string]any{"action": "stop", "device_id": "pc"})
	}
}

func TestControlSessionExpiry(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	id := a.session("alice")
	g.mu.Lock()
	s := g.state.ControlSessions[id]
	s.Granted, s.Expires = time.Now().Add(-10*time.Minute), time.Now().Add(-time.Second)
	g.mu.Unlock()
	if r := controlTestTool(g, "alice", toolComputer, map[string]any{"action": "screenshot", "device_id": "pc"}); r.code() != "expired" {
		t.Fatal(r.raw)
	}
	if s.Status != "ended" || s.Reason != "expired" || g.state.ControlUsage["alice"].Seconds < 590 || g.state.ControlUsage["alice"].Seconds > 600 {
		t.Fatalf("%+v %+v", s, g.state.ControlUsage["alice"])
	}
	state := a.report(controlModeAsk)
	state.Lease = &ControlLeaseState{SessionID: id, Mode: controlModeAsk, SecondsLeft: 500}
	if sig, _ := a.sync(state); len(sig.Stop) != 1 || sig.Stop[0] != id || s.Status != "ended" {
		t.Fatalf("a lease that is over must be stopped: %+v", sig)
	}
}

func TestControlSessionStartIsIdempotent(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	one := controlTestStart(g, "alice", "pc")
	controlTestUntil(t, g, "the request", func() bool { return len(g.state.Jobs) == 1 })
	two := controlTestStart(g, "alice", "pc", "minutes", 60)
	var q ControlSessionRequest
	j := a.next(opControlSession, &q)
	a.result(j.ID, a.grant(q))
	r1, r2 := <-one, <-two
	r3 := controlTestTool(g, "alice", toolControlSession, map[string]any{"action": "start", "device_id": "pc", "minutes": 60})
	for _, r := range []controlTestReply{r1, r2, r3} {
		if r.isError || r.text["session_id"] != q.SessionID || r.text["status"] != "active" || r.text["seconds_left"].(float64) > 900 {
			t.Fatal(r.raw)
		}
	}
	if len(g.state.Jobs) != 1 || g.state.ControlUsage["alice"].Sessions != 1 {
		t.Fatal("a second start queued a second request")
	}
}

func TestControlRemoteStopCancelsQueuedAndRunning(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	id := a.session("alice")
	running := make(chan controlTestReply, 1)
	go func() {
		running <- controlTestTool(g, "alice", toolComputer, map[string]any{"device_id": "pc", "action": "type", "text": "secret-typed-words"})
	}()
	var q ControlStepRequest
	j := a.next(opControlStep, &q)
	g.mu.Lock() // a second job that is still in the queue
	queued := *g.state.Jobs[j.ID]
	queued.ID, queued.Status = "queued-step", "queued"
	g.state.Jobs[queued.ID] = &queued
	g.mu.Unlock()
	if r := controlTestTool(g, "alice", toolControlSession, map[string]any{"action": "stop", "device_id": "pc"}); r.text["reason"] != "stopped_by_owner" {
		t.Fatal(r.raw)
	}
	if r := <-running; r.code() != "stopped" { // the waiting caller hears it at once
		t.Fatal(r.raw)
	}
	for _, job := range []string{j.ID, queued.ID} {
		if x := g.state.Jobs[job]; x.Status != "cancelled" || x.Data != "" || x.Finished.IsZero() {
			t.Errorf("%+v", x)
		}
	}
	if code := a.result(j.ID, controlTestStep(t, q)); code != 409 {
		t.Errorf("a late result answers %d, want 409", code)
	}
	if s := g.state.ControlSessions[id]; s.Reason != "stopped_by_owner" || strings.Contains(controlTestFile(t, g), base64.StdEncoding.EncodeToString([]byte("secret-typed"))[:12]) {
		t.Errorf("%+v", s)
	}
	r := controlTestTool(g, "alice", toolComputer, map[string]any{"device_id": "pc", "action": "screenshot"})
	if r.code() != "no_session" || !strings.Contains(r.raw, "Do not start a new session on your own") {
		t.Errorf("after a stop: %s", r.raw)
	}
}

func TestControlDeviceStopEndsMirror(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	for _, reason := range []string{"stopped_on_device", "indicator_lost", "no-such-reason"} {
		id := a.session("alice")
		state := a.report(controlModeAsk)
		state.Ended = []ControlEnded{{SessionID: id, Reason: reason, Steps: 3, Seconds: 20}}
		sig, code := a.sync(state)
		if code != 200 || len(sig.Ack) != 1 || sig.Ack[0] != id || len(sig.Stop) != 0 {
			t.Fatalf("%d %+v", code, sig)
		}
		want := reason
		if reason == "no-such-reason" {
			want = "agent_exit"
		}
		if s := g.state.ControlSessions[id]; s.Status != "ended" || s.Reason != want {
			t.Fatalf("%+v", s)
		}
		if sig, _ = a.sync(state); len(sig.Ack) != 1 || g.state.ControlSessions[id].Reason != want {
			t.Fatal("a repeated report must be acknowledged again and change nothing")
		}
	}
}

func TestControlRestartedDeviceEndsSession(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	id := a.session("alice")
	s := g.state.ControlSessions[id]
	a.sync(a.report(controlModeAsk)) // sent before the grant, arrived after it
	if s.Status != "active" {
		t.Fatal("a fresh session must survive a sync without a lease")
	}
	g.mu.Lock()
	s.Granted = time.Now().Add(-time.Minute)
	g.mu.Unlock()
	a.sync(a.report(controlModeAsk))
	if s.Status != "ended" || s.Reason != "agent_exit" {
		t.Fatalf("%+v", s)
	}
}

func TestControlMirrorStaleRefuses(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	id := a.session("alice")
	s, d := g.state.ControlSessions[id], g.state.Devices["pc"]
	g.mu.Lock()
	s.Synced = time.Now().Add(-controlMirrorTTL)
	g.mu.Unlock()
	if g.liveControlSession(d, time.Now()) != nil {
		t.Fatal("a session nobody confirmed is live")
	}
	if r := controlTestTool(g, "alice", toolComputer, map[string]any{"device_id": "pc", "action": "screenshot"}); r.code() != "offline" {
		t.Fatal(r.raw)
	}
	state := a.report(controlModeAsk)
	state.Lease = &ControlLeaseState{SessionID: id, SecondsLeft: 500}
	controlSyncHold = 10 * time.Millisecond
	a.sync(state)
	if g.liveControlSession(d, time.Now()) == nil {
		t.Fatal("the lease report must make the session live again")
	}
	// Three times as long without a word ends it.
	g.mu.Lock()
	s.Synced = time.Now().Add(-3 * controlMirrorTTL)
	g.controlSweep(time.Now())
	g.mu.Unlock()
	if s.Status != "ended" || s.Reason != "device_offline" {
		t.Fatalf("%+v", s)
	}
}

func TestControlSessionOfGoneDeviceEnds(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	one := a.session("alice")
	g.mu.Lock()
	g.state.Devices["pc"].Owner = "bob" // paired again by somebody else
	g.controlSweep(time.Now())
	g.mu.Unlock()
	if s := g.state.ControlSessions[one]; s.Status != "ended" {
		t.Fatalf("%+v", s)
	}
	two := a.session("bob")
	g.mu.Lock()
	delete(g.state.Devices, "pc")
	g.controlSweep(time.Now())
	g.mu.Unlock()
	if s := g.state.ControlSessions[two]; s.Status != "ended" || s.Reason != "device_offline" {
		t.Fatalf("%+v", s)
	}
}

func TestControlStateCompat(t *testing.T) {
	g := controlTestGateway(t)
	old := `{"devices":{"pc":{"id":"pc","name":"n","token_hash":"h","exec_enabled":true,"file_enabled":false,"owner":"alice"}},` +
		`"jobs":{"j":{"id":"j","device_id":"pc","operation":"open_url","status":"queued","timeout_seconds":20,"created":"2026-12-01T00:00:00Z"}},"monthly_usage":{"alice":{"month":"2026-12","used":3}}}`
	if e := json.Unmarshal([]byte(old), &g.state); e != nil {
		t.Fatal(e)
	}
	g.controlStateLoaded()
	if _, e := os.Stat(g.path); e == nil || g.state.Jobs["j"].Status != "queued" {
		t.Fatal("an old file without control must be left alone")
	}
	// The first control calls create the maps.
	a := startFakeAgent(t, g, "two", "alice", "windows", controlModeAsk)
	id := a.session("alice")
	pending := make(chan controlTestReply, 1)
	go func() {
		pending <- controlTestTool(g, "alice", toolComputer, map[string]any{"device_id": "two", "action": "type", "text": "typed-before-restart"})
	}()
	var q ControlStepRequest
	step := a.next(opControlStep, &q)

	// Restart: a new gateway reads the file. The lease does not survive, nor does the typed text.
	var again State
	if e := json.Unmarshal([]byte(controlTestFile(t, g)), &again); e != nil {
		t.Fatal(e)
	}
	if again.Jobs[step.ID].Data == "" {
		t.Fatal("the test needs a payload in the file")
	}
	g2 := &Gateway{state: again, path: g.path, notify: make(chan struct{})}
	g2.controlStateLoaded()
	s := g2.state.ControlSessions[id]
	if s.Status != "ended" || s.Reason != "device_offline" || g2.state.Jobs[step.ID].Status != "expired" || g2.state.Jobs[step.ID].Data != "" || g2.state.Jobs["j"].Status != "queued" {
		t.Fatalf("%+v %+v", s, g2.state.Jobs[step.ID])
	}
	var file State
	if e := json.Unmarshal([]byte(controlTestFile(t, g2)), &file); e != nil || file.Jobs[step.ID].Data != "" || file.ControlSessions[id].Status != "ended" {
		t.Fatal("the cleared payload must be cleared on disk too")
	}
	// The device still holds its lease and is told to drop it.
	g2.state.Devices["two"].LastSeen = time.Now()
	b := *a
	b.g = g2
	srv := startFakeAgent(t, g2, "helper", "alice", "windows", "")
	b.url = srv.url
	state := b.report(controlModeAsk)
	state.Lease = &ControlLeaseState{SessionID: id, SecondsLeft: 500}
	if sig, _ := b.sync(state); len(sig.Stop) != 1 || sig.Stop[0] != id {
		t.Fatalf("%+v", sig)
	}
	controlTestTool(g, "alice", toolControlSession, map[string]any{"action": "stop", "device_id": "two"})
	<-pending
}

// The gateway may stop and cancel. Nothing it says or takes can switch control on.
func TestGatewayCannotEnableControlMode(t *testing.T) {
	kind := reflect.TypeOf(ControlSignal{})
	for i := 0; i < kind.NumField(); i++ {
		if name := strings.ToLower(kind.Field(i).Name); strings.Contains(name, "mode") || strings.Contains(name, "allow") || strings.Contains(name, "unattended") {
			t.Errorf("ControlSignal has a field %s", kind.Field(i).Name)
		}
	}
	for _, v := range []any{ControlSessionRequest{}, ControlStepRequest{}, ControlTaskRequest{}} {
		b, _ := json.Marshal(v)
		if strings.Contains(string(b), "mode") {
			t.Errorf("%T can carry a mode: %s", v, b)
		}
	}
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeOff)
	t.Setenv(envNabuGateKey, controlTestKey)
	off := func(step string) {
		t.Helper()
		if d := g.state.Devices["pc"]; d.Control.Mode != controlModeOff || len(g.state.Jobs) != 0 {
			t.Fatalf("%s: mode %q, %d jobs", step, d.Control.Mode, len(g.state.Jobs))
		}
	}
	for _, tool := range []string{toolControlSession, toolComputer, toolComputerTask} {
		for _, args := range []map[string]any{{"action": "start"}, {"action": "start", "mode": "ask"}, {"action": "enable"}, {"action": "screenshot"}, {"action": "start", "goal": "switch control on"}} {
			args["device_id"] = "pc"
			if r := controlTestTool(g, "alice", tool, args); !r.isError {
				t.Errorf("%s %v: %s", tool, args, r.raw)
			}
		}
	}
	off("tools")
	for _, path := range []string{"/v1/workspace/control/sessions", "/v1/workspace/control/tasks"} {
		for _, body := range []map[string]any{{"device_id": "pc", "minutes": 5, "mode": "unattended"}, {"device_id": "pc"}, {"device_id": "pc", "goal": "switch control on", "start_session": true}} {
			if w := controlTestWeb(g, "alice", "POST", path, body); w.Code < 400 {
				t.Errorf("%s %v: %d", path, body, w.Code)
			}
		}
	}
	off("workspace")
	// Whatever the device reports, the answer has no word about the mode, and an unknown mode is off.
	state := a.report("administrator")
	code, b, _ := a.call(pathAgentControlSync, state)
	if code != 200 || strings.Contains(string(b), "mode") || strings.Contains(string(b), "ask") {
		t.Fatalf("%d %s", code, b)
	}
	off("sync")
	if heartbeat, _, _ := a.call("/v1/agent/heartbeat", map[string]any{"host": "h", "os": "windows", "arch": "amd64", "control": map[string]string{"mode": "ask"}}); heartbeat != 400 {
		t.Fatalf("a heartbeat with a control mode answers %d", heartbeat)
	}
	off("heartbeat")
}

func TestControlPurposeCleaned(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	reply := controlTestStart(g, "alice", "pc", "purpose", "Tidy\nup \u202egnp.exe\u2066\x07 "+strings.Repeat("x", 400))
	var q ControlSessionRequest
	j := a.next(opControlSession, &q)
	want := "Tidy up gnp.exe " + strings.Repeat("x", 184)
	if q.Purpose != want || g.state.ControlSessions[q.SessionID].Purpose != want {
		t.Fatalf("%q", q.Purpose)
	}
	if strings.Contains(j.Path, "Tidy") {
		t.Fatal("the summary has no purpose")
	}
	a.result(j.ID, a.grant(q))
	<-reply
}
