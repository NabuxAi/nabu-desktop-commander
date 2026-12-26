package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestOrigin(t *testing.T) {
	dir := t.TempDir()
	py := filepath.Join(dir, ".venv", "bin", "python")
	if runtime.GOOS == "windows" {
		py = filepath.Join(dir, ".venv", "Scripts", "python.exe")
	}
	os.MkdirAll(filepath.Dir(py), 0700)
	for _, path := range []string{py, filepath.Join(dir, "chrome_link.py")} {
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	exe := filepath.Join(dir, "NabuChrome.exe")
	if runtime.GOOS == "darwin" {
		exe = filepath.Join(dir, "bin", "nabuchrome")
	}
	for _, args := range [][]string{nil, {"unrelated"}, {origin, "bad"}, {origin, "--parent-window=1", "argument"}} {
		if _, err := launch(exe, args); err == nil {
			t.Fatal("unexpected launch")
		}
	}
	c, err := launch(exe, []string{origin, "--parent-window=0"})
	if err != nil || c.Args[len(c.Args)-1] != "--native" {
		t.Fatal(err)
	}
}
