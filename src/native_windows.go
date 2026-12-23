package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

const (
	smSwapButton   = 23
	smCXDrag       = 68
	smCYDrag       = 69
	smXVirtual     = 76
	smYVirtual     = 77
	smCXVirtual    = 78
	smCYVirtual    = 79
	srcCopy        = 0x00CC0020
	captureBlt     = 0x40000000
	maxCaptureArea = 64 << 20 // pixels
)

type winPoint struct{ X, Y int32 }

type winRect struct{ Left, Top, Right, Bottom int32 }

func (r winRect) screen() screenRect {
	return screenRect{int(r.Left), int(r.Top), int(r.Right - r.Left), int(r.Bottom - r.Top)}
}

// winMonitorInfo is MONITORINFOEXW.
type winMonitorInfo struct {
	Size    uint32
	Monitor winRect
	Work    winRect
	Flags   uint32
	Device  [32]uint16
}

// winBitmapInfo is BITMAPINFOHEADER.
type winBitmapInfo struct {
	Size          uint32
	Width, Height int32
	Planes, Bits  uint16
	Compression   uint32
	SizeImage     uint32
	XPels, YPels  int32
	ClrUsed       uint32
	ClrImportant  uint32
}

// ---- Start-up and scaling ----

var (
	winInitOnce sync.Once
	winDPIMode  string // "per-monitor-v2" | "per-monitor" | "system" | "unaware"
)

// winInit makes screen coordinates physical pixels. It must run before
// anything that depends on scaling, so it is the first line of
// newNativeBackend, newIndicator and osConfirm.
func winInit() {
	winInitOnce.Do(func() { winDPIMode = winSetDPI() })
}

func winSetDPI() string {
	if p := procSetProcessDpiAwarenessContext(); p.Find() == nil {
		for i, mode := range []string{"per-monitor-v2", "per-monitor"} {
			r, _, e := p.Call(^uintptr(3) + uintptr(i)) // -4, then -3 for Windows 10 before 1703
			if r != 0 {
				return mode
			}
			if e == syscall.ERROR_ACCESS_DENIED { // already set, for example by a manifest
				return winReadDPI()
			}
		}
	}
	if p := procSetProcessDpiAwareness(); p.Find() == nil {
		p.Call(2)
		return winReadDPI()
	}
	if p := procSetProcessDPIAware(); p.Find() == nil {
		if r, _, _ := p.Call(); r != 0 {
			return "system"
		}
	}
	return "unaware"
}

func winReadDPI() string {
	p := procGetProcessDpiAwareness()
	if p.Find() != nil {
		return "unaware"
	}
	var v uint32
	if hr, _, _ := p.Call(0, uintptr(unsafe.Pointer(&v))); hr != 0 || v > 2 {
		return "unaware"
	}
	return []string{"unaware", "system", "per-monitor"}[v]
}

func winPerMonitor() bool { return strings.HasPrefix(winDPIMode, "per-monitor") }

func winMetric(i int) int {
	r, _, _ := procGetSystemMetrics().Call(uintptr(i))
	return int(int32(r))
}

// winVirtual is the rectangle around all monitors. It is read fresh on every
// call because monitors come and go.
func winVirtual() screenRect {
	return screenRect{winSys.metric(smXVirtual), winSys.metric(smYVirtual), winSys.metric(smCXVirtual), winSys.metric(smCYVirtual)}
}

// ---- Session state ----

// winSessionState is "ok", "protected" (lock screen, sign-in, administrator
// prompt) or "no_desktop" (running as a service). Nothing here is bypassed.
func winSessionState() string {
	var session uint32
	if r, _, _ := procProcessIdToSessionId().Call(uintptr(syscall.Getpid()), uintptr(unsafe.Pointer(&session))); r != 0 && session == 0 {
		return "no_desktop"
	}
	const readObjects, uoiName = 0x0001, 2
	desk, _, _ := procOpenInputDesktop().Call(0, 0, readObjects)
	if desk == 0 {
		return "protected"
	}
	defer procCloseDesktop().Call(desk)
	var name [64]uint16
	var need uint32
	r, _, _ := procGetUserObjectInformationW().Call(desk, uoiName, uintptr(unsafe.Pointer(&name[0])), unsafe.Sizeof(name), uintptr(unsafe.Pointer(&need)))
	if r == 0 || !strings.EqualFold(syscall.UTF16ToString(name[:]), "Default") {
		return "protected"
	}
	return "ok"
}

var errNoDesktop = errors.New("Nabu Commander is running as a Windows service, which has no screen. Run it as the signed-in user.")

func winMissingError() error {
	if m := winMissing(); len(m) > 0 {
		return errors.New("this version of Windows lacks functions that desktop control needs: " + strings.Join(m, ", "))
	}
	return nil
}

func winSessionCheck() error {
	if e := winMissingError(); e != nil {
		return e
	}
	switch winSessionState() {
	case "ok":
		return nil
	case "no_desktop":
		return errNoDesktop
	}
	return errProtected
}

var winSelfElevated = sync.OnceValue(func() bool {
	h, e := syscall.GetCurrentProcess()
	if e != nil {
		return false
	}
	up, e := winElevated(h)
	return e == nil && up
})

// winElevated reports whether a process runs as administrator.
func winElevated(process syscall.Handle) (bool, error) {
	var t syscall.Token
	if e := syscall.OpenProcessToken(process, syscall.TOKEN_QUERY, &t); e != nil {
		return false, e
	}
	defer t.Close()
	var elevated, n uint32
	e := syscall.GetTokenInformation(t, syscall.TokenElevation, (*byte)(unsafe.Pointer(&elevated)), uint32(unsafe.Sizeof(elevated)), &n)
	return elevated != 0, e
}

const processQueryLimited = 0x1000 // PROCESS_QUERY_LIMITED_INFORMATION

// winWindowElevated reports whether Windows will silently drop our input to a
// window because its program has more rights than we do. A program that does
// not let us look counts as one.
func winWindowElevated(hwnd uintptr) bool {
	if hwnd == 0 || winSelfElevated() {
		return false
	}
	pid := winWindowProcess(hwnd)
	if pid == 0 || pid == uint32(syscall.Getpid()) {
		return false
	}
	h, e := syscall.OpenProcess(processQueryLimited, false, pid)
	if e != nil {
		return true
	}
	defer syscall.CloseHandle(h)
	up, e := winElevated(h)
	return e != nil || up
}

func winForeground() uintptr {
	h, _, _ := procGetForegroundWindow().Call()
	return h
}

func winWindowProcess(hwnd uintptr) (pid uint32) {
	procGetWindowThreadProcessId().Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return pid
}

// winWindowAt is the window under a screen point, or 0. POINT travels by value
// in one register on both 64-bit targets.
func winWindowAt(x, y int) uintptr {
	h, _, _ := procWindowFromPoint().Call(uintptr(uint32(int32(x))) | uintptr(uint32(int32(y)))<<32)
	return h
}

// ---- Backend ----

type winBackend struct{}

func newNativeBackend() nativeBackend {
	winInit()
	return winBackend{}
}

func (winBackend) Status() nativeStatus {
	s := nativeStatus{Backend: "win32", Indicator: newIndicator().Level(), DPI: winDPIMode, Session: "unknown"}
	var consentProblem string
	s.Consent, consentProblem = osConsent()
	if chords := stopChords(); len(chords) > 0 {
		s.Hotkey = chordLabel(chords[0])
	}
	if e := winMissingError(); e != nil {
		s.Problems = append(s.Problems, e.Error())
	} else {
		s.Session = winSessionState()
		// A lock screen passes; a service never gets a screen.
		able := s.Session != "no_desktop"
		s.Capture, s.Pointer, s.Keyboard, s.Unicode = able, able, able, able
		switch s.Session {
		case "protected":
			s.Problems = append(s.Problems, errProtected.Error())
		case "no_desktop":
			s.Problems = append(s.Problems, errNoDesktop.Error())
		}
	}
	if !winPerMonitor() {
		s.Problems = append(s.Problems, "Windows display scaling could not be set to per-monitor mode on this version of Windows; control is limited to the main display.")
	}
	if consentProblem != "" {
		s.Problems = append(s.Problems, consentProblem)
	}
	return s
}

type winMonitor struct {
	Handle uintptr
	winMonitorInfo
	Scale int // percent, 0 = unknown
}

func (m winMonitor) primary() bool { return m.Flags&1 != 0 }

// winMonitors lists the monitors: the primary first, then left to right.
func winMonitors() ([]winMonitor, error) {
	if e := winMissingError(); e != nil {
		return nil, e
	}
	winMonitorEnum.mu.Lock()
	winMonitorEnum.handles = nil
	procEnumDisplayMonitors().Call(0, 0, winMonitorCallback(), 0)
	handles := winMonitorEnum.handles
	winMonitorEnum.mu.Unlock()
	var out []winMonitor
	for _, h := range handles {
		m := winMonitor{Handle: h}
		m.Size = uint32(unsafe.Sizeof(m.winMonitorInfo))
		if r, _, _ := procGetMonitorInfoW().Call(h, uintptr(unsafe.Pointer(&m.winMonitorInfo))); r == 0 {
			continue // unplugged since the list was made
		}
		if p := procGetDpiForMonitor(); p.Find() == nil {
			var dx, dy uint32
			if hr, _, _ := p.Call(h, 0, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy))); hr == 0 {
				m.Scale = int(dx) * 100 / 96
			}
		}
		out = append(out, m)
	}
	if len(out) == 0 {
		return nil, errors.New("Windows reports no display")
	}
	slices.SortFunc(out, func(a, b winMonitor) int {
		return cmp.Or(cmp.Compare(b.Flags&1, a.Flags&1), cmp.Compare(a.Monitor.Left, b.Monitor.Left), cmp.Compare(a.Monitor.Top, b.Monitor.Top))
	})
	return out, nil
}

func (winBackend) Displays() ([]displayInfo, error) {
	ms, e := winMonitors()
	if e != nil {
		return nil, e
	}
	if !winPerMonitor() {
		ms = ms[:1] // coordinates on the other monitors would not be pixels
	}
	var out []displayInfo
	for i, m := range ms {
		out = append(out, displayInfo{Index: i, Primary: m.primary(), Rect: m.Monitor.screen(), Scale: m.Scale,
			Name: strings.TrimPrefix(syscall.UTF16ToString(m.Device[:]), `\\.\`)})
	}
	return out, nil
}

// Capture copies a screen area with GDI. The pointer is not part of it.
func (winBackend) Capture(ctx context.Context, area screenRect) (*captureFrame, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if e := winSessionCheck(); e != nil {
		return nil, e
	}
	v := winVirtual()
	if area.W < 1 || area.H < 1 || area.W > v.W || area.H > v.H || !v.contains(area.X, area.Y) || !v.contains(area.X+area.W-1, area.Y+area.H-1) {
		return nil, fmt.Errorf("the area %d,%d %dx%d is outside the screen", area.X, area.Y, area.W, area.H)
	}
	if area.W*area.H > maxCaptureArea {
		return nil, errors.New("the screen area is too large to capture")
	}
	// A device context must be released by the thread that took it.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	failed := func(step string) error { return errors.New("the screen could not be captured (" + step + ")") }
	screen, _, _ := procGetDC().Call(0)
	if screen == 0 {
		return nil, failed("GetDC")
	}
	defer procReleaseDC().Call(0, screen)
	mem, _, _ := procCreateCompatibleDC().Call(screen)
	if mem == 0 {
		return nil, failed("CreateCompatibleDC")
	}
	defer procDeleteDC().Call(mem)
	bmp, _, _ := procCreateCompatibleBitmap().Call(screen, uintptr(area.W), uintptr(area.H))
	if bmp == 0 {
		return nil, failed("CreateCompatibleBitmap")
	}
	defer procDeleteObject().Call(bmp)
	old, _, _ := procSelectObject().Call(mem, bmp)
	if old == 0 {
		return nil, failed("SelectObject")
	}
	ok, _, _ := procBitBlt().Call(mem, 0, 0, uintptr(area.W), uintptr(area.H), screen, uintptr(area.X), uintptr(area.Y), srcCopy|captureBlt)
	procSelectObject().Call(mem, old) // GetDIBits needs the bitmap deselected
	if ok == 0 {
		return nil, failed("BitBlt")
	}
	img := image.NewRGBA(image.Rect(0, 0, area.W, area.H))
	// A negative height asks for rows from the top down.
	bi := winBitmapInfo{Width: int32(area.W), Height: int32(-area.H), Planes: 1, Bits: 32}
	bi.Size = uint32(unsafe.Sizeof(bi))
	rows, _, _ := procGetDIBits().Call(screen, bmp, 0, uintptr(area.H), uintptr(unsafe.Pointer(&img.Pix[0])), uintptr(unsafe.Pointer(&bi)), 0)
	if int(rows) != area.H {
		return nil, failed("GetDIBits")
	}
	bgraToRGBA(img.Pix)
	return &captureFrame{Image: img, Area: area}, nil
}

// ForegroundWindow names the window that receives the keyboard.
func (winBackend) ForegroundWindow() (title, app string) {
	hwnd := winForeground()
	if hwnd == 0 {
		return "", ""
	}
	buf := make([]uint16, 1024)
	n, _, _ := procGetWindowTextW().Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	title = clip(syscall.UTF16ToString(buf[:n]), 120)
	h, e := syscall.OpenProcess(processQueryLimited, false, winWindowProcess(hwnd))
	if e != nil {
		return title, ""
	}
	defer syscall.CloseHandle(h)
	size := uint32(len(buf))
	if r, _, _ := procQueryFullProcessImageNameW().Call(uintptr(h), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size))); r == 0 {
		return title, ""
	}
	return title, clip(filepath.Base(syscall.UTF16ToString(buf[:size])), 120)
}
