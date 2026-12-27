package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSSHPublicToolLifecycle(t *testing.T) {
	t.Setenv("NABU_CLOUD_MCP_MODE", "public")
	t.Setenv("NABU_PUBLIC_SSH_ENABLED", "false")
	t.Setenv("NABU_CLOUD_ADVANCED_GRANTS", `{"alice":{"mac":["ssh"]}}`)
	old := sso
	defer func() { sso = old }()
	sso = newNabuSSO()
	sso.secret = token()
	sso.allowed = nil
	key := token()
	d := &Device{ID: "mac", Owner: "alice", TokenHash: hash(key)}
	g := &Gateway{state: State{Devices: map[string]*Device{"mac": d}, Jobs: map[string]*Job{}}, path: filepath.Join(t.TempDir(), "state.json"), notify: make(chan struct{})}
	h := g.routes()
	agent := func(path string, body any, want int) []byte {
		t.Helper()
		b, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", "/v1/agent/"+path, bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer "+key)
		r.Header.Set("X-Device-ID", "mac")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s returned %d %s", path, w.Code, w.Body)
		}
		return w.Body.Bytes()
	}
	session := testSSHSession(t)
	hb := Heartbeat{OS: "darwin", SSHSession: session.id, SSHProfile: session.host, DesktopActions: []string{"ssh:check", "ssh:status", "ssh:deploy"}}
	agent("heartbeat", hb, 200)
	owner, scope := "alice", "openid profile commander:ssh"
	call := func(name, args string, fail bool) string {
		t.Helper()
		claims, _ := json.Marshal(map[string]any{"active": true, "sub": owner, "aud": cloudClient, "client_id": cloudClient, "token_use": "access", "scope": scope, "exp": time.Now().Add(time.Hour).Unix()})
		sso.client.Transport = publicMockIntrospection(claims)
		r := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+name+`","arguments":`+args+`}}`))
		r.Header.Set("Authorization", "Bearer "+token())
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var rpc struct {
			Result struct {
				IsError bool
				Content []struct{ Text string }
			}
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &rpc) != nil || rpc.Result.IsError != fail || len(rpc.Result.Content) != 1 {
			t.Fatalf("%s %s", name, w.Body)
		}
		return rpc.Result.Content[0].Text
	}
	schema := func() string { b, _ := json.Marshal(publicCloudTools()); return string(b) }
	const args = `{"device_id":"mac","profile":"stage","action":"deploy"}`
	if strings.Contains(schema(), sshOp) {
		t.Error("tool enabled by default")
	}
	call(sshOp, args, true)
	t.Setenv("NABU_PUBLIC_SSH_ENABLED", "true")
	if !strings.Contains(schema(), sshOp) || !strings.Contains(schema(), sshResultOp) || !slices.Contains(publicResourceScopes(), "commander:ssh") {
		t.Fatal("SSH tools or scope missing")
	}
	status := call("device_status", "{}", false)
	if !strings.Contains(status, `"ssh_profile":"stage"`) || strings.Contains(status, session.id) {
		t.Fatal("incorrect public SSH fields")
	}
	scope = "openid profile commander:terminal"
	call(sshOp, args, true)
	scope = "openid profile commander:ssh"
	owner = "bob"
	call(sshOp, args, true)
	owner = "alice"
	call("desktop_action", `{"device_id":"mac","operation":"ssh_task","path":"deploy"}`, true)
	for _, bad := range []string{`{"device_id":"mac","action":"check"}`, `{"device_id":"mac","profile":"other","action":"deploy"}`, `{"device_id":"mac","profile":"stage","action":"shell"}`, `{"device_id":"mac","profile":"stage","action":"deploy","command":"ignored"}`} {
		call(sshOp, bad, true)
	}
	d.LastSeen = time.Now().Add(-time.Minute)
	call(sshOp, args, true)
	hb.DesktopActions = hb.DesktopActions[:2]
	agent("heartbeat", hb, 200)
	call(sshOp, args, true)
	hb.DesktopActions = append(hb.DesktopActions, "ssh:deploy")
	agent("heartbeat", hb, 200)
	if len(g.state.Jobs) != 0 {
		t.Fatal("denied requests queued")
	}
	queued := call(sshOp, args, false)
	call(sshOp, args, true)
	var j Job
	if json.Unmarshal(agent("poll", nil, 200), &j) != nil || !validSSHJob(&j) || j.Status != "running" || !strings.Contains(queued, j.ID) || j.SSHSession != session.id || j.SSHProfile != session.host {
		t.Fatal("bad dispatch")
	}
	for _, bad := range []Result{{Stdout: "output"}, {Stderr: "details"}, {Data: "raw"}, {ExitCode: 1, Error: "server output"}, {SHA256: "raw"}} {
		agent("result/"+j.ID, bad, 409)
	}
	agent("result/"+j.ID, Result{}, 200)
	read := `{"request_id":"` + j.ID + `"}`
	result := call(sshResultOp, read, false)
	if !strings.Contains(result, `"status":"completed"`) || strings.Contains(result, session.id) || strings.Contains(result, "mute_verified") {
		t.Error(result)
	}
	call("request_result", `{"id":"`+j.ID+`"}`, true)
	owner = "bob"
	call(sshResultOp, read, true)
	owner = "alice"
	t.Setenv("NABU_CLOUD_ADVANCED_GRANTS", `{"alice":{"mac":["terminal"]}}`)
	call(sshResultOp, read, true)
	call(sshOp, args, true)
	if g.state.MonthlyUsage[owner].Used != 1 {
		t.Error("quota mismatch")
	}
}

func TestSSHRevocationCancelsQueue(t *testing.T) {
	t.Setenv("NABU_PUBLIC_SSH_ENABLED", "true")
	t.Setenv("NABU_CLOUD_ADVANCED_GRANTS", `{"alice":{"mac":["ssh"]}}`)
	s := testSSHSession(t)
	d := &Device{ID: "mac", Owner: "alice", OS: "darwin", LastSeen: time.Now(), SSHProfile: s.host, SSHSession: s.id, DesktopActions: []string{"ssh:check"}}
	g := &Gateway{state: State{Devices: map[string]*Device{"mac": d}, Jobs: map[string]*Job{}}, path: filepath.Join(t.TempDir(), "state.json")}
	expires := time.Now().Add(20 * time.Second)
	g.sshCall("alice", downloadAuth{"openid profile commander:ssh", expires}, sshOp, json.RawMessage(`{"device_id":"mac","profile":"stage","action":"check"}`))
	if len(g.state.Jobs) != 1 {
		t.Fatal("missing job")
	}
	for _, j := range g.state.Jobs {
		if !sshDispatchAllowed(d, j) || j.CloudAdvancedExpires != expires {
			t.Fatal("invalid grant lifetime")
		}
		d.SSHSession = token()
		if sshDispatchAllowed(d, j) || g.cancelDeniedAdvancedQueue(d) != nil || j.Status != "cancelled" {
			t.Fatal("old session dispatched")
		}
	}
}
