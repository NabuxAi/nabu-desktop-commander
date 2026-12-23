//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// Named apart from the variables of the program, which may come to need the
// same calls.
var (
	testProcDestroyWindow         = requiredProc(modUser32, "DestroyWindow")
	testProcGetDlgItem            = requiredProc(modUser32, "GetDlgItem")
	testProcGetAncestor           = requiredProc(modUser32, "GetAncestor")
	testProcGetKeyState           = requiredProc(modUser32, "GetKeyState")
	testProcGetLastInputInfo      = requiredProc(modUser32, "GetLastInputInfo")
	testProcGetTickCount          = requiredProc(kernel32, "GetTickCount")
	testProcIsWindow              = requiredProc(modUser32, "IsWindow")
	testProcLockSetForeground     = requiredProc(modUser32, "LockSetForegroundWindow")
	testProcSendMessageW          = requiredProc(modUser32, "SendMessageW")
	testProcSetFocus              = requiredProc(modUser32, "SetFocus")
	testProcSetForegroundWindow   = requiredProc(modUser32, "SetForegroundWindow")
	testProcSetWindowTextW        = requiredProc(modUser32, "SetWindowTextW")
	testProcSystemParametersInfoW = requiredProc(modUser32, "SystemParametersInfoW")
	testProcUnregisterClassW      = requiredProc(modUser32, "UnregisterClassW")
)

func winRoot(hwnd uintptr) uintptr {
	r, _, _ := testProcGetAncestor().Call(hwnd, 2) // GA_ROOT
	return r
}

// winForegroundIs reports whether the window that receives the keyboard is
// hwnd, or the window hwnd is a part of.
func winForegroundIs(hwnd uintptr) bool {
	root := winRoot(hwnd)
	return root != 0 && winRoot(winForeground()) == root
}

// ---- Is somebody using the computer? ----

const mustBeIdle = 20 * time.Second

// inputWatch tells our own input from that of a person. Windows only gives the
// time of the last input, whoever made it: before our first one it must be old
// enough, and later it must not be newer than our last one.
type inputWatch struct {
	clock  func() (last, now uint32, ok bool) // ms, both wrap around
	sent   bool
	sentAt uint32
	person bool // stays set
}

// desktopWatch is shared by all tests of a run, so that one test does not take
// the input of the test before it for a person.
var desktopWatch = &inputWatch{clock: winLastInput}

func winLastInput() (last, now uint32, ok bool) {
	info := struct{ Size, Time uint32 }{Size: 8}
	r, _, _ := testProcGetLastInputInfo().Call(uintptr(unsafe.Pointer(&info)))
	tick, _, _ := testProcGetTickCount().Call()
	return info.Time, uint32(tick), r != 0
}

// check returns an error when input must not be sent.
func (w *inputWatch) check() error {
	if w == nil {
		return errors.New("refused: nothing watches whether somebody is using the computer")
	}
	last, now, ok := w.clock()
	if !ok {
		return errors.New("refused: Windows does not say when the mouse or keyboard was last used")
	}
	const slack = 200 // ms until our own input is counted
	if w.sent && int32(last-w.sentAt) > slack {
		w.person = true
	}
	if w.person {
		return errors.New("stopped: somebody is using the mouse or keyboard")
	}
	if idle := time.Duration(now-last) * time.Millisecond; !w.sent && idle < mustBeIdle {
		return fmt.Errorf("the mouse or keyboard was used %.0f s ago; this test needs the computer to itself, so leave both alone for %v and start it again", idle.Seconds(), mustBeIdle)
	}
	return nil
}

func (w *inputWatch) noteSent() {
	if _, now, ok := w.clock(); ok {
		w.sent, w.sentAt = true, now
	}
}

func TestWinInputWatch(t *testing.T) {
	var last, now uint32
	ok := true
	watch := func() *inputWatch {
		return &inputWatch{clock: func() (uint32, uint32, bool) { return last, now, ok }}
	}
	for _, base := range []uint32{1000, 1<<32 - 5000} { // the second one wraps around
		w := watch()
		last, now = base, base+19_000
		if w.check() == nil {
			t.Error("started 19 s after the last input")
		}
		now = base + 21_000
		if e := w.check(); e != nil {
			t.Error(e)
		}
		last = now + 15 // our own first input
		now += 16
		w.noteSent()
		now += 3000
		if e := w.check(); e != nil {
			t.Errorf("took our own input for a person: %v", e)
		}
		last = now
		if w.check() == nil {
			t.Error("missed a person")
		}
		w.noteSent()
		if w.check() == nil {
			t.Error("went on after a person had come back")
		}
	}
	if (*inputWatch)(nil).check() == nil {
		t.Error("sends without watching")
	}
	last, now, ok = 0, 1<<30, false
	if watch().check() == nil {
		t.Error("sends although Windows gives no answer")
	}
	if l, n, ok := winLastInput(); !ok || int32(n-l) < 0 {
		t.Errorf("last input %d, now %d, %v", l, n, ok)
	}
}

// ---- The window that receives the input ----

// winTestBox is a window of the test's own, over the middle half of the
// primary display, with one text box. The test types into this and nothing
// else: every input first asks ownsPoint or ownsKeyboard, and the watch.
type winTestBox struct {
	window, edit uintptr
	area         screenRect
	done         chan struct{}
	watch        *inputWatch
	sent         bool    // something went out
	bar          uintptr // an indicator that may be clicked as well, or 0
	anywhere     bool    // the Start menu is open: do not ask who receives the input
}

// startInputTest prepares a test that sends real input. It ends the test,
// with nothing sent, unless nobody has used the computer for a while and the
// test window is in front. unguard is for the Start menu only.
func startInputTest(t *testing.T) (g boxBackend, unguard func()) {
	t.Helper()
	if sysNative() == nil {
		t.Fatal("unset NABU_WIN_INPUT: this test is about the native adapter")
	}
	if e := winSessionCheck(); e != nil {
		t.Fatal(e)
	}
	if e := desktopWatch.check(); e != nil {
		t.Fatalf("nothing was sent: %v", e)
	}
	ctx, adapter := context.Background(), nativeDefault().backend
	x, y, e := adapter.CursorPos()
	if e != nil {
		t.Fatal(e)
	}
	box := openWinTestBox(t, true)
	box.watch = desktopWatch
	box.guardSend(t)
	t.Cleanup(func() {
		if e := adapter.ReleaseAll(ctx); e != nil {
			t.Errorf("letting go of keys and buttons: %v", e)
		}
		if !box.sent {
			return
		}
		if e := box.watch.check(); e != nil {
			t.Logf("the pointer is not put back: %v", e)
		} else if e := adapter.MoveTo(ctx, x, y); e != nil {
			t.Errorf("putting the pointer back: %v", e)
		}
	})
	if e := box.comeForward(t); e != nil {
		t.Fatalf("nothing was sent: %v", e)
	}
	holdFront(t)
	return boxBackend{adapter, box}, func() { box.anywhere = true }
}

// holdFront keeps other programs from coming to the front between the last
// check and the input. Windows ends that by itself when Alt is pressed or
// another window is clicked.
func holdFront(t *testing.T) {
	if r, _, e := testProcLockSetForeground().Call(1); r == 0 { // LSFW_LOCK
		t.Logf("other programs can still come to the front: %v", e)
	}
	t.Cleanup(freeFront)
}

func freeFront() { testProcLockSetForeground().Call(2) } // LSFW_UNLOCK

// comeForward activates the window without any input. Windows can refuse that
// to a program in the background until nobody has used the computer for the
// "foreground lock" time, so it tries again after that.
func (b *winTestBox) comeForward(t *testing.T) error {
	testProcSetForegroundWindow().Call(b.window)
	if b.ownsKeyboard() {
		return nil
	}
	const getForegroundLockTimeout = 0x2000
	var ms uint32
	testProcSystemParametersInfoW().Call(getForegroundLockTimeout, 0, uintptr(unsafe.Pointer(&ms)), 0)
	t.Logf("Windows keeps the test window in the background until nobody has used the computer for %d s; waiting", ms/1000)
	for end := time.Now().Add(5 * time.Minute); time.Now().Before(end); time.Sleep(250 * time.Millisecond) {
		if e := b.watch.check(); e != nil {
			return e
		}
		if last, now, ok := b.watch.clock(); ok && now-last > ms+1000 {
			break
		}
	}
	testProcSetForegroundWindow().Call(b.window)
	if !b.ownsKeyboard() {
		return errors.New("Windows does not let the test window come to the front")
	}
	return b.watch.check()
}

const winTestBoxClass = "NabuPilotTestBox"

var winTestBoxProc = sync.OnceValue(func() uintptr {
	return syscall.NewCallback(func(hwnd, msg, wp, lp uintptr) uintptr {
		const wmDestroy, wmSetFocus, gwChildID = 0x0002, 0x0007, 1
		switch msg {
		case wmDestroy:
			procPostQuitMessage().Call(0)
			return 0
		case wmSetFocus:
			edit, _, _ := testProcGetDlgItem().Call(hwnd, gwChildID)
			testProcSetFocus().Call(edit)
			return 0
		}
		r, _, _ := procDefWindowProcW().Call(hwnd, msg, wp, lp)
		return r
	})
})

// openWinTestBox opens the window without activating it. With visible false it
// never appears on screen, which is enough to test the helper itself.
func openWinTestBox(t *testing.T, visible bool) *winTestBox {
	t.Helper()
	d, e := nativeDefault().primary()
	if e != nil {
		t.Fatal(e)
	}
	r := d.Rect
	box := &winTestBox{done: make(chan struct{}), area: screenRect{r.X + r.W/4, r.Y + r.H/4, r.W / 2, r.H / 2}}
	ready := make(chan error, 1)
	go box.run(visible, ready)
	select {
	case e := <-ready:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the test window did not appear within 2 s")
	}
	t.Cleanup(func() {
		procPostMessageW().Call(box.window, 0x0010, 0, 0) // WM_CLOSE
		select {
		case <-box.done:
		case <-time.After(5 * time.Second):
			t.Error("the test window did not close")
		}
	})
	return box
}

// run owns the window: Windows delivers its messages to the creating thread.
func (b *winTestBox) run(visible bool, ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(b.done)
	const (
		wsPopup, wsChild, wsVisible, wsVScroll = 0x80000000, 0x40000000, 0x10000000, 0x00200000
		wsExTopmost                            = 0x00000008
		esMultiline, esAutoVScroll, esWantRet  = 0x0004, 0x0040, 0x1000
		wmKeyDown, emSetSel                    = 0x0100, 0x00B1
	)
	inst, _, _ := procGetModuleHandleW().Call(0)
	class, title := syscall.StringToUTF16Ptr(winTestBoxClass), syscall.StringToUTF16Ptr("Nabu pilot test")
	wc := winWndClass{WndProc: winTestBoxProc(), Instance: inst, ClassName: class}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if r, _, e := procRegisterClassExW().Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		ready <- fmt.Errorf("test window class: %v", e)
		return
	}
	defer testProcUnregisterClassW().Call(uintptr(unsafe.Pointer(class)), inst)
	a := b.area
	var e error
	b.window, _, e = procCreateWindowExW().Call(wsExTopmost, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)), wsPopup,
		uintptr(a.X), uintptr(a.Y), uintptr(a.W), uintptr(a.H), 0, 0, inst, 0)
	if b.window == 0 {
		ready <- fmt.Errorf("test window: %v", e)
		return
	}
	b.edit, _, e = procCreateWindowExW().Call(0, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("EDIT"))), 0,
		wsChild|wsVisible|wsVScroll|esMultiline|esAutoVScroll|esWantRet, 0, 0, uintptr(a.W), uintptr(a.H), b.window, 1, inst, 0)
	if b.edit == 0 {
		testProcDestroyWindow().Call(b.window)
		ready <- fmt.Errorf("test text box: %v", e)
		return
	}
	if visible {
		procShowWindow().Call(b.window, 4) // SW_SHOWNOACTIVATE: the first click activates it
	}
	ready <- nil
	var m winMsg
	for {
		if r, _, _ := procGetMessageW().Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(r) <= 0 {
			return
		}
		// A plain multi-line EDIT has no Ctrl+A of its own; Notepad adds it the
		// same way.
		if m.Message == wmKeyDown && m.WParam == 'A' {
			if ctrl, _, _ := testProcGetKeyState().Call(vkControl); ctrl&0x8000 != 0 {
				testProcSendMessageW().Call(b.edit, emSetSel, 0, ^uintptr(0))
				continue
			}
		}
		procTranslateMessage().Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW().Call(uintptr(unsafe.Pointer(&m)))
	}
}

func (b *winTestBox) alive() bool {
	r, _, _ := testProcIsWindow().Call(b.window)
	return r != 0
}

func (b *winTestBox) text() string {
	buf := make([]uint16, 8192)
	n, _, _ := procGetWindowTextW().Call(b.edit, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf[:n])
}

// waitText gives the box time to handle what was sent.
func (b *winTestBox) waitText(want string) (got string, ok bool) {
	for end := time.Now().Add(2 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if got = b.text(); got == want {
			return got, true
		}
		if time.Now().After(end) {
			return got, false
		}
	}
}

// ownsPoint reports whether a click at a screen point lands in the test window
// or on the indicator under test.
func (b *winTestBox) ownsPoint(x, y int) bool {
	hit := winRoot(winWindowAt(x, y))
	return b.alive() && hit != 0 && (hit == b.window || hit == b.bar)
}

// ownsKeyboard reports whether typed keys land in the test window. It waits a
// moment because activation follows a click with a short delay.
func (b *winTestBox) ownsKeyboard() bool {
	for i := 0; i < 25; i++ {
		if b.alive() && winForegroundIs(b.window) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

var errNotTestWindow = errors.New("refused: the input would not go to the test window")

// boxBackend is the real adapter behind a guard: it refuses every click and
// key that would reach any window but the test's own, and everything once
// somebody is using the computer.
type boxBackend struct {
	nativeBackend
	box *winTestBox
}

func (g boxBackend) allow(owned bool) error {
	if e := g.box.watch.check(); e != nil {
		return e
	}
	if !owned {
		return errNotTestWindow
	}
	return nil
}

func (g boxBackend) Click(ctx context.Context, x, y int, button string, count int) error {
	if e := g.allow(g.box.ownsPoint(x, y)); e != nil {
		return e
	}
	return g.nativeBackend.Click(ctx, x, y, button, count)
}

func (g boxBackend) Drag(ctx context.Context, x1, y1, x2, y2 int, button string) error {
	if e := g.allow(g.box.ownsPoint(x1, y1) && g.box.ownsPoint(x2, y2)); e != nil {
		return e
	}
	return g.nativeBackend.Drag(ctx, x1, y1, x2, y2, button)
}

func (g boxBackend) Scroll(ctx context.Context, x, y, dx, dy int) error {
	if e := g.allow(g.box.ownsPoint(x, y)); e != nil {
		return e
	}
	return g.nativeBackend.Scroll(ctx, x, y, dx, dy)
}

func (g boxBackend) TypeText(ctx context.Context, text string) error {
	if e := g.allow(g.box.ownsKeyboard()); e != nil {
		return e
	}
	return g.nativeBackend.TypeText(ctx, text)
}

func (g boxBackend) KeyChord(ctx context.Context, keys []string) error {
	if e := g.allow(g.box.ownsKeyboard()); e != nil {
		return e
	}
	return g.nativeBackend.KeyChord(ctx, keys)
}

// guardSend checks again at the moment each batch goes out, because another
// window can come to the front, or somebody can sit down, halfway through a
// text.
func (b *winTestBox) guardSend(t *testing.T) {
	send := winSys.send
	winSys.send = func(events unsafe.Pointer, n int) int {
		if e := b.mayReceive(events, n); e != nil {
			t.Logf("input held back: %v", e)
			return 0
		}
		b.sent = true
		n = send(events, n)
		b.watch.noteSent()
		return n
	}
	t.Cleanup(func() { winSys.send = send })
}

// mayReceive judges every event of a batch. Only a batch that lets go and does
// nothing else always passes.
func (b *winTestBox) mayReceive(events unsafe.Pointer, n int) error {
	letsGo, owned, moved := true, true, false
	for i := range n {
		ev := unsafe.Add(events, i*inputSize)
		if *(*uint32)(ev) == inputKeyboard {
			if (*winKeybdInput)(ev).Flags&keyUp == 0 {
				letsGo = false
				owned = owned && b.alive() && winForegroundIs(b.window)
			}
			continue
		}
		flags := (*winMouseInput)(ev).Flags
		letsGo = letsGo && flags&^(mouseDowns<<1) == 0
		moved = moved || flags&mouseMove != 0
		if flags&(mouseDowns|mouseWheel|mouseHWheel) != 0 {
			x, y, ok := winSys.cursor()
			owned = owned && ok && !moved && b.ownsPoint(x, y) // after a move it lands somewhere else
		}
		if flags&(mouseWheel|mouseHWheel) != 0 { // Windows can be set to scroll the window in front
			owned = owned && winForegroundIs(b.window)
		}
	}
	if letsGo {
		return nil
	}
	if e := b.watch.check(); e != nil {
		return e
	}
	if !owned && !b.anywhere {
		return errNotTestWindow
	}
	return nil
}

// TestWinTestBoxGuard checks the guard with a window that is never shown: it
// is not in front and under no point, so nothing may be sent.
func TestWinTestBoxGuard(t *testing.T) {
	needScreen(t)
	f := newFakeWin(t) // even a broken guard cannot reach the real desktop
	box := openWinTestBox(t, false)
	if winForegroundIs(box.window) || winForegroundIs(box.edit) || winForegroundIs(0) {
		t.Error("a hidden window counts as the foreground window")
	}
	if front := winForeground(); front != 0 && !winForegroundIs(front) {
		t.Error("the foreground window is not recognised as such")
	}
	if winRoot(box.edit) != box.window || !box.alive() {
		t.Error("the text box does not belong to the test window")
	}
	g, ctx := boxBackend{winBackend{}, box}, context.Background()
	x, y := box.area.X+10, box.area.Y+10
	last, now := uint32(0), uint32(time.Hour/time.Millisecond) // nobody is there
	box.watch = &inputWatch{clock: func() (uint32, uint32, bool) { return last, now, true }}
	f.refused("click", g.Click(ctx, x, y, "left", 1), errNotTestWindow)
	f.refused("drag", g.Drag(ctx, x, y, x+50, y, "left"), errNotTestWindow)
	f.refused("scroll", g.Scroll(ctx, x, y, 0, 1), errNotTestWindow)
	f.refused("type", g.TypeText(ctx, "x"), errNotTestWindow)
	f.refused("key", g.KeyChord(ctx, []string{"ctrl", "a"}), errNotTestWindow)

	box.guardSend(t)
	f.refused("a batch of text", winBackend{}.TypeText(ctx, "x"), errInputBlocked)
	f.refused("a mouse button", sendMouse(ctx, []winMouseInput{winMouseEvent(mouseLeftDown, 0)}), errInputBlocked)
	f.refused("a wheel turn", sendMouse(ctx, []winMouseInput{winMouseEvent(mouseWheel, wheelDelta)}), errInputBlocked)
	f.want("a move", sendMouse(ctx, []winMouseInput{winMoveEvent(5, 5)}), "move 5,5")
	k := winKey('A', false)
	f.want("letting go", sendKeys(ctx, []winKeybdInput{winKeyEvent(k, false)}), "-41")
	f.refused("a key after letting go", sendKeys(ctx, []winKeybdInput{winKeyEvent(k, false), winKeyEvent(k, true)}), errInputBlocked)
	f.refused("a button after letting go", sendMouse(ctx, []winMouseInput{winMouseEvent(mouseLeftDown<<1, 0), winMouseEvent(mouseLeftDown, 0)}), errInputBlocked)
	f.refused("a button after a move", sendMouse(ctx, []winMouseInput{winMoveEvent(5, 5), winMouseEvent(mouseLeftDown, 0)}), errInputBlocked)

	now += 1000
	last = now // somebody comes back
	person := box.watch.check()
	if person == nil {
		t.Error("the test would go on under the hands of a person")
	}
	for name, e := range map[string]error{
		"click": g.Click(ctx, x, y, "left", 1), "drag": g.Drag(ctx, x, y, x+50, y, "left"), "scroll": g.Scroll(ctx, x, y, 0, 1),
		"type": g.TypeText(ctx, "x"), "key": g.KeyChord(ctx, []string{"a"}),
	} {
		if e == nil || e.Error() != person.Error() {
			t.Errorf("%s with a person there: %v", name, e)
		}
	}
	f.refused("a move with a person there", sendMouse(ctx, []winMouseInput{winMoveEvent(6, 6)}), errInputBlocked)
	f.want("letting go with a person there", sendMouse(ctx, []winMouseInput{winMouseEvent(mouseLeftDown<<1, 0)}), "button 0x4")

	const want = "سلام\r\nx 😀"
	testProcSetWindowTextW().Call(box.edit, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(want))))
	if got, ok := box.waitText(want); !ok {
		t.Errorf("the text box holds %q", got)
	}
}
