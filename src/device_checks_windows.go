package main

import (
	"errors"
	"path/filepath"
	"syscall"
	"unsafe"
)

func checkPowerShell() (string, error) {
	var path [32768]uint16
	n, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)))
	if n == 0 || n >= uintptr(len(path)) {
		return "", errors.New("Windows system directory unavailable")
	}
	return filepath.Join(syscall.UTF16ToString(path[:n]), "WindowsPowerShell", "v1.0", "powershell.exe"), nil
}
