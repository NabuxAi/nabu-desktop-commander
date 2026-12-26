package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInkGrammarAndPolicy(t *testing.T) {
	for _, path := range []string{"clear", "circle blue 0 1000 medium", "arrow green 251 15 large", "tree white 900 6 small"} {
		if err := validateDesktopTarget("draw", path); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"", "clear all", "mic on", "circle green -1 4 small", "arrow red 1001 23 large", "star red 5 5 small\n", "line red 0 0 large other", "text blue 100 100 small", "https://example.org"} {
		if validateDesktopTarget("draw", path) == nil {
			t.Fatal(path)
		}
	}
	ctx := context.Background()
	job := &Job{Operation: "draw", Path: "circle blue 0 1000 medium", Created: time.Now()}
	if r := execute(ctx, job, Config{AllowDesktopNavigation: true, AllowExec: true}); r.ExitCode == 0 {
		t.Fatal("allowed with unrelated permissions")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfg := Config{AllowScreenDraw: true}
	if r := execute(ctx, job, cfg); r.ExitCode == 0 {
		t.Fatal("missing session")
	}
	dir := filepath.Join(home, ".nabu-ink")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	active := filepath.Join(dir, "active")
	if err := os.WriteFile(active, []byte("../untrusted 123"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, e := inkSession(cfg); e == nil {
		t.Fatal("bad session")
	}
	if err := os.WriteFile(active, []byte(strings.Repeat("a", 32)+" 123"), 0600); err != nil {
		t.Fatal(err)
	}
	job.Created = time.Now().Add(-30 * time.Second)
	if r := execute(ctx, job, cfg); r.ExitCode == 0 || !strings.Contains(r.Error, "expired") {
		t.Fatal(r)
	}
	if err := os.Chtimes(active, time.Now(), time.Now().Add(-10*time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, e := inkSession(cfg); e == nil {
		t.Fatal("stale session")
	}
}

// Go's standard test runs use an isolated mailbox. Set NABU_INK_QA=1 only
// inside a disposable home with the test overlay open to exercise real Qt.
func TestInkPublicMCP(t *testing.T) {
	t.Setenv("NABU_CLOUD_MCP_MODE", "public")
	old := sso
	defer func() { sso = old }()
	sso = newNabuSSO()
	sso.secret = token()
	sso.allowed = nil
	now := time.Now().UTC()
	claims, _ := json.Marshal(map[string]any{"active": true, "sub": "reviewer", "scope": "openid profile", "aud": cloudClient, "client_id": cloudClient, "token_use": "access", "exp": now.Add(time.Hour).Unix()})
	sso.client.Transport = publicMockIntrospection(claims)
	key := token()
	d := &Device{ID: "demo", Name: "Ink QA", Owner: "reviewer", TokenHash: hash(key), OS: "darwin", LastSeen: now}
	g := &Gateway{state: State{Devices: map[string]*Device{"demo": d}, Jobs: map[string]*Job{}}, path: filepath.Join(t.TempDir(), "state.json"), notify: make(chan struct{})}
	h := g.routes()
	const mark = "star yellow 800 200 medium"
	call := func(path string) bool {
		body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"desktop_action","arguments":{"device_id":"demo","operation":"draw","path":"` + path + `"}}}`
		req := httptest.NewRequest("POST", "/mcp", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token())
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		var out struct{ Result struct{ IsError bool } }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal(w.Body.String())
		}
		return !out.Result.IsError
	}
	if call(mark) {
		t.Fatal("device missing draw capability")
	}
	d.DesktopActions = []string{"draw"}
	if call("mic on") {
		t.Fatal("accepted voice activation")
	}
	if !call(mark) {
		t.Fatal("valid draw rejected")
	}
	post := func(path, body string) string {
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("X-Device-ID", d.ID)
		req.Header.Set("Authorization", "Bearer "+key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatal(w.Body.String())
		}
		return w.Body.String()
	}
	var j Job
	if json.Unmarshal([]byte(post("/v1/agent/poll", "")), &j) != nil || j.Path != mark || j.Operation != "draw" || j.Status != "running" {
		t.Fatal(j)
	}
	cfg := Config{AllowScreenDraw: true}
	if os.Getenv("NABU_INK_QA") != "1" {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		folder := filepath.Join(home, ".nabu-ink")
		if err := os.Mkdir(folder, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "active"), []byte(strings.Repeat("b", 32)+" 1"), 0600); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		defer close(done)
		go func() {
			for {
				select {
				case <-done:
					return
				case <-time.After(10 * time.Millisecond):
					requests, _ := filepath.Glob(filepath.Join(folder, "*.ink"))
					for _, file := range requests {
						if b, _ := os.ReadFile(file); string(b) == mark {
							_ = os.Rename(file, strings.TrimSuffix(file, ".ink")+".ok")
							return
						}
					}
				}
			}
		}()
	}
	result := execute(context.Background(), &j, cfg)
	if result.ExitCode != 0 || result.Error != "" {
		t.Fatal(result)
	}
	data, _ := json.Marshal(result)
	post("/v1/agent/result/"+j.ID, string(data))
	if g.state.Jobs[j.ID].Status != "completed" {
		t.Fatal(g.state.Jobs[j.ID])
	}
}
