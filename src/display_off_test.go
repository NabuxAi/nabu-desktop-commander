package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestDisplayOffGrantAndExpiry(t *testing.T) {
	cfg := Config{Server: nabuOrigin, DeviceID: "pc", AllowRemoteDisplayOff: true}
	old, err := panelConfig(cfg, []byte(`{"device":"pc","brightness":true}`))
	if err != nil || old.AllowRemoteDisplayOff {
		t.Fatal("grant inherited", err)
	}
	approved, err := panelConfig(cfg, []byte(`{"device":"pc","display_off":true}`))
	if err != nil || approved.AllowRemoteDisplayOff != (runtime.GOOS == "windows") || approved.AllowExec || approved.AllowRemoteBrightness || approved.AllowDesktopNavigation {
		t.Fatal("grant expanded", err)
	}
	j := Job{Owner: "alice", Operation: displayOffOp, DeviceID: "pc", Status: "running", Path: "both", Created: time.Now()}
	d := Device{ID: "pc", OS: "windows", Owner: "alice", DesktopActions: []string{displayOffOp}}
	if !displayOffAllowed(&d, &j) {
		t.Fatal("valid job rejected")
	}
	if execute(context.Background(), &j, old).ExitCode == 0 {
		t.Fatal("brightness grant allowed standby")
	}
	for _, when := range []time.Time{{}, time.Now().Add(-time.Minute), time.Now().Add(20 * time.Second)} {
		stale := j
		stale.Created = when
		if displayOffAllowed(&d, &stale) || !desktopRequestExpired(&stale) {
			t.Fatal("stale request")
		}
	}
	d.Owner = "bob"
	if displayOffAllowed(&d, &j) {
		t.Fatal("reassigned device")
	}
	d.Owner = "alice"
	d.DesktopActions = nil
	if displayOffAllowed(&d, &j) {
		t.Fatal("revoked")
	}
	for _, p := range []string{"1", "all", "both 0", " both", "both\n", "both && echo", "both off", ""} {
		if validateDesktopTarget(displayOffOp, p) == nil {
			t.Fatal(p)
		}
	}
}

func TestDisplayOffGateway(t *testing.T) {
	key := token()
	d := &Device{ID: "pc", OS: "windows", Owner: "alice", LastSeen: time.Now(), TokenHash: hash(key)}
	g := &Gateway{state: State{Devices: map[string]*Device{"pc": d}, Jobs: map[string]*Job{}}, path: filepath.Join(t.TempDir(), "state.json"), notify: make(chan struct{})}
	schema, _ := json.Marshal(publicCloudTools())
	if !strings.Contains(string(schema), `"display_off"`) {
		t.Fatal("missing discovery")
	}
	call := func(owner, path string, wantErr bool) Job {
		t.Helper()
		args, _ := json.Marshal(map[string]string{"device_id": "pc", "operation": displayOffOp, "path": path})
		params := json.RawMessage(`{"name":"desktop_action","arguments":` + string(args) + `}`)
		reply := g.publicCloudCall(httptest.NewRequest("POST", "/mcp", nil), owner, params).(map[string]any)
		payload := reply["content"].([]map[string]string)[0]["text"]
		if reply["isError"] != wantErr {
			t.Fatal(payload)
		}
		var j Job
		if !wantErr && json.Unmarshal([]byte(payload), &j) != nil {
			t.Fatal(payload)
		}
		return j
	}
	call("alice", "both", true)
	d.DesktopActions = []string{displayOffOp}
	call("bob", "both", true)
	call("alice", "both 0", true)
	d.OS = "darwin"
	call("alice", "both", true)
	d.OS = "windows"
	d.LastSeen = time.Now().Add(-time.Minute)
	call("alice", "both", true)
	d.LastSeen = time.Now()
	j := call("alice", "both", false)
	if j.Status != "queued" || len(g.state.Jobs) != 1 {
		t.Fatal(j)
	}
	poll := httptest.NewRequest("POST", "/v1/agent/poll", nil)
	poll.Header.Set("Authorization", "Bearer "+key)
	poll.Header.Set("X-Device-ID", "pc")
	w := httptest.NewRecorder()
	g.routes().ServeHTTP(w, poll)
	var got Job
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.ID != j.ID || got.Status != "running" || got.Path != "both" || got.Operation != displayOffOp {
		t.Fatal(w.Body.String())
	}
}
