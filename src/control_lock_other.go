//go:build !windows && !linux && !darwin

package main

import (
	"errors"
	"os"
)

func controlLockOpen(string) (*os.File, error) {
	return nil, errors.New("control sessions are not supported on this system")
}
func controlLocked(string) bool    { return false }
func controlLockRemove(f *os.File) { f.Close() }
