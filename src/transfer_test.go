package main

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTransfer(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "test.txt")
	if e := os.WriteFile(p, []byte("before"), 0600); e != nil {
		t.Fatal(e)
	}
	cfg := Config{FileRoot: root}
	r := transferJob(&Job{Operation: "download", Path: "test.txt"}, cfg)
	if r.ExitCode != 0 || r.SHA256 != hash("before") {
		t.Fatal(r)
	}
	j := &Job{Operation: "edit", Path: "test.txt", Data: base64.StdEncoding.EncodeToString([]byte("after")), ExpectedHash: r.SHA256}
	if transferJob(j, cfg).ExitCode == 0 {
		t.Fatal("write enabled by default")
	}
	cfg.AllowFileWrite = true
	if r = transferJob(j, cfg); r.ExitCode != 0 {
		t.Fatal(r)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "after" {
		t.Fatal(string(b))
	}
	if transferJob(j, cfg).ExitCode == 0 {
		t.Fatal("stale hash accepted")
	}
	if transferJob(&Job{Operation: "download", Path: "../outside"}, cfg).ExitCode == 0 {
		t.Fatal("outside path accepted")
	}
}
func TestMCPHTTP(t *testing.T) {
	secret := token()
	t.Setenv("NABU_MCP_READ_TOKEN", secret)
	g := &Gateway{admin: token(), state: State{Devices: map[string]*Device{}}}
	h := g.routes()
	for _, x := range []struct {
		secret, origin string
		status         int
	}{{"", "", 200}, {g.admin, "", 401}, {secret, "https://wrong.example", 403}, {secret, "", 200}} {
		r := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		r.Header.Set("Authorization", "Bearer "+x.secret)
		r.Header.Set("Origin", x.origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != x.status {
			t.Fatalf("want %d got %d", x.status, w.Code)
		}
		if w.Code == http.StatusOK && !strings.Contains(w.Body.String(), "device_status") {
			t.Fatal(w.Body.String())
		}
	}
}
