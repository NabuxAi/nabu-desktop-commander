package main

import (
	"errors"
	"os"
	"syscall"
)

// controlLockOpen opens a file so that no other process can open it for writing or remove it.
// Windows lets go of it when this process ends, however it ends.
func controlLockOpen(path string) (*os.File, error) {
	return controlLockHandle(path, syscall.GENERIC_READ|syscall.GENERIC_WRITE, syscall.OPEN_ALWAYS)
}

func controlLockHandle(path string, access, disposition uint32) (*os.File, error) {
	name, e := syscall.UTF16PtrFromString(path)
	if e != nil {
		return nil, e
	}
	h, e := syscall.CreateFile(name, access, syscall.FILE_SHARE_READ, nil, disposition, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	const sharingViolation = syscall.Errno(32)
	if errors.Is(e, sharingViolation) {
		return nil, errControlLocked
	}
	if e != nil {
		return nil, e
	}
	return os.NewFile(uintptr(h), path), nil
}

// controlLocked reports whether a living process holds the file.
func controlLocked(path string) bool {
	f, e := controlLockHandle(path, syscall.GENERIC_READ, syscall.OPEN_EXISTING)
	if e == nil {
		f.Close()
	}
	return errors.Is(e, errControlLocked)
}

// controlLockRemove lets go of the file and removes it. If somebody else takes it in between, the
// file stays, because Windows does not remove a file that is held.
func controlLockRemove(f *os.File) {
	f.Close()
	_ = os.Remove(f.Name())
}
