package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

var (
	testProcCreateDesktopW      = requiredProc(modUser32, "CreateDesktopW")
	testProcSetThreadDesktop    = requiredProc(modUser32, "SetThreadDesktop")
	testProcSetMessageExtraInfo = requiredProc(modUser32, "SetMessageExtraInfo")
	testProcKillTimer           = requiredProc(modUser32, "KillTimer")
)

// testDesktop stays open until the tests are over. Windows forgets a window
// class together with the desktop it was registered on, and the program
// registers each of its classes only once.
var testDesktop = sync.OnceValues(func() (uintptr, error) {
	const genericAll = 0x10000000
	name := syscall.StringToUTF16Ptr(fmt.Sprintf("nabu-test-%d", os.Getpid()))
	desk, _, e := testProcCreateDesktopW().Call(uintptr(unsafe.Pointer(name)), 0, 0, 0, genericAll, 0)
	return desk, e
})

// hiddenDesktop moves the test and every window it opens to a desktop of their
// own. Windows never switches to it, so nothing appears on the screen and
// nothing takes the focus, while every window call is the real one. The
// thread is given up at the end of the test.
func hiddenDesktop(t *testing.T) {
	t.Helper()
	needScreen(t)
	desk, e := testDesktop()
	if desk == 0 {
		t.Skipf("no second desktop here: %v", e)
	}
	enter := func() {
		runtime.LockOSThread()
		if r, _, e := testProcSetThreadDesktop().Call(desk); r == 0 {
			panic(fmt.Sprintf("the thread stays on the real desktop: %v", e))
		}
	}
	enter()
	saved := winUIThread
	winUIThread = enter
	t.Cleanup(func() { winUIThread = saved })
}

func showBar(t *testing.T, o indicatorOptions) *winIndicator {
	t.Helper()
	b := newIndicator().(*winIndicator)
	if e := b.Show(o); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(b.Close)
	return b
}

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !f(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never happened: " + what)
		}
	}
}

// notStopped gives a wrong Stop a moment to arrive.
func (b *winIndicator) notStopped(t *testing.T, after string) {
	t.Helper()
	select {
	case r := <-b.Stopped():
		t.Fatalf("%s stopped the session (%s)", after, r)
	case <-time.After(100 * time.Millisecond):
	}
}

func (b *winIndicator) stops(t *testing.T, want string) {
	t.Helper()
	select {
	case got := <-b.Stopped():
		if got != want {
			t.Errorf("stopped by %q, want %q", got, want)
		}
	case <-time.After(10 * time.Second):
		t.Errorf("no stop, want %q", want)
	}
}

// release delivers a mouse button release to the bar the way Windows does
// after a click, with the mark the input carries. No real input is involved.
func (b *winIndicator) release(x, y int, tag uintptr) {
	b.onThread(func(hwnd uintptr) {
		testProcSetMessageExtraInfo().Call(tag)
		testProcSendMessageW().Call(hwnd, wmLButtonUp, 0, uintptr(uint32(y)<<16|uint32(x)))
		testProcSetMessageExtraInfo().Call(0)
	})
}

func (b *winIndicator) stopButton() (x, y int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.parts.stop.X + b.parts.stop.W/2, b.parts.stop.Y + b.parts.stop.H/2
}

func TestWinBarShown(t *testing.T) {
	hiddenDesktop(t)
	b := newIndicator().(*winIndicator)
	if b.Level() != "topmost" || b.Visible() || b.Rect() != (screenRect{}) || b.HotkeyLabel() != "" {
		t.Error("a bar that was never shown claims to be there")
	}
	b.Close() // must not block
	if e := b.Show(indicatorOptions{}); !errors.Is(e, errBarGone) {
		t.Errorf("shown after Close: %v", e)
	}

	b = showBar(t, indicatorOptions{Lang: "en", Client: "My AI", Hotkey: defaultStopKeys, Expires: time.Now().Add(time.Minute)})
	ms, e := winMonitors()
	if e != nil {
		t.Fatal(e)
	}
	work, r := ms[0].Work.screen(), b.Rect()
	if !b.Visible() || r.Y != work.Y+8 || r.W < 420 || r.X != work.X+(work.W-r.W)/2 {
		t.Errorf("bar at %+v in %+v, visible %v", r, work, b.Visible())
	}
	if winForeground() == b.hwnd {
		t.Error("the bar took the focus")
	}
	if winBuild() >= 19041 && !b.ExcludedFromCapture() {
		t.Error("the bar is not left out of captures")
	}
	label := b.HotkeyLabel()
	if s := nativeDefault().Status(); s.Hotkey != label || s.Indicator != "topmost" {
		t.Errorf("shortcut %q, status %+v", label, s)
	}
	t.Logf("Windows build %d, bar %+v, shortcut %q", winBuild(), r, label)

	b.Update("click\r\nand more")
	if e := b.Show(indicatorOptions{Lang: "fa", Client: "My AI", Expires: time.Now().Add(time.Hour)}); e != nil {
		t.Error(e)
	}
	if l := b.look(100); l.note != "My AI · click and more" || !l.fa || !strings.Contains(l.title, "مانده") {
		t.Errorf("%+v", l)
	}
	if b.HotkeyLabel() != label {
		t.Error("a second Show changed the shortcut")
	}

	b.Close()
	if b.Visible() || b.Rect() != (screenRect{}) || b.HotkeyLabel() != "" || len(stopChords()) != 0 {
		t.Error("something is left after Close")
	}
	b.notStopped(t, "our own Close")
	b.Update("late") // none of these may block or crash
	b.Dodge(r.X, r.Y)
	b.HideForCapture()()
	b.Close()

	b = newWinIndicator()
	t.Cleanup(b.Close)
	shown := make(chan error, 2)
	for range 2 {
		go func() {
			winUIThread() // Show looks for the bar on the desktop of its thread
			shown <- b.Show(indicatorOptions{})
		}()
	}
	e, windows := errors.Join(<-shown, <-shown), 0
	winBars.Range(func(_, v any) bool {
		if v == b {
			windows++
		}
		return true
	})
	if e != nil || windows != 1 {
		t.Errorf("two calls of Show at once: %d windows, %v", windows, e)
	}
}

func TestWinBarStops(t *testing.T) {
	hiddenDesktop(t)
	post := func(b *winIndicator, msg, wp uintptr) { procPostMessageW().Call(b.hwnd, msg, wp, 0) }

	t.Log("Stop button")
	b := showBar(t, indicatorOptions{Lang: "en"})
	x, y := b.stopButton()
	b.release(x, y, nabuInputTag)
	b.notStopped(t, "a click we injected")
	b.release(20, y, 0)
	b.notStopped(t, "a click beside the button")
	b.release(x, y, 0)
	b.stops(t, "button")
	post(b, wmHotkey, barHotkeyID)
	b.notStopped(t, "a second reason")
	if !b.Visible() {
		t.Error("the bar must stay until the session has ended")
	}
	b.Close()

	t.Log("Persian: the button is on the other side")
	b = showBar(t, indicatorOptions{Lang: "fa"})
	x, y = b.stopButton()
	if x > b.Rect().W/2 {
		t.Error("the bar is not mirrored")
	}
	b.release(x, y, 0)
	b.stops(t, "button")
	b.Close()

	t.Log("shortcut")
	b = showBar(t, indicatorOptions{})
	post(b, wmHotkey, barHotkeyID+1)
	b.notStopped(t, "another shortcut")
	post(b, wmHotkey, barHotkeyID)
	b.stops(t, "hotkey")
	b.Close()

	t.Log("closed from outside")
	b = showBar(t, indicatorOptions{})
	post(b, wmClose, 0)
	b.stops(t, "closed")
	b.Close()

	for name, f := range map[string]func(uintptr){
		"a crash":       func(uintptr) { panic("crash made by the test") },
		"a lost window": func(hwnd uintptr) { procDestroyWindow().Call(hwnd) },
	} {
		t.Log(name)
		b = showBar(t, indicatorOptions{Hotkey: defaultStopKeys})
		b.onThread(f)
		b.stops(t, "failed")
		<-b.ended
		if b.Visible() || len(stopChords()) != 0 {
			t.Errorf("%s: the bar still counts as visible, or keeps its shortcut", name)
		}
		if e := b.Show(indicatorOptions{}); !errors.Is(e, errBarGone) {
			t.Errorf("%s: %v", name, e)
		}
	}
}

func TestWinBarDodge(t *testing.T) {
	hiddenDesktop(t)
	b := showBar(t, indicatorOptions{})
	home := b.Rect()
	b.Dodge(home.X+home.W/2, home.Y+home.H+200)
	if b.Rect() != home {
		t.Error("moved for a click somewhere else")
	}
	x, y := home.X+home.W/2, home.Y+home.H/2
	b.Dodge(x, y)
	away := b.Rect()
	if away == home || away.contains(x, y) || winWindowAt(x, y) == b.hwnd || !b.Visible() {
		t.Errorf("the bar went from %+v to %+v, visible %v", home, away, b.Visible())
	}
	b.Dodge(away.X+5, away.Y+5)
	if b.Rect() != home {
		t.Error("the bar does not make way at the bottom")
	}
	until := func() time.Time {
		end := make(chan time.Time, 1)
		b.onThread(func(uintptr) { end <- b.dodgeUntil })
		return <-end
	}
	b.Dodge(x, y)
	first := until()
	time.Sleep(50 * time.Millisecond)
	b.Dodge(x, y) // it is at the bottom, but on its way back to this point
	if !until().After(first) {
		t.Error("the bar comes back under a second click")
	}
	eventually(t, "the bar goes back to the top", func() bool { return b.Rect() == home })
}

func TestWinBarVisible(t *testing.T) {
	hiddenDesktop(t)
	b := showBar(t, indicatorOptions{})

	if b.ExcludedFromCapture() {
		restore := b.HideForCapture()
		if !b.Visible() {
			t.Error("hidden although captures leave it out")
		}
		restore()
	}
	b.mu.Lock()
	b.excluded = false // as on Windows before build 19041
	b.mu.Unlock()
	first, second := b.HideForCapture(), b.HideForCapture()
	if b.Visible() {
		t.Error("the bar would be in the capture")
	}
	first()
	first()
	if b.Visible() {
		t.Error("back before the second capture was done")
	}
	second()
	eventually(t, "the bar is back after the captures", b.Visible)

	// A busy window thread hides the bar only after HideForCapture gave up.
	b.mu.Lock()
	b.work = append(b.work, func() { time.Sleep(1200 * time.Millisecond) })
	b.mu.Unlock()
	b.HideForCapture()()
	eventually(t, "the window thread has caught up", func() bool { return b.onThread(func(uintptr) {}) })
	eventually(t, "the bar is back after a late hide", b.Visible)

	// Somebody hides or covers it: Visible says so, and the bar comes back.
	tick := func(on bool) {
		b.onThread(func(hwnd uintptr) {
			if on {
				procSetTimer().Call(hwnd, 1, uintptr(barTick/time.Millisecond), 0)
			} else {
				testProcKillTimer().Call(hwnd, 1)
			}
		})
	}
	tick(false)
	procShowWindow().Call(b.hwnd, swHide)
	if b.Visible() {
		t.Error("a hidden bar counts as visible")
	}
	tick(true)
	eventually(t, "a hidden bar shows itself again", b.Visible)

	tick(false)
	const wsPopup, wsVisible, topmost, neverActivated = 0x80000000, 0x10000000, 0x8, 0x08000000
	r := b.Rect()
	button := uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("BUTTON")))
	cover, _, e := procCreateWindowExW().Call(topmost|neverActivated, button, button, wsPopup|wsVisible, uintptr(r.X), uintptr(r.Y), uintptr(r.W), uintptr(r.H), 0, 0, 0, 0)
	if cover == 0 {
		t.Fatal(e)
	}
	defer procDestroyWindow().Call(cover)
	if b.Visible() {
		t.Error("a covered bar counts as visible")
	}
	tick(true)
	eventually(t, "a covered bar comes to the top again", b.Visible)

	tick(false)
	b.mu.Lock()
	b.beat = time.Now().Add(-barStale)
	b.mu.Unlock()
	if b.Visible() {
		t.Error("a bar whose thread hangs counts as visible")
	}
}

func TestWinHotkey(t *testing.T) {
	const alt, ctrl, shift = 1, 2, 4
	for _, c := range []struct {
		keys     string
		mods, vk uintptr
	}{
		{"ctrl alt shift esc", ctrl | alt | shift, 0x1B}, {"ctrl alt esc", ctrl | alt, 0x1B}, {"alt q", alt, 'Q'}, {"ctrl shift f9", ctrl | shift, 0x78},
		{"cmd s", 0, 0}, {"ctrl cmd s", 0, 0}, {"shift a", 0, 0}, {"a", 0, 0}, {"ctrl alt delete", 0, 0}, {"ctrl f12", 0, 0}, {"cmd", 0, 0}, {"ctrl nonsense", 0, 0},
	} {
		if mods, vk, ok := winHotkey(strings.Fields(c.keys)); mods != c.mods || vk != c.vk || ok != (c.vk != 0) {
			t.Errorf("%s: %#x %#x %v", c.keys, mods, vk, ok)
		}
	}

	b := newWinIndicator()
	if got := b.ProbeHotkey(nil); got != "" {
		t.Errorf("no shortcut wanted, got %q", got)
	}
	if got := b.ProbeHotkey([]string{"cmd", "s"}); got == "Cmd+S" {
		t.Error("took a shortcut that belongs to Windows")
	}
	// Taken by another program, played by this thread for a moment.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	mods, vk, _ := winHotkey(defaultStopKeys)
	if r, _, e := procRegisterHotKey().Call(0, barHotkeyID+1, mods, vk); r == 0 {
		t.Skipf("the usual shortcut is in use on this computer: %v", e)
	}
	defer procUnregisterHotKey().Call(0, barHotkeyID+1)
	if got := b.ProbeHotkey(defaultStopKeys); got == "Ctrl+Alt+Shift+Esc" {
		t.Error("claims a shortcut another program has")
	} else {
		t.Logf("fallback: %q", got)
	}
}

// drawBar draws a bar into memory.
func drawBar(t *testing.T, l barLook) (*image.RGBA, barParts) {
	t.Helper()
	p := l.parts(0, 4000)
	screen, _, _ := procGetDC().Call(0)
	defer procReleaseDC().Call(0, screen)
	mem, _, _ := procCreateCompatibleDC().Call(screen)
	defer procDeleteDC().Call(mem)
	bmp, _, _ := procCreateCompatibleBitmap().Call(screen, uintptr(p.w), uintptr(p.h))
	defer procDeleteObject().Call(bmp)
	old, _, _ := procSelectObject().Call(mem, bmp)
	l.draw(mem, p)
	procSelectObject().Call(mem, old)
	img := image.NewRGBA(image.Rect(0, 0, p.w, p.h))
	bi := winBitmapInfo{Width: int32(p.w), Height: int32(-p.h), Planes: 1, Bits: 32}
	bi.Size = uint32(unsafe.Sizeof(bi))
	if rows, _, _ := procGetDIBits().Call(screen, bmp, 0, uintptr(p.h), uintptr(unsafe.Pointer(&img.Pix[0])), uintptr(unsafe.Pointer(&bi)), 0); int(rows) != p.h {
		t.Fatal("GetDIBits")
	}
	bgraToRGBA(img.Pix)
	return img, p
}

// TestWinBarLooks draws the bar into memory. Set NABU_BAR_PICTURES to a folder
// to get the pictures: the real bar cannot be photographed.
func TestWinBarLooks(t *testing.T) {
	if e := winMissingError(); e != nil {
		t.Skip(e)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	rgb := func(v uint32) color.RGBA { return color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 0xFF} }
	for _, scale := range []int{100, 150} {
		for _, lang := range []string{"en", "fa"} {
			for _, full := range []bool{true, false} {
				l := barLook{fa: lang == "fa", scale: scale, lit: full}
				l.title, l.stop = indicatorText(lang, 0, "")
				if full {
					l.title, l.stop = indicatorText(lang, 14*time.Minute+32*time.Second, "")
					l.hotkey, l.note = "Ctrl+Alt+Shift+Esc", "My AI · "+hudLine(hudMsg{State: "act", Kind: "click", Detail: "double click", Step: 3, Max: 25}, lang)
				}
				name := fmt.Sprintf("bar-%s-%d-%v", lang, scale, full)
				img, p := drawBar(t, l)
				if dir := os.Getenv("NABU_BAR_PICTURES"); dir != "" {
					f, e := os.Create(filepath.Join(dir, name+".png"))
					if e != nil {
						t.Fatal(e)
					}
					png.Encode(f, img)
					f.Close()
				}
				share := func(r screenRect, c color.RGBA) float64 {
					n := 0
					for y := r.Y; y < r.Y+r.H; y++ {
						for x := r.X; x < r.X+r.W; x++ {
							if img.RGBAAt(x, y) == c {
								n++
							}
						}
					}
					return float64(n) / float64(max(1, r.W*r.H))
				}
				whole := screenRect{0, 0, p.w, p.h}
				for part, r := range map[string]screenRect{"dot": p.dot, "title": p.title, "note": p.note, "stop": p.stop, "label": p.label, "hotkey": p.hotkey} {
					if r != (screenRect{}) && r.X+r.W > 0 && r.W > 0 && (!whole.contains(r.X, r.Y) || !whole.contains(r.X+r.W-1, r.Y+r.H-1)) {
						t.Errorf("%s: %s at %+v sticks out of %+v", name, part, r, whole)
					}
				}
				if p.w < 420*scale/100 || p.h != 56*scale/100 || p.title.X < p.stop.X+p.stop.W && p.stop.X < p.title.X+p.title.W {
					t.Errorf("%s: layout %+v", name, p)
				}
				dot := rgb(barDotDark)
				if full {
					dot = rgb(barStop)
				}
				if s := share(p.stop, rgb(barStop)); s < 0.6 {
					t.Errorf("%s: only %.2f of the Stop button is red", name, s)
				}
				if share(p.dot, dot) < 0.6 || share(whole, rgb(barBack)) < 0.4 {
					t.Errorf("%s: dot or background missing", name)
				}
				if share(p.title, rgb(barWhite)) < 0.01 || share(p.label, rgb(barWhite)) < 0.005 {
					t.Errorf("%s: no text", name)
				}
				// The last pixels before the end of the title stay empty unless the
				// text was cut.
				edge := screenRect{p.title.X + p.title.W - 1, p.title.Y, 1, p.title.H}
				if l.fa {
					edge.X = p.title.X
				}
				if share(edge, rgb(barBack)) < 1 {
					t.Errorf("%s: the title does not fit", name)
				}
			}
		}
	}
	if size := unsafe.Sizeof(winPaint{}); size != 72 {
		t.Errorf("PAINTSTRUCT: %d", size)
	}
	// A long client name must not push the button off the bar.
	l := barLook{scale: 100, title: "t", stop: "Stop", note: strings.Repeat("name ", 40)}
	if p := l.parts(0, 600); p.w > 600 || p.stop.X+p.stop.W > p.w || p.note.X+p.note.W > p.stop.X {
		t.Errorf("long note: %+v", p)
	}
}

// ---- On the real screen, only when asked for ----

// desktopLevel skips the test unless NABU_DESKTOP_TEST has one of these values.
func desktopLevel(t *testing.T, levels ...string) string {
	t.Helper()
	got := os.Getenv("NABU_DESKTOP_TEST")
	for _, l := range levels {
		if got == l {
			return l
		}
	}
	t.Skip("this test uses the real desktop; set NABU_DESKTOP_TEST=" + strings.Join(levels, " or ") + " to run it")
	return ""
}

// TestWinIndicatorDemo shows the bar for 4 seconds, for a person to look at.
// It sends no input. NABU_HUD_LANG=fa shows it in Persian.
func TestWinIndicatorDemo(t *testing.T) {
	desktopLevel(t, "show")
	before := winForeground()
	b := showBar(t, indicatorOptions{Client: "Demo", Hotkey: defaultStopKeys, Expires: time.Now().Add(65 * time.Second)})
	t.Logf("bar at %+v, shortcut %q, left out of captures %v", b.Rect(), b.HotkeyLabel(), b.ExcludedFromCapture())
	if before != 0 && winForeground() == b.hwnd {
		t.Error("the bar took the focus")
	}
	for i, line := range []string{"look at the screen", "click", "type 12 characters", "press Ctrl+S"} {
		b.Update(line)
		select {
		case why := <-b.Stopped():
			t.Logf("stopped by %q", why)
			return
		case <-time.After(time.Second):
		}
		if !b.Visible() {
			t.Errorf("not visible after %d s", i+1)
		}
	}
}

// TestWinIndicatorHiddenFromCapture shows the bar and looks for it in captures
// of its own area, which are not kept. It sends no input.
func TestWinIndicatorHiddenFromCapture(t *testing.T) {
	desktopLevel(t, "1", "2")
	b := showBar(t, indicatorOptions{Lang: "en"})
	area := b.Rect()
	b.mu.Lock()
	stop := b.parts.stop
	b.mu.Unlock()
	reds := func() float64 {
		f, e := nativeDefault().backend.Capture(context.Background(), area)
		if e != nil {
			t.Fatal(e)
		}
		n := 0
		for y := stop.Y; y < stop.Y+stop.H; y++ {
			for x := stop.X; x < stop.X+stop.W; x++ {
				if c := f.Image.RGBAAt(x, y); c.R > 180 && c.G < 75 && c.B < 75 {
					n++
				}
			}
		}
		return float64(n) / float64(stop.W*stop.H)
	}
	time.Sleep(300 * time.Millisecond)
	restore := b.HideForCapture()
	hidden := reds()
	restore()
	if b.ExcludedFromCapture() {
		// The same bar without the exclusion proves that the test can see it.
		b.onThread(func(hwnd uintptr) { procSetWindowDisplayAffinity().Call(hwnd, 0) })
	}
	time.Sleep(300 * time.Millisecond)
	shown := reds()
	b.Close()
	time.Sleep(300 * time.Millisecond)
	without := reds()
	t.Logf("red part of the button area: hidden %.2f, shown %.2f, without the bar %.2f", hidden, shown, without)
	if shown < 0.5 {
		t.Error("the test cannot see the bar even without the exclusion")
	}
	if hidden > without+0.1 {
		t.Error("the bar is in the capture")
	}
}

// TestWinStopHotkey clicks the real Stop button and presses the real stop
// shortcut with injected input: the click must not count, the shortcut must.
func TestWinStopHotkey(t *testing.T) {
	desktopLevel(t, "1", "2")
	g, _ := startInputTest(t)
	b := showBar(t, indicatorOptions{Lang: "en", Hotkey: defaultStopKeys})
	label := b.HotkeyLabel()
	if label == "" {
		t.Fatal("no stop shortcut could be registered")
	}
	ctx := context.Background()
	g.box.bar = b.hwnd
	x, y := b.stopButton()
	r := b.Rect()
	if e := g.Click(ctx, r.X+x, r.Y+y, "left", 1); e != nil {
		t.Fatal(e)
	}
	time.Sleep(200 * time.Millisecond)
	b.notStopped(t, "our own click on Stop")
	if !winForegroundIs(g.box.window) {
		t.Fatal("a click on the bar took the focus away")
	}
	keys := strings.Split(strings.ToLower(label), "+")
	if e := g.KeyChord(ctx, keys); !errors.Is(e, errStopChord) {
		t.Fatalf("the adapter agrees to press the stop shortcut: %v", e)
	}
	strokes, e := vkChord(keys, nil)
	if e != nil {
		t.Fatal(e)
	}
	var in []winKeybdInput
	for _, s := range strokes {
		in = append(in, winKeyEvent(winKey(s.VK, s.Ext), s.Down))
	}
	start := time.Now()
	if e := sendKeys(ctx, in); e != nil {
		t.Fatal(e)
	}
	select {
	case why := <-b.Stopped():
		t.Logf("%s after %v: %s", label, time.Since(start), why)
		if why != "hotkey" {
			t.Errorf("stopped by %q", why)
		}
	case <-time.After(500 * time.Millisecond):
		t.Errorf("%s did not stop anything within 500 ms", label)
	}
}
