package main

import (
	"errors"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// FOLDERID_Downloads follows the interactive user's Windows folder settings.
// Reject remote drives, volumes rooted at Downloads, and reparse points.
func windowsDownloads() (string, error) {
	unavailable := errors.New("local Windows Downloads unavailable")
	kernel := syscall.NewLazyDLL("kernel32.dll")
	var system [1024]uint16
	n, _, _ := kernel.NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&system[0])), uintptr(len(system)))
	if n == 0 || n >= uintptr(len(system)) {
		return "", unavailable
	}
	systemDir := syscall.UTF16ToString(system[:n])
	if !filepath.IsAbs(systemDir) {
		return "", unavailable
	}
	known := syscall.NewLazyDLL(filepath.Join(systemDir, "shell32.dll")).NewProc("SHGetKnownFolderPath")
	free := syscall.NewLazyDLL(filepath.Join(systemDir, "ole32.dll")).NewProc("CoTaskMemFree")
	if known.Find() != nil || free.Find() != nil {
		return "", unavailable
	}
	id := syscall.GUID{Data1: 0x374DE290, Data2: 0x123F, Data3: 0x4565, Data4: [8]byte{0x91, 0x64, 0x39, 0xC4, 0x92, 0x5E, 0x46, 0x7B}}
	var ptr *uint16
	// KF_FLAG_DONT_VERIFY avoids resolving remote locations before checking the volume.
	hr, _, _ := known.Call(uintptr(unsafe.Pointer(&id)), 0x4000, 0, uintptr(unsafe.Pointer(&ptr)))
	if ptr != nil {
		defer free.Call(uintptr(unsafe.Pointer(ptr)))
	}
	if hr != 0 || ptr == nil {
		return "", unavailable
	}
	length := 0
	for length < 32768 && *(*uint16)(unsafe.Add(unsafe.Pointer(ptr), length*2)) != 0 {
		length++
	}
	if length == 0 || length == 32768 {
		return "", unavailable
	}
	dir := filepath.Clean(syscall.UTF16ToString(unsafe.Slice(ptr, length)))
	volume := filepath.VolumeName(dir)
	if !filepath.IsAbs(dir) || len(volume) != 2 || volume[1] != ':' || strings.Contains(dir[2:], ":") || filepath.Dir(dir) == dir {
		return "", unavailable
	}
	root, err := syscall.UTF16PtrFromString(volume + `\`)
	if err != nil {
		return "", unavailable
	}
	drive, _, _ := kernel.NewProc("GetDriveTypeW").Call(uintptr(unsafe.Pointer(root)))
	if drive != 3 {
		return "", unavailable
	} // DRIVE_FIXED
	// Check ancestors before touching a deeper path.
	var path = volume + `\`
	for _, part := range strings.Split(dir[3:], `\`) {
		path = filepath.Join(path, part)
		w, err := syscall.UTF16PtrFromString(path)
		if err != nil {
			return "", unavailable
		}
		attrs, err := syscall.GetFileAttributes(w)
		if err != nil || attrs&syscall.FILE_ATTRIBUTE_DIRECTORY == 0 || attrs&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return "", unavailable
		}
	}
	return dir, nil
}
