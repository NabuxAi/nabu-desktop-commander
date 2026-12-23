package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

// Desktop is the model's eyes and hands on the primary display. Do never gets
// shell, wait, ask or done: the run loop handles those itself.
type Desktop interface {
	Screenshot(ctx context.Context) ([]byte, error)
	Do(ctx context.Context, a Action) error
}

// sysDesktop drives the real desktop with tools the OS already ships (or, on
// Linux, xdotool and ImageMagick). Linux/X11 is runtime-tested. The macOS and
// Windows paths compile and their command construction is unit-tested, but
// they have not been run on those systems. Where sysNative has an adapter, that
// one is used instead.
type sysDesktop struct{}

func runTool(ctx context.Context, stdin []byte, name string, args ...string) ([]byte, error) {
	return runToolEnv(ctx, nil, stdin, name, args...)
}

// runToolEnv is runTool with an environment; nil keeps the agent's own.
func runToolEnv(ctx context.Context, env []string, stdin []byte, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = env
	cmd.Stdin = bytes.NewReader(stdin)
	var out, errout bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errout
	if e := cmd.Run(); e != nil {
		msg := strings.TrimSpace(errout.String())
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return nil, fmt.Errorf("%s: %v %s", name, e, msg)
	}
	return out.Bytes(), nil
}

func (sysDesktop) Screenshot(ctx context.Context) ([]byte, error) {
	if n := sysNative(); n != nil {
		return n.Screenshot(ctx)
	}
	switch runtime.GOOS {
	case "linux":
		if os.Getenv("DISPLAY") == "" {
			return nil, errors.New("no X11 display; Wayland-only sessions are not supported yet")
		}
		return runTool(ctx, nil, "import", "-silent", "-window", "root", "png:-")
	case "darwin":
		dir, e := os.MkdirTemp("", "nabu-shot")
		if e != nil {
			return nil, e
		}
		defer os.RemoveAll(dir)
		p := filepath.Join(dir, "s.png")
		if _, e = runTool(ctx, nil, "screencapture", "-x", "-m", "-t", "png", p); e != nil {
			return nil, e
		}
		return os.ReadFile(p)
	case "windows":
		b, e := winRun(ctx, Action{Kind: "screenshot"})
		if e != nil {
			return nil, e
		}
		return base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
	}
	return nil, errors.New("desktop control is not supported on " + runtime.GOOS)
}

func (sysDesktop) Do(ctx context.Context, a Action) error {
	if e := inputGate(); e != nil {
		return e
	}
	if n := sysNative(); n != nil {
		return n.Do(ctx, a)
	}
	return runInput(func() error { return legacyDo(ctx, a) })
}

// legacyDo runs an action through the helper programs of each OS.
func legacyDo(ctx context.Context, a Action) error {
	switch runtime.GOOS {
	case "linux":
		return linuxDo(ctx, a)
	case "darwin":
		return macDo(ctx, a)
	case "windows":
		return winDo(ctx, a)
	}
	return errors.New("desktop control is not supported on " + runtime.GOOS)
}

// ---- Linux (X11, xdotool) ----

// xdoArgs builds one xdotool command line for a pointer or keyboard action on
// a display of w by h pixels.
func xdoArgs(a Action, w, h int) ([]string, error) {
	at := func(x, y *int) []string {
		return []string{"mousemove", strconv.Itoa(toPixel(*x, w)), strconv.Itoa(toPixel(*y, h)), "sleep", "0.05"}
	}
	switch a.Kind {
	case "move":
		return at(a.X, a.Y), nil
	case "click":
		b := map[string]string{"left": "1", "middle": "2", "right": "3"}[a.Button]
		return append(at(a.X, a.Y), "click", "--repeat", strconv.Itoa(a.Count), "--delay", "80", b), nil
	case "drag":
		args := append(at(a.X, a.Y), "mousedown", "1", "sleep", "0.1")
		return append(append(args, at(a.X2, a.Y2)...), "sleep", "0.1", "mouseup", "1"), nil
	case "scroll":
		b, n := "5", a.DY // button 5 scrolls down
		if n < 0 {
			b, n = "4", -n
		}
		return append(at(a.X, a.Y), "click", "--repeat", strconv.Itoa(n), "--delay", "30", b), nil
	case "type":
		return []string{"type", "--clearmodifiers", "--delay", "12", "--", a.Text}, nil
	case "key":
		mods, key, e := normalizeKeys(a.Keys)
		if e != nil {
			return nil, e
		}
		combo, e := xdoKey(mods, key)
		if e != nil {
			return nil, e
		}
		return []string{"key", "--clearmodifiers", combo}, nil
	}
	return nil, fmt.Errorf("%s is not a pointer or keyboard action", a.Kind)
}

func linuxDo(ctx context.Context, a Action) error {
	switch a.Kind {
	case "open_url":
		_, e := runTool(ctx, nil, "xdg-open", a.URL)
		return e
	case "open_app":
		for _, n := range []string{a.Name, strings.ToLower(a.Name), strings.ReplaceAll(strings.ToLower(a.Name), " ", "-")} {
			if p, e := exec.LookPath(n); e == nil {
				cmd := exec.Command(p)
				if e = cmd.Start(); e != nil {
					return e
				}
				go cmd.Wait()
				return nil
			}
		}
		_, e := runTool(ctx, nil, "gtk-launch", strings.ToLower(a.Name))
		return e
	}
	out, e := runTool(ctx, nil, "xdotool", "getdisplaygeometry")
	if e != nil {
		return e
	}
	var w, h int
	if _, e = fmt.Sscan(string(out), &w, &h); e != nil {
		return fmt.Errorf("display size: %v", e)
	}
	args, e := xdoArgs(a, w, h)
	if e != nil {
		return e
	}
	_, e = runToolEnv(ctx, utf8Env(), nil, "xdotool", args...)
	return e
}

// utf8Env is the environment with a UTF-8 character type. xdotool decodes the
// text to type with the process locale and rejects anything beyond ASCII
// ("Invalid multi-byte sequence") when that locale is C or POSIX, as it is
// under many service managers.
func utf8Env() []string {
	for _, k := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if v := os.Getenv(k); v != "" {
			if u := strings.ToLower(v); strings.Contains(u, "utf-8") || strings.Contains(u, "utf8") {
				return nil
			}
			break
		}
	}
	return append(os.Environ(), "LC_ALL=C.UTF-8")
}

// ---- macOS (osascript). Needs Accessibility and Screen Recording granted to
// the process that runs the agent. ----

// macMouseJXA posts mouse events through CoreGraphics. The action arrives as
// one JSON argument; nothing from the model is spliced into the script.
const macMouseJXA = `ObjC.import('CoreGraphics'); ObjC.import('AppKit');
function run(argv) {
  // screens[0] is the primary display, the one screencapture -m captures and
  // whose top-left corner is the origin of CoreGraphics event coordinates.
  var a = JSON.parse(argv[0]), f = $.NSScreen.screens.objectAtIndex(0).frame.size;
  function pt(x, y) { return {x: x * (f.width - 1) / 1000, y: y * (f.height - 1) / 1000}; }
  function post(type, p, button, clicks) {
    var e = $.CGEventCreateMouseEvent($(), type, p, button);
    if (clicks) $.CGEventSetIntegerValueField(e, $.kCGMouseEventClickState, clicks);
    $.CGEventPost($.kCGHIDEventTap, e); delay(0.05);
  }
  var p = pt(a.x, a.y);
  post($.kCGEventMouseMoved, p, $.kCGMouseButtonLeft, 0);
  if (a.action === 'move') return;
  if (a.action === 'drag') {
    post($.kCGEventLeftMouseDown, p, $.kCGMouseButtonLeft, 1);
    var q = pt(a.x2, a.y2);
    post($.kCGEventLeftMouseDragged, q, $.kCGMouseButtonLeft, 1);
    post($.kCGEventLeftMouseUp, q, $.kCGMouseButtonLeft, 1);
    return;
  }
  var t = {left: [$.kCGEventLeftMouseDown, $.kCGEventLeftMouseUp, $.kCGMouseButtonLeft],
           right: [$.kCGEventRightMouseDown, $.kCGEventRightMouseUp, $.kCGMouseButtonRight],
           middle: [$.kCGEventOtherMouseDown, $.kCGEventOtherMouseUp, $.kCGMouseButtonCenter]}[a.button];
  for (var i = 1; i <= a.count; i++) { post(t[0], p, t[2], i); post(t[1], p, t[2], i); }
}`

// macScrollJXA moves the pointer and turns the wheel. The fixed-argument
// CGEventCreateScrollWheelEvent2 is bound by hand because the bridge cannot
// call the variadic original. One dy step is three lines, like a wheel notch.
const macScrollJXA = `ObjC.import('CoreGraphics'); ObjC.import('AppKit');
ObjC.bindFunction('CGEventCreateScrollWheelEvent2', ['void *', ['void *', 'unsigned int', 'unsigned int', 'int', 'int', 'int']]);
ObjC.bindFunction('CGEventPost', ['void', ['unsigned int', 'void *']]);
function run(argv) {
  var a = JSON.parse(argv[0]), f = $.NSScreen.screens.objectAtIndex(0).frame.size;
  var p = {x: a.x * (f.width - 1) / 1000, y: a.y * (f.height - 1) / 1000};
  $.CGEventPost($.kCGHIDEventTap, $.CGEventCreateMouseEvent($(), $.kCGEventMouseMoved, p, $.kCGMouseButtonLeft));
  delay(0.08);
  for (var i = 0; i < Math.abs(a.dy); i++) {
    $.CGEventPost($.kCGHIDEventTap, $.CGEventCreateScrollWheelEvent2($(), 1, 1, a.dy > 0 ? -3 : 3, 0, 0));
    delay(0.03);
  }
}`

// macTypeJXA types text as Unicode key events, so the result does not depend
// on the active keyboard layout (Latin text while a Persian layout is
// selected, and the reverse) and the clipboard is left alone. Events carry at
// most 16 UTF-16 units; newline and tab are sent as their real keys.
const macTypeJXA = `ObjC.import('CoreGraphics'); ObjC.import('Foundation');
// Rebound with untyped pointers: the bridge otherwise refuses the NSData buffer.
ObjC.bindFunction('CGEventKeyboardSetUnicodeString', ['void', ['void *', 'unsigned long', 'void *']]);
function key(code) {
  [true, false].forEach(function (down) { $.CGEventPost($.kCGHIDEventTap, $.CGEventCreateKeyboardEvent($(), code, down)); });
  delay(0.03);
}
function text(part) {
  if (!part.length) return;
  var data = $(part).dataUsingEncoding($.NSUTF16LittleEndianStringEncoding);
  [true, false].forEach(function (down) {
    var e = $.CGEventCreateKeyboardEvent($(), 0, down);
    $.CGEventKeyboardSetUnicodeString(e, part.length, data.bytes);
    $.CGEventPost($.kCGHIDEventTap, e);
  });
  delay(0.03);
}
function run(argv) {
  var part = '';
  Array.from(argv[0].replace(/\r\n/g, '\n')).forEach(function (c) {
    if (c === '\n' || c === '\t') { text(part); part = ''; key(c === '\n' ? 36 : 48); return; }
    if (part.length + c.length > 16) { text(part); part = ''; }
    part += c;
  });
  text(part);
}`

// macCommand returns the program and arguments for one action on macOS.
func macCommand(a Action) (string, []string, error) {
	switch a.Kind {
	case "click", "drag", "move":
		b, _ := json.Marshal(a)
		return "osascript", []string{"-l", "JavaScript", "-e", macMouseJXA, string(b)}, nil
	case "scroll":
		b, _ := json.Marshal(a)
		return "osascript", []string{"-l", "JavaScript", "-e", macScrollJXA, string(b)}, nil
	case "type":
		return "osascript", []string{"-l", "JavaScript", "-e", macTypeJXA, a.Text}, nil
	case "key":
		mods, key, e := normalizeKeys(a.Keys)
		if e != nil {
			return "", nil, e
		}
		script, args, e := macKeyScript(mods, key)
		if e != nil {
			return "", nil, e
		}
		return "osascript", append([]string{"-e", script}, args...), nil
	case "open_app":
		return "open", []string{"-a", a.Name}, nil
	case "open_url":
		return "open", []string{a.URL}, nil
	}
	return "", nil, fmt.Errorf("%s is not supported on macOS yet", a.Kind)
}

func macDo(ctx context.Context, a Action) error {
	name, args, e := macCommand(a)
	if e != nil {
		return e
	}
	if a.Kind == "click" || a.Kind == "drag" {
		if e = ctx.Err(); e != nil {
			return e
		}
		ctx = context.WithoutCancel(ctx) // killed halfway, the script would leave the button down
	}
	_, e = runTool(ctx, nil, name, args...)
	return e
}

// ---- Windows (PowerShell, primary display) ----

// winScript reads one JSON request on stdin. SendKeys strings are prepared and
// escaped in Go (sendKeysText); the script only passes them on.
const winScript = `$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms, System.Drawing
Add-Type @'
using System; using System.Runtime.InteropServices;
public static class NabuInput {
  [DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
  [DllImport("user32.dll")] public static extern void mouse_event(uint flags, uint dx, uint dy, int data, UIntPtr extra);
}
'@
$a = [Console]::In.ReadToEnd() | ConvertFrom-Json
$b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
function Move($x, $y) { [void][NabuInput]::SetCursorPos($b.X + [int]($x * ($b.Width - 1) / 1000), $b.Y + [int]($y * ($b.Height - 1) / 1000)); Start-Sleep -Milliseconds 50 }
function Mouse($flags, $data) { [NabuInput]::mouse_event($flags, 0, 0, $data, [UIntPtr]::Zero); Start-Sleep -Milliseconds 40 }
switch ($a.action) {
  'screenshot' {
    $bmp = New-Object System.Drawing.Bitmap $b.Width, $b.Height
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    $g.CopyFromScreen($b.Location, [System.Drawing.Point]::Empty, $b.Size)
    $ms = New-Object System.IO.MemoryStream
    $bmp.Save($ms, [System.Drawing.Imaging.ImageFormat]::Png)
    [Console]::Out.Write([Convert]::ToBase64String($ms.ToArray()))
  }
  'click' {
    Move $a.x $a.y
    $f = @{ left = 2, 4; right = 8, 16; middle = 32, 64 }[$a.button]
    for ($i = 0; $i -lt $a.count; $i++) { Mouse $f[0] 0; Mouse $f[1] 0 }
  }
  'move' { Move $a.x $a.y }
  'drag' { Move $a.x $a.y; Mouse 2 0; Start-Sleep -Milliseconds 100; Move $a.x2 $a.y2; Mouse 4 0 }
  'scroll' { Move $a.x $a.y; Mouse 0x0800 (-120 * $a.dy) }
  'type' { [System.Windows.Forms.SendKeys]::SendWait($a.send) }
  'key' { [System.Windows.Forms.SendKeys]::SendWait($a.send) }
  'open_app' { Start-Process -FilePath $a.name }
  default { throw "unsupported action" }
}`

// winRequest is the JSON the script receives: the action plus, for keyboard
// actions, the ready SendKeys string.
func winRequest(a Action) ([]byte, error) {
	send := ""
	switch a.Kind {
	case "type":
		send = sendKeysText(a.Text)
	case "key":
		mods, key, e := normalizeKeys(a.Keys)
		if e != nil {
			return nil, e
		}
		if send, e = sendKeysCombo(mods, key); e != nil {
			return nil, e
		}
	}
	return json.Marshal(struct {
		Action
		Send string `json:"send,omitempty"`
	}{a, send})
}

// psEncoded is the -EncodedCommand form of a script: base64 of UTF-16LE.
func psEncoded(script string) string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, 2*len(u))
	for i, v := range u {
		binary.LittleEndian.PutUint16(b[2*i:], v)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func winRun(ctx context.Context, a Action) ([]byte, error) {
	req, e := winRequest(a)
	if e != nil {
		return nil, e
	}
	return runTool(ctx, req, "powershell", "-NoProfile", "-NonInteractive", "-EncodedCommand", psEncoded(winScript))
}

func winDo(ctx context.Context, a Action) error {
	if a.Kind == "open_url" {
		_, e := runTool(ctx, nil, "rundll32", "url.dll,FileProtocolHandler", a.URL)
		return e
	}
	_, e := winRun(ctx, a)
	return e
}

// ---- Screenshot size ----

// shrinkPNG box-filters a screenshot down by a whole factor so its width is at
// most maxW. Small local models cannot use a 4K frame, and coordinates are
// relative, so the reduced image needs no coordinate correction.
func shrinkPNG(b []byte, maxW int) ([]byte, int, int, error) {
	src, e := png.Decode(bytes.NewReader(b))
	if e != nil {
		return nil, 0, 0, fmt.Errorf("screenshot is not a PNG: %v", e)
	}
	sb := src.Bounds()
	f := (sb.Dx() + maxW - 1) / maxW
	if f <= 1 {
		return b, sb.Dx(), sb.Dy(), nil
	}
	rgba := image.NewRGBA(image.Rect(0, 0, sb.Dx(), sb.Dy()))
	draw.Draw(rgba, rgba.Bounds(), src, sb.Min, draw.Src)
	w, h := sb.Dx()/f, sb.Dy()/f
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	n := uint32(f * f)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var s [4]uint32
			for dy := 0; dy < f; dy++ {
				p := rgba.Pix[(y*f+dy)*rgba.Stride+x*f*4:]
				for dx := 0; dx < f; dx++ {
					s[0] += uint32(p[dx*4])
					s[1] += uint32(p[dx*4+1])
					s[2] += uint32(p[dx*4+2])
					s[3] += uint32(p[dx*4+3])
				}
			}
			o := dst.Pix[y*dst.Stride+x*4:]
			o[0], o[1], o[2], o[3] = uint8(s[0]/n), uint8(s[1]/n), uint8(s[2]/n), uint8(s[3]/n)
		}
	}
	var out bytes.Buffer
	if e = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&out, dst); e != nil {
		return nil, 0, 0, e
	}
	return out.Bytes(), w, h, nil
}
