package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestWindowsDesktop moves the real mouse and types on the real keyboard of
// the machine it runs on, into a window it opens itself; anything that would
// go elsewhere is refused. It only runs when asked for: set
// NABU_DESKTOP_TEST=1 in an interactive Windows session, or 2 to press the
// Windows key as well, which opens the Start menu for a moment.
func TestWindowsDesktop(t *testing.T) {
	level := os.Getenv("NABU_DESKTOP_TEST")
	if level != "1" && level != "2" {
		t.Skip("set NABU_DESKTOP_TEST=1 on Windows to run; it moves the mouse and types")
	}
	if sysNative() == nil {
		t.Fatal("unset NABU_WIN_INPUT: this test is about the native adapter")
	}
	if e := winSessionCheck(); e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	adapter := nativeDefault().backend
	startX, startY, e := adapter.CursorPos()
	if e != nil {
		t.Fatal(e)
	}
	box := openWinTestBox(t, true)
	t.Cleanup(func() {
		adapter.ReleaseAll(ctx)
		adapter.MoveTo(ctx, startX, startY)
	})
	unguard := box.guardSend(t)
	b := boxBackend{adapter, box}
	time.Sleep(300 * time.Millisecond)

	// The whole pilot loop: screenshots, model answers, actions.
	local, _ := scripted(t,
		`{"action":"click","x":500,"y":500}`,
		`{"action":"type","text":"hello nabu 100%"}`,
		`{"action":"key","keys":["enter"]}`,
		`{"action":"type","text":"ok"}`,
		`{"action":"done","text":"typed"}`)
	nano, _ := tierByName("nano")
	o := pilotOptions{Task: "type two lines", Tier: nano, MaxSteps: 8, Out: io.Discard, LogDir: t.TempDir(), Local: pilotEndpoint{URL: local.URL}, Settle: 400 * time.Millisecond}
	res, e := runPilotLoop(ctx, &nativeDesktop{backend: b}, Config{}, o)
	if e != nil || res != "done: typed" {
		t.Fatalf("%q %v", res, e)
	}
	if got, ok := box.waitText("hello nabu 100%\r\nok"); !ok {
		t.Fatalf("the window received %q", got)
	}
	raw, _ := os.ReadFile(filepath.Join(o.LogDir, "steps.jsonl"))
	var first PilotLogStep
	json.Unmarshal([]byte(strings.SplitN(string(raw), "\n", 2)[0]), &first)
	if first.Width < 640 || first.Height < 480 || first.Error != "" {
		t.Fatalf("screenshot step: %+v", first)
	}

	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	key := func(keys ...string) { t.Helper(); must(b.KeyChord(ctx, keys)) }
	empty := func() {
		t.Helper()
		key("ctrl", "a")
		key("delete")
		if got, ok := box.waitText(""); !ok {
			t.Fatalf("ctrl+a and delete left %q", got)
		}
	}
	for _, c := range []struct{ name, text, want string }{
		{"Persian", "سلام دنیا ۱۲۳", "سلام دنیا ۱۲۳"},
		{"surrogate pair", "😀", "😀"},
		{"new line", "a\nb", "a\r\nb"},
		{"more than one batch", strings.Repeat("نابو ", 20) + "😀", strings.Repeat("نابو ", 20) + "😀"},
	} {
		empty()
		must(b.TypeText(ctx, c.text))
		if got, ok := box.waitText(c.want); !ok {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	empty()
	must(b.TypeText(ctx, "abc"))
	key("ctrl", "a")
	must(b.TypeText(ctx, "x"))
	if got, ok := box.waitText("x"); !ok {
		t.Errorf("typing over a ctrl+a selection: %q", got)
	}
	empty()
	key("shift", "/")
	key("a")
	key("shift", "left")
	key("delete")
	if got, ok := box.waitText("?"); !ok {
		t.Errorf("shift+left and delete: %q", got)
	}

	// Pointer accuracy: corners and centre of every display. No clicks.
	displays, e := adapter.Displays()
	must(e)
	for _, d := range displays {
		r := d.Rect
		for _, p := range [][2]int{{r.X, r.Y}, {r.X + r.W - 1, r.Y + r.H - 1}, {r.X + r.W/2, r.Y + r.H/2}, {r.X + r.W/3, r.Y + r.H/7}} {
			must(adapter.MoveTo(ctx, p[0], p[1]))
			if x, y, e := adapter.CursorPos(); e != nil || x != p[0] || y != p[1] {
				t.Errorf("pointer at %d,%d instead of %v (%v)", x, y, p, e)
			}
		}
	}

	timed := func(name string, limit time.Duration, f func() error) {
		t.Helper()
		start := time.Now()
		e := f()
		took := time.Since(start)
		t.Logf("%s: %v", name, took)
		if e != nil {
			t.Fatalf("%s: %v", name, e)
		}
		if took > limit {
			t.Errorf("%s took %v, more than %v", name, took, limit)
		}
	}
	screen, centreX, centreY := displays[0].Rect, box.area.X+box.area.W/2, box.area.Y+box.area.H/2
	timed("capture", time.Second, func() error { _, e := adapter.Capture(ctx, screen); return e })
	timed("capture, scale and JPEG", time.Second, func() error {
		f, e := adapter.Capture(ctx, screen)
		if e != nil {
			return e
		}
		_, _, e = encodeFrame(scaleRGBA(f.Image, 1280), "jpeg", 75)
		return e
	})
	timed("click", 300*time.Millisecond, func() error { return b.Click(ctx, centreX, centreY, "left", 1) })
	timed("shortcut", 300*time.Millisecond, func() error { return b.KeyChord(ctx, []string{"ctrl", "a"}) })
	timed("15 characters", 300*time.Millisecond, func() error { return b.TypeText(ctx, "fifteen letters") })
	timed("drag", time.Second, func() error { return b.Drag(ctx, centreX-100, centreY, centreX+100, centreY+20, "left") })
	timed("scroll", 300*time.Millisecond, func() error { return b.Scroll(ctx, centreX, centreY, 0, 2) })

	if level == "2" {
		empty()
		key("cmd")
		time.Sleep(time.Second)
		if winForegroundIs(box.window) {
			t.Error("the Windows key did not open the Start menu")
		} else {
			unguard()                                                  // the Start menu is in front now
			if e := adapter.KeyChord(ctx, []string{"cmd"}); e != nil { // closes it again
				t.Error(e)
			}
		}
	}
}
