package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestNavigationSessionScopeAndLifetime(t *testing.T) {
	t.Setenv("DISPLAY", ":1")
	cfg := newDesktopConfig()
	dir := filepath.Join(t.TempDir(), "پوشه کار")
	child := "assets"
	if err := os.MkdirAll(filepath.Join(dir, child), 0700); err != nil {
		t.Fatal(err)
	}
	before, _ := json.Marshal(cfg)
	r, w := io.Pipe()
	defer r.Close()
	defer w.Close()
	done := make(chan struct{})
	go func() {
		_ = json.NewEncoder(w).Encode(dir)
	}()
	s, err := readNavigationSession(cfg, r, func() { close(done) })
	if err != nil {
		t.Fatal(err)
	}
	cfg.navigation = s
	after, _ := json.Marshal(cfg)
	actions, apps := desktopCapabilities(cfg)
	if !bytes.Equal(before, after) || !slices.Contains(actions, "open_folder") || len(apps) != 0 || cfg.FileRoot != "" || cfg.WorkspaceRoot != "" || cfg.AllowFileWrite {
		t.Fatal("navigation must not persist the selection or expand permissions")
	}
	ctx := context.Background()
	for _, op := range []string{"list", "read", "edit", "download"} {
		if res := execute(ctx, &Job{Operation: op, Path: "."}, cfg); res.ExitCode == 0 {
			t.Fatal("file access expanded", op)
		}
	}
	job := Job{Owner: "alice", DeviceID: cfg.DeviceID, Status: "running", Created: time.Now(), Operation: "open_folder", Path: "."}
	for _, target := range []string{".", child} {
		job.Path = target
		cmd, err := desktopCommand(ctx, &job, cfg)
		if err != nil || cmd.Args[len(cmd.Args)-1] != filepath.Join(s.root, target) {
			t.Fatalf("invalid command for %q: %v %v", target, cmd, err)
		}
		if runtime.GOOS == "darwin" && !slices.Contains(cmd.Args, "/System/Library/CoreServices/Finder.app") {
			t.Fatal("unexpected macOS handler")
		}
	}
	outside := t.TempDir()
	if runtime.GOOS != "windows" {
		if err = os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
			t.Fatal(err)
		}
	}
	if err = os.WriteFile(filepath.Join(dir, "note"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{dir, outside, "..", "link", "note", "missing", "assets/..", "assets/../../folder"} {
		job.Path = target
		if _, err := desktopCommand(ctx, &job, cfg); err == nil || strings.Contains(err.Error(), dir) {
			t.Fatalf("unsafe or disclosing folder response for %q: %v", target, err)
		}
	}
	job.Path = "."
	for _, modify := range []func(*Job){
		func(j *Job) { j.Owner = "" },
		func(j *Job) { j.Status = "queued" },
		func(j *Job) { j.DeviceID = "other" },
		func(j *Job) { j.Created = s.since.Add(-time.Second) },
		func(j *Job) { j.Created = time.Now().Add(time.Minute) },
	} {
		bad := job
		modify(&bad)
		if _, err := desktopCommand(ctx, &bad, cfg); err == nil {
			t.Fatal("stale or unrelated job accepted")
		}
	}
	if err = os.Rename(dir, dir+"-old"); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = desktopCommand(ctx, &job, cfg); err == nil {
		t.Fatal("directory replaced")
	}
	_ = w.Close()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("orphan folder lease")
	}
}

func TestNavigationSessionRejectsInvalidInput(t *testing.T) {
	cfg := newDesktopConfig()
	dir := t.TempDir()
	payload, _ := json.Marshal(dir)
	bundle := filepath.Join(dir, "Unsafe.APP")
	if err := os.Mkdir(bundle, 0700); err != nil {
		t.Fatal(err)
	}
	app, _ := json.Marshal(bundle)
	for _, raw := range []string{string(app) + "\n", string(payload), string(payload) + "{}\n", "\"/\"\n", "\".\"\n", strings.Repeat("x", 9000) + "\n"} {
		if _, err := readNavigationSession(cfg, strings.NewReader(raw), func() {}); err == nil {
			t.Fatal("invalid grant accepted")
		}
	}
	cfg.AllowDesktopNavigation = false
	if _, err := readNavigationSession(cfg, strings.NewReader(string(payload)+"\n"), func() {}); err == nil {
		t.Fatal("navigation explicitly disabled")
	}
	if err := connectDesktopProfile(true, []string{"--folder-stdin"}); err == nil {
		t.Fatal("verification cannot receive folder grants")
	}
	if !macApplicationFolder("Unsafe.app") || !macApplicationFolder("Unsafe.WORKFLOW") || macApplicationFolder("documents") {
		t.Fatal("Finder safety check")
	}
}

func TestLiveAgentHeadersDoNotChangeLegacyResponse(t *testing.T) {
	key := token()
	d := &Device{ID: "mac", Owner: "alice", TokenHash: hash(key), LastSeen: time.Now(), AgentVersion: "v0.8.1", DesktopActions: []string{"open_folder"}}
	g := &Gateway{state: State{Devices: map[string]*Device{d.ID: d}}}
	check := func(secret, v, folder string) {
		t.Helper()
		r := httptest.NewRequest("POST", "/v1/agent/link-status", nil)
		r.Header.Set("X-Device-ID", d.ID)
		r.Header.Set("Authorization", "Bearer "+secret)
		w := httptest.NewRecorder()
		g.linkStatus(w, r)
		var reply map[string]bool
		if w.Code != 200 || w.Header().Get("X-Nabu-Agent-Version") != v || w.Header().Get("X-Nabu-Open-Folder") != folder ||
			w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &reply) != nil || len(reply) != 3 {
			t.Fatal("incorrect or disclosing link status", w.Header(), w.Body.String())
		}
	}
	check(key, "v0.8.1", "on")
	check(token(), "", "")
	d.DesktopActions = nil
	d.AgentVersion = "unrecognized"
	check(key, "", "off")
	d.AgentVersion = "v0.8.1"
	d.LastSeen = time.Now().Add(-time.Minute)
	check(key, "", "")
	d.LastSeen, d.Owner = time.Now(), ""
	check(key, "", "")
}

func TestNavigationSessionDesktopHandoff(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("mock xdg-open only")
	}
	dir := t.TempDir()
	dest := filepath.Join(dir, "پوشه تست")
	if err := os.Mkdir(dest, 0700); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "selection")
	t.Setenv("DISPLAY", ":1")
	t.Setenv("PATH", dir)
	t.Setenv("TEST_SELECTION", log)
	// A local fixture records the handoff, never touching a real desktop.
	stub := `#!/bin/sh
[ "$#" -eq 1 ] || exit 1
printf '%s' "$1" > "$TEST_SELECTION"
printf '%s' "$1" >&2
`
	if err := os.WriteFile(filepath.Join(dir, "xdg-open"), []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := newDesktopConfig()
	cfg.navigation = &navigationSession{root: dir, dir: info, since: time.Now()}
	j := &Job{DeviceID: cfg.DeviceID, Owner: "alice", Created: time.Now(), Status: "running", Operation: "open_folder", Path: filepath.Base(dest)}
	result := execute(context.Background(), j, cfg)
	data, err := os.ReadFile(log)
	if err != nil || string(data) != dest || result.ExitCode != 0 || result.Stderr != "" || strings.Contains(result.Stdout, dir) {
		t.Fatal("incorrect or disclosing desktop handoff", err, result)
	}
}
