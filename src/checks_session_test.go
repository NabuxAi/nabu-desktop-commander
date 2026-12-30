package main

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

func TestCheckSessionScopeAndLifetime(t *testing.T) {
	cfg := newDesktopConfig()
	cfg.AllowExec = false
	cfg.ExecutionPolicy = ""
	cfg.AllowedExecutables = nil
	cfg.CloudAdvancedOptIns = []CloudAdvancedCapability{cloudTerminal}
	cfg.WorkspaceRoot = t.TempDir()
	// An existing profile with checks off can temporarily opt in without relinking.
	saved, _ := json.Marshal(cfg)
	r, w := io.Pipe()
	defer r.Close()
	defer w.Close()
	done := make(chan struct{})
	go func() { _, _ = io.WriteString(w, "checks\n") }()
	got, _, err := readCheckSession(cfg, r, false, func() { close(done) })
	if err != nil || !diagnosticsEnabled(got) || len(cloudAdvancedLocalOptIns(got)) != 0 || got.DeviceID != cfg.DeviceID {
		t.Fatal("incorrect temporary policy", err)
	}
	if result := execute(context.Background(), &Job{Operation: "exec", Argv: []string{"/bin/echo", "hello"}, Timeout: 10}, got); result.Error == "" {
		t.Fatal("accepted an arbitrary command")
	}
	if raw, _ := json.Marshal(cfg); string(raw) != string(saved) {
		t.Fatal("profile changed")
	}
	select {
	case <-done:
		t.Fatal("closed before disconnect")
	default:
	}
	w.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("pipe closure did not end connection")
	}
}

func TestCheckSessionInputsAndFollowingGrants(t *testing.T) {
	cfg := newDesktopConfig()
	for _, bad := range []string{"", "checks", "checks \n", "run\n", "checks; uptime\n", strings.Repeat("z", 160) + "\n"} {
		if _, _, err := readCheckSession(cfg, strings.NewReader(bad), true, nil); err == nil {
			t.Fatal("accepted invalid input")
		}
	}
	got, rest, err := readCheckSession(cfg, strings.NewReader("disabled\nnext-grant\n"), true, nil)
	if err != nil || got.AllowExec || diagnosticsEnabled(got) || !diagnosticsEnabled(cfg) {
		t.Fatal("disable failed", err)
	}
	if data, _ := io.ReadAll(rest); string(data) != "next-grant\n" {
		t.Fatal("lost next session input")
	}
	cfg.Server = "https://example.org"
	if _, _, err = readCheckSession(cfg, strings.NewReader("checks\n"), true, nil); err == nil {
		t.Fatal("unexpected gateway")
	}
	for _, args := range [][]string{{"--no-browser", "--checks-stdin"}, {"--checks-stdin"}} {
		if err = connectDesktopProfile(len(args) == 1, args); err == nil {
			t.Fatal("noninteractive check session")
		}
	}
}
