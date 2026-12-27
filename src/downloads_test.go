package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDownloadsLocalBoundaries(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "child"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"گزارش.txt", filepath.Join("child", "nested.pdf")} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("file-body-must-stay-local"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	job := &Job{Operation: downloadsOp, DeviceID: "pc", Owner: "alice", CloudSubject: "alice", CloudAdvancedScope: cloudFiles.scope(), CloudAdvancedExpires: time.Now().Add(time.Minute)}
	cfg := Config{DeviceID: "pc", AllowDownloadsList: true}
	resolutions, approvals := 0, 0
	resolve := func() (string, error) { resolutions++; return dir, nil }
	allow := func(context.Context, string) error { approvals++; return nil }
	refuse := func(context.Context, string) error { return errors.New("no") }
	ctx := context.Background()
	for _, change := range []func(*Job, *Config){
		func(_ *Job, c *Config) { c.AllowDownloadsList = false },
		func(j *Job, _ *Config) { j.Path = ".." },
		func(j *Job, _ *Config) { j.CloudAdvancedExpires = time.Now() },
		func(j *Job, _ *Config) { j.CloudSubject = "bob" },
		func(j *Job, _ *Config) { j.DeviceID = "another" },
		func(j *Job, _ *Config) { j.CloudAdvancedScope = "openid" },
		func(j *Job, _ *Config) { j.Argv = []string{"test"} },
	} {
		j, c := *job, cfg
		change(&j, &c)
		if r := approvedDownloads(ctx, &j, c, resolve, allow); r.ExitCode == 0 || r.Stdout != "" {
			t.Fatal("invalid local job executed")
		}
	}
	if r := approvedDownloads(ctx, job, cfg, resolve, refuse); r.ExitCode == 0 || r.Stdout != "" {
		t.Fatal("approval refusal ignored")
	}
	if resolutions != 0 || approvals != 0 {
		t.Fatal("directory resolved or prompt shown too early")
	}
	r := approvedDownloads(ctx, job, cfg, resolve, allow)
	if r.ExitCode != 0 || r.Truncated || !validDownloadsResult(r) || resolutions != 1 || approvals != 1 {
		t.Fatal(r)
	}
	if r.Stdout != `[{"name":"child","kind":"folder"},{"name":"گزارش.txt","kind":"file"}]` {
		t.Fatal("unexpected directory data", r.Stdout)
	}
	if r, e := downloadNames(ctx, t.TempDir()); e != nil || r.Stdout != "[]" || r.Truncated {
		t.Fatal("empty directory", r, e)
	}
	if err := os.Symlink(dir, filepath.Join(dir, "link")); err == nil {
		if _, e := downloadNames(ctx, filepath.Join(dir, "link")); e == nil {
			t.Fatal("followed root symlink")
		}
		if r, e := downloadNames(ctx, dir); e != nil || !strings.Contains(r.Stdout, `"kind":"link"`) {
			t.Fatal("symlink enumeration", e, r)
		}
	}
	for _, bad := range []string{`null`, `[{"name":"abc","kind":"file","content":"bytes"}]`, `[{"name":"../x","kind":"folder"}]`, `[{"name":"x","kind":"content"}]`} {
		if validDownloadsResult(Result{Stdout: bad}) {
			t.Fatal("accepted invalid entry")
		}
	}
}

func TestDownloadsBounded(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i <= downloadsLimit; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%04d.txt", i)), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	r, e := downloadNames(context.Background(), dir)
	var entries []downloadEntry
	if e != nil || !validDownloadsResult(r) || !r.Truncated || json.Unmarshal([]byte(r.Stdout), &entries) != nil || len(entries) != downloadsLimit {
		t.Fatal(e, len(entries), r.Truncated)
	}
}

func TestDownloadsMCP(t *testing.T) {
	t.Setenv("NABU_CLOUD_MCP_MODE", "public")
	t.Setenv("NABU_PUBLIC_DOWNLOADS_ENABLED", "false")
	old := sso
	defer func() { sso = old }()
	sso = newNabuSSO()
	sso.secret = token()
	sso.allowed = nil
	key := token()
	now := time.Now().UTC()
	d := &Device{ID: "pc", Owner: "alice", TokenHash: hash(key), OS: "windows", LastSeen: now, DesktopActions: []string{downloadsOp}}
	g := &Gateway{state: State{Devices: map[string]*Device{"pc": d}, Jobs: map[string]*Job{}}, path: filepath.Join(t.TempDir(), "state.json"), notify: make(chan struct{})}
	h := g.routes()
	call := func(user, scope, name, args string, bad bool) string {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"active": true, "sub": user, "scope": scope, "aud": cloudClient, "client_id": cloudClient, "token_use": "access", "exp": now.Add(time.Hour).Unix()})
		sso.client.Transport = publicMockIntrospection(b)
		req := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+name+`","arguments":`+args+`}}`))
		req.Header.Set("Authorization", "Bearer "+token())
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		var out struct {
			Result struct {
				IsError bool
				Content []struct{ Text string }
			}
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Result.Content) != 1 || out.Result.IsError != bad {
			t.Fatalf("%s %d %s", name, w.Code, w.Body.String())
		}
		return out.Result.Content[0].Text
	}
	send := func(path, body string, code int) string {
		t.Helper()
		req := httptest.NewRequest("POST", "/v1/agent/"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("X-Device-ID", "pc")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatal(path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	const scope = "openid profile commander:files"
	const args = `{"device_id":"pc"}`
	const grants = `{"alice":{"pc":["files"]},"bob":{"pc":["files"]}}`
	t.Setenv("NABU_CLOUD_ADVANCED_GRANTS", grants)
	schema := func() string { b, _ := json.Marshal(publicCloudTools()); return string(b) }
	if strings.Contains(schema(), downloadsOp) {
		t.Fatal("downloads visible by default")
	}
	call("alice", scope, downloadsOp, args, true)
	t.Setenv("NABU_PUBLIC_DOWNLOADS_ENABLED", "true")
	if data := schema(); !strings.Contains(data, downloadsOp) || !strings.Contains(data, downloadsResultOp) || !strings.Contains(data, cloudFiles.scope()) {
		t.Fatal(data)
	}
	call("bob", scope, downloadsOp, args, true)
	call("alice", "openid profile", downloadsOp, args, true)
	call("alice", scope, downloadsOp, `{"device_id":"pc","path":"C:/"}`, true)
	call("alice", scope, "desktop_action", `{"device_id":"pc","operation":"list_downloads","path":"."}`, true)
	d.OS = "linux"
	call("alice", scope, downloadsOp, args, true)
	d.OS = "windows"
	d.DesktopActions = nil
	call("alice", scope, downloadsOp, args, true)
	d.DesktopActions = []string{downloadsOp}
	d.LastSeen = now.Add(-time.Hour)
	call("alice", scope, downloadsOp, args, true)
	d.LastSeen = now
	t.Setenv("NABU_CLOUD_ADVANCED_GRANTS", "{}")
	call("alice", scope, downloadsOp, args, true)
	if len(g.state.Jobs) != 0 {
		t.Fatal("unapproved job persisted")
	}
	t.Setenv("NABU_CLOUD_ADVANCED_GRANTS", grants)
	start := call("alice", scope, downloadsOp, args, false)
	call("alice", scope, downloadsOp, args, true)
	var job Job
	if json.Unmarshal([]byte(send("poll", "", 200)), &job) != nil || job.Status != "running" || !validDownloadsJob(&job) || !strings.Contains(start, job.ID) {
		t.Fatal(start)
	}
	query := `{"request_id":"` + job.ID + `"}`
	items := make([]downloadEntry, 51)
	for i := range items {
		items[i] = downloadEntry{Name: fmt.Sprintf("private-name-%d", i), Kind: "file"}
	}
	payload, _ := json.Marshal(items)
	body, _ := json.Marshal(Result{Stdout: string(payload)})
	t.Setenv("NABU_CLOUD_ADVANCED_GRANTS", "{}")
	send("result/"+job.ID, string(body), 409)
	t.Setenv("NABU_CLOUD_ADVANCED_GRANTS", grants)
	send("result/"+job.ID, `{"stdout":"null"}`, 409)
	send("result/"+job.ID, string(body), 200)
	call("bob", scope, downloadsResultOp, query, true)
	call("alice", "openid profile", downloadsResultOp, query, true)
	call("alice", scope, "request_result", `{"id":"`+job.ID+`"}`, true)
	page := call("alice", scope, downloadsResultOp, query, false)
	if !strings.Contains(page, `"next_offset":50`) || strings.Contains(page, "private-name-50") || !strings.Contains(page, "private-name-49") {
		t.Fatal(page)
	}
	page = call("alice", scope, downloadsResultOp, `{"request_id":"`+job.ID+`","offset":50}`, false)
	if !strings.Contains(page, "private-name-50") || strings.Contains(page, "private-name-49") {
		t.Fatal(page)
	}
	disk, err := os.ReadFile(g.path)
	if err != nil || strings.Contains(string(disk), "private-name") || g.state.Jobs[job.ID].Result.Stdout != "" {
		t.Fatal("name persisted", err)
	}
	t.Setenv("NABU_CLOUD_ADVANCED_GRANTS", "{}")
	call("alice", scope, downloadsResultOp, query, true)
	t.Setenv("NABU_CLOUD_ADVANCED_GRANTS", grants)
	g.pruneAdvancedResults(time.Now().Add(6 * time.Minute))
	if got := call("alice", scope, downloadsResultOp, query, false); !strings.Contains(got, "expired") || strings.Contains(got, "private-name") {
		t.Fatal(got)
	}
	call("alice", scope, downloadsOp, args, false)
	d.DesktopActions = nil
	if err := g.cancelDeniedAdvancedQueue(d); err != nil {
		t.Fatal(err)
	}
	for _, j := range g.state.Jobs {
		if j.Status == "queued" {
			t.Fatal("revoked job still queued")
		}
	}
}
