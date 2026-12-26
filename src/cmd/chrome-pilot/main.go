// Nabu Chrome native messaging launcher for a single explicitly installed extension.
package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const origin = "chrome-extension://lielllmijckbcdpdgmmpblchcfifddkg/"

func launch(exe string, args []string) (*exec.Cmd, error) {
	if len(args) < 1 || len(args) > 2 || args[0] != origin || (len(args) == 2 && !strings.HasPrefix(args[1], "--parent-window=")) {
		return nil, errors.New("unrecognized extension")
	}
	base := filepath.Dir(exe)
	if runtime.GOOS == "darwin" {
		base = filepath.Dir(base)
	}
	python := filepath.Join(base, ".venv", "bin", "python")
	if runtime.GOOS == "windows" {
		python = filepath.Join(base, ".venv", "Scripts", "python.exe")
	}
	script := filepath.Join(base, "chrome_link.py")
	for _, p := range []string{script, python} {
		if info, err := os.Stat(p); err != nil || !info.Mode().IsRegular() {
			return nil, errors.New("missing installed component")
		}
	}
	c := exec.Command(python, "-E", "-s", "-u", script, "--native")
	c.Stdin = os.Stdin
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	c.Dir = base
	return c, nil
}
func main() {
	exe, err := os.Executable()
	if err != nil {
		os.Exit(1)
	}
	c, err := launch(exe, os.Args[1:])
	if err != nil || c.Run() != nil {
		os.Exit(1)
	}
}
