package displaypower

import (
	"errors"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

var systemDir = sync.OnceValue(func() string {
	var buf [32768]uint16
	size, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if size == 0 || size >= uintptr(len(buf)) {
		return ""
	}
	return syscall.UTF16ToString(buf[:size])
})

func systemProc(dll, name string) *syscall.LazyProc {
	root := systemDir()
	if root == "" {
		return nil
	}
	p := syscall.NewLazyDLL(filepath.Join(root, dll)).NewProc(name)
	if p.Find() != nil {
		return nil
	}
	return p
}

var getDisplayConfigBufferSizes = sync.OnceValue(func() *syscall.LazyProc { return systemProc("user32.dll", "GetDisplayConfigBufferSizes") })
var queryDisplayConfig = sync.OnceValue(func() *syscall.LazyProc { return systemProc("user32.dll", "QueryDisplayConfig") })
var getDesktopWindow = sync.OnceValue(func() *syscall.LazyProc { return systemProc("user32.dll", "GetDesktopWindow") })
var sendMessageTimeoutW = sync.OnceValue(func() *syscall.LazyProc { return systemProc("user32.dll", "SendMessageTimeoutW") })
var powerSettingRegisterNotification = sync.OnceValue(func() *syscall.LazyProc { return systemProc("powrprof.dll", "PowerSettingRegisterNotification") })
var powerSettingUnregisterNotification = sync.OnceValue(func() *syscall.LazyProc { return systemProc("powrprof.dll", "PowerSettingUnregisterNotification") })

// Count active target paths rather than desktops. In clone mode both
// monitors can share a source, and the buffer size is only an upper bound.
func activeTargets() (int, error) {
	sizes := getDisplayConfigBufferSizes()
	query := queryDisplayConfig()
	failure := errors.New("cannot determine active Windows displays")
	if sizes == nil || query == nil {
		return 0, failure
	}
	const onlyActive = 2
	var paths, modes uint32
	rc, _, _ := sizes.Call(onlyActive, uintptr(unsafe.Pointer(&paths)), uintptr(unsafe.Pointer(&modes)))
	if rc != 0 || paths == 0 || modes == 0 || paths > 512 || modes > 1024 {
		return 0, failure
	}
	// Opaque, aligned output buffers. The Windows SDK's PATH_INFO and
	// MODE_INFO are 72 and 64 bytes. Only the returned path count is used.
	p := make([][9]uint64, paths)
	m := make([][8]uint64, modes)
	rc, _, _ = query.Call(onlyActive, uintptr(unsafe.Pointer(&paths)), uintptr(unsafe.Pointer(&p[0])), uintptr(unsafe.Pointer(&modes)), uintptr(unsafe.Pointer(&m[0])), 0)
	if rc != 0 {
		return 0, failure
	}
	return int(paths), nil
}

// Send only to the interactive desktop. A broadcast could wait for every
// window, including unrelated hung applications. Never retry on timeout.
func sendOff() error {
	desktop := getDesktopWindow()
	send := sendMessageTimeoutW()
	if desktop == nil || send == nil {
		return errors.New("Windows display power API unavailable")
	}
	hwnd, _, _ := desktop.Call()
	if hwnd == 0 {
		return errors.New("interactive desktop unavailable")
	}
	const (
		wmSysCommand   = 0x0112
		scMonitorPower = 0xF170
		powerOff       = 2
		abortIfHung    = 2
	)
	var reply uintptr
	ok, _, _ := send.Call(hwnd, wmSysCommand, scMonitorPower, powerOff, abortIfHung, 2000, uintptr(unsafe.Pointer(&reply)))
	if ok == 0 {
		return errors.New("Windows did not acknowledge the display request; outcome unknown")
	}
	return nil
}

// GUID_SESSION_DISPLAY_STATUS. A value of zero means off; dimmed is two.
var sessionGUID = syscall.GUID{Data1: 0x2b84c20e, Data2: 0xad23, Data3: 0x4ddf, Data4: [8]byte{0x93, 0xdb, 0x05, 0xff, 0xbd, 0x7e, 0xfc, 0xa5}}

type powerSetting struct {
	GUID        syscall.GUID
	Size, Value uint32
}

var observers sync.Map
var nextObserver atomic.Uintptr
var onPowerChange = syscall.NewCallback(func(id uintptr, event uint32, setting *powerSetting) uintptr {
	const settingChange = 0x8013
	if event == settingChange && setting != nil && setting.GUID == sessionGUID && setting.Size == 4 {
		if v, ok := observers.Load(id); ok {
			v.(*atomic.Bool).Store(setting.Value == 0)
		}
	}
	return 0
})

func watchSession() (func() bool, func()) {
	register := powerSettingRegisterNotification()
	unregister := powerSettingUnregisterNotification()
	if register == nil || unregister == nil {
		return nil, func() {}
	}
	// A unique integer token keeps Go pointers out of retained callback data.
	id := nextObserver.Add(1)
	var off atomic.Bool
	observers.Store(id, &off)
	params := &[2]uintptr{onPowerChange, id}
	var handle uintptr
	const deviceNotifyCallback = 2
	rc, _, _ := register.Call(uintptr(unsafe.Pointer(&sessionGUID)), deviceNotifyCallback, uintptr(unsafe.Pointer(params)), uintptr(unsafe.Pointer(&handle)))
	if rc != 0 {
		observers.Delete(id)
		return nil, func() {}
	}
	return off.Load, func() { unregister.Call(handle); observers.Delete(id); runtime.KeepAlive(params) }
}
