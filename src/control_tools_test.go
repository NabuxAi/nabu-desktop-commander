package main

import (
	"encoding/json"
	"log"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func controlTestToolNames(t *testing.T, g *Gateway) (names []string) {
	t.Helper()
	w := httptest.NewRecorder()
	g.publicCloudMCP(w, httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)))
	var x struct {
		Result struct{ Tools []struct{ Name string } }
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &x) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, tool := range x.Result.Tools {
		names = append(names, tool.Name)
	}
	return names
}

func TestControlToolsHiddenWhenDisabled(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	a.session("alice")
	var control string
	g.mu.Lock()
	for id := range g.state.Jobs {
		control = id
	}
	g.mu.Unlock()
	for _, off := range []string{"", "0", "true"} { // only "1" switches it on
		t.Setenv(envCloudControl, off)
		if got, want := controlTestToolNames(t, g), []string{"device_status", "recent_requests", "request_result", "desktop_action", "get_profile"}; !slices.Equal(got, want) {
			t.Fatalf("%q: tools %v, want %v", off, got, want)
		}
		for _, tool := range []string{toolControlSession, toolComputer, toolComputerTask, toolPhone} {
			if r := controlTestTool(g, "alice", tool, map[string]any{"device_id": "pc", "action": "start"}); r.handled {
				t.Errorf("%q: %s was handled", off, tool)
			}
		}
		if r := controlTestTool(g, "alice", "request_result", map[string]any{"id": control}); r.handled {
			t.Errorf("%q: the result of a control job was handled", off)
		}
	}
}

func TestControlToolsListed(t *testing.T) {
	g := controlTestGateway(t)
	names := controlTestToolNames(t, g)
	if len(names) != 8 || slices.Contains(names, toolComputerTask) || !slices.Contains(names, toolPhone) {
		t.Fatalf("without the NabuGate key: %v", names)
	}
	t.Setenv(envNabuGateKey, controlTestKey)
	names = controlTestToolNames(t, g)
	if len(names) != 9 || !slices.Contains(names, toolControlSession) || !slices.Contains(names, toolComputer) || !slices.Contains(names, toolComputerTask) {
		t.Fatalf("with the NabuGate key: %v", names)
	}
	for _, never := range []string{"computer_action", "mobile_action"} {
		if slices.Contains(names, never) {
			t.Errorf("%s must not be public", never)
		}
	}
}

func TestControlToolSchemasAreClosed(t *testing.T) {
	controlTestGateway(t)
	t.Setenv(envNabuGateKey, controlTestKey)
	pattern := publicCloudTools()[0].(map[string]any)
	for _, x := range controlTools() {
		tool := x.(map[string]any)
		name := tool["name"].(string)
		if len(tool) != len(pattern) {
			t.Errorf("%s has other keys than the existing tools", name)
		}
		for key := range pattern {
			if tool[key] == nil {
				t.Errorf("%s has no %s", name, key)
			}
		}
		schema := tool["inputSchema"].(map[string]any)
		if schema["additionalProperties"] != false || !slices.Contains(schema["required"].([]string), "device_id") || !slices.Contains(schema["required"].([]string), "action") {
			t.Errorf("%s: the schema is not closed", name)
		}
		if !reflect.DeepEqual(tool["securitySchemes"], pattern["securitySchemes"]) {
			t.Errorf("%s: other security schemes", name)
		}
		hints := tool["annotations"].(map[string]bool)
		moves := name != toolControlSession
		if hints["readOnlyHint"] || hints["idempotentHint"] || hints["destructiveHint"] != moves || hints["openWorldHint"] != moves {
			t.Errorf("%s: annotations %v", name, hints)
		}
		text := tool["description"].(string)
		if n := utf8.RuneCountInString(text); n > 1024 {
			t.Errorf("%s: the description has %d characters", name, n)
		}
		say := []string{"control_session", "ask the user", "password"}
		switch name {
		case toolControlSession:
			say = []string{"device_status", "pending_consent", "approve on the screen", "You cannot approve", "stop", "Stop button", "do what next says", "denied", "control_off"}
		case toolComputer, toolPhone:
			say = append(say, "pixels of the LAST screenshot", "request_result", "do what next says")
		case toolComputerTask:
			say = append(say, "task_id", "needs_input", "cancel")
		}
		for _, words := range say {
			if !strings.Contains(text, words) {
				t.Errorf("%s: the description does not say %q", name, words)
			}
		}
	}
	for _, code := range controlErrorCodes {
		if controlGateNext[code] == "" {
			t.Errorf("no next step for %s", code)
		}
	}
}

func TestControlCallRefusesWithoutPrincipal(t *testing.T) {
	g := controlTestGateway(t)
	startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	all := []string{capRead, capAct, capControl}
	for _, x := range []struct {
		name  string
		p     *mcpPrincipal
		owner string
	}{
		{"no principal", nil, "alice"},
		{"another subject", &mcpPrincipal{Subject: "bob", Scopes: all}, "alice"},
		{"no subject", &mcpPrincipal{Scopes: all}, ""},
	} {
		r := controlTestAs(g, x.p, x.owner, toolControlSession, map[string]any{"action": "start", "device_id": "pc"})
		if !r.handled || !r.isError || r.code() != "not_found" {
			t.Errorf("%s: %+v", x.name, r)
		}
	}
	if len(g.state.Jobs) != 0 || len(g.state.ControlSessions) != 0 {
		t.Fatal("a refused call left a job")
	}
}

func TestControlCallNeedsControlScope(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	a.session("alice")
	t.Setenv(envNabuGateKey, controlTestKey)
	jobs := len(g.state.Jobs)
	weak := &mcpPrincipal{Subject: "alice", Via: viaPAT, TokenID: "t", Scopes: []string{capRead, capAct}}
	for tool, args := range map[string]map[string]any{
		toolControlSession: {"action": "stop"}, toolComputer: {"action": "screenshot"}, toolComputerTask: {"action": "start", "goal": "open the editor"}, toolPhone: {"action": "screenshot"},
	} {
		args["device_id"] = "pc"
		if r := controlTestAs(g, weak, "alice", tool, args); !r.handled || r.code() != "not_found" {
			t.Errorf("%s without the capability: %+v", tool, r)
		}
	}
	if len(g.state.Jobs) != jobs || g.liveControlSession(g.state.Devices["pc"], time.Now()) == nil {
		t.Fatal("a caller without the capability changed something")
	}
}

func TestControlOtherOwnerRefused(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	a.session("alice")
	t.Setenv(envNabuGateKey, controlTestKey)
	jobs := len(g.state.Jobs)
	for tool, args := range map[string]map[string]any{
		toolControlSession: {"action": "start"}, toolComputer: {"action": "screenshot"}, toolComputerTask: {"action": "start", "goal": "open the editor"}, toolPhone: {"action": "screenshot"},
	} {
		args["device_id"] = "pc"
		foreign := controlTestTool(g, "bob", tool, args)
		args["device_id"] = "no-such-device"
		unknown := controlTestTool(g, "bob", tool, args)
		if foreign.code() != "not_found" || foreign.raw != unknown.raw {
			t.Errorf("%s: a foreign device answers %s, an unknown one %s", tool, foreign.raw, unknown.raw)
		}
	}
	for _, action := range []string{"status", "stop"} {
		if r := controlTestTool(g, "bob", toolControlSession, map[string]any{"action": action, "device_id": "pc"}); r.code() != "not_found" {
			t.Errorf("%s: %s", action, r.raw)
		}
	}
	if len(g.state.Jobs) != jobs || g.liveControlSession(g.state.Devices["pc"], time.Now()) == nil {
		t.Fatal("another account changed something")
	}
}

func TestRequestResultControlFrameNeedsControlScope(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	id := a.session("alice")
	job := g.state.ControlSessions[id].JobID
	args := map[string]any{"id": job}
	reader := &mcpPrincipal{Subject: "alice", Via: viaPAT, TokenID: "t", Scopes: []string{capRead}}
	for _, p := range []*mcpPrincipal{reader, nil} {
		if r := controlTestAs(g, p, "alice", "request_result", args); !r.handled || !r.isError || len(r.image) != 0 || r.code() != "not_found" {
			t.Fatalf("%+v got %+v", p, r)
		}
	}
	if r := controlTestTool(g, "alice", "request_result", args); r.isError || len(r.image) == 0 || r.text["status"] != "active" {
		t.Fatalf("the owner did not get the picture: %s", r.raw)
	}
	if r := controlTestTool(g, "bob", "request_result", args); r.handled {
		t.Fatal("a foreign job must be left to the general reader, which answers not found")
	}
}

func TestControlRoutesDisabled(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	t.Setenv(envNabuGateKey, controlTestKey)
	t.Setenv(envCloudControl, "")
	for _, path := range []string{pathAgentControlSync, pathAgentControlFrame + "j", pathAgentVision + "pc/v1/chat/completions"} {
		if code, b, _ := a.call(path, a.report(controlModeAsk)); code != 404 || !strings.Contains(string(b), `"control disabled"`) {
			t.Errorf("%s: %d %s", path, code, b)
		}
	}
	for _, route := range []string{"GET /v1/workspace/control", "GET /v1/workspace/control/sessions", "POST /v1/workspace/control/sessions",
		"GET /v1/workspace/control/sessions/x", "POST /v1/workspace/control/sessions/x/stop", "POST /v1/workspace/control/tasks",
		"GET /v1/workspace/control/tasks/x", "GET /v1/workspace/control/tasks/x/frame", "POST /v1/workspace/control/tasks/x/cancel", "POST /v1/workspace/transcribe"} {
		method, path, _ := strings.Cut(route, " ")
		for _, who := range []string{"alice", ""} {
			if w := controlTestWeb(g, who, method, path, nil); w.Code != 404 || !strings.Contains(w.Body.String(), `"control disabled"`) {
				t.Errorf("%s as %q: %d %s", route, who, w.Code, w.Body.String())
			}
		}
	}
}

func controlTestStepCall(g *Gateway, owner, tool string, args map[string]any) chan controlTestReply {
	out := make(chan controlTestReply, 1)
	go func() { out <- controlTestTool(g, owner, tool, args) }()
	return out
}

func TestComputerReturnsTextAndImage(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	id := a.session("alice")
	reply := controlTestStepCall(g, "alice", toolComputer, map[string]any{"device_id": "pc", "action": "click", "x": 612, "y": 388})
	var q ControlStepRequest
	j := a.next(opControlStep, &q)
	if q.SessionID != id || q.DeviceID != "pc" || q.Kind != "click" || *q.X != 612 || *q.Y != 388 || j.Timeout != 30 {
		t.Fatalf("%+v %+v", q, j)
	}
	res := controlTestStep(t, q)
	res.Stdout = strings.Replace(res.Stdout, `"ok":true`, `"ok":true,"message":"The bar at the top is the control indicator."`, 1)
	if code := a.result(j.ID, res); code != 200 {
		t.Fatal(code)
	}
	r := <-reply
	image, _ := r.text["image"].(map[string]any)
	if r.isError || r.text["ok"] != true || r.text["action"] != "click" || r.text["request_id"] != j.ID || image["width"] != 1280.0 || image["height"] != 720.0 ||
		image["screen_width"] != 1920.0 || r.text["message"] != "The bar at the top is the control indicator." || !strings.Contains(r.text["note"].(string), "not verified") {
		t.Fatal(r.raw)
	}
	if string(r.image) != string(controlTestJPEG(t, 1280, 720)) {
		t.Fatal("the picture changed on the way")
	}
	if g.state.ControlSessions[id].Steps != 1 {
		t.Fatal("the step was not counted")
	}
}

func TestComputerArgumentsAndDefaults(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	a.session("alice")
	for _, args := range []map[string]any{
		{"action": "screenshot"}, {"device_id": "pc"}, {"device_id": "pc", "action": "tap", "x": 1, "y": 1}, {"device_id": "pc", "action": "click", "x": 1},
		{"device_id": "pc", "action": "click", "x": 1.5, "y": 1}, {"device_id": "pc", "action": "click", "x": -1, "y": 1}, {"device_id": "pc", "action": "scroll", "x": 1, "y": 1, "direction": "up", "amount": 31},
		{"device_id": "pc", "action": "type", "text": strings.Repeat("x", 2001)}, {"device_id": "pc", "action": "key", "keys": "ctrl+nothing"}, {"device_id": "pc", "action": "screenshot", "shell": "dir"},
		{"device_id": "pc", "action": "screenshot", "display": 3}, {"device_id": "pc", "action": "screenshot", "detail": "huge"}, {"device_id": "pc", "action": "wait", "ms": 9000},
	} {
		if r := controlTestTool(g, "alice", toolComputer, args); r.code() != "invalid_arguments" {
			t.Errorf("%v: %s", args, r.raw)
		}
	}
	for _, x := range []struct {
		args  map[string]any
		check func(q ControlStepRequest) bool
	}{
		{map[string]any{"action": "scroll", "x": 1, "y": 2, "direction": "down"}, func(q ControlStepRequest) bool { return q.Amount == 3 }},
		{map[string]any{"action": "screenshot", "detail": "normal", "display": 0}, func(q ControlStepRequest) bool { return q.Detail == "" && *q.Display == 0 }},
		{map[string]any{"action": "screenshot", "detail": "high"}, func(q ControlStepRequest) bool { return q.Detail == "high" }},
		{map[string]any{"action": "type", "text": "سلام\nworld"}, func(q ControlStepRequest) bool { return q.Text == "سلام\nworld" }},
	} {
		x.args["device_id"] = "pc"
		reply := controlTestStepCall(g, "alice", toolComputer, x.args)
		var q ControlStepRequest
		j := a.next(opControlStep, &q)
		if !x.check(q) {
			t.Errorf("%v became %+v", x.args, q)
		}
		a.result(j.ID, controlTestStep(t, q))
		if r := <-reply; r.isError {
			t.Error(r.raw)
		}
	}
}

func TestComputerTimeoutReturnsRequestID(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	a.session("alice")
	controlSyncWait = 20 * time.Millisecond
	r := controlTestTool(g, "alice", toolComputer, map[string]any{"device_id": "pc", "action": "screenshot"})
	id, _ := r.text["request_id"].(string)
	if r.isError || r.text["status"] != "running" || r.text["ok"] != false || id == "" || !strings.Contains(r.text["next"].(string), "request_result") {
		t.Fatal(r.raw)
	}
	if again := controlTestTool(g, "alice", toolComputer, map[string]any{"device_id": "pc", "action": "screenshot"}); again.code() != "busy" || !strings.Contains(again.raw, id) {
		t.Fatal(again.raw)
	}
}

func TestRequestResultReturnsControlFrame(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	a.session("alice")
	controlSyncWait = 20 * time.Millisecond
	id := controlTestTool(g, "alice", toolComputer, map[string]any{"device_id": "pc", "action": "screenshot"}).text["request_id"].(string)
	ask := func() controlTestReply {
		return controlTestTool(g, "alice", "request_result", map[string]any{"id": id})
	}
	if r := ask(); r.text["status"] != "running" || len(r.image) != 0 {
		t.Fatal(r.raw)
	}
	var q ControlStepRequest
	a.result(a.next(opControlStep, &q).ID, controlTestStep(t, q))
	if r := ask(); r.isError || r.text["ok"] != true || len(r.image) == 0 {
		t.Fatal(r.raw)
	}
	g.mu.Lock()
	g.hub().frames[id].expires = time.Now()
	g.controlMakeRoom(0, time.Now())
	g.mu.Unlock()
	if r := ask(); r.isError || len(r.image) != 0 || !strings.Contains(r.text["note"].(string), "no screenshot") {
		t.Fatal(r.raw)
	}
	if r := controlTestTool(g, "alice", "request_result", map[string]any{"id": "nothing"}); r.handled {
		t.Fatal("an unknown id is not a control job")
	}
}

func TestComputerRefusedWithoutSession(t *testing.T) {
	g := controlTestGateway(t)
	startFakeAgent(t, g, "pc", "alice", "windows", controlModeUnattended)
	r := controlTestTool(g, "alice", toolComputer, map[string]any{"device_id": "pc", "action": "screenshot"})
	if r.code() != "no_session" || !strings.Contains(r.text["next"].(string), "control_session") || len(g.state.Jobs) != 0 {
		t.Fatal(r.raw)
	}
}

func TestComputerRefusalsOfTheDevice(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	a.session("alice")
	for _, code := range []string{"stale_frame", "stopped", "audit_error", "invalid_arguments", "unheard-of"} {
		reply := controlTestStepCall(g, "alice", toolComputer, map[string]any{"device_id": "pc", "action": "click", "x": 1, "y": 1})
		var q ControlStepRequest
		j := a.next(opControlStep, &q)
		res := controlTestStep(t, q) // a refusal may carry a picture, so that the AI can look again
		res.ExitCode, res.Error = 1, code
		a.result(j.ID, res)
		want := code
		if code == "unheard-of" {
			want = "adapter_error"
		}
		if r := <-reply; !r.isError || r.code() != want || r.text["ok"] != false || r.text["next"] != controlGateNext[want] || len(r.image) == 0 {
			t.Errorf("%s: %s", code, r.raw)
		}
	}
}

func TestComputerAndPhoneTakeTheirOwnDevices(t *testing.T) {
	g := controlTestGateway(t)
	startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	p := startFakeAgent(t, g, "phone", "alice", "android", controlModeAsk)
	d := g.state.Devices["phone"]
	if r := controlTestTool(g, "alice", toolComputer, map[string]any{"device_id": "phone", "action": "screenshot"}); r.code() != "unsupported" || !strings.Contains(r.text["next"].(string), "phone") {
		t.Fatal(r.raw)
	}
	if r := controlTestTool(g, "alice", toolPhone, map[string]any{"device_id": "pc", "action": "screenshot"}); r.code() != "unsupported" || !strings.Contains(r.text["next"].(string), "computer") {
		t.Fatal(r.raw)
	}
	// The poll hands control jobs to phones only once mobileDispatchAllowed lets them through (another
	// package), so the session is put into the state and the job is taken by hand.
	now := time.Now()
	g.mu.Lock()
	g.state.ControlSessions = map[string]*ControlSession{"s": {ID: "s", DeviceID: "phone", Owner: "alice", Status: "active", Plan: "free", Minutes: 15,
		Requested: now, Granted: now, Synced: now, Expires: now.Add(15 * time.Minute)}}
	d.Control.Apps = []string{"com.example.notes"}
	g.mu.Unlock()
	for _, x := range []struct {
		code string
		args map[string]any
	}{
		{"invalid_arguments", map[string]any{"action": "open_app", "app": "com.example.bank"}},
		{"invalid_arguments", map[string]any{"action": "click", "x": 1, "y": 1}},
		{"unsupported", map[string]any{"action": "back"}},
	} {
		x.args["device_id"] = "phone"
		if r := controlTestTool(g, "alice", toolPhone, x.args); r.code() != x.code {
			t.Errorf("%v: %s", x.args, r.raw)
		}
	}
	reply := controlTestStepCall(g, "alice", toolPhone, map[string]any{"device_id": "phone", "action": "open_app", "app": "com.example.notes"})
	id := ""
	controlTestUntil(t, g, "the step", func() bool {
		for _, j := range g.state.Jobs {
			if id = j.ID; g.controlDispatchAllowed(d, j) {
				j.Status, j.Started = "running", time.Now()
				return true
			}
		}
		return false
	})
	p.result(id, controlTestStep(t, ControlStepRequest{SessionID: "s", Kind: "open_app"}))
	if r := <-reply; r.isError || len(r.image) == 0 {
		t.Fatal(r.raw)
	}
	d.Control.Caps = []string{"screenshot", "touch", "ascii_text_only"}
	if r := controlTestTool(g, "alice", toolPhone, map[string]any{"device_id": "phone", "action": "type", "text": "سلام"}); r.code() != "invalid_arguments" {
		t.Fatal(r.raw)
	}
}

// Everything secret of a session goes through once: the words typed, the goal, the purpose, the
// pictures. None of it may reach the log, and neither pictures nor typed words the finished state.
func TestControlFrameAndTextNotPersisted(t *testing.T) {
	var lines strings.Builder
	var mu sync.Mutex
	log.SetOutput(controlTestWriter(func(b []byte) (int, error) { mu.Lock(); defer mu.Unlock(); return lines.Write(b) }))
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	g := controlTestGateway(t)
	t.Setenv(envNabuGateKey, controlTestKey)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	reply := controlTestStepCall(g, "alice", toolControlSession, map[string]any{"device_id": "pc", "action": "start", "purpose": "purpose-words"})
	var ask ControlSessionRequest
	j := a.next(opControlSession, &ask)
	a.result(j.ID, a.grant(ask))
	<-reply
	reply = controlTestStepCall(g, "alice", toolComputer, map[string]any{"device_id": "pc", "action": "type", "text": "typed-secret-words"})
	var q ControlStepRequest
	j = a.next(opControlStep, &q)
	typed := g.state.Jobs[j.ID].Data
	res := controlTestStep(t, q)
	picture := res.Data
	a.result(j.ID, res)
	if r := <-reply; r.isError {
		t.Fatal(r.raw)
	}
	reply = controlTestStepCall(g, "alice", toolComputerTask, map[string]any{"device_id": "pc", "action": "start", "goal": "goal-words of the task"})
	var task ControlTaskRequest
	j = a.next(opControlTask, &task)
	a.call(pathAgentControlFrame+j.ID, map[string]any{"jpeg_base64": picture, "seq": 1})
	a.result(j.ID, controlTestResult(ControlTaskResult{SessionID: task.SessionID, Status: "done", Summary: "summary-words"}, controlTestJPEG(t, 1280, 720)))
	if r := <-reply; r.isError {
		t.Fatal(r.raw)
	}
	controlTestTool(g, "alice", toolControlSession, map[string]any{"device_id": "pc", "action": "stop"})
	file := controlTestFile(t, g)
	for _, never := range []string{typed, "typed-secret-words", picture, picture[:200], controlTestKey} {
		if strings.Contains(file, never) {
			t.Errorf("the state holds %.40q", never)
		}
	}
	for _, x := range g.state.Jobs {
		if x.Data != "" || (x.Result != nil && x.Result.Data != "") {
			t.Errorf("%s still has a payload", x.Operation)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(lines.String(), "control session") {
		t.Fatal("the test did not catch the log")
	}
	for _, never := range []string{"typed-secret-words", "goal-words", "purpose-words", "summary-words", typed, picture[:60], controlTestKey} {
		if strings.Contains(lines.String(), never) {
			t.Errorf("the log holds %.40q", never)
		}
	}
}

type controlTestWriter func(b []byte) (int, error)

func (f controlTestWriter) Write(b []byte) (int, error) { return f(b) }
