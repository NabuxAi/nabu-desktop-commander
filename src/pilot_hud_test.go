package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type recHUD struct {
	mu   sync.Mutex
	msgs []hudMsg
}

func (r *recHUD) Notify(m hudMsg) { r.mu.Lock(); r.msgs = append(r.msgs, m); r.mu.Unlock() }
func (r *recHUD) Shown() bool     { return false }

func TestRunPilotHUD(t *testing.T) {
	local, _ := scripted(t, `{"action":"click","x":250,"y":750,"count":2}`, `nonsense`, `{"action":"type","text":"hello   there"}`, `{"action":"done","text":"ok"}`)
	nano, _ := tierByName("nano")
	h := &recHUD{}
	o := pilotOptions{Task: "do it", Tier: nano, MaxSteps: 9, Out: io.Discard, Local: pilotEndpoint{URL: local.URL}, HUD: h}
	if _, e := runPilotLoop(context.Background(), &fakeDesktop{}, Config{}, o); e != nil {
		t.Fatal(e)
	}
	var states []string
	for _, m := range h.msgs {
		states = append(states, m.State+":"+m.Kind)
	}
	want := []string{"hide:", "think:", "act:click", "hide:", "think:", "error:", "hide:", "think:", "act:type", "hide:", "think:", "done:"}
	if !reflect.DeepEqual(states, want) {
		t.Fatalf("got  %v\nwant %v", states, want)
	}
	// The overlay must be hidden before every screenshot, i.e. first in each step.
	if c := h.msgs[2]; c.Detail != "double click" || *c.X != 250 || *c.Y != 750 || c.Step != 1 || c.Max != 9 || c.Tier != "nano" {
		t.Fatalf("click message: %+v", c)
	}
	if h.msgs[8].Detail != "hello there" || h.msgs[11].Detail != "ok" {
		t.Fatalf("details: %q %q", h.msgs[8].Detail, h.msgs[11].Detail)
	}
	if clip("abcdefghij", 5) != "abcd…" || clip("سلام دنیا", 20) != "سلام دنیا" {
		t.Fatal("clip")
	}
}

// TestProcHUD talks to a stand-in helper over the real pipe protocol.
func TestProcHUD(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	dir := t.TempDir()
	logf := filepath.Join(dir, "seen.txt")
	helper := filepath.Join(dir, "hud.sh")
	script := "#!/bin/sh\nwhile IFS= read -r line; do echo \"$line\" >> '" + logf + "'; echo ok; case \"$line\" in *'\"state\":\"act\"'*) echo stop;; esac; done\n"
	if e := os.WriteFile(helper, []byte(script), 0o700); e != nil {
		t.Fatal(e)
	}
	if startHUD(filepath.Join(dir, "missing")) != nil {
		t.Fatal("a missing helper must give no overlay, not an error")
	}
	h := startHUD(helper)
	if h == nil {
		t.Fatal("helper did not start")
	}
	start := time.Now()
	h.Notify(hudMsg{State: "hide"})
	h.Notify(hudMsg{State: "think", Detail: "سلام"})
	if time.Since(start) > 600*time.Millisecond {
		t.Fatalf("acks were not received: %v", time.Since(start))
	}
	select {
	case <-h.Stopped():
		t.Fatal("stopped too early")
	default:
	}
	x := 5
	h.Notify(hudMsg{State: "act", Kind: "click", X: &x, Y: &x})
	select {
	case <-h.Stopped():
	case <-time.After(2 * time.Second):
		t.Fatal("stop was not reported")
	}
	h.Close()
	h.Notify(hudMsg{State: "done"}) // after close: must not panic or block
	b, _ := os.ReadFile(logf)
	if lines := strings.Split(strings.TrimSpace(string(b)), "\n"); len(lines) != 3 || !strings.Contains(lines[1], "سلام") || !strings.Contains(lines[2], `"x":5`) {
		t.Fatalf("helper saw: %s", b)
	}
}
