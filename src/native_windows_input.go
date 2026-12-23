//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
	"unsafe"
)

// ---- INPUT, as Windows lays it out on 64-bit ----

const (
	inputMouse    = 0
	inputKeyboard = 1
	inputSize     = 40

	mouseMove        = 0x0001
	mouseLeftDown    = 0x0002
	mouseRightDown   = 0x0008
	mouseMiddleDown  = 0x0020
	mouseWheel       = 0x0800
	mouseHWheel      = 0x1000
	mouseVirtualDesk = 0x4000
	mouseAbsolute    = 0x8000
	mouseDowns       = mouseLeftDown | mouseRightDown | mouseMiddleDown // each up flag is its down flag << 1

	keyExtended = 0x0001
	keyUp       = 0x0002
	keyUnicode  = 0x0004

	wheelDelta = 120
	maxNotches = 50

	// nabuInputTag ("NABU") marks every event we inject, so the indicator can
	// tell its own clicks from the user's.
	nabuInputTag = 0x4E414255
)

type winMouseInput struct {
	Type      uint32
	_         uint32 // padding before the union
	Dx, Dy    int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	_         uint32 // padding before ULONG_PTR
	ExtraInfo uintptr
}

type winKeybdInput struct {
	Type      uint32
	_         uint32
	Vk        uint16
	Scan      uint16
	Flags     uint32
	Time      uint32
	_         uint32
	ExtraInfo uintptr
	_         [8]byte // the union is as large as MOUSEINPUT
}

// These fail to compile on any GOARCH where the layout is not 40 bytes.
var (
	_ [inputSize - unsafe.Sizeof(winMouseInput{})]byte
	_ [unsafe.Sizeof(winMouseInput{}) - inputSize]byte
	_ [inputSize - unsafe.Sizeof(winKeybdInput{})]byte
	_ [unsafe.Sizeof(winKeybdInput{}) - inputSize]byte
)

// winSyscalls are the calls that touch the real pointer and keyboard.
type winSyscalls struct {
	send      func(events unsafe.Pointer, n int) int // how many events went in
	cursor    func() (x, y int, ok bool)
	setCursor func(x, y int)
	keyIsDown func(vk uint16) bool
	metric    func(index int) int
	session   func() error
	elevated  func(hwnd uintptr) bool
	windowAt  func(x, y int) uintptr
}

// Tests replace winSys to run every sequence without sending input.
var winSys = winSyscalls{
	send: func(events unsafe.Pointer, n int) int {
		r, _, _ := procSendInput().Call(uintptr(n), uintptr(events), inputSize)
		return int(uint32(r))
	},
	cursor: func() (int, int, bool) {
		var p winPoint
		r, _, _ := procGetCursorPos().Call(uintptr(unsafe.Pointer(&p)))
		return int(p.X), int(p.Y), r != 0
	},
	setCursor: func(x, y int) { procSetCursorPos().Call(uintptr(x), uintptr(y)) },
	keyIsDown: func(vk uint16) bool {
		r, _, _ := procGetAsyncKeyState().Call(uintptr(vk))
		return r&0x8000 != 0
	},
	metric:   winMetric,
	session:  winSessionCheck,
	elevated: winWindowElevated,
	windowAt: winWindowAt,
}

// ---- Sending, and what we still hold down ----

// winKeyID identifies a key we pressed: the event without its "up" flag.
type winKeyID struct {
	Vk, Scan uint16
	Flags    uint32
}

// winHeld records what went down and has not come up. Its lock also keeps
// batches from different goroutines apart.
var winHeld struct {
	sync.Mutex
	keys    []winKeyID // in the order they were pressed
	buttons uint32     // mouse*Down flags
	mods    []winKeyID // modifiers of our last shortcut
	modsAt  time.Time
}

// winMaySend is checked under the lock, so nothing goes down after ReleaseAll
// has run for a cancelled context.
func winMaySend(ctx context.Context) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	if e := inputGate(); e != nil {
		return e
	}
	return winSys.session()
}

// sendMouse and sendKeys insert one batch that no other input can split. When
// Windows takes only part of it, whatever stayed down is lifted again.
func sendMouse(ctx context.Context, in []winMouseInput) error {
	winHeld.Lock()
	defer winHeld.Unlock()
	if e := winMaySend(ctx); e != nil {
		return e
	}
	return winPushMouse(in)
}

func sendKeys(ctx context.Context, in []winKeybdInput) error {
	winHeld.Lock()
	defer winHeld.Unlock()
	if e := winMaySend(ctx); e != nil {
		return e
	}
	return winPushKeys(in)
}

// The caller holds winHeld in the functions below.

func winPushMouse(in []winMouseInput) error {
	if len(in) == 0 {
		return nil
	}
	n := winSys.send(unsafe.Pointer(&in[0]), len(in))
	for _, ev := range in[:min(n, len(in))] {
		winHeld.buttons |= ev.Flags & mouseDowns
		winHeld.buttons &^= ev.Flags >> 1 & mouseDowns
	}
	if n != len(in) {
		winLift()
		return errInputBlocked
	}
	return nil
}

func winPushKeys(in []winKeybdInput) error {
	if len(in) == 0 {
		return nil
	}
	n := winSys.send(unsafe.Pointer(&in[0]), len(in))
	for _, ev := range in[:min(n, len(in))] {
		id := winKeyID{ev.Vk, ev.Scan, ev.Flags &^ keyUp}
		winHeld.keys = slices.DeleteFunc(winHeld.keys, func(k winKeyID) bool { return k == id })
		if ev.Flags&keyUp == 0 {
			winHeld.keys = append(winHeld.keys, id)
		}
	}
	if n != len(in) {
		winLift()
		return errInputBlocked
	}
	return nil
}

// winLift sends the "up" of everything we hold and reports whether nothing is
// left. It ignores the input gate and the session state: letting go is always
// allowed. What Windows refuses stays recorded for the next try.
func winLift() bool {
	for len(winHeld.keys) > 0 {
		last := len(winHeld.keys) - 1
		ev := winKeyEvent(winHeld.keys[last], false)
		if winSys.send(unsafe.Pointer(&ev), 1) != 1 {
			return false
		}
		winHeld.keys = winHeld.keys[:last]
	}
	for _, down := range []uint32{mouseLeftDown, mouseRightDown, mouseMiddleDown} {
		if winHeld.buttons&down == 0 {
			continue
		}
		ev := winMouseEvent(down<<1, 0)
		if winSys.send(unsafe.Pointer(&ev), 1) != 1 {
			return false
		}
		winHeld.buttons &^= down
	}
	return true
}

func winMouseEvent(flags, data uint32) winMouseInput {
	return winMouseInput{Type: inputMouse, Flags: flags, MouseData: data, ExtraInfo: nabuInputTag}
}

func winKeyEvent(k winKeyID, down bool) winKeybdInput {
	flags := k.Flags
	if !down {
		flags |= keyUp
	}
	return winKeybdInput{Type: inputKeyboard, Vk: k.Vk, Scan: k.Scan, Flags: flags, ExtraInfo: nabuInputTag}
}

// winKey is a real key with its scan code, for programs that read that.
func winKey(vk uint16, ext bool) winKeyID {
	scan, _, _ := procMapVirtualKeyW().Call(uintptr(vk), 0)
	k := winKeyID{Vk: vk, Scan: uint16(scan)}
	if ext {
		k.Flags = keyExtended
	}
	return k
}

// winRelease lifts everything after a press, whatever happened to the context.
func winRelease() error {
	winHeld.Lock()
	defer winHeld.Unlock()
	if !winLift() {
		return errInputBlocked
	}
	return nil
}

// ReleaseAll is the clean-up after a cancelled step, so it runs even when its
// context has ended. It tries for at most 200 ms.
func (winBackend) ReleaseAll(context.Context) error {
	winHeld.Lock()
	defer winHeld.Unlock()
	// A modifier of our last shortcut can still count as down if another
	// program swallowed its "up". Keys the user holds are not ours to lift.
	if time.Since(winHeld.modsAt) < time.Second {
		for _, k := range winHeld.mods {
			if !slices.Contains(winHeld.keys, k) && winSys.keyIsDown(k.Vk) {
				winHeld.keys = append(winHeld.keys, k)
			}
		}
	}
	winHeld.mods = nil
	for end := time.Now().Add(200 * time.Millisecond); !winLift(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			return errInputBlocked
		}
	}
	return nil
}

// ---- Mouse ----

func (winBackend) CursorPos() (x, y int, err error) {
	if e := winMissingError(); e != nil {
		return 0, 0, e
	}
	x, y, ok := winSys.cursor()
	if !ok {
		return 0, 0, errProtected
	}
	return x, y, nil
}

func winMoveEvent(x, y int) winMouseInput {
	v := winVirtual()
	ev := winMouseEvent(mouseMove|mouseAbsolute|mouseVirtualDesk, 0)
	ev.Dx, ev.Dy = winNorm(x, v.X, v.W), winNorm(y, v.Y, v.H)
	return ev
}

func winOnScreen(x, y int) error {
	if e := winMissingError(); e != nil {
		return e
	}
	if v := winVirtual(); !v.contains(x, y) {
		return fmt.Errorf("the point %d,%d is outside the screen", x, y)
	}
	return nil
}

// winCursorAt waits a moment for the pointer to arrive.
func winCursorAt(x, y int) bool {
	for i := 0; ; i++ {
		if cx, cy, ok := winSys.cursor(); ok && cx == x && cy == y {
			return true
		}
		if i == 4 {
			return false
		}
		time.Sleep(3 * time.Millisecond)
	}
}

// MoveTo is absolute, because pointer speed settings change relative motion,
// and checks where the pointer ended up.
func (winBackend) MoveTo(ctx context.Context, x, y int) error {
	if e := winOnScreen(x, y); e != nil {
		return e
	}
	if e := sendMouse(ctx, []winMouseInput{winMoveEvent(x, y)}); e != nil {
		return e
	}
	if winCursorAt(x, y) {
		return nil
	}
	if e := winMaySend(ctx); e != nil {
		return e
	}
	winSys.setCursor(x, y)
	if winCursorAt(x, y) {
		return nil
	}
	return errCursorBlocked
}

// winButton returns the "down" flag. "left" always means the primary button,
// also when the user has swapped them.
func winButton(name string) (uint32, error) {
	swapped := winSys.metric(smSwapButton) != 0
	switch {
	case name == "middle":
		return mouseMiddleDown, nil
	case name == "left" && !swapped, name == "right" && swapped:
		return mouseLeftDown, nil
	case name == "right", name == "left":
		return mouseRightDown, nil
	}
	return 0, fmt.Errorf("unknown mouse button %q", name)
}

// winPointerTarget refuses a click Windows would drop without telling us.
func winPointerTarget(ctx context.Context, x, y int) error {
	if e := winMaySend(ctx); e != nil {
		return e
	}
	if e := winOnScreen(x, y); e != nil {
		return e
	}
	if winSys.elevated(winForeground()) || winSys.elevated(winSys.windowAt(x, y)) {
		return errElevated
	}
	return nil
}

func (b winBackend) Click(ctx context.Context, x, y int, button string, count int) error {
	if count < 1 || count > 3 {
		return errors.New("click count must be 1-3")
	}
	if e := winPointerTarget(ctx, x, y); e != nil {
		return e
	}
	down, e := winButton(button)
	if e != nil {
		return e
	}
	if e = b.MoveTo(ctx, x, y); e != nil {
		return e
	}
	ms, _, _ := procGetDoubleClickTime().Call()
	gap := min(time.Duration(ms)*time.Millisecond/4, 80*time.Millisecond)
	wait := 30 * time.Millisecond
	for ; count > 0; count-- {
		if e = sleepCtx(ctx, wait); e != nil {
			return e
		}
		if e = sendMouse(ctx, []winMouseInput{winMouseEvent(down, 0)}); e != nil {
			return e
		}
		time.Sleep(25 * time.Millisecond)
		if e = winRelease(); e != nil {
			return e
		}
		wait = gap
	}
	return nil
}

func (b winBackend) Drag(ctx context.Context, x1, y1, x2, y2 int, button string) (err error) {
	if e := winPointerTarget(ctx, x1, y1); e != nil {
		return e
	}
	if e := winPointerTarget(ctx, x2, y2); e != nil {
		return e
	}
	down, e := winButton(button)
	if e != nil {
		return e
	}
	if e = b.MoveTo(ctx, x1, y1); e != nil {
		return e
	}
	if e = sendMouse(ctx, []winMouseInput{winMouseEvent(down, 0)}); e != nil {
		return e
	}
	defer func() {
		if e := winRelease(); err == nil {
			err = e
		}
	}()
	if e = sleepCtx(ctx, 60*time.Millisecond); e != nil {
		return e
	}
	threshold := max(winSys.metric(smCXDrag), winSys.metric(smCYDrag)) + 1
	for _, p := range dragPath(x1, y1, x2, y2, threshold, 24) {
		if e = sendMouse(ctx, []winMouseInput{winMoveEvent(p[0], p[1])}); e != nil {
			return e
		}
		if e = sleepCtx(ctx, 10*time.Millisecond); e != nil {
			return e
		}
	}
	if e = b.MoveTo(ctx, x2, y2); e != nil {
		return e
	}
	return sleepCtx(ctx, 60*time.Millisecond)
}

func (b winBackend) Scroll(ctx context.Context, x, y, dx, dy int) error {
	if (dx == 0 && dy == 0) || max(dx, -dx, dy, -dy) > maxNotches {
		return fmt.Errorf("scroll needs 1-%d notches", maxNotches)
	}
	if e := winPointerTarget(ctx, x, y); e != nil {
		return e
	}
	if e := b.MoveTo(ctx, x, y); e != nil {
		return e
	}
	turn := func(flag uint32, notches, delta int) error { // delta: wheel data of one positive notch
		if notches < 0 {
			notches, delta = -notches, -delta
		}
		for ; notches > 0; notches-- {
			if e := sendMouse(ctx, []winMouseInput{winMouseEvent(flag, uint32(int32(delta)))}); e != nil {
				return e
			}
			if e := sleepCtx(ctx, 10*time.Millisecond); e != nil {
				return e
			}
		}
		return nil
	}
	if e := turn(mouseWheel, dy, -wheelDelta); e != nil {
		return e
	}
	return turn(mouseHWheel, dx, wheelDelta)
}

// ---- Keyboard ----

// winKeyboardReady refuses keys Windows would drop silently, and waits for the
// user to let go of a modifier that would turn our keys into shortcuts.
func winKeyboardReady(ctx context.Context) error {
	if e := winMaySend(ctx); e != nil {
		return e
	}
	if winSys.elevated(winForeground()) {
		return errElevated
	}
	for end := time.Now().Add(500 * time.Millisecond); ; {
		if !slices.ContainsFunc([]uint16{vkControl, vkAlt, vkWin, vkRightWin}, winSys.keyIsDown) {
			return nil
		}
		if time.Now().After(end) {
			return errModifierHeld
		}
		if e := sleepCtx(ctx, 20*time.Millisecond); e != nil {
			return e
		}
	}
}

// TypeText sends characters, not keys, so the result is the same under every
// keyboard layout.
func (winBackend) TypeText(ctx context.Context, text string) error {
	plan, e := typePlan(text)
	if e != nil {
		return e
	}
	for i, chunk := range typeChunks(plan, 24) {
		if i > 0 {
			if e = sleepCtx(ctx, 10*time.Millisecond); e != nil {
				return e
			}
		}
		if e = winKeyboardReady(ctx); e != nil {
			return e
		}
		var in []winKeybdInput
		for _, s := range chunk {
			k := winKeyID{Scan: s.Unit, Flags: keyUnicode}
			if s.VK != 0 {
				k = winKey(s.VK, false)
			}
			in = append(in, winKeyEvent(k, true), winKeyEvent(k, false))
		}
		if e = sendKeys(ctx, in); e != nil {
			return e
		}
	}
	return nil
}

func (b winBackend) KeyChord(ctx context.Context, keys []string) error {
	if text, ok := chordText(keys); ok {
		return b.TypeText(ctx, text)
	}
	strokes, e := vkChord(keys, stopChords())
	if e != nil {
		return e
	}
	if e = winKeyboardReady(ctx); e != nil {
		return e
	}
	var in []winKeybdInput
	var mods []winKeyID
	for _, s := range strokes {
		k := winKey(s.VK, s.Ext)
		in = append(in, winKeyEvent(k, s.Down))
		if s.Down && slices.Contains([]uint16{vkControl, vkAlt, vkShift, vkWin}, s.VK) {
			mods = append(mods, k)
		}
	}
	winHeld.Lock()
	winHeld.mods, winHeld.modsAt = mods, time.Now()
	winHeld.Unlock()
	return sendKeys(ctx, in)
}
