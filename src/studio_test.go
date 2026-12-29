package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestStudioConstraints(t *testing.T) {
	if peer, err := newStudioWire("http://localhost:8878/mcp", ""); err != nil || peer.endpoint != "http://127.0.0.1:8878/mcp" {
		t.Fatal("invalid localhost mapping")
	}

	for _, url := range []string{"http://example.org/mcp", "http://127.0.0.1.evil.test", "file:///tmp/m", "https://alice:pass@server/mcp", "https://server/mcp?key=abc", "https://server/#token"} {
		if _, err := studioURL(url); err == nil {
			t.Fatal(url)
		}
	}
	for _, raw := range []string{"null", "[]", `{"command":"anything"}`, `{"text":"x","path":"../note"}`, `{"text":""}`, `{"text":null}`, `{"text":"ok","action":"date"}`} {
		if _, _, err := parseStudio("create_note", []byte(raw), false); err == nil {
			t.Fatal(raw)
		}
	}
	for _, a := range []studioInput{
		{Action: "date", Text: "arg"}, {Action: "edit_note", Note: "../", Expected: token(), Text: "x"}, {Action: "shell"},
		{Action: "create_note", Text: strings.Repeat("x", studioLimit+1)}, {Action: "create_note", Text: "x\x00"},
		{Action: "blender_scene", Shape: "torus", Color: "blue"}, {Action: "peer_scene", Shape: "code", Color: "#000000"},
		{Action: "peer_tools", Text: "http://example.net"}, {Action: "peer_info", Note: "x"},
	} {
		if a.valid() {
			t.Fatal(a.Action)
		}
	}
	for _, policy := range []string{"", "checks,checks", "all", "peer", "blender,notes,"} {
		if _, err := newStudio(t.TempDir(), policy, ""); err == nil {
			t.Fatal(policy)
		}
	}
	for _, jsonPolicy := range []string{"", `{"*":{"id":["checks"]}}`, `{"alice":{"*":["checks"]}}`, `{"alice":{"dev":["shell"]}}`} {
		t.Setenv("NABU_STUDIO_GRANTS", jsonPolicy)
		if len(studioTools()) > 0 || slices.Contains(publicResourceScopes(), studioScope) {
			t.Fatal("invalid policy exposed tools")
		}
	}
}
func TestStudioNote(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX private directory")
	}
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "studio")
	s, _ := newStudio(dir, "notes", "")
	if _, err := s.run(ctx, studioInput{Action: "date"}); err == nil {
		t.Fatal("grant ignored")
	}
	first, err := s.run(ctx, studioInput{Action: "create_note", Text: "تست"})
	if err != nil || first.SHA != hash("تست") {
		t.Fatal(err)
	}
	input := studioInput{Action: "edit_note", Note: first.Note, Expected: first.SHA, Text: "edited"}
	second, err := s.run(ctx, input)
	if err != nil || second.SHA != hash(input.Text) {
		t.Fatal(err)
	}
	if _, err = s.run(ctx, input); err == nil {
		t.Fatal("stale update accepted")
	}
	file := filepath.Join(dir, first.File)
	outside := filepath.Join(t.TempDir(), "outside")
	if os.Rename(file, outside) != nil || os.Symlink(outside, file) != nil {
		t.Fatal("fixture")
	}
	input.Expected = second.SHA
	if _, err = s.run(ctx, input); err == nil {
		t.Fatal("symlink followed")
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != "edited" {
		t.Fatal("outside changed")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = s.run(cancelled, studioInput{Action: "create_note", Text: "stop"}); err == nil {
		t.Fatal("still writing")
	}
}
func TestStudioHTTP(t *testing.T) {
	s, _ := newStudio(t.TempDir(), "checks", "")
	key := token()
	h := s.handler(key)
	for _, r := range []struct {
		host, auth, origin string
		code               int
	}{
		{"127.0.0.1:9001", "", "", 401}, {"127.0.0.1:9001", key, "https://untrusted.test", 403},
		{"attacker.invalid:9001", key, "", 403}, {"127.0.0.1:9001", key, "", 200},
	} {
		req := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Host = r.host
		req.Header.Set("Authorization", "Bearer "+r.auth)
		req.Header.Set("Origin", r.origin)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != r.code || strings.Contains(w.Body.String(), "create_note") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	c, _ := newStudioWire(srv.URL+"/mcp", key)
	names, err := c.discover(context.Background())
	if err != nil || !slices.Equal(names, []string{"date", "architecture", "uptime"}) {
		t.Fatal(names, err)
	}
}
func TestStudioPeerSessionSSE(t *testing.T) {
	key := token()
	var closed, called atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("bad auth")
		}
		if r.Method == "DELETE" {
			closed.Store(true)
			w.WriteHeader(204)
			return
		}
		var q rpcRequest
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			t.Error("rpc")
			return
		}
		if q.Method != "initialize" && (r.Header.Get("Mcp-Session-Id") != "example" || r.Header.Get("MCP-Protocol-Version") != studioProtocol) {
			t.Error("missing negotiation")
		}
		var v string
		switch q.Method {
		case "initialize":
			w.Header().Set("Mcp-Session-Id", "example")
			v = `{"protocolVersion":"2025-06-18","capabilities":{"tools":{}}}`
		case "notifications/initialized":
			w.WriteHeader(202)
			return
		case "tools/list":
			if strings.Contains(string(q.Params), "cursor") {
				v = `{"tools":[{"name":"blender_scene"}]}`
			} else {
				v = `{"tools":[{"name":"get_scene_info"}],"nextCursor":"p2"}`
			}
		case "tools/call":
			if string(q.Params) != `{"arguments":{"color":"#AAbB00","shape":"cube"},"name":"blender_scene"}` {
				t.Error(string(q.Params))
			}
			called.Store(true)
			v = `{"content":[{"type":"text","text":"ok"}]}`
		default:
			t.Error(q.Method)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\"}\n\ndata: {\"jsonrpc\":\"2.0\",\"id\":%s,\ndata: \"result\":%s}\n\n", q.ID, v)
	}))
	defer srv.Close()
	s := &studioService{enabled: []string{"peer"}, peerToken: key, peer: srv.URL}
	out, err := s.run(context.Background(), studioInput{Action: "peer_scene", Shape: "cube", Color: "#AAbB00"})
	if err != nil || !called.Load() || !closed.Load() || !strings.Contains(out.Value, "ok") {
		t.Fatal(err, out)
	}
}
func TestStudioLease(t *testing.T) {
	cfg := Config{Server: nabuOrigin, DeviceID: "demo", AllowDesktopNavigation: true}
	for _, folder := range []bool{false, true} {
		var b bytes.Buffer
		fmt.Fprintln(&b, `{"allow":"notes,checks","peer":""}`)
		if folder {
			json.NewEncoder(&b).Encode(t.TempDir())
		}
		input, write := io.Pipe()
		go func() { _, _ = write.Write(b.Bytes()); write.Close() }()
		done := make(chan struct{})
		cancel := func() { close(done) }
		s, remaining, err := readStudioSession(cfg, input, folder, cancel)
		if err != nil || !studioDigest.MatchString(s.id) {
			t.Fatal(err)
		}
		if folder {
			if _, err = readNavigationSession(cfg, remaining, cancel); err != nil {
				t.Fatal(err)
			}
		}
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("parent exit did not cancel")
		}
	}
}
func TestStudioCloudLifecycle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX Studio agent")
	}
	t.Setenv("NABU_CLOUD_MCP_MODE", "public")
	t.Setenv("NABU_STUDIO_GRANTS", `{"alice":{"dev":["checks","notes","blender"]},"bob":{"other":["notes"]}}`)
	previous := sso
	defer func() { sso = previous }()
	sso = newNabuSSO()
	sso.secret = token()
	sso.allowed = nil
	deviceToken := token()
	d := &Device{ID: "dev", Owner: "alice", TokenHash: hash(deviceToken)}
	g := &Gateway{state: State{Devices: map[string]*Device{"dev": d}, Jobs: map[string]*Job{}}, notify: make(chan struct{}), path: filepath.Join(t.TempDir(), "db")}
	h := g.routes()
	srv := httptest.NewServer(h)
	defer srv.Close()
	client, _ := newClient(srv.URL, d.ID, deviceToken)
	service, _ := newStudio(filepath.Join(t.TempDir(), "test"), "checks,notes,blender", "")
	cfg := Config{DeviceID: "dev", studio: &studioSession{service, token()}}
	ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), studioKey{}, cfg.studio.id), 90*time.Second)
	defer cancel()
	auth := func(who, scope string) {
		claims, _ := json.Marshal(map[string]any{"active": true, "sub": who, "aud": cloudClient, "client_id": cloudClient, "token_use": "access", "scope": "openid profile " + scope, "exp": time.Now().Add(time.Hour).Unix()})
		sso.client.Transport = publicMockIntrospection(claims)
	}
	type response struct {
		ID     string `json:"request_id"`
		Status string
		Output studioOutput
	}
	call := func(name string, args map[string]string, bad bool) response {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "tools/call", "id": 1, "params": map[string]any{"name": name, "arguments": args}})
		r := httptest.NewRequest("POST", "/mcp", bytes.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token())
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var result struct {
			Result struct {
				IsError bool
				Content []struct{ Text string }
			}
		}
		var out response
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Result.IsError != bad || len(result.Result.Content) != 1 || json.Unmarshal([]byte(result.Result.Content[0].Text), &out) != nil {
			t.Fatal(name, w.Code, w.Body.String())
		}
		return out
	}
	beat := func(ctx context.Context) {
		hb := Heartbeat{OS: "linux", DesktopActions: []string{"studio:checks", "studio:notes", "studio:blender"}}
		if err := client.call(ctx, "POST", "/v1/agent/heartbeat", hb, nil); err != nil {
			t.Fatal(err)
		}
	}
	base := map[string]string{"device_id": "dev"}
	auth("alice", studioScope)
	call("studio_date", base, true)
	beat(ctx)
	auth("alice", "")
	call("studio_date", base, true)
	auth("bob", studioScope)
	call("studio_date", base, true)
	auth("alice", studioScope)
	call("studio_peer_tools", base, true)
	call("studio_create_note", map[string]string{"device_id": "dev", "text": "x", "path": "anything"}, true)
	run := func(name string, args map[string]string) studioOutput {
		t.Helper()
		resp := call(name, args, false)
		if !studioID.MatchString(resp.ID) || resp.Status != "queued" {
			t.Fatal(resp)
		}
		req := map[string]string{"request_id": resp.ID}
		if got := call("studio_result", req, false); got.Status != "queued" {
			t.Fatal(got)
		}
		g.mu.Lock()
		wrong := g.pollStudio(d, token())
		g.mu.Unlock()
		if wrong != nil {
			t.Fatal("mismatched session received input")
		}
		var job *Job
		if err := client.call(ctx, "POST", "/v1/agent/poll", nil, &job); err != nil || job == nil || job.ID != resp.ID {
			t.Fatal(err, job)
		}
		if execute(ctx, job, Config{DeviceID: "dev"}).ExitCode == 0 {
			t.Fatal("missing session")
		}
		malicious := *job
		malicious.Argv = []string{"arg"}
		if execute(ctx, &malicious, cfg).ExitCode == 0 {
			t.Fatal("unexpected argv allowed")
		}
		result := execute(ctx, job, cfg)
		if result.ExitCode != 0 {
			t.Fatal(result.Error)
		}
		path := "/v1/agent/result/" + resp.ID
		if client.call(context.Background(), "POST", path, result, nil) == nil {
			t.Fatal("accepted unauthenticated result")
		}
		if err := client.call(ctx, "POST", path, result, nil); err != nil {
			t.Fatal(err)
		}
		auth("bob", studioScope)
		call("studio_result", req, true)
		auth("alice", studioScope)
		out := call("studio_result", req, false)
		if out.Status != "done" {
			t.Fatal(out)
		}
		return out.Output
	}
	if run("studio_date", base).Value == "" {
		t.Fatal("missing date")
	}
	first := run("studio_create_note", map[string]string{"device_id": "dev", "text": "private creation test"})
	second := run("studio_edit_note", map[string]string{"device_id": "dev", "note": first.Note, "expected_sha256": first.SHA, "text": "local edit"})
	data, err := os.ReadFile(filepath.Join(service.dir, second.File))
	if err != nil || string(data) != "local edit" || hash(string(data)) != second.SHA {
		t.Fatal(err)
	}
	if os.Getenv("NABU_TEST_BLENDER") == "1" {
		scene := run("studio_blender_scene", map[string]string{"device_id": "dev", "shape": "sphere", "color": "#135ACB"})
		data, err = os.ReadFile(filepath.Join(service.dir, scene.File))
		if err != nil || !bytes.HasPrefix(data, []byte("BLENDER")) {
			t.Fatal(err)
		}
	}
	data, _ = json.Marshal(g.state)
	if len(g.state.Jobs) > 0 || bytes.Contains(data, []byte(cfg.studio.id)) || bytes.Contains(data, []byte("private creation test")) {
		t.Fatal("session or job persisted")
	}
	id := call("studio_date", base, false).ID
	client.stopStudio(context.WithValue(ctx, studioKey{}, token()))
	if call("studio_result", map[string]string{"request_id": id}, false).Status != "queued" {
		t.Fatal("wrong session stopped agent")
	}
	client.stopStudio(ctx)
	call("studio_result", map[string]string{"request_id": id}, true)
	beat(ctx)
	id = call("studio_date", base, false).ID
	beat(context.Background())
	call("studio_result", map[string]string{"request_id": id}, true)
	call("studio_date", base, true)
}
