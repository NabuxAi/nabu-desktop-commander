//go:build linux || darwin

package main

import (
	"errors"
	"os"
	"syscall"
)

// controlLockOpen opens a file and locks it for this process. The system lets go of it when the
// process ends, however it ends.
func controlLockOpen(path string) (*os.File, error) {
	for range 10 {
		f, e := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
		if e != nil {
			return nil, e
		}
		if e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
			f.Close()
			if errors.Is(e, syscall.EWOULDBLOCK) {
				e = errControlLocked
			}
			return nil, e
		}
		// Whoever held it before may have removed it between the two calls.
		mine, e1 := f.Stat()
		there, e2 := os.Stat(path)
		if e1 == nil && e2 == nil && os.SameFile(mine, there) {
			return f, nil
		}
		f.Close()
	}
	return nil, errControlLocked
}

// controlLocked reports whether a living process holds the file.
func controlLocked(path string) bool {
	f, e := os.Open(path)
	if e != nil {
		return false
	}
	defer f.Close()
	return errors.Is(syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB), syscall.EWOULDBLOCK)
}

// controlLockRemove removes the file and lets go of it, in this order: nobody else can have it yet.
func controlLockRemove(f *os.File) {
	_ = os.Remove(f.Name())
	f.Close()
}
