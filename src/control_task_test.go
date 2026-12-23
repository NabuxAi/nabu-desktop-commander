package main

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

// controlTestTask starts a task through the tool and lets the device take it. The reply arrives in out.
func controlTestTask(a *fakeAgent, owner string, more map[string]any) (q ControlTaskRequest, j *Job, out chan controlTestReply) {
	a.t.Helper()
	args := map[string]any{"device_id": a.id, "action": "start", "goal": "Open the editor and write a line"}
	for k, v := range more {
		args[k] = v
	}
	out = controlTestStepCall(a.g, owner, toolComputerTask, args)
	return q, a.next(opControlTask, &q), out
}

func TestControlTaskRunsToTheEnd(t *testing.T) {
	g := controlTestGateway(t)
	t.Setenv(envNabuGateKey, controlTestKey)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	id := a.session("alice")
	args := map[string]any{"device_id": "pc", "action": "start", "goal": "Open\nthe \u202eeditor", "max_steps": 40}
	out := controlTestStepCall(g, "alice", toolComputerTask, args)
	var q ControlTaskRequest
	j := a.next(opControlTask, &q)
	if q.SessionID != id || q.Goal != "Open the editor" || q.MaxSteps != 25 || !q.Vision || j.Timeout != 600 {
		t.Fatalf("%+v timeout %d", q, j.Timeout)
	}
	res := controlTestResult(ControlTaskResult{SessionID: id, Status: "done", Summary: "The editor is open.", Steps: 4, Seconds: 31}, controlTestJPEG(t, 1280, 720))
	if code := a.result(j.ID, res); code != 200 {
		t.Fatal(code)
	}
	r := <-out
	if r.isError || r.text["status"] != "done" || r.text["task_id"] != j.ID || r.text["summary"] != "The editor is open." || r.text["step"] != 4.0 || r.text["seconds"] != 31.0 || len(r.image) == 0 {
		t.Fatal(r.raw)
	}
	if u := g.state.ControlUsage["alice"]; u.Tasks != 1 {
		t.Fatalf("%+v", u)
	}
	// The same answer again, over both tools.
	for tool, args := range map[string]map[string]any{toolComputerTask: {"device_id": "pc", "action": "status", "task_id": j.ID}, "request_result": {"id": j.ID}} {
		if again := controlTestTool(g, "alice", tool, args); again.text["status"] != "done" || len(again.image) == 0 {
			t.Errorf("%s: %s", tool, again.raw)
		}
	}
}

func TestControlTaskEnds(t *testing.T) {
	g := controlTestGateway(t)
	t.Setenv(envNabuGateKey, controlTestKey)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	id := a.session("alice")
	for _, x := range []struct {
		res          ControlTaskResult
		exit         int
		code         string
		status, want string
	}{
		{ControlTaskResult{Status: "needs_input", Summary: "Which file?"}, 0, "", "needs_input", ""},
		{ControlTaskResult{Status: "step_limit"}, 0, "", "step_limit", ""},
		{ControlTaskResult{Status: "failed", Code: "timeout"}, 1, "timeout", "failed", "timeout"},
		{ControlTaskResult{Status: "stopped"}, 1, "stopped", "stopped", "stopped"},
		{ControlTaskResult{Status: "splendid"}, 0, "", "failed", ""},
		{ControlTaskResult{Status: "done"}, 1, "adapter_error", "failed", "adapter_error"},
	} {
		_, j, out := controlTestTask(a, "alice", nil)
		x.res.SessionID = id
		res := controlTestResult(x.res, nil)
		res.ExitCode, res.Error = x.exit, x.code
		a.result(j.ID, res)
		r := <-out
		code, _ := r.text["code"].(string)
		if r.text["status"] != x.status || code != x.want || r.text["next"] == "" {
			t.Errorf("%+v: %s", x, r.raw)
		}
	}
}

func TestControlTaskArguments(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	a.session("alice")
	start := map[string]any{"device_id": "pc", "action": "start", "goal": "Open the editor"}
	if r := controlTestTool(g, "alice", toolComputerTask, start); r.code() != "unsupported" {
		t.Fatalf("without any model: %s", r.raw)
	}
	t.Setenv(envNabuGateKey, controlTestKey)
	for _, args := range []map[string]any{
		{"action": "start"}, {"action": "start", "goal": "ab"}, {"action": "start", "goal": strings.Repeat("x", 1001)}, {"action": "start", "goal": "good goal", "max_steps": 41},
		{"action": "start", "goal": "good goal", "max_steps": 0}, {"action": "start", "goal": "good goal", "wait_seconds": 26}, {"action": "status"}, {"action": "cancel"}, {"action": "pause", "task_id": "x"}, {"action": "start", "goal": "good goal", "model": "x"},
	} {
		args["device_id"] = "pc"
		if r := controlTestTool(g, "alice", toolComputerTask, args); r.code() != "invalid_arguments" {
			t.Errorf("%v: %s", args, r.raw)
		}
	}
	if r := controlTestTool(g, "alice", toolComputerTask, map[string]any{"device_id": "pc", "action": "status", "task_id": "none"}); r.code() != "not_found" {
		t.Error(r.raw)
	}
	controlTestTool(g, "alice", toolControlSession, map[string]any{"device_id": "pc", "action": "stop"})
	if r := controlTestTool(g, "alice", toolComputerTask, start); r.code() != "no_session" {
		t.Error(r.raw)
	}
}

func TestControlTaskProgressAndBusy(t *testing.T) {
	g := controlTestGateway(t)
	t.Setenv(envNabuGateKey, controlTestKey)
	controlSyncHold = 10 * time.Millisecond
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	id := a.session("alice")
	_, j, out := controlTestTask(a, "alice", map[string]any{"wait_seconds": 0})
	if r := <-out; r.text["task_id"] == nil || controlTaskOver(r.text) {
		t.Fatal(r.raw)
	}
	in := a.report(controlModeAsk)
	in.Lease = &ControlLeaseState{SessionID: id, SecondsLeft: 800}
	in.Task = &ControlTaskProgress{JobID: j.ID, State: "dance", Step: 3, MaxSteps: 9999, Action: "click\n", Detail: strings.Repeat("d", 900), Tier: "vision"}
	a.sync(in)
	r := controlTestTool(g, "alice", toolComputerTask, map[string]any{"device_id": "pc", "action": "status", "task_id": j.ID, "wait_seconds": 0})
	if r.text["status"] != "running" || r.text["step"] != 3.0 || r.text["max_steps"] != 25.0 || r.text["action"] != "click" || len(r.text["detail"].(string)) != 200 {
		t.Fatal(r.raw)
	}
	for tool, args := range map[string]map[string]any{toolComputer: {"action": "screenshot"}, toolComputerTask: {"action": "start", "goal": "another goal"}} {
		args["device_id"] = "pc"
		if r := controlTestTool(g, "alice", tool, args); r.code() != "busy" || !strings.Contains(r.raw, j.ID) {
			t.Errorf("%s: %s", tool, r.raw)
		}
	}
	for _, x := range []struct {
		owner, device string
	}{{"bob", "pc"}, {"alice", "other"}} {
		for _, action := range []string{"status", "cancel"} {
			if r := controlTestTool(g, x.owner, toolComputerTask, map[string]any{"device_id": x.device, "action": action, "task_id": j.ID}); r.code() != "not_found" {
				t.Errorf("%s %s: %s", x.owner, action, r.raw)
			}
		}
	}
	if g.state.Jobs[j.ID].Status != "running" {
		t.Fatal("a stranger cancelled the task")
	}
}

func TestControlTaskCancel(t *testing.T) {
	g := controlTestGateway(t)
	t.Setenv(envNabuGateKey, controlTestKey)
	controlSyncHold = 60 * time.Second
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	id := a.session("alice")
	_, j, out := controlTestTask(a, "alice", nil)
	in := a.report(controlModeAsk)
	in.Lease = &ControlLeaseState{SessionID: id, SecondsLeft: 800}
	in.Task = &ControlTaskProgress{JobID: j.ID, State: "act", Step: 1}
	sig := make(chan ControlSignal, 1)
	go func() { s, _ := a.sync(in); sig <- s }()
	controlTestUntil(t, g, "the progress", func() bool { return g.hub().tasks[j.ID] != nil })
	r := controlTestTool(g, "alice", toolComputerTask, map[string]any{"device_id": "pc", "action": "cancel", "task_id": j.ID})
	if r.text["status"] != "stopped" || !strings.Contains(r.text["next"].(string), "still live") {
		t.Fatal(r.raw)
	}
	if s := <-sig; len(s.CancelJobs) != 1 || s.CancelJobs[0] != j.ID || len(s.Stop) != 0 {
		t.Fatalf("%+v", s)
	}
	if first := <-out; first.text["status"] != "stopped" {
		t.Fatal("the waiting start did not hear of it", first.raw)
	}
	if s, _ := a.sync(in); len(s.CancelJobs) != 1 {
		t.Fatal("the cancel was not repeated while the task goes on")
	}
	if g.liveControlSession(g.state.Devices["pc"], time.Now()) == nil || g.state.Jobs[j.ID].Data != "" {
		t.Fatal("cancel must end the task and only the task")
	}
}

func TestControlTaskStopsWithSession(t *testing.T) {
	g := controlTestGateway(t)
	t.Setenv(envNabuGateKey, controlTestKey)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	id := a.session("alice")
	_, j, out := controlTestTask(a, "alice", nil)
	in := a.report(controlModeAsk)
	in.Ended = []ControlEnded{{SessionID: id, Reason: "stopped_on_device"}}
	a.sync(in)
	if r := <-out; r.text["status"] != "stopped" || r.text["code"] != "stopped" || !strings.Contains(r.text["next"].(string), "ask the user") {
		t.Fatal(r.raw)
	}
	if code := a.result(j.ID, Result{}); code != 409 {
		t.Fatal(code)
	}
}

func TestControlTaskFrameOwnerOnly(t *testing.T) {
	g := controlTestGateway(t)
	t.Setenv(envNabuGateKey, controlTestKey)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	b := startFakeAgent(t, g, "other", "alice", "windows", controlModeAsk)
	a.session("alice")
	_, j, out := controlTestTask(a, "alice", map[string]any{"wait_seconds": 0})
	<-out
	frame := func(w, h, seq int) map[string]any {
		return map[string]any{"jpeg_base64": base64.StdEncoding.EncodeToString(controlTestJPEG(t, w, h)), "seq": seq}
	}
	again := func() { g.mu.Lock(); g.hub().tasks[j.ID].frameAt = time.Now().Add(-time.Minute); g.mu.Unlock() }
	path := pathAgentControlFrame + j.ID
	for _, x := range []struct {
		name string
		a    *fakeAgent
		path string
		body any
		head []string
		want int
	}{
		{"another device", b, path, frame(640, 360, 1), nil, 404},
		{"unknown job", a, pathAgentControlFrame + "none", frame(640, 360, 1), nil, 404},
		{"no token", a, path, frame(640, 360, 1), []string{"Authorization", ""}, 401},
		{"browser", a, path, frame(640, 360, 1), []string{"Origin", nabuOrigin}, 403},
		{"no picture", a, path, map[string]any{"jpeg_base64": "aGVsbG8="}, nil, 400},
		{"too wide", a, path, frame(1281, 10, 1), nil, 400},
		{"too heavy", a, path, []byte(`{"jpeg_base64":"` + strings.Repeat("A", 500<<10) + `"}`), nil, 413},
		{"good", a, path, frame(640, 360, 7), nil, 204},
		{"at once again", a, path, frame(640, 360, 8), nil, 429},
	} {
		code, body, head := x.a.call(x.path, x.body, x.head...)
		if code != x.want || (code == 429 && head.Get("Retry-After") == "") {
			t.Errorf("%s: %d %s", x.name, code, body)
		}
	}
	if v := g.hub().tasks[j.ID]; v.seq != 7 {
		t.Fatal("seq", v.seq)
	}
	again()
	a.call(path, frame(640, 360, 2)) // the device counts again from the start: the number only grows
	if v := g.hub().tasks[j.ID]; v.seq != 8 {
		t.Fatal("seq", v.seq)
	}
	r := controlTestTool(g, "alice", toolComputerTask, map[string]any{"device_id": "pc", "action": "status", "task_id": j.ID, "wait_seconds": 0})
	if len(r.image) == 0 || r.text["image"] != nil || !strings.Contains(r.raw, "no coordinates") {
		t.Fatal(r.raw)
	}
	controlTestTool(g, "alice", toolComputerTask, map[string]any{"device_id": "pc", "action": "cancel", "task_id": j.ID})
	again()
	if code, _, _ := a.call(path, frame(640, 360, 9)); code != 404 {
		t.Error("a cancelled task still takes pictures", code)
	}
}
