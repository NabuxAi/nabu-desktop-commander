package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

type blankShots struct{ sysDesktop }

func (blankShots) Screenshot(context.Context) ([]byte, error) { return testPNG(64, 48), nil }

func osa(args ...string) (string, error) {
	b, e := exec.Command("osascript", args...).CombinedOutput()
	return strings.TrimSpace(string(b)), e
}

// macWindow is a dialog the test opens itself, so the pilot never touches the
// user's own windows.
type macWindow struct {
	t      *testing.T
	cmd    *exec.Cmd
	out    bytes.Buffer
	exited chan struct{}
}

func openMacWindow(t *testing.T, script ...string) *macWindow {
	w := &macWindow{t: t, exited: make(chan struct{})}
	var args []string
	for _, line := range script {
		args = append(args, "-e", line)
	}
	w.cmd = exec.Command("osascript", args...)
	w.cmd.Stdout, w.cmd.Stderr = &w.out, &w.out
	if e := w.cmd.Start(); e != nil {
		t.Fatal(e)
	}
	go func() { w.cmd.Wait(); close(w.exited) }()
	t.Cleanup(func() { w.cmd.Process.Kill() })
	// Bring it to the primary display, where the pilot works.
	w.ax(`set frontmost to true
set position of window 1 to {140, 140}
delay 0.4
return "ok"`)
	return w
}

// ax runs AppleScript against the dialog's process, retrying while the dialog
// is still coming up.
func (w *macWindow) ax(body string) string {
	script := fmt.Sprintf("tell application \"System Events\" to tell (first process whose unix id is %d)\n%s\nend tell", w.cmd.Process.Pid, body)
	var out string
	var e error
	for i := 0; i < 16; i++ {
		if out, e = osa("-e", script); e == nil {
			return out
		}
		time.Sleep(500 * time.Millisecond)
	}
	w.t.Fatalf("accessibility query failed (is Accessibility granted?): %s", out)
	return ""
}

// rect returns position and size of an element such as `button "OK" of window 1`.
func (w *macWindow) rect(element string) (x, y, width, height float64) {
	out := w.ax(fmt.Sprintf(`set e to %s
set {eX, eY} to position of e
set {eW, eH} to size of e
return "" & eX & " " & eY & " " & eW & " " & eH`, element))
	if _, e := fmt.Sscan(out, &x, &y, &width, &height); e != nil {
		w.t.Fatalf("geometry of %s: %q", element, out)
	}
	return
}

func (w *macWindow) result() string {
	select {
	case <-w.exited:
	case <-time.After(5 * time.Second):
		w.t.Fatalf("the dialog is still open: its button was not clicked")
	}
	return strings.TrimSpace(w.out.String())
}

// TestMacDesktop moves the real mouse and types on the real keyboard of the
// Mac it runs on, only into dialogs it opens itself. It runs when asked for
// (NABU_DESKTOP_TEST=1) and needs Accessibility and Screen Recording granted
// to the app that launches the test. With NABU_PILOT_HUD set to the overlay
// helper, the overlay is shown during the run.
func TestMacDesktop(t *testing.T) {
	if runtime.GOOS != "darwin" || os.Getenv("NABU_DESKTOP_TEST") != "1" {
		t.Skip("set NABU_DESKTOP_TEST=1 on macOS to run; it moves the mouse and types")
	}
	size, e := osa("-l", "JavaScript", "-e", `ObjC.import("AppKit"); var f = $.NSScreen.screens.objectAtIndex(0).frame.size; f.width + " " + f.height`)
	var sw, sh float64
	if _, se := fmt.Sscan(size, &sw, &sh); e != nil || se != nil {
		t.Fatalf("screen size: %q %v %v", size, e, se)
	}
	at := func(x, y float64) (int, int) {
		return int(math.Round(x * 1000 / (sw - 1))), int(math.Round(y * 1000 / (sh - 1)))
	}
	click := func(x, y float64, extra string) string {
		nx, ny := at(x, y)
		return fmt.Sprintf(`{"action":"click","x":%d,"y":%d%s}`, nx, ny, extra)
	}
	var d Desktop = sysDesktop{}
	if os.Getenv("NABU_DESKTOP_TEST_NOSHOT") == "1" {
		t.Log("screenshots replaced by a blank image; screencapture is NOT tested in this run")
		d = blankShots{}
	}
	var hud pilotHUD
	if p := os.Getenv("NABU_PILOT_HUD"); p != "" {
		h := startHUD(p)
		if h == nil {
			t.Fatalf("overlay helper did not start: %s", p)
		}
		defer h.Close()
		hud = h
	}
	nano, _ := tierByName("nano")
	run := func(t *testing.T, task string, answers ...string) string {
		local, _ := scripted(t, append(answers, `{"action":"done","text":"finished"}`)...)
		logDir := t.TempDir()
		o := pilotOptions{Task: task, Tier: nano, MaxSteps: len(answers) + 2, Out: io.Discard, LogDir: logDir, Local: pilotEndpoint{URL: local.URL}, Settle: 450 * time.Millisecond, HUD: hud}
		res, e := runPilotLoop(context.Background(), d, Config{}, o)
		steps, _ := os.ReadFile(logDir + "/steps.jsonl")
		if e != nil || res != "done: finished" || strings.Contains(string(steps), `"error"`) || !strings.Contains(string(steps), `"screen_sha256"`) {
			t.Fatalf("%q %v\n%s", res, e, steps)
		}
		return string(steps)
	}
	textDialog := func(t *testing.T, answer string) (w *macWindow, fx, fy, fw, fh, okX, okY float64) {
		w = openMacWindow(t,
			fmt.Sprintf(`set r to display dialog "Nabu pilot test. Please do not touch the mouse or keyboard." default answer %q buttons {"Cancel", "OK"} default button "OK" giving up after 45`, answer),
			`return (button returned of r) & "|" & (text returned of r)`)
		fx, fy, fw, fh = w.rect(`text field 1 of window 1`)
		bx, by, bw, bh := w.rect(`button "OK" of window 1`)
		return w, fx, fy, fw, fh, bx + bw/2, by + bh/2
	}

	t.Run("click type keys", func(t *testing.T) {
		w, fx, fy, fw, fh, okX, okY := textDialog(t, "")
		run(t, "fill the dialog",
			click(fx+fw/2, fy+fh/2, ""),
			`{"action":"type","text":"hello nabu pilot 12345xy"}`,
			`{"action":"key","keys":["backspace"]}`,
			`{"action":"key","keys":["shift","left"]}`,
			`{"action":"type","text":"!"}`,
			`{"action":"key","keys":["cmd","a"]}`,
			`{"action":"key","keys":["right"]}`,
			`{"action":"type","text":" سلام"}`,
			click(okX, okY, ""))
		if got := w.result(); got != "OK|hello nabu pilot 12345! سلام" {
			t.Fatalf("the dialog returned %q", got)
		}
	})

	t.Run("double click", func(t *testing.T) {
		w, fx, fy, _, fh, okX, okY := textDialog(t, "alpha beta")
		run(t, "replace the first word",
			click(fx+18, fy+fh/2, `,"count":2`),
			`{"action":"type","text":"one"}`,
			click(okX, okY, ""))
		if got := w.result(); got != "OK|one beta" {
			t.Fatalf("the dialog returned %q", got)
		}
	})

	t.Run("drag", func(t *testing.T) {
		w, fx, fy, fw, fh, okX, okY := textDialog(t, "alpha beta")
		x1, y1 := at(fx+fw-4, fy+fh/2)
		x2, y2 := at(fx+3, fy+fh/2)
		run(t, "replace all the text",
			click(fx+fw-4, fy+fh/2, ""), // drop the initial selection, caret at the end
			fmt.Sprintf(`{"action":"drag","x":%d,"y":%d,"x2":%d,"y2":%d}`, x1, y1, x2, y2),
			`{"action":"type","text":"Z"}`,
			click(okX, okY, ""))
		if got := w.result(); got != "OK|Z" {
			t.Fatalf("the dialog returned %q", got)
		}
	})

	t.Run("scroll", func(t *testing.T) {
		var items []string
		for i := 1; i <= 80; i++ {
			items = append(items, fmt.Sprintf(`"row %d"`, i))
		}
		w := openMacWindow(t, fmt.Sprintf(`choose from list {%s} with prompt "Nabu pilot test. Please do not touch the mouse or keyboard."`, strings.Join(items, ", ")))
		sx, sy, sWidth, sHeight := w.rect(`scroll area 1 of window 1`)
		bar := func() float64 {
			var v float64
			out := w.ax(`return "" & (value of scroll bar 1 of scroll area 1 of window 1)`)
			if _, e := fmt.Sscan(strings.ReplaceAll(out, ",", "."), &v); e != nil {
				t.Fatalf("scroll bar value: %q", out)
			}
			return v
		}
		nx, ny := at(sx+sWidth/2, sy+sHeight/2)
		before := bar()
		run(t, "scroll down", fmt.Sprintf(`{"action":"scroll","x":%d,"y":%d,"dy":4}`, nx, ny))
		down := bar()
		run(t, "scroll up", fmt.Sprintf(`{"action":"scroll","x":%d,"y":%d,"dy":-2}`, nx, ny))
		up := bar()
		if !(down > before && up < down) {
			t.Fatalf("scroll bar went %v -> %v (down 4) -> %v (up 2)", before, down, up)
		}
	})

	t.Run("open app", func(t *testing.T) {
		running := func() bool { return exec.Command("pgrep", "-x", "Calculator").Run() == nil }
		if running() {
			t.Skip("Calculator is already open; not touching it")
		}
		defer osa("-e", `quit app "Calculator"`)
		run(t, "open the calculator", `{"action":"open_app","name":"Calculator"}`)
		for i := 0; !running(); i++ {
			if i > 20 {
				t.Fatal("Calculator did not start")
			}
			time.Sleep(250 * time.Millisecond)
		}
	})
}

// TestMacRealModel lets a real model act on this Mac, fenced into a dialog the
// test opens itself: it may click only inside that dialog, type only when the
// dialog has the keyboard, and never use shortcuts or open anything. Needs
// NABU_DESKTOP_TEST=1 and NABU_MODEL_URL (an OpenAI-compatible vision server).
func TestMacRealModel(t *testing.T) {
	url := os.Getenv("NABU_MODEL_URL")
	if runtime.GOOS != "darwin" || os.Getenv("NABU_DESKTOP_TEST") != "1" || url == "" {
		t.Skip("set NABU_DESKTOP_TEST=1 and NABU_MODEL_URL on macOS to run; the model moves the mouse and types")
	}
	size, e := osa("-l", "JavaScript", "-e", `ObjC.import("AppKit"); var f = $.NSScreen.screens.objectAtIndex(0).frame.size; f.width + " " + f.height`)
	var sw, sh float64
	if _, se := fmt.Sscan(size, &sw, &sh); e != nil || se != nil {
		t.Fatalf("screen size: %q %v %v", size, e, se)
	}
	var hud pilotHUD
	if p := os.Getenv("NABU_PILOT_HUD"); p != "" {
		if h := startHUD(p); h != nil {
			defer h.Close()
			hud = h
		}
	}
	old := pilotModelTimeout
	pilotModelTimeout = 5 * time.Minute
	defer func() { pilotModelTimeout = old }()
	nano, _ := tierByName("nano")

	for _, c := range []struct{ name, task, want string }{
		{"click a button", "Click the Cancel button in the small dialog window.", "User canceled"},
		{"type and confirm", "Click the text field in the small dialog window, type hello nabu, then click the OK button.", "OK|hello nabu"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := openMacWindow(t,
				`set r to display dialog "Nabu pilot test. Please do not touch the mouse or keyboard." default answer "" buttons {"Cancel", "OK"} default button "OK" giving up after 240`,
				`return (button returned of r) & "|" & (text returned of r)`)
			wx, wy, ww, wh := w.rect(`window 1`)
			alive := func() bool {
				select {
				case <-w.exited:
					return false
				default:
					return true
				}
			}
			fence := &fencedDesktop{Desktop: sysDesktop{}, alive: alive,
				x0: int(math.Floor(wx * 1000 / (sw - 1))), y0: int(math.Floor(wy * 1000 / (sh - 1))),
				x1: int(math.Ceil((wx + ww) * 1000 / (sw - 1))), y1: int(math.Ceil((wy + wh) * 1000 / (sh - 1))),
				keyboardOK: func() bool {
					out, e := osa("-e", fmt.Sprintf(`tell application "System Events" to tell (first process whose unix id is %d) to get value of attribute "AXFocused" of text field 1 of window 1`, w.cmd.Process.Pid))
					return e == nil && out == "true"
				}}
			logDir := t.TempDir()
			var trace strings.Builder
			o := pilotOptions{Task: c.task, Tier: nano, MaxSteps: 6, Out: &trace, LogDir: logDir, Settle: 600 * time.Millisecond, HUD: hud,
				Local: pilotEndpoint{URL: url, Model: os.Getenv("NABU_MODEL_NAME"), Dialect: os.Getenv("NABU_MODEL_DIALECT")}}
			start := time.Now()
			res, e := runPilotLoop(context.Background(), fence, Config{}, o)
			time.Sleep(700 * time.Millisecond)
			w.cmd.Process.Kill()
			<-w.exited
			got := strings.TrimSpace(w.out.String())
			t.Logf("result %q err %v in %s; dialog returned %q; fence %d,%d-%d,%d refused %v\n%s", res, e, time.Since(start).Round(time.Second), got, fence.x0, fence.y0, fence.x1, fence.y1, fence.refused, trace.String())
			if !strings.Contains(got, c.want) {
				t.Errorf("the dialog returned %q, want %q", got, c.want)
			}
			if !strings.HasPrefix(res, "done:") {
				t.Errorf("the model did not report the task as finished")
			}
		})
	}
}
