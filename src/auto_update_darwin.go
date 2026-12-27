package main

import (
	"os"
	"syscall"
)

// Preserve the login agent's PID so launchd retains control of its lifetime.
func resumeMacAgent(exe, cfg string) error {
	return syscall.Exec(exe, []string{exe, "agent", "--config", cfg}, os.Environ())
}
