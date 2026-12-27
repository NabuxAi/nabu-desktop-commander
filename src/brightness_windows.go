package main

import (
	"errors"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"syscall"
	"unsafe"
)

// Match the PHYSICAL_MONITOR and RECT layouts from the Windows SDK.
type monitorHandle struct {
	handle      uintptr
	description [128]uint16
}
type displayPosition struct {
	handle uintptr
	x, y   int32
}

// Allocate a single callback for the process. The slice belongs to this
// synchronous EnumDisplayMonitors call, including on concurrent status reads.
var collectMonitor = syscall.NewCallback(func(h, dc uintptr, rect *[4]int32, items *[]displayPosition) uintptr {
	*items = append(*items, displayPosition{h, rect[0], rect[1]})
	return 1
})

// Resolve the system DLLs once per agent, including across repeated status requests.
type monitorAPI struct {
	enum, count, fetch, destroy, get, set *syscall.LazyProc
}

var systemMonitors = sync.OnceValues(func() (*monitorAPI, error) {
	unready := errors.New("Windows monitor configuration API unavailable")
	var dir [32768]uint16
	n, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&dir[0])), uintptr(len(dir)))
	if n == 0 || n >= uintptr(len(dir)) {
		return nil, unready
	}
	root := syscall.UTF16ToString(dir[:n])
	user := syscall.NewLazyDLL(filepath.Join(root, "user32.dll"))
	api := syscall.NewLazyDLL(filepath.Join(root, "dxva2.dll"))
	enum := user.NewProc("EnumDisplayMonitors")
	count := api.NewProc("GetNumberOfPhysicalMonitorsFromHMONITOR")
	fetch := api.NewProc("GetPhysicalMonitorsFromHMONITOR")
	destroy := api.NewProc("DestroyPhysicalMonitor")
	get := api.NewProc("GetMonitorBrightness")
	set := api.NewProc("SetMonitorBrightness")
	for _, fn := range []*syscall.LazyProc{enum, count, fetch, destroy, get, set} {
		if fn.Find() != nil {
			return nil, unready
		}
	}
	return &monitorAPI{enum, count, fetch, destroy, get, set}, nil
})

func openDisplays() ([]physicalDisplay, func(), error) {
	api, err := systemMonitors()
	if err != nil {
		return nil, nil, err
	}
	var logical []displayPosition
	ok, _, _ := api.enum.Call(0, 0, collectMonitor, uintptr(unsafe.Pointer(&logical)))
	runtime.KeepAlive(&logical)
	if ok == 0 || len(logical) == 0 {
		return nil, nil, errors.New("no Windows display found")
	}
	sort.SliceStable(logical, func(i, j int) bool {
		a, b := logical[i], logical[j]
		if a.x == b.x {
			return a.y < b.y
		}
		return a.x < b.x
	})
	var panels []physicalDisplay
	var handles []uintptr
	release := func() {
		for _, h := range handles {
			api.destroy.Call(h)
		}
		handles = nil
	}
	for _, item := range logical {
		var number uint32
		ok, _, _ = api.count.Call(item.handle, uintptr(unsafe.Pointer(&number)))
		if ok == 0 || number == 0 {
			panels = append(panels, physicalDisplay{})
			continue
		}
		if number > 2 || len(panels)+int(number) > 2 {
			release()
			return nil, nil, errors.New("more than two physical displays; no change made")
		}
		items := make([]monitorHandle, number)
		ok, _, _ = api.fetch.Call(item.handle, uintptr(number), uintptr(unsafe.Pointer(&items[0])))
		if ok == 0 {
			panels = append(panels, make([]physicalDisplay, number)...)
			continue
		}
		for _, m := range items {
			h := m.handle
			handles = append(handles, h)
			panels = append(panels, physicalDisplay{
				read: func() (lightRange, bool) {
					var v lightRange
					ret, _, _ := api.get.Call(h, uintptr(unsafe.Pointer(&v.min)), uintptr(unsafe.Pointer(&v.current)), uintptr(unsafe.Pointer(&v.max)))
					return v, ret != 0
				},
				set: func(level uint32) bool {
					ret, _, _ := api.set.Call(h, uintptr(level))
					return ret != 0
				},
			})
		}
	}
	return panels, release, nil
}
