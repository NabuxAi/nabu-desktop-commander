package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// phoneTest is a gateway with one Android phone of alice that offers a task.
func phoneTest(t *testing.T) (*Gateway, *fakeAgent) {
	t.Helper()
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "phone", "alice", "android", controlModeAsk)
	g.mu.Lock()
	d := g.state.Devices["phone"]
	d.DesktopActions, d.DesktopApps = []string{"android_tasker", "android_action"}, []string{"open_browser", "battery_status"}
	g.mu.Unlock()
	return g, a
}

// phoneTestRequest is a request of an AI that alice allowed everything.
func phoneTestRequest() *http.Request {
	r := httptest.NewRequest("POST", "/mcp", nil)
	return r.WithContext(withMCPPrincipal(r.Context(), mcpPrincipal{Subject: "alice", Via: viaOAuth, ClientID: "client-1", Scopes: []string{capRead, capAct, capControl}}))
}

func TestAndroidOpsReachAndroidDevice(t *testing.T) {
	g, a := phoneTest(t)
	res := g.cloudCall(cloudClaims{Subject: "alice", Scope: "openid commander:control"}, cloudGrant{Devices: []string{"phone"}, AllowAndroid: true},
		"android_tasker_run", json.RawMessage(`{"device_id":"phone","task":"open_browser"}`))
	b, _ := json.Marshal(res)
	var answer struct{ Content []struct{ Type, Text string } }
	if json.Unmarshal(b, &answer) != nil || len(answer.Content) != 1 || answer.Content[0].Type != "text" || !strings.Contains(answer.Content[0].Text, `"status":"queued"`) {
		t.Fatalf("not a tool result: %s", b)
	}
	j := a.poll(10 * time.Second)
	if j == nil || j.Operation != "android_tasker" || j.Path != "open_browser" {
		t.Fatalf("%+v", j)
	}
	for name, d := range map[string]*Device{
		"a computer":      {ID: "phone", Owner: "alice", OS: "windows"},
		"an iPhone":       {ID: "phone", Owner: "alice", OS: "ios"},
		"somebody else's": {ID: "phone", Owner: "bob", OS: "android"},
	} {
		if mobileDispatchAllowed(d, j) {
			t.Error("the job would reach " + name)
		}
	}
}

func TestAdminAndroidJobSkipsOwnedPhone(t *testing.T) {
	job := &Job{Operation: "android_action", Path: "battery_status", Created: time.Now()} // the administrator route sets no owner
	if mobileDispatchAllowed(&Device{OS: "android", Owner: "alice"}, job) {
		t.Fatal("a job without an owner reaches a phone that has one")
	}
	if !mobileDispatchAllowed(&Device{OS: "android"}, job) {
		t.Fatal("a phone without an owner gets no job")
	}
}

func TestPublicDesktopActionRejectsAndroidOps(t *testing.T) {
	g, a := phoneTest(t)
	t.Setenv("NABU_CLOUD_MCP_MODE", "public")
	call := func(operation, path string) string {
		req := phoneTestRequest()
		params, _ := json.Marshal(map[string]any{"name": "desktop_action", "arguments": map[string]string{"device_id": "phone", "operation": operation, "path": path}})
		b, _ := json.Marshal(g.publicCloudCall(req, "alice", params))
		return string(b)
	}
	for operation, path := range map[string]string{"android_tasker": "open_browser", "android_action": "battery_status", "android_file": "x"} {
		if answer := call(operation, path); !strings.Contains(answer, `"isError":true`) {
			t.Errorf("%s: %s", operation, answer)
		}
		if !isDesktopOperation(operation) {
			t.Errorf("%s left the private routes too", operation)
		}
	}
	g.mu.Lock()
	jobs := len(g.state.Jobs)
	g.state.Jobs["old"] = &Job{ID: "old", DeviceID: "phone", Owner: "alice", CloudSubject: "alice", Operation: "android_action", Path: "battery_status", Status: "completed", Created: time.Now(), Result: &Result{Stdout: "71 percent"}}
	g.mu.Unlock()
	if jobs != 0 {
		t.Fatalf("%d jobs", jobs)
	}
	for _, params := range []string{`{"name":"recent_requests","arguments":{}}`, `{"name":"request_result","arguments":{"id":"old"}}`} {
		if b, _ := json.Marshal(g.publicCloudCall(phoneTestRequest(), "alice", json.RawMessage(params))); strings.Contains(string(b), "battery") || strings.Contains(string(b), "71 percent") {
			t.Errorf("%s shows a phone job: %s", params, b)
		}
	}
	// What the server accepts is what the list offers.
	var offered []string
	b, _ := json.Marshal(publicCloudTools())
	var tools []struct {
		Name        string
		InputSchema struct {
			Properties map[string]struct{ Enum []string }
		}
	}
	if e := json.Unmarshal(b, &tools); e != nil {
		t.Fatal(e)
	}
	for _, x := range tools {
		if x.Name == "desktop_action" {
			offered = x.InputSchema.Properties["operation"].Enum
		}
	}
	if len(offered) != 4 || slices.ContainsFunc(offered, func(op string) bool { return !publicDesktopOperation(op) }) {
		t.Fatal(offered)
	}
	if a.poll(300*time.Millisecond) != nil {
		t.Fatal("something reached the phone")
	}
}

func TestControlOpsReachMobileDevice(t *testing.T) {
	g, a := phoneTest(t)
	tap := map[string]any{"device_id": "phone", "action": "tap", "x": 100, "y": 200}
	if r := controlTestTool(g, "alice", toolPhone, tap); r.code() != "no_session" {
		t.Fatal(r.raw)
	}
	id := a.session("alice") // the request itself comes through the real poll
	reply := make(chan controlTestReply, 1)
	go func() { reply <- controlTestTool(g, "alice", toolPhone, tap) }()
	var q ControlStepRequest
	j := a.next(opControlStep, &q)
	if q.Kind != "tap" || q.SessionID != id || *q.X != 100 || *q.Y != 200 {
		t.Fatalf("%+v", q)
	}
	if code := a.result(j.ID, controlTestStep(t, q)); code != 200 {
		t.Fatal(code)
	}
	if r := <-reply; r.isError || r.image == nil {
		t.Fatal(r.raw)
	}
	// The same job without its session stays in the queue.
	g.mu.Lock()
	again := *g.state.Jobs[j.ID]
	again.ID, again.Status, again.Created, again.Result = "again", "queued", time.Now().UTC(), nil
	g.endControlSession(g.state.ControlSessions[id], "stopped_by_owner")
	allowed := g.controlDispatchAllowed(g.state.Devices["phone"], &again)
	g.mu.Unlock()
	if allowed {
		t.Fatal("a step without a session would reach the phone")
	}
}

func TestPhonePictureNotInRequestResult(t *testing.T) {
	g, _ := phoneTest(t)
	g.mu.Lock()
	g.state.Jobs["shot"] = &Job{ID: "shot", DeviceID: "phone", Owner: "alice", CloudSubject: "alice", Operation: "mobile_action", Path: `{"device_id":"phone","action":"screen_snapshot"}`, Status: "completed", Created: time.Now(), Result: &Result{Stdout: "{}"}}
	g.mobileAttachments = map[string]mobileAttachment{"shot": {owner: "alice", device: "phone", name: "s.jpg", data: []byte("SCREENBYTES"), expires: time.Now().Add(time.Minute)}}
	g.mu.Unlock()
	b, _ := json.Marshal(g.cloudCall(cloudClaims{Subject: "alice", Scope: "openid commander:read"}, cloudGrant{Devices: []string{"phone"}}, "request_result", json.RawMessage(`{"request_id":"shot"}`)))
	if !strings.Contains(string(b), "/v1/workspace/jobs/shot/attachment") || strings.Contains(string(b), `"image"`) || strings.Contains(string(b), "U0NSRUVO") {
		t.Fatalf("%s", b)
	}
	if w := controlTestWeb(g, "bob", "GET", "/v1/workspace/jobs/shot/attachment", nil); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w := controlTestWeb(g, "", "GET", "/v1/workspace/jobs/shot/attachment", nil); w.Code != 401 {
		t.Fatal(w.Code)
	}
}
