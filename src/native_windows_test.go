package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unsafe"
)

// Nothing in this file sends input, shows a window or keeps a picture.

func TestWinStructSizes(t *testing.T) {
	var m winMouseInput
	var k winKeybdInput
	for _, c := range []struct {
		name      string
		got, want uintptr
	}{
		{"mouse INPUT", unsafe.Sizeof(m), 40}, {"Dx", unsafe.Offsetof(m.Dx), 8}, {"mouse ExtraInfo", unsafe.Offsetof(m.ExtraInfo), 32},
		{"keyboard INPUT", unsafe.Sizeof(k), 40}, {"Vk", unsafe.Offsetof(k.Vk), 8}, {"Scan", unsafe.Offsetof(k.Scan), 10},
		{"keyboard Flags", unsafe.Offsetof(k.Flags), 12}, {"keyboard ExtraInfo", unsafe.Offsetof(k.ExtraInfo), 24},
		{"MSG", unsafe.Sizeof(winMsg{}), 48}, {"WNDCLASSEXW", unsafe.Sizeof(winWndClass{}), 80},
		{"BITMAPINFOHEADER", unsafe.Sizeof(winBitmapInfo{}), 40}, {"MONITORINFOEXW", unsafe.Sizeof(winMonitorInfo{}), 104},
	} {
		if c.got != c.want {
			t.Errorf("%s: %d, want %d", c.name, c.got, c.want)
		}
	}
}

func TestWinDLLPaths(t *testing.T) {
	for _, dll := range []winDLL{modUser32, modGdi32, modShcore} {
		if p := dll().Name; !filepath.IsAbs(p) || !strings.HasPrefix(p, winSysDir()+`\`) {
			t.Errorf("%s is not loaded from the system directory", p)
		}
	}
	if m := winMissing(); len(m) > 0 {
		t.Errorf("missing exports: %v", m)
	}
	if len(winRequired) < 30 {
		t.Errorf("only %d exports are checked", len(winRequired))
	}
}

func needScreen(t *testing.T) nativeBackend {
	b := nativeDefault().backend
	if s := winSessionState(); s != "ok" {
		t.Skip("no usable screen in this session: " + s)
	}
	return b
}

func TestWinDisplays(t *testing.T) {
	b := needScreen(t)
	ds, e := b.Displays()
	if e != nil || len(ds) == 0 {
		t.Fatal(ds, e)
	}
	v, primaries := winVirtual(), 0
	for i, d := range ds {
		r := d.Rect
		if d.Index != i || !v.contains(r.X, r.Y) || !v.contains(r.X+r.W-1, r.Y+r.H-1) {
			t.Errorf("display %+v does not fit into %+v", d, v)
		}
		if d.Primary {
			primaries++
		}
	}
	if primaries != 1 || !ds[0].Primary {
		t.Errorf("exactly the first display must be the primary one: %+v", ds)
	}
	t.Logf("scaling %s, displays %+v", winDPIMode, ds)
}

func TestWinCapture(t *testing.T) {
	b := needScreen(t)
	d, e := nativeDefault().primary()
	if e != nil {
		t.Fatal(e)
	}
	best := time.Hour
	for range 3 { // the machine may be busy
		start := time.Now()
		f, e := b.Capture(context.Background(), d.Rect)
		took := time.Since(start)
		if e != nil {
			t.Fatal(e)
		}
		if f.Area != d.Rect || f.Image.Rect.Dx() != d.Rect.W || f.Image.Rect.Dy() != d.Rect.H || !f.Image.Opaque() {
			t.Fatalf("captured %v as %v", d.Rect, f.Image.Rect)
		}
		best = min(best, took)
	}
	t.Logf("capture of %dx%d: %v (best of 3)", d.Rect.W, d.Rect.H, best)
	if best > time.Second {
		t.Errorf("a capture takes %v", best)
	}
	v := winVirtual()
	for _, bad := range []screenRect{{v.X - 1, v.Y, 10, 10}, {v.X, v.Y, v.W + 1, 10}, {v.X, v.Y, 0, 10}, {v.X + v.W, v.Y, 1, 1}} {
		if _, e := b.Capture(context.Background(), bad); e == nil {
			t.Errorf("captured %v outside %v", bad, v)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := b.Capture(ctx, d.Rect); !errors.Is(e, context.Canceled) {
		t.Errorf("a cancelled capture: %v", e)
	}
}

func TestWinStatus(t *testing.T) {
	s := nativeDefault().Status()
	if s.Backend != "win32" || s.DPI == "" || s.Indicator == "" || s.Consent == "" || s.Hotkey != "" {
		t.Errorf("%+v", s)
	}
	if s.Session == "ok" && !(s.Capture && s.Pointer && s.Keyboard && s.Unicode) {
		t.Errorf("%+v", s)
	}
	defer registerStopChord([]string{"ctrl", "alt", "shift", "esc"})()
	if s = nativeDefault().Status(); s.Hotkey != "Ctrl+Alt+Shift+Esc" {
		t.Errorf("stop shortcut %q", s.Hotkey)
	}
	if sysNative() != nativeDefault() {
		t.Error("sysDesktop must use the native adapter")
	}
	t.Setenv("NABU_WIN_INPUT", "powershell")
	if sysNative() != nil {
		t.Error("NABU_WIN_INPUT=powershell must select the older path")
	}
}

// fakeWin stands in for the real pointer and keyboard.
type fakeWin struct {
	t        *testing.T
	log      []string
	x, y     int
	stuck    bool            // SendInput moves nothing
	pinned   bool            // SetCursorPos moves nothing either
	accept   int             // events still accepted; -1 = no limit
	down     map[uint16]bool // keys GetAsyncKeyState reports
	metrics  map[int]int
	session  error
	elevated bool
	onSend   func()
}

func newFakeWin(t *testing.T) *fakeWin {
	f := &fakeWin{t: t, accept: -1, down: map[uint16]bool{},
		metrics: map[int]int{smXVirtual: -1920, smYVirtual: 0, smCXVirtual: 3840, smCYVirtual: 1080, smCXDrag: 4, smCYDrag: 4}}
	saved := winSys
	// Built from nothing: a call that is not replaced here panics instead of
	// reaching the real desktop.
	winSys = winSyscalls{
		send:      f.send,
		cursor:    func() (int, int, bool) { return f.x, f.y, true },
		setCursor: func(x, y int) { f.add("set %d,%d", x, y); f.moveTo(x, y, f.pinned) },
		keyIsDown: func(vk uint16) bool { return f.down[vk] },
		metric:    func(i int) int { return f.metrics[i] },
		session:   func() error { return f.session },
		elevated:  func(uintptr) bool { return f.elevated },
		windowAt:  func(x, y int) uintptr { return 1 },
	}
	t.Cleanup(func() {
		winSys = saved
		winHeld.Lock()
		defer winHeld.Unlock()
		if len(winHeld.keys) != 0 || winHeld.buttons != 0 {
			t.Errorf("still held: keys %v, buttons %#x", winHeld.keys, winHeld.buttons)
		}
		winHeld.keys, winHeld.buttons, winHeld.mods = nil, 0, nil
	})
	return f
}

func (f *fakeWin) add(format string, args ...any) {
	f.log = append(f.log, fmt.Sprintf(format, args...))
}

func (f *fakeWin) moveTo(x, y int, blocked bool) {
	if !blocked {
		f.x, f.y = x, y
	}
}

func (f *fakeWin) send(events unsafe.Pointer, n int) int {
	for i := range n {
		if f.accept == 0 {
			return i
		}
		f.accept--
		p := unsafe.Add(events, i*inputSize)
		var extra uintptr
		if *(*uint32)(p) == inputMouse {
			ev := (*winMouseInput)(p)
			extra = ev.ExtraInfo
			switch {
			case ev.Flags == 0xC001:
				x, y := int(ev.Dx)*f.metrics[smCXVirtual]/65536+f.metrics[smXVirtual], int(ev.Dy)*f.metrics[smCYVirtual]/65536+f.metrics[smYVirtual]
				f.add("move %d,%d", x, y)
				f.moveTo(x, y, f.stuck)
			case ev.Flags == mouseWheel || ev.Flags == mouseHWheel:
				f.add("wheel %#x %d", ev.Flags, int32(ev.MouseData))
			default:
				f.add("button %#x", ev.Flags)
			}
		} else {
			ev := (*winKeybdInput)(p)
			extra = ev.ExtraInfo
			sign := "+"
			if ev.Flags&keyUp != 0 {
				sign = "-"
			}
			switch {
			case ev.Flags&keyUnicode != 0:
				f.add("%su%04X", sign, ev.Scan)
				if ev.Vk != 0 || ev.Flags&^(keyUnicode|keyUp) != 0 {
					f.t.Errorf("a character with key code %#x and flags %#x", ev.Vk, ev.Flags)
				}
			case ev.Flags&keyExtended != 0:
				f.add("%s%02Xe", sign, ev.Vk)
			default:
				f.add("%s%02X", sign, ev.Vk)
			}
			if ev.Vk != 0 && ev.Scan == 0 {
				f.t.Errorf("key %#x has no scan code", ev.Vk)
			}
		}
		if extra != nabuInputTag {
			f.t.Errorf("event %d is not marked as ours", i)
		}
	}
	if f.onSend != nil {
		f.onSend()
	}
	return n
}

func (f *fakeWin) want(name string, e error, want ...string) {
	f.t.Helper()
	if e != nil {
		f.t.Errorf("%s: %v", name, e)
	}
	if !reflect.DeepEqual(f.log, want) {
		f.t.Errorf("%s:\n got  %q\n want %q", name, f.log, want)
	}
	f.log = nil
}

func (f *fakeWin) refused(name string, e, want error) {
	f.t.Helper()
	if !errors.Is(e, want) {
		f.t.Errorf("%s: %v, want %v", name, e, want)
	}
	if len(f.log) != 0 {
		f.t.Errorf("%s still sent %q", name, f.log)
	}
	f.log = nil
}

func TestWinMouseSequences(t *testing.T) {
	f, b, ctx := newFakeWin(t), winBackend{}, context.Background()
	f.want("click", b.Click(ctx, -1920, 1079, "left", 1), "move -1920,1079", "button 0x2", "button 0x4")
	f.want("double click", b.Click(ctx, 5, 6, "right", 2), "move 5,6", "button 0x8", "button 0x10", "button 0x8", "button 0x10")
	f.want("middle", b.Click(ctx, 5, 6, "middle", 1), "move 5,6", "button 0x20", "button 0x40")
	f.want("drag", b.Drag(ctx, 100, 100, 160, 130, "left"),
		"move 100,100", "button 0x2", "move 105,102", "move 129,114", "move 153,126", "move 160,130", "button 0x4")
	f.want("scroll down and right", b.Scroll(ctx, 1, 1, 1, 2), "move 1,1", "wheel 0x800 -120", "wheel 0x800 -120", "wheel 0x1000 120")
	f.want("scroll up and left", b.Scroll(ctx, 1, 1, -1, -1), "move 1,1", "wheel 0x800 120", "wheel 0x1000 -120")

	f.metrics[smSwapButton] = 1
	f.want("swapped left", b.Click(ctx, 5, 6, "left", 1), "move 5,6", "button 0x8", "button 0x10")
	f.want("swapped right", b.Click(ctx, 5, 6, "right", 1), "move 5,6", "button 0x2", "button 0x4")
	f.metrics[smSwapButton] = 0

	f.stuck = true
	f.want("pointer set directly", b.MoveTo(ctx, 50, 50), "move 50,50", "set 50,50")
	f.pinned = true
	if e := b.Click(ctx, 60, 60, "left", 1); !errors.Is(e, errCursorBlocked) || !reflect.DeepEqual(f.log, []string{"move 60,60", "set 60,60"}) {
		t.Errorf("clicked although the pointer is elsewhere: %v %q", e, f.log)
	}
	f.log, f.stuck, f.pinned = nil, false, false

	for name, e := range map[string]error{
		"outside": b.MoveTo(ctx, 1920, 0), "drag outside": b.Drag(ctx, 0, 0, 0, 1080, "left"), "button": b.Click(ctx, 0, 0, "side", 1),
		"count": b.Click(ctx, 0, 0, "left", 4), "no scroll": b.Scroll(ctx, 0, 0, 0, 0), "much scroll": b.Scroll(ctx, 0, 0, 0, 51),
	} {
		if e == nil || len(f.log) != 0 {
			t.Errorf("%s: %v %q", name, e, f.log)
		}
	}
}

func TestWinKeyboardSequences(t *testing.T) {
	f, b, ctx := newFakeWin(t), winBackend{}, context.Background()
	f.want("text", b.TypeText(ctx, "س\n😀"), "+u0633", "-u0633", "+0D", "-0D", "+uD83D", "-uD83D", "+uDE00", "-uDE00")
	f.want("chord", b.KeyChord(ctx, []string{"ctrl", "shift", "left"}), "+11", "+10", "+25e", "-25e", "-10", "-11")
	f.want("Windows key", b.KeyChord(ctx, []string{"cmd"}), "+5Be", "-5Be")
	f.want("punctuation is typed", b.KeyChord(ctx, []string{"/"}), "+u002F", "-u002F")

	defer registerStopChord([]string{"ctrl", "alt", "shift", "esc"})()
	f.refused("stop shortcut", b.KeyChord(ctx, []string{"ctrl", "alt", "shift", "esc"}), errStopChord)
	f.refused("Ctrl+Alt+Delete", b.KeyChord(ctx, []string{"ctrl", "alt", "delete"}), errSASChord)

	f.down[vkControl] = true
	f.refused("typing with Ctrl held", b.TypeText(ctx, "w"), errModifierHeld)
	f.refused("a key with Ctrl held", b.KeyChord(ctx, []string{"w"}), errModifierHeld)
	f.down[vkControl] = false
	asked := 0
	winSys.keyIsDown = func(vk uint16) bool { asked++; return vk == vkWin && asked < 10 }
	f.want("the user lets go in time", b.TypeText(ctx, "w"), "+u0077", "-u0077")
}

func TestWinInputRefused(t *testing.T) {
	f, b := newFakeWin(t), winBackend{}
	all := func(name string, ctx context.Context, want error) {
		t.Helper()
		f.refused(name+": move", b.MoveTo(ctx, 1, 1), want)
		f.refused(name+": click", b.Click(ctx, 1, 1, "left", 1), want)
		f.refused(name+": drag", b.Drag(ctx, 1, 1, 9, 9, "left"), want)
		f.refused(name+": scroll", b.Scroll(ctx, 1, 1, 0, 1), want)
		f.refused(name+": type", b.TypeText(ctx, "a"), want)
		f.refused(name+": key", b.KeyChord(ctx, []string{"a"}), want)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	all("cancelled", cancelled, context.Canceled)
	resume := pauseInput()
	all("consent prompt open", context.Background(), errInputPaused)
	resume()
	f.session = errProtected
	all("protected screen", context.Background(), errProtected)
	f.session = nil
	f.elevated = true
	f.refused("elevated: click", b.Click(context.Background(), 1, 1, "left", 1), errElevated)
	f.refused("elevated: type", b.TypeText(context.Background(), "a"), errElevated)
	f.refused("elevated: key", b.KeyChord(context.Background(), []string{"a"}), errElevated)
}

func TestWinReleasesWhatItPressed(t *testing.T) {
	f, b := newFakeWin(t), winBackend{}

	// Stop during a drag: the button must come up, and nothing else happens.
	ctx, cancel := context.WithCancel(context.Background())
	sent := 0
	f.onSend = func() {
		if sent++; sent == 3 { // move, button, first step
			cancel()
		}
	}
	if e := b.Drag(ctx, 0, 0, 500, 0, "left"); !errors.Is(e, context.Canceled) {
		t.Error(e)
	}
	f.want("cancelled drag", nil, "move 0,0", "button 0x2", "move 5,0", "button 0x4")
	f.onSend = nil

	// A prompt that opens while a button is down must not trap it.
	var resume func()
	f.onSend = func() {
		if resume == nil {
			resume = pauseInput()
		}
	}
	if e := sendMouse(context.Background(), []winMouseInput{winMouseEvent(mouseLeftDown, 0)}); e != nil {
		t.Fatal(e)
	}
	f.want("release while paused", b.ReleaseAll(context.Background()), "button 0x2", "button 0x4")
	resume()
	f.onSend = nil

	// Windows accepts only part of a shortcut.
	f.accept = 2
	e := sendKeys(context.Background(), []winKeybdInput{winKeyEvent(winKey(vkControl, false), true), winKeyEvent(winKey(vkShift, false), true), winKeyEvent(winKey('C', false), true)})
	if !errors.Is(e, errInputBlocked) || !reflect.DeepEqual(f.log, []string{"+11", "+10"}) {
		t.Errorf("half a shortcut: %v %q", e, f.log)
	}
	f.log = nil
	if e = b.ReleaseAll(context.Background()); !errors.Is(e, errInputBlocked) {
		t.Errorf("release while everything is refused: %v", e)
	}
	f.accept = -1
	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	f.want("release later, with a dead context", b.ReleaseAll(ctx), "-10", "-11")
	f.want("nothing left", b.ReleaseAll(ctx))

	// Another program swallowed the "up" of our modifier.
	f.want("chord", b.KeyChord(context.Background(), []string{"alt", "tab"}), "+12", "+09", "-09", "-12")
	f.down[vkAlt], f.down[vkShift] = true, true
	f.want("only our modifier", b.ReleaseAll(context.Background()), "-12")
}
