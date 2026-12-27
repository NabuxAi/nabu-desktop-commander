// One-shot, offline Windows launcher for the same command as the agent.
// No registration, persistence, network or administrator rights.
package main

import (
	"context"
	"nabulink/internal/displaypower"
	"os"
	"syscall"
	"time"
	"unsafe"
)

func main() {
	if len(os.Args) != 1 {
		os.Exit(2)
	}
	// Let the user release the mouse or Enter key before requesting standby.
	time.Sleep(800 * time.Millisecond)
	report, err := displaypower.Off(context.Background())
	if err != nil {
		if !report.Sent {
			message, _ := syscall.UTF16PtrFromString(err.Error())
			title, _ := syscall.UTF16PtrFromString("Nabu Commander | Monitors")
			syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(message)), uintptr(unsafe.Pointer(title)), 0x30)
		}
		os.Exit(1)
	}
}
