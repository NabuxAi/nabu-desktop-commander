package main

import (
	"context"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	procGetCurrentThreadId = requiredProc(kernel32, "GetCurrentThreadId")
	procMessageBoxW        = requiredProc(modUser32, "MessageBoxW")
	procMessageBoxTimeoutW = optionalProc(modUser32, "MessageBoxTimeoutW") // not documented
	procFindWindowExW      = requiredProc(modUser32, "FindWindowExW")
	procGetDlgItem         = requiredProc(modUser32, "GetDlgItem")
	procSetWindowTextW     = requiredProc(modUser32, "SetWindowTextW")
	procEnableWindow       = requiredProc(modUser32, "EnableWindow")
	procIsWindowEnabled    = requiredProc(modUser32, "IsWindowEnabled")
)

const (
	mbYesNo         = 0x4
	mbWarning       = 0x30
	mbSecondDefault = 0x100 // Deny: a stray Enter or Space refuses
	mbSystemModal   = 0x1000
	mbForeground    = 0x10000
	mbTopmost       = 0x40000
	mbRight         = 0x80000
	mbRTLReading    = 0x100000

	idYes     = 6
	idNo      = 7
	idTimeout = 32000

	// promptYesDelay keeps Allow locked at first, so a click or key meant for
	// the window the prompt has just covered cannot approve.
	promptYesDelay = time.Second
)

// osConsent says how this computer can ask for approval ("dialog", "terminal"
// or "none") and, when it cannot, why. Cheap, shows nothing.
func osConsent() (kind, problem string) {
	if e := winMissingError(); e != nil {
		return "none", e.Error()
	}
	if winSessionState() == "no_desktop" {
		return "none", errNoDesktop.Error()
	}
	return "dialog", ""
}

// osConfirm: see confirmSpec for the answers it may give.
func osConfirm(ctx context.Context, c confirmSpec) string {
	winInit()
	if kind, _ := osConsent(); kind == "none" {
		return "unavailable"
	}
	if winSessionState() != "ok" {
		return "protected"
	}
	box := winPlainBox
	if procMessageBoxTimeoutW().Find() == nil {
		box = winTimedBox
	}
	return winConfirm(ctx, c, box)
}

// winBox shows a message box, blocks, and returns the id of the button.
type winBox func(title, body *uint16, flags uint32, limit time.Duration) int

func winTimedBox(title, body *uint16, flags uint32, limit time.Duration) int {
	r, _, _ := procMessageBoxTimeoutW().Call(0, uintptr(unsafe.Pointer(body)), uintptr(unsafe.Pointer(title)), uintptr(flags), 0, uintptr(limit.Milliseconds()))
	return int(int32(r))
}

// winPlainBox has no limit of its own; winTendPrompt closes it.
func winPlainBox(title, body *uint16, flags uint32, _ time.Duration) int {
	r, _, _ := procMessageBoxW().Call(0, uintptr(unsafe.Pointer(body)), uintptr(unsafe.Pointer(title)), uintptr(flags))
	return int(int32(r))
}

// winConfirm runs the box on a thread of its own and turns the button into an
// answer. Whatever is not a Yes in time is a refusal.
func winConfirm(ctx context.Context, c confirmSpec, box winBox) string {
	if ctx.Err() != nil {
		return "timeout"
	}
	defer pauseInput()()
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	if strings.Contains(c.Title+c.Body+c.Yes+c.No, "\x00") {
		return "error" // it would cut the text the user has to judge
	}
	title, body := syscall.StringToUTF16Ptr(c.Title), syscall.StringToUTF16Ptr(c.Body)
	flags := uint32(mbYesNo | mbWarning | mbSecondDefault | mbSystemModal | mbForeground | mbTopmost)
	if c.RTL {
		flags |= mbRight | mbRTLReading
	}
	button, closed := make(chan int, 1), make(chan struct{})
	var unlocked atomic.Bool
	go func() {
		winUIThread()
		defer close(closed)
		thread, _, _ := procGetCurrentThreadId().Call()
		go winTendPrompt(ctx, c, thread, closed, &unlocked)
		button <- box(title, body, flags, c.Timeout)
	}()
	id := idTimeout
	select {
	case id = <-button:
	case <-ctx.Done():
		select { // the prompt is being taken off the screen
		case <-button:
		case <-time.After(2 * time.Second):
		}
	}
	switch {
	case id == idTimeout || ctx.Err() != nil:
		return "timeout"
	case id == idYes && !unlocked.Load():
		return "no" // nobody can have read it; on a busy computer Allow is locked late
	case id == idYes:
		return "yes"
	case id == idNo:
		return "no"
	}
	return "error"
}

// winTendPrompt looks after the box of another thread. It puts our words on
// the buttons, which also removes their one-letter shortcuts: with the
// standard ones, somebody typing a "y" when the prompt appears would approve.
// Only a Yes after it has set unlocked counts. When ctx ends first it presses
// Deny.
func winTendPrompt(ctx context.Context, c confirmSpec, thread uintptr, closed <-chan struct{}, unlocked *atomic.Bool) {
	const wmCommand = 0x0111
	winUIThread()
	wait := func(d time.Duration, also <-chan struct{}) bool { // false when the box is gone
		select {
		case <-closed:
			return false
		case <-also:
		case <-time.After(d):
		}
		return true
	}
	var dialog, yes uintptr
	for ready := false; !ready; {
		if dialog = winThreadDialog(thread, c.Title); dialog != 0 {
			yes, ready = winDressPrompt(dialog, c)
		}
		if !ready && !wait(5*time.Millisecond, nil) {
			return
		}
	}
	if !wait(promptYesDelay, ctx.Done()) {
		return
	}
	if ctx.Err() == nil {
		unlocked.Store(true)
		procEnableWindow().Call(yes, 1)
	}
	select {
	case <-closed:
		return
	case <-ctx.Done():
	}
	for wait(10*time.Millisecond, nil) {
		procPostMessageW().Call(dialog, wmCommand, idNo, 0)
	}
}

// winDressPrompt locks Allow and sets the labels. The box can be found while
// Windows is still building it, so this reports whether it was already
// complete, on screen, and like that.
func winDressPrompt(dialog uintptr, c confirmSpec) (yes uintptr, ready bool) {
	visible, _, _ := procIsWindowVisible().Call(dialog)
	yes, _, _ = procGetDlgItem().Call(dialog, idYes)
	no, _, _ := procGetDlgItem().Call(dialog, idNo)
	ready = visible != 0 && yes != 0 && no != 0
	if on, _, _ := procIsWindowEnabled().Call(yes); on != 0 {
		procEnableWindow().Call(yes, 0)
		ready = false
	}
	for _, b := range []struct {
		hwnd  uintptr
		label string
	}{{yes, c.Yes}, {no, c.No}} {
		if winWindowText(b.hwnd) != b.label {
			procSetWindowTextW().Call(b.hwnd, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(b.label))))
			ready = false
		}
	}
	return yes, ready
}

func winWindowText(hwnd uintptr) string {
	buf := make([]uint16, 1024)
	n, _, _ := procGetWindowTextW().Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf[:n])
}

// winThreadDialog finds the message box a thread has open, or 0.
func winThreadDialog(thread uintptr, title string) uintptr {
	class, name := syscall.StringToUTF16Ptr("#32770"), syscall.StringToUTF16Ptr(title)
	for hwnd := uintptr(0); ; {
		hwnd, _, _ = procFindWindowExW().Call(0, hwnd, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(name)))
		if hwnd == 0 {
			return 0
		}
		if owner, _, _ := procGetWindowThreadProcessId().Call(hwnd, 0); owner == thread {
			return hwnd
		}
	}
}
