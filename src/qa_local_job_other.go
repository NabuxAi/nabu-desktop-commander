//go:build !windows

package main

import "os"

// Elsewhere an emulator is stopped only when this program ends normally.
func tieToThisProcess(*os.Process) error { return nil }
