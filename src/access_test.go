package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newTestAccess(t *testing.T, approve func(string) bool) *accessBridge {
	t.Helper()
	data := t.TempDir()
	if err := os.WriteFile(filepath.Join(data, "گزارش.txt"), []byte("not-sent-in-a-list"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(data, "sample"), 0700); err != nil {
		t.Fatal(err)
	}
	return &accessBridge{grants: panelAccess{Files: true}, origin: "https://site.test", key: token(), grantFile: filepath.Join(t.TempDir(), "approval.json"), local: localAccess{roots: map[string]string{"Downloads": data}, screen: sysDesktop{}}, approve: approve, cancel: func() {}, used: make(map[string]time.Time)}
}
func TestAccessPairAndRevoke(t *testing.T) {
	count := 0
	b := newTestAccess(t, func(string) bool { count++; return count >= 2 })
	account := token()
	invoke := func(path string, env accessEnvelope, origin, key string, code int) string {
		t.Helper()
		raw, _ := json.Marshal(env)
		r := httptest.NewRequest("POST", "http://"+accessListen+path, strings.NewReader(string(raw)))
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Nabu-Session", key)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		b.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s: code %d: %s", path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	env := accessEnvelope{Account: account, Request: accessRequest{Op: "downloads"}, ID: token()}
	invoke("/run", env, b.origin, b.key, 403)
	invoke("/connect", env, "https://untrusted.invalid", b.key, 403)
	invoke("/connect", env, b.origin, "", 403)
	if count != 0 {
		t.Fatal("unauthorized prompt")
	}
	invoke("/connect", env, b.origin, b.key, 403)
	if _, err := os.Stat(b.grantFile); !os.IsNotExist(err) {
		t.Fatal("refusal persisted")
	}
	invoke("/connect", env, b.origin, b.key, 200)
	b.grants = panelAccess{Screen: true}
	if denied := invoke("/run", env, b.origin, b.key, 200); !strings.Contains(denied, "permission") || strings.Contains(denied, "گزارش.txt") {
		t.Fatal(denied)
	}
	env.ID = token()
	b.grants = panelAccess{Files: true}
	out := invoke("/run", env, b.origin, b.key, 200)
	if !strings.Contains(out, "گزارش.txt") || strings.Contains(out, "not-sent") {
		t.Fatal(out)
	}
	invoke("/run", env, b.origin, b.key, 409)
	invoke("/connect", accessEnvelope{Account: token()}, b.origin, b.key, 403)
	invoke("/stop", env, b.origin, b.key, 200)
	invoke("/connect", env, b.origin, b.key, 403)
	next := newTestAccess(t, func(string) bool { t.Fatal("prompt repeated"); return false })
	next.grantFile = b.grantFile
	b = next
	invoke("/connect", env, b.origin, b.key, 200)
	invoke("/run", env, b.origin, b.key, 200)
	invoke("/revoke", env, b.origin, b.key, 200)
	if _, e := os.Stat(b.grantFile); !os.IsNotExist(e) {
		t.Fatal("grant still present")
	}
	env.ID = token()
	invoke("/run", env, b.origin, b.key, 403)
	if count != 2 {
		t.Fatal(count)
	}
}
func TestAccessFilesAndLimits(t *testing.T) {
	b := newTestAccess(t, nil)
	call := func(req accessRequest, ok bool) accessOutput {
		t.Helper()
		req.Root = "Downloads"
		out := b.local.perform(context.Background(), req)
		if (out["error"] == nil) != ok {
			t.Fatal(req.Op, out)
		}
		return out
	}
	for _, v := range []string{"..", "../q", "/tmp", "a//b", "C:/a", `a\b`, "abc:alt", "test. ", "a/../b"} {
		call(accessRequest{Op: "list", Path: v}, false)
	}
	call(accessRequest{Op: "shell"}, false)
	call(accessRequest{Op: "input", Input: &Action{Kind: "shell", Argv: []string{"echo"}}}, false)
	call(accessRequest{Op: "input", Input: &Action{Kind: "click"}}, false)
	call(accessRequest{Op: "volume"}, false)
	call(accessRequest{Op: "create", Path: "file.cmd", Text: "test"}, false)
	call(accessRequest{Op: "mkdir", Path: "notes"}, true)
	call(accessRequest{Op: "create", Path: "notes/item.txt", Text: "first"}, true)
	call(accessRequest{Op: "create", Path: "notes/item.txt", Text: "again"}, false)
	out := call(accessRequest{Op: "read", Path: "notes/item.txt"}, true)
	if out["text"] != "first" {
		t.Fatal(out)
	}
	call(accessRequest{Op: "edit", Path: "notes/item.txt", Text: "changed", Expected: hash("wrong")}, false)
	call(accessRequest{Op: "edit", Path: "notes/item.txt", Text: "changed", Expected: hash("first")}, true)
	call(accessRequest{Op: "move", Path: "notes/item.txt", Destination: "گزارش.txt"}, false)
	call(accessRequest{Op: "move", Path: "notes/item.txt", Destination: "notes/ok.txt"}, true)
	if out := call(accessRequest{Op: "search", Query: "OK."}, true); out["count"] != 1 {
		t.Fatal(out)
	}
	if out := call(accessRequest{Op: "read", Path: "notes/ok.txt"}, true); out["text"] != "changed" {
		t.Fatal(out)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(b.local.roots["Downloads"], "link")); err == nil {
		call(accessRequest{Op: "list", Path: "link"}, false)
		call(accessRequest{Op: "create", Path: "link/out.txt"}, false)
	}
	for i := 0; i < 90; i++ {
		call(accessRequest{Op: "create", Path: fmt.Sprintf("item%03d.txt", i)}, true)
	}
	if out := call(accessRequest{Op: "list"}, true); out["next_offset"] != 80 {
		t.Fatal("no continuation")
	}
	call(accessRequest{Op: "list", Offset: 80}, true)
}
func TestAccessInstall(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "input")
	target := filepath.Join(dir, "app")
	if e := os.WriteFile(source, []byte("executable fixture"), 0700); e != nil {
		t.Fatal(e)
	}
	if e := installAccessFile(source, target); e != nil {
		t.Fatal(e)
	}
	if b, e := os.ReadFile(target); e != nil || string(b) != "executable fixture" {
		t.Fatal(e)
	}
	if e := installAccessFile(target, target); e != nil {
		t.Fatal(e)
	}
}
func TestAccessLoopback(t *testing.T) {
	bridge := newTestAccess(t, func(string) bool { return true })
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	srv := &http.Server{Handler: bridge, ReadHeaderTimeout: time.Second}
	go srv.Serve(ln)
	defer srv.Close()
	for _, endpoint := range []string{"/connect", "/run"} {
		req, e := http.NewRequest(http.MethodPost, "http://"+ln.Addr().String()+endpoint, strings.NewReader(`{"account":"`+hash("test")+`","id":"`+token()+`","request":{"op":"downloads"}}`))
		if e != nil {
			t.Fatal(e)
		}
		req.Host = accessListen
		req.Header.Set("Origin", bridge.origin)
		req.Header.Set("X-Nabu-Session", bridge.key)
		req.Header.Set("Content-Type", "application/json")
		response, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		data, e := io.ReadAll(response.Body)
		response.Body.Close()
		if e != nil || response.StatusCode != 200 || endpoint == "/run" && !strings.Contains(string(data), "گزارش.txt") {
			t.Fatal(e, response.StatusCode)
		}
	}
}
