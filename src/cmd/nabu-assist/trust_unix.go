//go:build darwin || linux

package main

import (
	"os"
	"syscall"
)

func trusted(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Uid == uint32(os.Geteuid()) && os.Geteuid() != 0 && (info.IsDir() || st.Nlink == 1)
}
