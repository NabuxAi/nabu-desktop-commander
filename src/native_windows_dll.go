//go:build windows

package main

import (
	"sync"
	"syscall"
	"unsafe"
)

// Only kernel32 is loaded by name. A bare name for any other DLL is searched
// in several folders, which would let a planted file run; those use the full
// path of the system directory.
var modKernel32 = syscall.NewLazyDLL("kernel32.dll")

var winSysDir = sync.OnceValue(func() string {
	buf := make([]uint16, syscall.MAX_PATH)
	n, _, _ := modKernel32.NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || int(n) >= len(buf) {
		return `C:\Windows\System32`
	}
	return syscall.UTF16ToString(buf[:n])
})

type (
	winDLL  = func() *syscall.LazyDLL
	winProc = func() *syscall.LazyProc
)

func lazyDLL(name string) winDLL {
	return sync.OnceValue(func() *syscall.LazyDLL { return syscall.NewLazyDLL(winSysDir() + `\` + name) })
}

var (
	modUser32 = lazyDLL("user32.dll")
	modGdi32  = lazyDLL("gdi32.dll")
	modShcore = lazyDLL("shcore.dll")
)

// optionalProc is an export some Windows versions lack: calling a missing one
// panics, so check Find() == nil first.
func optionalProc(dll winDLL, name string) winProc {
	return sync.OnceValue(func() *syscall.LazyProc { return dll().NewProc(name) })
}

// winRequired lists every export the adapter cannot work without. It is only
// written while package variables are set up.
var winRequired []winProc

func requiredProc(dll winDLL, name string) winProc {
	p := optionalProc(dll, name)
	winRequired = append(winRequired, p)
	return p
}

// winMissing names the required exports this Windows does not have.
var winMissing = sync.OnceValue(func() (names []string) {
	for _, p := range winRequired {
		if p().Find() != nil {
			names = append(names, p().Name)
		}
	}
	return names
})

func kernel32() *syscall.LazyDLL { return modKernel32 }

// winMsg is MSG, winWndClass is WNDCLASSEXW.
type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      winPoint
	_       uint32
}

type winWndClass struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

// What every window of ours needs. A window file adds the rest it uses with
// requiredProc or optionalProc, and TestWinDLLPaths then checks those too.
var (
	procGetModuleHandleW = requiredProc(kernel32, "GetModuleHandleW")
	procRegisterClassExW = requiredProc(modUser32, "RegisterClassExW")
	procCreateWindowExW  = requiredProc(modUser32, "CreateWindowExW")
	procDefWindowProcW   = requiredProc(modUser32, "DefWindowProcW")
	procShowWindow       = requiredProc(modUser32, "ShowWindow")
	procGetMessageW      = requiredProc(modUser32, "GetMessageW")
	procTranslateMessage = requiredProc(modUser32, "TranslateMessage")
	procDispatchMessageW = requiredProc(modUser32, "DispatchMessageW")
	procPostMessageW     = requiredProc(modUser32, "PostMessageW")
	procPostQuitMessage  = requiredProc(modUser32, "PostQuitMessage")
)

var (
	procProcessIdToSessionId       = requiredProc(kernel32, "ProcessIdToSessionId")
	procQueryFullProcessImageNameW = requiredProc(kernel32, "QueryFullProcessImageNameW")

	procSetProcessDpiAwarenessContext = optionalProc(modUser32, "SetProcessDpiAwarenessContext")
	procSetProcessDPIAware            = optionalProc(modUser32, "SetProcessDPIAware")
	procSetProcessDpiAwareness        = optionalProc(modShcore, "SetProcessDpiAwareness")
	procGetProcessDpiAwareness        = optionalProc(modShcore, "GetProcessDpiAwareness")
	procGetDpiForMonitor              = optionalProc(modShcore, "GetDpiForMonitor")

	procGetSystemMetrics    = requiredProc(modUser32, "GetSystemMetrics")
	procEnumDisplayMonitors = requiredProc(modUser32, "EnumDisplayMonitors")
	procGetMonitorInfoW     = requiredProc(modUser32, "GetMonitorInfoW")

	procOpenInputDesktop          = requiredProc(modUser32, "OpenInputDesktop")
	procCloseDesktop              = requiredProc(modUser32, "CloseDesktop")
	procGetUserObjectInformationW = requiredProc(modUser32, "GetUserObjectInformationW")

	procGetForegroundWindow      = requiredProc(modUser32, "GetForegroundWindow")
	procGetWindowTextW           = requiredProc(modUser32, "GetWindowTextW")
	procGetWindowThreadProcessId = requiredProc(modUser32, "GetWindowThreadProcessId")
	procWindowFromPoint          = requiredProc(modUser32, "WindowFromPoint")

	procSendInput          = requiredProc(modUser32, "SendInput")
	procGetCursorPos       = requiredProc(modUser32, "GetCursorPos")
	procSetCursorPos       = requiredProc(modUser32, "SetCursorPos")
	procGetAsyncKeyState   = requiredProc(modUser32, "GetAsyncKeyState")
	procMapVirtualKeyW     = requiredProc(modUser32, "MapVirtualKeyW")
	procGetDoubleClickTime = requiredProc(modUser32, "GetDoubleClickTime")

	procGetDC                  = requiredProc(modUser32, "GetDC")
	procReleaseDC              = requiredProc(modUser32, "ReleaseDC")
	procCreateCompatibleDC     = requiredProc(modGdi32, "CreateCompatibleDC")
	procCreateCompatibleBitmap = requiredProc(modGdi32, "CreateCompatibleBitmap")
	procSelectObject           = requiredProc(modGdi32, "SelectObject")
	procBitBlt                 = requiredProc(modGdi32, "BitBlt")
	procGetDIBits              = requiredProc(modGdi32, "GetDIBits")
	procDeleteObject           = requiredProc(modGdi32, "DeleteObject")
	procDeleteDC               = requiredProc(modGdi32, "DeleteDC")
)

// winMonitorEnum collects the handles EnumDisplayMonitors reports. The callback
// is created once because Go never frees callbacks; the caller holds mu.
var winMonitorEnum struct {
	mu      sync.Mutex
	handles []uintptr
}

var winMonitorCallback = sync.OnceValue(func() uintptr {
	return syscall.NewCallback(func(monitor, dc, rect, data uintptr) uintptr {
		winMonitorEnum.handles = append(winMonitorEnum.handles, monitor)
		return 1
	})
})
