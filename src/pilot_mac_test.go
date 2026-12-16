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

// TestMacDesktop moves the real mouse and types on the real keyboard of the
// Mac it runs on, into a dialog it opens itself: click the text field, type,
// press keys and shortcuts, click OK, then compare what the dialog returned. It only runs
// when asked for (NABU_DESKTOP_TEST=1) and needs Accessibility and Screen
// Recording granted to the app that launches the test.
func TestMacDesktop(t *testing.T) {
	if runtime.GOOS != "darwin" || os.Getenv("NABU_DESKTOP_TEST") != "1" {
		t.Skip("set NABU_DESKTOP_TEST=1 on macOS to run; it moves the mouse and types")
	}
	osa := func(args ...string) (string, error) {
		b, e := exec.Command("osascript", args...).CombinedOutput()
		return strings.TrimSpace(string(b)), e
	}
	size, e := osa("-l", "JavaScript", "-e", `ObjC.import("AppKit"); var f = $.NSScreen.screens.objectAtIndex(0).frame.size; f.width + " " + f.height`)
	var sw, sh float64
	if _, se := fmt.Sscan(size, &sw, &sh); e != nil || se != nil {
		t.Fatalf("screen size: %q %v %v", size, e, se)
	}

	dialog := exec.Command("osascript",
		"-e", `set r to display dialog "Nabu pilot test. Please do not touch the mouse or keyboard." default answer "" buttons {"Cancel", "OK"} default button "OK" giving up after 45`,
		"-e", `return (button returned of r) & "|" & (text returned of r)`)
	var out bytes.Buffer
	dialog.Stdout, dialog.Stderr = &out, &out
	if e = dialog.Start(); e != nil {
		t.Fatal(e)
	}
	exited := make(chan struct{})
	go func() { dialog.Wait(); close(exited) }()
	defer dialog.Process.Kill()

	// Put the dialog on the primary display and read where its parts are.
	locate := fmt.Sprintf(`tell application "System Events" to tell (first process whose unix id is %d)
set frontmost to true
set position of window 1 to {140, 140}
delay 0.5
set b to button "OK" of window 1
set f to text field 1 of window 1
set {okX, okY} to position of b
set {okW, okH} to size of b
set {tfX, tfY} to position of f
set {tfW, tfH} to size of f
return "" & okX & " " & okY & " " & okW & " " & okH & " " & tfX & " " & tfY & " " & tfW & " " & tfH
end tell`, dialog.Process.Pid)
	var bx, by, bw, bh, fx, fy, fw, fh float64
	var where string
	for i := 0; ; i++ {
		time.Sleep(500 * time.Millisecond)
		where, e = osa("-e", locate)
		if _, se := fmt.Sscan(where, &bx, &by, &bw, &bh, &fx, &fy, &fw, &fh); e == nil && se == nil {
			break
		}
		if i > 16 {
			t.Fatalf("could not find the test dialog (is Accessibility granted?): %s", where)
		}
	}
	at := func(x, y float64) string {
		return fmt.Sprintf(`{"action":"click","x":%d,"y":%d}`, int(math.Round(x*1000/(sw-1))), int(math.Round(y*1000/(sh-1))))
	}
	local, _ := scripted(t,
		at(fx+fw/2, fy+fh/2),
		`{"action":"type","text":"hello nabu pilot 12345xy"}`,
		`{"action":"key","keys":["backspace"]}`,
		`{"action":"key","keys":["shift","left"]}`,
		`{"action":"type","text":"!"}`,
		`{"action":"key","keys":["cmd","a"]}`,
		`{"action":"key","keys":["right"]}`,
		`{"action":"type","text":" سلام"}`,
		at(bx+bw/2, by+bh/2),
		`{"action":"done","text":"typed"}`)
	nano, _ := tierByName("nano")
	logDir := t.TempDir()
	o := pilotOptions{Task: "fill the dialog", Tier: nano, MaxSteps: 14, Out: io.Discard, LogDir: logDir, Local: pilotEndpoint{URL: local.URL}, Settle: 500 * time.Millisecond}
	var d Desktop = sysDesktop{}
	if os.Getenv("NABU_DESKTOP_TEST_NOSHOT") == "1" {
		// Screen Recording not granted yet: still exercise mouse and keyboard.
		t.Log("screenshots replaced by a blank image; screencapture is NOT tested in this run")
		d = blankShots{}
	}
	res, e := runPilot(context.Background(), d, Config{}, o)
	steps, _ := os.ReadFile(logDir + "/steps.jsonl")
	if e != nil || res != "done: typed" {
		t.Fatalf("%q %v\n%s", res, e, steps)
	}
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatalf("the OK button was not clicked; dialog still open. button at %v,%v size %v,%v; screen %vx%v\n%s", bx, by, bw, bh, sw, sh, steps)
	}
	if got := strings.TrimSpace(out.String()); got != "OK|hello nabu pilot 12345! سلام" {
		t.Fatalf("the dialog returned %q\n%s", got, steps)
	}
	if strings.Contains(string(steps), `"error"`) || !strings.Contains(string(steps), `"screen_sha256"`) {
		t.Fatalf("a step failed or no screenshot was logged: %s", steps)
	}
}
