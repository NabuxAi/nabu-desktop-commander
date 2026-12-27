package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMediaGate(t *testing.T) {
	for _, s := range []string{"volume 0", "mute", "unmute", "brightness 20", "brightness 100", "volume 80", "dim", "bright", "play باران", "pause", "stop_music"} {
		if validateDesktopTarget("media", s) != nil || !isDesktopOperation("media") {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"volume 81", "brightness 19", "mute; ls", "play ../a", "play https://test.example", "play  ", "play " + strings.Repeat("a", 81), "mic", "write", "exec", "dim\n"} {
		if validateDesktopTarget("media", s) == nil {
			t.Fatal(s)
		}
	}
}
func TestMediaOptIn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	base := Config{Server: nabuOrigin, DeviceID: "pc", AllowExec: true}
	if _, e := panelConfig(base, []byte(`{"device":"pc","media":"bad"}`)); e == nil {
		t.Fatal("malformed")
	}
	cfg, e := panelConfig(base, []byte(`{"device":"pc","media":"0123456789abcdef0123456789abcdef"}`))
	if e != nil || cfg.AllowExec || cfg.AllowRemoteInput || cfg.AllowRemoteAudio || cfg.AllowDesktopNavigation {
		t.Fatal(e)
	}
	dir := filepath.Join(home, ".nabu-media")
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	marker := filepath.Join(dir, "active")
	if e := os.WriteFile(marker, []byte(cfg.panelMedia), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := mediaSession(base); e == nil {
		t.Fatal("no grant")
	}
	run := func(path string, date time.Time) Result {
		return execute(context.Background(), &Job{Operation: "media", Path: path, Created: date}, cfg)
	}
	if run("dim", time.Now().Add(-30*time.Second)).ExitCode == 0 || run("exec", time.Now()).ExitCode == 0 {
		t.Fatal("expired or invalid")
	}
	done := make(chan Result, 1)
	go func() { done <- run("dim", time.Now()) }()
	until := time.Now().Add(time.Second)
	for time.Now().Before(until) {
		matches, _ := filepath.Glob(filepath.Join(dir, "*.media"))
		if len(matches) == 1 {
			data, e := os.ReadFile(matches[0])
			if e != nil || string(data) != "dim" {
				t.Fatal(e)
			}
			if e = os.Rename(matches[0], strings.TrimSuffix(matches[0], ".media")+".ok"); e != nil {
				t.Fatal(e)
			}
			break
		}
		time.Sleep(time.Millisecond * 10)
	}
	if result := <-done; result.ExitCode != 0 || result.Stdout == "" {
		t.Fatal(result)
	}
	os.Remove(marker)
	if run("dim", time.Now()).ExitCode == 0 {
		t.Fatal("after revoke")
	}
}
