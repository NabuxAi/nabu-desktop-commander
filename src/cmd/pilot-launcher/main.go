// NabuPilot.exe is the sole allowed application, not the Python interpreter.
// It accepts no arguments and can only show this user's installed Pilot.
package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const version = "0.7.0-beta.11"

func command(local, exe string, args []string) (*exec.Cmd, error) {
	if len(args) != 0 || !filepath.IsAbs(local) || strings.HasPrefix(local, `\\`) {
		return nil, errors.New("expected a local installation with no arguments")
	}
	dir := filepath.Join(local, "NabuPilot", version)
	if !strings.EqualFold(filepath.Clean(exe), filepath.Join(dir, "NabuPilot.exe")) {
		return nil, errors.New("open the installed copy of Nabu Pilot")
	}
	py := filepath.Join(dir, ".venv", "Scripts", "pythonw.exe")
	script := filepath.Join(dir, "nabu_ink.py")
	for _, p := range []string{exe, py, script} {
		info, err := os.Lstat(p)
		if err != nil || !info.Mode().IsRegular() {
			return nil, errors.New("incomplete Pilot installation")
		}
	}
	cmd := exec.Command(py, "-E", "-s", script, "--cloud-open")
	cmd.Dir = dir
	return cmd, nil
}

func main() {
	if runtime.GOOS != "windows" {
		os.Exit(1)
	}
	exe, err := os.Executable()
	if err != nil {
		os.Exit(1)
	}
	cmd, err := command(os.Getenv("LOCALAPPDATA"), exe, os.Args[1:])
	if err != nil || cmd.Start() != nil {
		os.Exit(1)
	}
	_ = cmd.Process.Release()
}
