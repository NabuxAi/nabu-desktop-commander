package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestWorkspaceControlNeedsOrigin(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	id := a.session("alice")
	t.Setenv(envNabuGateKey, controlTestKey)
	jobs := len(g.state.Jobs)
	for path, body := range map[string]any{
		"/v1/workspace/control/sessions": map[string]any{"device_id": "pc"}, "/v1/workspace/control/sessions/" + id + "/stop": nil,
		"/v1/workspace/control/tasks": map[string]any{"device_id": "pc", "goal": "open the editor"}, "/v1/workspace/control/tasks/x/cancel": nil, "/v1/workspace/transcribe": controlTestWebM,
	} {
		for _, origin := range []string{"", "null", "https://example.com", nabuOrigin + ".example.com"} {
			if w := controlTestWeb(g, "alice", "POST", path, body, "Origin", origin); w.Code != 403 {
				t.Errorf("%s from %q: %d", path, origin, w.Code)
			}
		}
		if w := controlTestWeb(g, "", "POST", path, body); w.Code != 401 {
			t.Errorf("%s not signed in: %d", path, w.Code)
		}
	}
	for _, path := range []string{"/v1/workspace/control", "/v1/workspace/control/sessions", "/v1/workspace/control/sessions/" + id, "/v1/workspace/control/tasks/x", "/v1/workspace/control/tasks/x/frame"} {
		if w := controlTestWeb(g, "", "GET", path, nil); w.Code != 401 {
			t.Errorf("%s not signed in: %d", path, w.Code)
		}
	}
	if len(g.state.Jobs) != jobs || g.state.ControlSessions[id].Status != "active" {
		t.Fatal("a refused request changed something")
	}
}

func TestWorkspaceControlOverview(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	startFakeAgent(t, g, "bobs", "bob", "windows", controlModeAsk)
	startFakeAgent(t, g, "old", "alice", "linux", "")
	id := a.session("alice")
	m := controlTestJSON(t, controlTestWeb(g, "alice", "GET", "/v1/workspace/control", nil), 200)
	list := m["devices"].([]any)
	if m["enabled"] != true || m["vision"] != false || m["stt"] != false || m["max_minutes"] != 15.0 || m["plan"] != "free" || m["usage"].(map[string]any)["sessions"] != 1.0 || len(list) != 2 {
		t.Fatal(m)
	}
	old, pc := list[0].(map[string]any), list[1].(map[string]any)
	if old["id"] != "old" || old["mode"] != "off" || old["session"] != nil || old["reason"] == "" || pc["id"] != "pc" || pc["mode"] != "ask" || pc["online"] != true || len(pc["displays"].([]any)) != 1 {
		t.Fatal(old, pc)
	}
	s := pc["session"].(map[string]any)
	if s["id"] != id || s["status"] != "active" || s["ended"] != nil || s["granted"] == nil || s["client"] != "oauth:client-1" {
		t.Fatal(s)
	}
}

func TestWorkspaceControlSessionLifecycle(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	started := make(chan map[string]any, 1)
	go func() {
		var m map[string]any
		w := controlTestWeb(g, "alice", "POST", "/v1/workspace/control/sessions", map[string]any{"device_id": "pc", "minutes": 5, "purpose": "help"})
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		m["code"] = w.Code
		started <- m
	}()
	var q ControlSessionRequest
	j := a.next(opControlSession, &q)
	if q.Client != "workspace" || q.Minutes != 5 {
		t.Fatalf("%+v", q)
	}
	a.result(j.ID, a.grant(q))
	if m := <-started; m["code"] != 201 || m["status"] != "active" || m["id"] != q.SessionID || m["mode"] != "ask" {
		t.Fatal(m)
	}
	path := "/v1/workspace/control/sessions/" + q.SessionID
	for _, x := range []string{"GET " + path, "POST " + path + "/stop"} {
		method, p, _ := strings.Cut(x, " ")
		if m := controlTestJSON(t, controlTestWeb(g, "bob", method, p, nil), 404); m["code"] != "not_found" {
			t.Errorf("%s as bob: %v", x, m)
		}
	}
	// A waiting page hears of the end at once. No GET changes the state.
	before := controlTestFile(t, g)
	waited := make(chan map[string]any, 1)
	go func() {
		var m map[string]any
		_ = json.Unmarshal(controlTestWeb(g, "alice", "GET", path+"?wait=20", nil).Body.Bytes(), &m)
		waited <- m
	}()
	controlTestWeb(g, "alice", "GET", "/v1/workspace/control", nil)
	controlTestWeb(g, "alice", "GET", "/v1/workspace/control/sessions", nil)
	if controlTestFile(t, g) != before {
		t.Fatal("a GET route wrote the state")
	}
	if m := controlTestJSON(t, controlTestWeb(g, "alice", "POST", path+"/stop", nil), 200); m["status"] != "ended" || m["reason"] != "stopped_by_owner" || m["ended"] == nil {
		t.Fatal(m)
	}
	if m := <-waited; m["status"] != "ended" {
		t.Fatal(m)
	}
	if m := controlTestJSON(t, controlTestWeb(g, "alice", "GET", "/v1/workspace/control/sessions", nil), 200); len(m["sessions"].([]any)) != 1 {
		t.Fatal(m)
	}
	if m := controlTestJSON(t, controlTestWeb(g, "bob", "GET", "/v1/workspace/control/sessions", nil), 200); len(m["sessions"].([]any)) != 0 {
		t.Fatal(m)
	}
}

func TestWorkspaceControlErrors(t *testing.T) {
	g := controlTestGateway(t)
	startFakeAgent(t, g, "pc", "alice", "windows", controlModeOff)
	startFakeAgent(t, g, "on", "alice", "windows", controlModeAsk)
	startFakeAgent(t, g, "bobs", "bob", "windows", controlModeAsk)
	t.Setenv(envNabuGateKey, controlTestKey)
	g.state.ControlUsage = map[string]*controlUsage{}
	for _, x := range []struct {
		path   string
		body   any
		status int
		code   string
	}{
		{"sessions", map[string]any{"device_id": "bobs"}, 404, "not_found"},
		{"sessions", map[string]any{"device_id": "pc"}, 409, "control_off"},
		{"sessions", map[string]any{"device_id": "on", "minutes": 61}, 400, "invalid_arguments"},
		{"sessions", map[string]any{"device_id": "on", "mode": "unattended"}, 400, "invalid_arguments"},
		{"sessions", []byte("{"), 400, "invalid_arguments"},
		{"tasks", map[string]any{"device_id": "bobs", "goal": "open the editor"}, 404, "not_found"},
		{"tasks", map[string]any{"device_id": "on", "goal": "open the editor"}, 409, "no_session"},
		{"tasks", map[string]any{"device_id": "on", "goal": "x"}, 400, "invalid_arguments"},
		{"tasks", map[string]any{"device_id": "on", "goal": "open the editor", "max_steps": 41}, 400, "invalid_arguments"},
		{"tasks", map[string]any{"device_id": "pc", "goal": "open the editor", "start_session": true}, 409, "control_off"},
	} {
		m := controlTestJSON(t, controlTestWeb(g, "alice", "POST", "/v1/workspace/control/"+x.path, x.body), x.status)
		if m["code"] != x.code || m["error"] == "" {
			t.Errorf("%s %v: %v", x.path, x.body, m)
		}
	}
	// A task over the daily limit must not leave a question for a session on the screen of the device.
	g.state.ControlUsage["alice"] = &controlUsage{Day: time.Now().UTC().Format("2006-01-02"), Tasks: 10}
	m := controlTestJSON(t, controlTestWeb(g, "alice", "POST", "/v1/workspace/control/tasks", map[string]any{"device_id": "on", "goal": "open the editor", "start_session": true}), 429)
	if m["code"] != "limit_reached" || len(g.state.Jobs) != 0 || len(g.state.ControlSessions) != 0 {
		t.Fatal(m)
	}
}

func TestWorkspaceControlTaskLifecycle(t *testing.T) {
	g := controlTestGateway(t)
	t.Setenv(envNabuGateKey, controlTestKey)
	controlSyncHold = 10 * time.Second
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	// The question for the session comes first, the task leaves the queue after the answer.
	m := controlTestJSON(t, controlTestWeb(g, "alice", "POST", "/v1/workspace/control/tasks", map[string]any{"device_id": "pc", "goal": "Open the editor", "start_session": true, "minutes": 10}), 201)
	task, session := m["task_id"].(string), m["session_id"].(string)
	if m["status"] != "queued" || g.state.ControlSessions[session].Purpose != "Open the editor" {
		t.Fatal(m)
	}
	var ask ControlSessionRequest
	j := a.next(opControlSession, &ask)
	if ask.SessionID != session || ask.Minutes != 10 {
		t.Fatalf("%+v", ask)
	}
	g.mu.Lock()
	early := g.controlDispatchAllowed(g.state.Devices["pc"], g.state.Jobs[task])
	g.mu.Unlock()
	if early {
		t.Fatal("the task may start before a person agreed")
	}
	a.result(j.ID, a.grant(ask))
	var q ControlTaskRequest
	if j = a.next(opControlTask, &q); j.ID != task || q.SessionID != session {
		t.Fatalf("%+v", q)
	}
	path := "/v1/workspace/control/tasks/" + task
	for _, p := range []string{"GET " + path, "GET " + path + "/frame", "POST " + path + "/cancel"} {
		method, url, _ := strings.Cut(p, " ")
		if w := controlTestWeb(g, "bob", method, url, nil); w.Code != 404 {
			t.Errorf("%s as bob: %d", p, w.Code)
		}
	}
	if w := controlTestWeb(g, "alice", "GET", "/v1/workspace/control/tasks/"+g.state.ControlSessions[session].JobID, nil); w.Code != 404 {
		t.Error("a session job is no task", w.Code)
	}
	// A new picture ends the wait for ?after=.
	seen := make(chan map[string]any, 1)
	go func() {
		var m map[string]any
		_ = json.Unmarshal(controlTestWeb(g, "alice", "GET", path+"?wait=20&after=0", nil).Body.Bytes(), &m)
		seen <- m
	}()
	if code, b, _ := a.call(pathAgentControlFrame+task, map[string]any{"jpeg_base64": base64.StdEncoding.EncodeToString(controlTestJPEG(t, 640, 360)), "seq": 1}); code != 204 {
		t.Fatal(code, string(b))
	}
	if m = <-seen; m["status"] != "running" || m["frame_seq"] != 1.0 {
		t.Fatal(m)
	}
	a.result(task, controlTestResult(ControlTaskResult{SessionID: session, Status: "needs_input", Summary: "Which file?", Steps: 2, Seconds: 9}, controlTestJPEG(t, 1280, 720)))
	m = controlTestJSON(t, controlTestWeb(g, "alice", "GET", path+"?wait=20&after=1", nil), 200)
	if m["status"] != "needs_input" || m["summary"] != "Which file?" || m["step"] != 2.0 || m["frame_seq"] != 2.0 || m["seconds"] != 9.0 {
		t.Fatal(m)
	}
	if m = controlTestJSON(t, controlTestWeb(g, "alice", "POST", path+"/cancel", nil), 200); m["status"] != "needs_input" {
		t.Fatal("a cancel after the end changes nothing", m)
	}
}

func TestWorkspaceControlTaskDenied(t *testing.T) {
	g := controlTestGateway(t)
	t.Setenv(envNabuGateKey, controlTestKey)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	m := controlTestJSON(t, controlTestWeb(g, "alice", "POST", "/v1/workspace/control/tasks", map[string]any{"device_id": "pc", "goal": "Open the editor", "start_session": true}), 201)
	var ask ControlSessionRequest
	j := a.next(opControlSession, &ask)
	res := controlTestResult(ControlSessionGrant{SessionID: ask.SessionID}, nil)
	res.ExitCode, res.Error = 1, "denied"
	a.result(j.ID, res)
	m = controlTestJSON(t, controlTestWeb(g, "alice", "GET", "/v1/workspace/control/tasks/"+m["task_id"].(string)+"?wait=20", nil), 200)
	if m["status"] != "stopped" || m["code"] != "denied" {
		t.Fatal(m)
	}
}

func TestWorkspaceControlTaskCancel(t *testing.T) {
	g := controlTestGateway(t)
	t.Setenv(envNabuGateKey, controlTestKey)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	id := a.session("alice")
	m := controlTestJSON(t, controlTestWeb(g, "alice", "POST", "/v1/workspace/control/tasks", map[string]any{"device_id": "pc", "goal": "Open the editor", "start_session": true}), 201)
	if m["session_id"] != id {
		t.Fatal("a live session is used, not asked for again", m)
	}
	var q ControlTaskRequest
	j := a.next(opControlTask, &q)
	if m = controlTestJSON(t, controlTestWeb(g, "alice", "POST", "/v1/workspace/control/tasks/"+j.ID+"/cancel", nil), 200); m["status"] != "stopped" || m["code"] != "stopped" {
		t.Fatal(m)
	}
	if s, _ := a.sync(a.report(controlModeAsk)); len(s.CancelJobs) != 1 || s.CancelJobs[0] != j.ID {
		t.Fatalf("%+v", s)
	}
}

func TestWorkspaceControlFrameHeaders(t *testing.T) {
	g := controlTestGateway(t)
	t.Setenv(envNabuGateKey, controlTestKey)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	a.session("alice")
	_, j, out := controlTestTask(a, "alice", map[string]any{"wait_seconds": 0})
	<-out
	path := "/v1/workspace/control/tasks/" + j.ID + "/frame"
	check := func(status int, kind string, body []byte) {
		t.Helper()
		w := controlTestWeb(g, "alice", "GET", path, nil)
		h := w.Header()
		if w.Code != status || h.Get("Content-Type") != kind || h.Get("Cache-Control") != "no-store" || h.Get("X-Content-Type-Options") != "nosniff" ||
			h.Get("Cross-Origin-Resource-Policy") != "same-origin" || !bytes.Equal(w.Body.Bytes(), body) {
			t.Fatalf("%d %v", w.Code, h)
		}
	}
	check(204, "", nil)
	img := controlTestJPEG(t, 640, 360)
	a.call(pathAgentControlFrame+j.ID, map[string]any{"jpeg_base64": base64.StdEncoding.EncodeToString(img), "seq": 1})
	check(200, "image/jpeg", img)
}
