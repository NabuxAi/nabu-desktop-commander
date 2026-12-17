package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// winTestWindow shows a topmost window over the middle half of the primary
// display with one text box, and mirrors the box's text into NABU_TEST_OUT.
// It closes itself after 40 seconds.
const winTestWindow = `Add-Type -AssemblyName System.Windows.Forms, System.Drawing
$out = $env:NABU_TEST_OUT
$b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
$f = New-Object System.Windows.Forms.Form
$f.Text = 'Nabu pilot test'
$f.TopMost = $true
$f.StartPosition = 'Manual'
$f.Location = New-Object System.Drawing.Point(($b.X + [int]($b.Width / 4)), ($b.Y + [int]($b.Height / 4)))
$f.Size = New-Object System.Drawing.Size([int]($b.Width / 2), [int]($b.Height / 2))
$tb = New-Object System.Windows.Forms.TextBox
$tb.Multiline = $true
$tb.Dock = 'Fill'
$tb.Add_TextChanged({ [System.IO.File]::WriteAllText($out, $tb.Text) })
$f.Controls.Add($tb)
$f.Add_Shown({ [System.IO.File]::WriteAllText($out, '') })
$t = New-Object System.Windows.Forms.Timer
$t.Interval = 40000
$t.Add_Tick({ $f.Close() })
$t.Start()
[System.Windows.Forms.Application]::Run($f)`

// TestWindowsDesktop moves the real mouse and types on the real keyboard of
// the machine it runs on, into a window it opens itself. It only runs when
// asked for: set NABU_DESKTOP_TEST=1 in an interactive Windows session.
func TestWindowsDesktop(t *testing.T) {
	if runtime.GOOS != "windows" || os.Getenv("NABU_DESKTOP_TEST") != "1" {
		t.Skip("set NABU_DESKTOP_TEST=1 on Windows to run; it moves the mouse and types")
	}
	out := filepath.Join(t.TempDir(), "typed.txt")
	win := exec.Command("powershell", "-NoProfile", "-STA", "-EncodedCommand", psEncoded(winTestWindow))
	win.Env = append(os.Environ(), "NABU_TEST_OUT="+out)
	if e := win.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { win.Process.Kill(); win.Wait() }()
	for i := 0; ; i++ {
		if _, e := os.Stat(out); e == nil {
			break
		}
		if i > 100 {
			t.Fatal("the test window did not appear; is this an interactive desktop session?")
		}
		time.Sleep(200 * time.Millisecond)
	}
	time.Sleep(500 * time.Millisecond)

	local, _ := scripted(t,
		`{"action":"click","x":500,"y":500}`,
		`{"action":"type","text":"hello nabu 100%"}`,
		`{"action":"key","keys":["enter"]}`,
		`{"action":"type","text":"ok"}`,
		`{"action":"done","text":"typed"}`)
	nano, _ := tierByName("nano")
	o := pilotOptions{Task: "type two lines", Tier: nano, MaxSteps: 8, Out: io.Discard, LogDir: t.TempDir(), Local: pilotEndpoint{URL: local.URL}, Settle: 400 * time.Millisecond}
	res, e := runPilotLoop(context.Background(), sysDesktop{}, Config{}, o)
	if e != nil || res != "done: typed" {
		t.Fatalf("%q %v", res, e)
	}
	time.Sleep(400 * time.Millisecond)
	if b, _ := os.ReadFile(out); string(b) != "hello nabu 100%\r\nok" {
		t.Fatalf("the window received %q", b)
	}
	b, _ := os.ReadFile(filepath.Join(o.LogDir, "steps.jsonl"))
	var first PilotLogStep
	json.Unmarshal([]byte(strings.SplitN(string(b), "\n", 2)[0]), &first)
	if first.Width < 640 || first.Height < 480 || first.Error != "" {
		t.Fatalf("screenshot step: %+v", first)
	}
}
