package main

import (
	"errors"
	"fmt"
	"log"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	procDestroyWindow              = requiredProc(modUser32, "DestroyWindow")
	procSetWindowPos               = requiredProc(modUser32, "SetWindowPos")
	procSetLayeredWindowAttributes = requiredProc(modUser32, "SetLayeredWindowAttributes")
	procSetWindowDisplayAffinity   = optionalProc(modUser32, "SetWindowDisplayAffinity")
	procIsWindowVisible            = requiredProc(modUser32, "IsWindowVisible")
	procInvalidateRect             = requiredProc(modUser32, "InvalidateRect")
	procSetTimer                   = requiredProc(modUser32, "SetTimer")
	procLoadCursorW                = requiredProc(modUser32, "LoadCursorW")
	procGetMessageExtraInfo        = requiredProc(modUser32, "GetMessageExtraInfo")
	procRegisterHotKey             = requiredProc(modUser32, "RegisterHotKey")
	procUnregisterHotKey           = requiredProc(modUser32, "UnregisterHotKey")
	procBeginPaint                 = requiredProc(modUser32, "BeginPaint")
	procEndPaint                   = requiredProc(modUser32, "EndPaint")
	procDrawTextW                  = requiredProc(modUser32, "DrawTextW")
	procCreateFontW                = requiredProc(modGdi32, "CreateFontW")
	procCreateSolidBrush           = requiredProc(modGdi32, "CreateSolidBrush")
	procGetStockObject             = requiredProc(modGdi32, "GetStockObject")
	procRoundRect                  = requiredProc(modGdi32, "RoundRect")
	procSetTextColor               = requiredProc(modGdi32, "SetTextColor")
	procSetBkMode                  = requiredProc(modGdi32, "SetBkMode")
)

const (
	wmDestroy       = 0x0002
	wmPaint         = 0x000F
	wmClose         = 0x0010
	wmEraseBkgnd    = 0x0014
	wmSettingChange = 0x001A
	wmMouseActivate = 0x0021
	wmDisplayChange = 0x007E
	wmTimer         = 0x0113
	wmLButtonUp     = 0x0202
	wmDPIChanged    = 0x02E0
	wmHotkey        = 0x0312
	wmWork          = 0x8000 + 1 // WM_APP + 1: run what is in winIndicator.work

	swHide           = 0
	swShowNoActivate = 4
	swpNoSize        = 0x0001
	swpNoMove        = 0x0002
	swpNoZOrder      = 0x0004
	swpNoActivate    = 0x0010

	barHotkeyID = 1
	barTick     = 500 * time.Millisecond
	barDodge    = 1500 * time.Millisecond
	barStale    = 3 * time.Second
)

// ---- What the bar looks like ----

// barLook is what the bar shows. Drawing it needs only a device context, so
// tests draw it into memory.
type barLook struct {
	fa                        bool
	title, note, stop, hotkey string
	lit                       bool // the red dot blinks
	scale                     int  // percent
}

// barParts are the pieces of the bar, in pixels from its top left corner.
type barParts struct {
	w, h                                  int
	dot, title, note, stop, label, hotkey screenRect
}

type barFont struct{ size, weight int } // size in pixels at 100 %

var (
	barTitleFont  = barFont{15, 600}
	barNoteFont   = barFont{12, 400}
	barHotkeyFont = barFont{11, 400}
	barFontName   = syscall.StringToUTF16Ptr("Segoe UI")
)

const (
	barBack    = 0x0B1220
	barStop    = 0xDC2626
	barDotDark = 0x5B1A1A
	barWhite   = 0xFFFFFF
	barMuted   = 0xCBD5E1

	dtCenter      = 0x0001
	dtRight       = 0x0002
	dtLine        = 0x0004 | 0x0020 | 0x0800 // vertically centred, one line, & is an ordinary character
	dtCalcRect    = 0x0400
	dtEndEllipsis = 0x8000
	dtRTL         = 0x20000
)

// colorRef turns 0xRRGGBB into the byte order GDI uses.
func colorRef(rgb uint32) uintptr {
	return uintptr(rgb>>16 | rgb&0xFF00 | rgb&0xFF<<16)
}

func (l barLook) px(n int) int { return n * l.scale / 100 }

// text draws one line inside r and returns its width; with dtCalcRect it only
// measures.
func (l barLook) text(dc uintptr, s string, f barFont, r screenRect, flags uintptr, colour uint32) int {
	if s == "" {
		return 0
	}
	const defaultCharset, clearType, transparent = 1, 5, 1
	font, _, _ := procCreateFontW().Call(uintptr(-l.px(f.size)), 0, 0, 0, uintptr(f.weight), 0, 0, 0,
		defaultCharset, 0, 0, clearType, 0, uintptr(unsafe.Pointer(barFontName)))
	defer procDeleteObject().Call(font)
	old, _, _ := procSelectObject().Call(dc, font)
	defer procSelectObject().Call(dc, old)
	procSetBkMode().Call(dc, transparent)
	procSetTextColor().Call(dc, colorRef(colour))
	u := utf16.Encode([]rune(s))
	box := winRect{int32(r.X), int32(r.Y), int32(r.X + r.W), int32(r.Y + r.H)}
	procDrawTextW().Call(dc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(unsafe.Pointer(&box)), flags|dtLine)
	return int(box.Right - box.Left)
}

// barShape fills a rectangle with rounded corners.
func barShape(dc uintptr, r screenRect, corner int, colour uint32) {
	const nullPen = 8
	brush, _, _ := procCreateSolidBrush().Call(colorRef(colour))
	defer procDeleteObject().Call(brush)
	pen, _, _ := procGetStockObject().Call(nullPen)
	oldBrush, _, _ := procSelectObject().Call(dc, brush)
	oldPen, _, _ := procSelectObject().Call(dc, pen)
	// Without a pen the shape ends one pixel early.
	procRoundRect().Call(dc, uintptr(r.X), uintptr(r.Y), uintptr(r.X+r.W+1), uintptr(r.Y+r.H+1), uintptr(corner), uintptr(corner))
	procSelectObject().Call(dc, oldPen)
	procSelectObject().Call(dc, oldBrush)
}

// parts lays the bar out: 420 wide at 100 %, or as wide as its text needs, up
// to maxW. Persian is the mirror image.
func (l barLook) parts(minW, maxW int) (p barParts) {
	dc, _, _ := procCreateCompatibleDC().Call(0)
	defer procDeleteDC().Call(dc)
	width := func(s string, f barFont) int { return l.text(dc, s, f, screenRect{}, dtCalcRect, 0) }

	stopW := max(l.px(76), max(width(l.stop, barTitleFont), width(l.hotkey, barHotkeyFont))+l.px(24))
	left := l.px(14 + 10 + 10) // margin, dot, gap
	// The spare pixels keep the text from being cut when it is drawn.
	need := left + width(l.title, barTitleFont) + l.px(2+14) + stopW + l.px(8)
	p.w, p.h = min(max(l.px(420), minW, need), maxW), l.px(56)
	p.stop = screenRect{p.w - l.px(8) - stopW, l.px(8), stopW, p.h - l.px(16)}
	p.dot = screenRect{l.px(14), (p.h - l.px(10)) / 2, l.px(10), l.px(10)}
	column := max(0, p.stop.X-l.px(14)-left)
	p.title = screenRect{left, 0, column, p.h}
	if l.note != "" {
		p.title.Y, p.title.H = l.px(8), l.px(21)
		p.note = screenRect{left, l.px(30), column, l.px(18)}
	}
	p.label = p.stop
	if l.hotkey != "" {
		p.label.Y, p.label.H = p.stop.Y+l.px(2), l.px(21)
		p.hotkey = screenRect{p.stop.X, p.stop.Y + l.px(21), stopW, l.px(16)}
	}
	if l.fa {
		for _, r := range []*screenRect{&p.dot, &p.title, &p.note, &p.stop, &p.label, &p.hotkey} {
			r.X = p.w - r.X - r.W
		}
	}
	return p
}

func (l barLook) draw(dc uintptr, p barParts) {
	barShape(dc, screenRect{0, 0, p.w, p.h}, 0, barBack)
	dot := uint32(barDotDark)
	if l.lit {
		dot = barStop
	}
	barShape(dc, p.dot, p.dot.W, dot)
	var side, reading uintptr
	if l.fa {
		side, reading = dtRight, dtRTL
	}
	l.text(dc, l.title, barTitleFont, p.title, side|reading|dtEndEllipsis, barWhite)
	l.text(dc, l.note, barNoteFont, p.note, side|reading|dtEndEllipsis, barMuted)
	barShape(dc, p.stop, l.px(10), barStop)
	l.text(dc, l.stop, barTitleFont, p.label, dtCenter|reading, barWhite)
	l.text(dc, l.hotkey, barHotkeyFont, p.hotkey, dtCenter, barWhite)
}

// ---- The stop shortcut ----

// winHotkey turns a shortcut into what RegisterHotKey takes. It refuses the
// ones that belong to Windows and the ones without Ctrl or Alt, which would
// take a plain key away from every program.
func winHotkey(keys []string) (mods, vk uintptr, ok bool) {
	const modAlt, modControl, modShift, vkDelete, vkF12 = 0x1, 0x2, 0x4, 0x2E, 0x7B
	down, e := vkDown(keys)
	if e != nil {
		return 0, 0, false
	}
	for _, k := range down {
		switch k.VK {
		case vkControl:
			mods |= modControl
		case vkAlt:
			mods |= modAlt
		case vkShift:
			mods |= modShift
		case vkWin, vkF12:
			return 0, 0, false
		default:
			vk = uintptr(k.VK)
		}
	}
	if vk == 0 || mods&(modControl|modAlt) == 0 || (vk == vkDelete && mods&(modControl|modAlt) == modControl|modAlt) {
		return 0, 0, false
	}
	return mods, vk, true
}

// winGrabHotkey registers the wanted shortcut or, when another program has it,
// one of ours. The bar always names the one that works. Nothing is registered
// when none was wanted.
func winGrabHotkey(hwnd uintptr, want []string) []string {
	const noRepeat = 0x4000
	if len(want) == 0 {
		return nil
	}
	for _, keys := range [][]string{want, defaultStopKeys, {"ctrl", "alt", "esc"}} {
		if mods, vk, ok := winHotkey(keys); ok {
			if r, _, _ := procRegisterHotKey().Call(hwnd, barHotkeyID, mods|noRepeat, vk); r != 0 {
				return keys
			}
		}
	}
	return nil
}

// ---- The window ----

// winIndicator is the bar on Windows. One goroutine, tied to its OS thread,
// owns the window; everyone else posts messages to it. It serves one session:
// after Close, or when the window is lost, take a new one.
type winIndicator struct {
	stopped  chan string
	stopOnce sync.Once
	ended    chan struct{} // closed when the window and its thread are gone
	showing  sync.Mutex    // one Show at a time

	mu       sync.Mutex
	opts     indicatorOptions
	line     string
	begun    bool
	closing  bool
	hwnd     uintptr // 0 = no window
	area     screenRect
	home     screenRect // where the bar goes back to after making way
	parts    barParts
	excluded bool
	hotkey   string
	beat     time.Time // the window thread was alive
	lit      bool      // the red dot blinks
	work     []func()

	// Only the window thread uses these.
	hidden     int // captures in progress
	scale      int
	width      int // the bar only grows, so it does not jump while counting down
	dodge      winPoint
	dodgeUntil time.Time
	unregister func()
}

// newIndicator must stay cheap: status calls it to read Level.
func newIndicator() Indicator {
	winInit()
	if e := winMissingError(); e != nil {
		return noIndicator{e.Error()}
	}
	if winSessionState() == "no_desktop" {
		return noIndicator{errNoDesktop.Error()}
	}
	return newWinIndicator()
}

func newWinIndicator() *winIndicator {
	return &winIndicator{stopped: make(chan string, 1), ended: make(chan struct{})}
}

// winUIThread is the first call on a thread that owns a window. The thread is
// never unlocked, so it ends with its goroutine. Tests put it on a desktop of
// their own, where nothing appears on screen.
var winUIThread = runtime.LockOSThread

var (
	winBars    sync.Map // window handle -> *winIndicator
	winBarProc = sync.OnceValue(func() uintptr {
		return syscall.NewCallback(func(hwnd, msg, wp, lp uintptr) uintptr {
			if b, ok := winBars.Load(hwnd); ok {
				return b.(*winIndicator).message(hwnd, uint32(msg), wp, lp)
			}
			r, _, _ := procDefWindowProcW().Call(hwnd, msg, wp, lp)
			return r
		})
	})
	winBarClassName = syscall.StringToUTF16Ptr("NabuCommanderIndicator")
	winBarClass     = sync.OnceValue(func() error {
		const arrow = 32512
		inst, _, _ := procGetModuleHandleW().Call(0)
		cursor, _, _ := procLoadCursorW().Call(0, arrow)
		wc := winWndClass{WndProc: winBarProc(), Instance: inst, Cursor: cursor, ClassName: winBarClassName}
		wc.Size = uint32(unsafe.Sizeof(wc))
		if r, _, e := procRegisterClassExW().Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
			return fmt.Errorf("the on-screen indicator could not be prepared: %w", e)
		}
		return nil
	})
)

var errBarGone = errors.New("the on-screen indicator has been closed")

// Show puts the bar on screen and returns when the user can see it. Calling it
// again changes the text and the countdown; the shortcut stays as it is.
func (b *winIndicator) Show(o indicatorOptions) error {
	b.showing.Lock()
	defer b.showing.Unlock()
	b.mu.Lock()
	again, gone := b.begun, b.closing || b.begun && b.hwnd == 0
	if !gone {
		b.opts = o
	}
	b.mu.Unlock()
	if gone {
		return errBarGone
	}
	if again {
		b.refresh()
		return nil
	}
	if e := winSessionCheck(); e != nil {
		return e
	}
	b.mu.Lock()
	b.begun = true
	b.mu.Unlock()
	ready := make(chan error, 1)
	go b.run(ready)
	var e error
	select {
	case e = <-ready:
	case <-time.After(10 * time.Second):
		e = errors.New("the on-screen indicator did not appear in time")
	}
	for end := time.Now().Add(2 * time.Second); e == nil && !b.Visible(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			e = errors.New("the on-screen indicator is covered by another window")
		}
	}
	if e != nil {
		b.Close()
	}
	return e
}

// run is the window thread.
func (b *winIndicator) run(ready chan error) {
	winUIThread()
	e := errors.New("the on-screen indicator failed to start")
	defer func() {
		if r := recover(); r != nil {
			log.Printf("the on-screen indicator failed: %v", r)
		}
		b.finish()
		select {
		case ready <- e: // Show is still waiting
		default:
		}
	}()
	if e = b.create(); e != nil {
		return
	}
	ready <- nil
	var m winMsg
	for {
		if r, _, _ := procGetMessageW().Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(r) <= 0 {
			return
		}
		procTranslateMessage().Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW().Call(uintptr(unsafe.Pointer(&m)))
	}
}

func (b *winIndicator) create() error {
	const (
		wsPopup                                      = 0x80000000
		topmost, toolWindow, layered, neverActivated = 0x8, 0x80, 0x80000, 0x08000000
		opacity, byAlpha                             = 235, 2
		excludeFromCapture                           = 0x11
	)
	if e := winBarClass(); e != nil {
		return e
	}
	failed := func(e error) error { return fmt.Errorf("the on-screen indicator could not be created: %w", e) }
	inst, _, _ := procGetModuleHandleW().Call(0)
	name := syscall.StringToUTF16Ptr("Nabu Commander control")
	hwnd, _, e := procCreateWindowExW().Call(topmost|toolWindow|layered|neverActivated, uintptr(unsafe.Pointer(winBarClassName)),
		uintptr(unsafe.Pointer(name)), wsPopup, 0, 0, 1, 1, 0, 0, inst, 0)
	if hwnd == 0 {
		return failed(e)
	}
	winBars.Store(hwnd, b)
	b.mu.Lock()
	b.hwnd, b.beat = hwnd, time.Now()
	closing, want := b.closing, b.opts.Hotkey
	b.mu.Unlock()
	if closing {
		return errBarGone
	}
	if r, _, e := procSetLayeredWindowAttributes().Call(hwnd, 0, opacity, byAlpha); r == 0 {
		return failed(e) // it would stay invisible
	}
	// Before build 19041 the same call paints a black box into captures.
	if p := procSetWindowDisplayAffinity(); winBuild() >= 19041 && p.Find() == nil {
		r, _, _ := p.Call(hwnd, excludeFromCapture)
		b.mu.Lock()
		b.excluded = r != 0
		b.mu.Unlock()
	}
	if keys := winGrabHotkey(hwnd, want); keys != nil {
		b.unregister = registerStopChord(keys)
		b.mu.Lock()
		b.hotkey = chordLabel(keys)
		b.mu.Unlock()
	}
	if e := b.place(); e != nil {
		return failed(e)
	}
	if r, _, e := procSetTimer().Call(hwnd, 1, uintptr(barTick/time.Millisecond), 0); r == 0 {
		return failed(e)
	}
	procShowWindow().Call(hwnd, swShowNoActivate)
	return nil
}

// finish runs last on the window thread, whatever ended it.
func (b *winIndicator) finish() {
	b.mu.Lock()
	hwnd := b.hwnd
	b.mu.Unlock()
	if hwnd != 0 {
		procDestroyWindow().Call(hwnd)
	}
	if b.unregister != nil {
		b.unregister()
	}
	b.mu.Lock()
	closing := b.closing
	b.hwnd = 0
	b.mu.Unlock()
	if !closing {
		b.stop("failed")
	}
	close(b.ended)
}

// message handles one window message. A crash here must not leave a session
// running without its bar.
func (b *winIndicator) message(hwnd uintptr, msg uint32, wp, lp uintptr) (result uintptr) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("the on-screen indicator failed: %v", r)
			b.stop("failed")
			procDestroyWindow().Call(hwnd)
		}
	}()
	switch msg {
	case wmPaint:
		b.paint(hwnd)
		return 0
	case wmEraseBkgnd:
		return 1
	case wmTimer:
		b.tick(hwnd)
		return 0
	case wmMouseActivate:
		const noActivate = 3
		return noActivate
	case wmLButtonUp:
		// Our own injected clicks do not count: the AI cannot press Stop.
		tag, _, _ := procGetMessageExtraInfo().Call()
		b.mu.Lock()
		hit := b.parts.stop.contains(int(int16(lp)), int(int16(lp>>16)))
		b.mu.Unlock()
		if hit && tag != nabuInputTag {
			b.stop("button")
		}
		return 0
	case wmHotkey:
		if wp == barHotkeyID {
			b.stop("hotkey")
		}
		return 0
	case wmClose:
		// The bar stays until the session has really ended and calls Close.
		b.stop("closed")
		return 0
	case wmDisplayChange, wmDPIChanged, wmSettingChange:
		b.place()
	case wmWork:
		for f := b.nextWork(); f != nil; f = b.nextWork() {
			f()
		}
		return 0
	case wmDestroy:
		procUnregisterHotKey().Call(hwnd, barHotkeyID)
		winBars.Delete(hwnd)
		b.mu.Lock()
		b.hwnd = 0
		b.mu.Unlock()
		procPostQuitMessage().Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW().Call(hwnd, uintptr(msg), wp, lp)
	return r
}

// stop reports the first reason only.
func (b *winIndicator) stop(reason string) {
	b.stopOnce.Do(func() { b.stopped <- reason })
}

func (b *winIndicator) nextWork() func() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.work) == 0 {
		return nil
	}
	f := b.work[0]
	b.work = b.work[1:]
	return f
}

// onThread runs f on the window thread and waits for it, but not forever: a
// bar that hangs must not hold up the session that wants to end.
func (b *winIndicator) onThread(f func(hwnd uintptr)) bool {
	done := make(chan struct{})
	b.mu.Lock()
	hwnd := b.hwnd
	if hwnd != 0 {
		b.work = append(b.work, func() { defer close(done); f(hwnd) })
	}
	b.mu.Unlock()
	if hwnd == 0 {
		return false
	}
	procPostMessageW().Call(hwnd, wmWork, 0, 0)
	select {
	case <-done:
		return true
	case <-b.ended:
	case <-time.After(time.Second):
	}
	return false
}

// refresh repaints with the current text. It does not wait.
func (b *winIndicator) refresh() {
	b.mu.Lock()
	hwnd := b.hwnd
	if hwnd != 0 {
		b.work = append(b.work, func() { b.place() })
	}
	b.mu.Unlock()
	if hwnd != 0 {
		procPostMessageW().Call(hwnd, wmWork, 0, 0)
	}
}

func (b *winIndicator) look(scale int) barLook {
	b.mu.Lock()
	defer b.mu.Unlock()
	l := barLook{fa: indicatorLang(b.opts.Lang) == "fa", hotkey: b.hotkey, lit: b.lit, scale: scale}
	var left time.Duration
	if !b.opts.Expires.IsZero() {
		left = time.Until(b.opts.Expires)
	}
	l.title, l.stop = indicatorText(b.opts.Lang, left, "")
	l.note = strings.Join(slices.DeleteFunc([]string{cleanLabel(b.opts.Client, 60), b.line}, func(s string) bool { return s == "" }), " · ")
	return l
}

// place lays the bar out again and moves it to where it belongs now: top
// centre of the main display, or the bottom while it makes way for a click.
func (b *winIndicator) place() error {
	ms, e := winMonitors()
	if e != nil {
		return e // displays are changing; the next tick tries again
	}
	scale := ms[0].Scale
	if scale == 0 {
		scale = 100
	}
	if scale != b.scale {
		b.scale, b.width = scale, 0
	}
	work := ms[0].Work.screen()
	p := b.look(scale).parts(b.width, work.W-16)
	b.width = p.w
	avoiding := func(x, y int) screenRect {
		nx, ny := dodgeAnchor(work, p.w, p.h, x, y)
		return screenRect{nx, ny, p.w, p.h}
	}
	home := avoiding(work.X, work.Y+work.H)
	area := home
	if time.Now().Before(b.dodgeUntil) {
		area = avoiding(int(b.dodge.X), int(b.dodge.Y))
	}
	b.mu.Lock()
	hwnd, moved := b.hwnd, area != b.area
	b.area, b.home, b.parts = area, home, p
	b.mu.Unlock()
	if moved {
		procSetWindowPos().Call(hwnd, 0, uintptr(area.X), uintptr(area.Y), uintptr(area.W), uintptr(area.H), swpNoActivate|swpNoZOrder)
	}
	procInvalidateRect().Call(hwnd, 0, 0)
	return nil
}

func (b *winIndicator) tick(hwnd uintptr) {
	b.mu.Lock()
	b.lit, b.beat = !b.lit, time.Now()
	b.mu.Unlock()
	b.place()
	if b.hidden == 0 && !b.onTop() {
		procShowWindow().Call(hwnd, swShowNoActivate)
		procSetWindowPos().Call(hwnd, ^uintptr(0), 0, 0, 0, 0, swpNoActivate|swpNoMove|swpNoSize) // HWND_TOPMOST
	}
}

// winPaint is PAINTSTRUCT.
type winPaint struct {
	DC       uintptr
	Erase    int32
	Area     winRect
	Restore  int32
	Update   int32
	Reserved [32]byte
}

// paint draws into memory first, so the bar does not flicker.
func (b *winIndicator) paint(hwnd uintptr) {
	var ps winPaint
	dc, _, _ := procBeginPaint().Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if dc == 0 {
		return
	}
	defer procEndPaint().Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	b.mu.Lock()
	p := b.parts
	b.mu.Unlock()
	mem, _, _ := procCreateCompatibleDC().Call(dc)
	defer procDeleteDC().Call(mem)
	bmp, _, _ := procCreateCompatibleBitmap().Call(dc, uintptr(p.w), uintptr(p.h))
	defer procDeleteObject().Call(bmp)
	old, _, _ := procSelectObject().Call(mem, bmp)
	defer procSelectObject().Call(mem, old)
	b.look(b.scale).draw(mem, p)
	procBitBlt().Call(dc, 0, 0, uintptr(p.w), uintptr(p.h), mem, 0, 0, srcCopy)
}

// winBuild is the Windows build number, or 0. It comes from the registry
// because Windows reports 6.2 to programs without a manifest.
var winBuild = sync.OnceValue(func() int {
	path := syscall.StringToUTF16Ptr(`SOFTWARE\Microsoft\Windows NT\CurrentVersion`)
	var key syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, path, 0, syscall.KEY_READ, &key) != nil {
		return 0
	}
	defer syscall.RegCloseKey(key)
	var value [32]uint16
	size := uint32(unsafe.Sizeof(value) - 2)
	if syscall.RegQueryValueEx(key, syscall.StringToUTF16Ptr("CurrentBuildNumber"), nil, nil, (*byte)(unsafe.Pointer(&value[0])), &size) != nil {
		return 0
	}
	n, _ := strconv.Atoi(syscall.UTF16ToString(value[:]))
	return n
})

// ---- The rest of Indicator ----

func (b *winIndicator) Update(line string) {
	b.mu.Lock()
	b.line = cleanLabel(line, 80)
	b.mu.Unlock()
	b.refresh()
}

func (b *winIndicator) Level() string { return "topmost" }

// onTop reports whether the text and the Stop button are on the desktop with
// no other window over them.
func (b *winIndicator) onTop() bool {
	b.mu.Lock()
	hwnd, area, p := b.hwnd, b.area, b.parts
	b.mu.Unlock()
	if hwnd == 0 {
		return false
	}
	if r, _, _ := procIsWindowVisible().Call(hwnd); r == 0 {
		return false
	}
	for _, r := range []screenRect{p.title, p.stop} {
		if winWindowAt(area.X+r.X+r.W/2, area.Y+r.Y+r.H/2) != hwnd {
			return false
		}
	}
	return true
}

// Visible is also false on the lock screen, and when the window thread hangs:
// the Stop button would be dead.
func (b *winIndicator) Visible() bool {
	b.mu.Lock()
	alive := time.Since(b.beat) < barStale
	b.mu.Unlock()
	return alive && b.onTop() && winSessionState() == "ok"
}

func (b *winIndicator) Rect() screenRect {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.hwnd == 0 {
		return screenRect{}
	}
	return b.area
}

// Dodge returns when the bar is out of the way. It goes back by itself.
func (b *winIndicator) Dodge(x, y int) {
	const margin = 12
	near := func(r screenRect) bool {
		return screenRect{r.X - margin, r.Y - margin, r.W + 2*margin, r.H + 2*margin}.contains(x, y)
	}
	b.mu.Lock()
	// While it makes way it must not come home under the next click either.
	inTheWay := b.hwnd != 0 && (near(b.area) || near(b.home))
	b.mu.Unlock()
	if !inTheWay {
		return
	}
	b.onThread(func(uintptr) {
		b.dodge, b.dodgeUntil = winPoint{int32(x), int32(y)}, time.Now().Add(barDodge)
		b.place()
	})
}

// ExcludedFromCapture reports whether captures leave the bar out by
// themselves. Known after Show.
func (b *winIndicator) ExcludedFromCapture() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.excluded
}

// HideForCapture is for Windows versions that cannot leave a window out of a
// capture.
func (b *winIndicator) HideForCapture() (restore func()) {
	if b.ExcludedFromCapture() {
		return func() {}
	}
	hid := false // only the window thread uses this
	b.onThread(func(hwnd uintptr) {
		hid = true
		b.hidden++
		procShowWindow().Call(hwnd, swHide)
	})
	time.Sleep(50 * time.Millisecond) // the screen is composed again
	// A busy window thread may hide the bar only after onThread gave up, so
	// restore is queued behind it in any case.
	return func() {
		b.onThread(func(hwnd uintptr) {
			if !hid {
				return
			}
			hid = false
			if b.hidden--; b.hidden == 0 {
				procShowWindow().Call(hwnd, swShowNoActivate)
			}
		})
	}
}

func (b *winIndicator) HotkeyLabel() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.hwnd == 0 {
		return ""
	}
	return b.hotkey
}

// ProbeHotkey names the shortcut Show would register now, or "" when Windows
// would refuse all of them.
func (b *winIndicator) ProbeHotkey(want []string) string {
	if label := b.HotkeyLabel(); label != "" {
		return label
	}
	runtime.LockOSThread() // a shortcut belongs to the thread that registers it
	defer runtime.UnlockOSThread()
	keys := winGrabHotkey(0, want)
	if keys != nil {
		procUnregisterHotKey().Call(0, barHotkeyID)
	}
	return chordLabel(keys)
}

func (b *winIndicator) Stopped() <-chan string { return b.stopped }

func (b *winIndicator) Close() {
	b.mu.Lock()
	b.closing = true
	begun := b.begun
	b.mu.Unlock()
	if !begun {
		return
	}
	b.onThread(func(hwnd uintptr) { procDestroyWindow().Call(hwnd) })
	select {
	case <-b.ended:
	case <-time.After(2 * time.Second):
	}
}
