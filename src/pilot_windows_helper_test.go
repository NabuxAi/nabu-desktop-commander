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
	testProcDestroyWindow    = requiredProc(modUser32, "DestroyWindow")
	testProcGetDlgItem       = requiredProc(modUser32, "GetDlgItem")
	testProcGetAncestor      = requiredProc(modUser32, "GetAncestor")
	testProcGetKeyState      = requiredProc(modUser32, "GetKeyState")
	testProcIsWindow         = requiredProc(modUser32, "IsWindow")
	testProcSendMessageW     = requiredProc(modUser32, "SendMessageW")
	testProcSetFocus         = requiredProc(modUser32, "SetFocus")
	testProcSetWindowTextW   = requiredProc(modUser32, "SetWindowTextW")
	testProcUnregisterClassW = requiredProc(modUser32, "UnregisterClassW")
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

// winTestBox is a window of the test's own, over the middle half of the
// primary display, with one text box. The test types into this and nothing
// else: every input first asks ownsPoint or ownsKeyboard.
type winTestBox struct {
	window, edit uintptr
	area         screenRect
	done         chan struct{}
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

// ownsPoint reports whether a click at a screen point lands in the test window.
func (b *winTestBox) ownsPoint(x, y int) bool {
	return b.alive() && winRoot(winWindowAt(x, y)) == b.window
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
// key that would reach any window but the test's own.
type boxBackend struct {
	nativeBackend
	box *winTestBox
}

func (g boxBackend) Click(ctx context.Context, x, y int, button string, count int) error {
	if !g.box.ownsPoint(x, y) {
		return errNotTestWindow
	}
	return g.nativeBackend.Click(ctx, x, y, button, count)
}

func (g boxBackend) Drag(ctx context.Context, x1, y1, x2, y2 int, button string) error {
	if !g.box.ownsPoint(x1, y1) || !g.box.ownsPoint(x2, y2) {
		return errNotTestWindow
	}
	return g.nativeBackend.Drag(ctx, x1, y1, x2, y2, button)
}

func (g boxBackend) Scroll(ctx context.Context, x, y, dx, dy int) error {
	if !g.box.ownsPoint(x, y) {
		return errNotTestWindow
	}
	return g.nativeBackend.Scroll(ctx, x, y, dx, dy)
}

func (g boxBackend) TypeText(ctx context.Context, text string) error {
	if !g.box.ownsKeyboard() {
		return errNotTestWindow
	}
	return g.nativeBackend.TypeText(ctx, text)
}

func (g boxBackend) KeyChord(ctx context.Context, keys []string) error {
	if !g.box.ownsKeyboard() {
		return errNotTestWindow
	}
	return g.nativeBackend.KeyChord(ctx, keys)
}

// guardSend checks the target again at the moment each batch goes out, because
// another window can come to the front halfway through a text. Letting go and
// moving the pointer always pass. The returned function ends the guard early.
func (b *winTestBox) guardSend(t *testing.T) (off func()) {
	send := winSys.send
	winSys.send = func(events unsafe.Pointer, n int) int {
		if !b.mayReceive(events) {
			return 0
		}
		return send(events, n)
	}
	off = func() { winSys.send = send }
	t.Cleanup(off)
	return off
}

func (b *winTestBox) mayReceive(events unsafe.Pointer) bool {
	if *(*uint32)(events) == inputKeyboard {
		return (*winKeybdInput)(events).Flags&keyUp != 0 || b.alive() && winForegroundIs(b.window)
	}
	if (*winMouseInput)(events).Flags&(mouseDowns|mouseWheel|mouseHWheel) == 0 {
		return true
	}
	x, y, ok := winSys.cursor()
	return ok && b.ownsPoint(x, y)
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
	f.refused("click", g.Click(ctx, x, y, "left", 1), errNotTestWindow)
	f.refused("drag", g.Drag(ctx, x, y, x+50, y, "left"), errNotTestWindow)
	f.refused("scroll", g.Scroll(ctx, x, y, 0, 1), errNotTestWindow)
	f.refused("type", g.TypeText(ctx, "x"), errNotTestWindow)
	f.refused("key", g.KeyChord(ctx, []string{"ctrl", "a"}), errNotTestWindow)

	box.guardSend(t)
	f.refused("a batch of text", winBackend{}.TypeText(ctx, "x"), errInputBlocked)
	f.refused("a mouse button", sendMouse(ctx, []winMouseInput{winMouseEvent(mouseLeftDown, 0)}), errInputBlocked)
	f.refused("a wheel turn", sendMouse(ctx, []winMouseInput{winMouseEvent(mouseWheel, wheelDelta)}), errInputBlocked)
	f.want("letting go", sendKeys(ctx, []winKeybdInput{winKeyEvent(winKey('A', false), false)}), "-41")

	const want = "سلام\r\nx 😀"
	testProcSetWindowTextW().Call(box.edit, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(want))))
	if got, ok := box.waitText(want); !ok {
		t.Errorf("the text box holds %q", got)
	}
}
