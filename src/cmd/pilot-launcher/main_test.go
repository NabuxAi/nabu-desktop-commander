package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestFixedLauncher(t *testing.T) {
	home := filepath.Join(t.TempDir(), "User with spaces")
	base := filepath.Join(home, "NabuPilot", version)
	py := filepath.Join(base, ".venv", "Scripts", "pythonw.exe")
	app := filepath.Join(base, "NabuPilot.exe")
	script := filepath.Join(base, "nabu_ink.py")
	if err := os.MkdirAll(filepath.Dir(py), 0700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{app, py, script} {
		if err := os.WriteFile(p, []byte("stub"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd, e := command(home, app, nil)
	if e != nil || cmd.Dir != base || !reflect.DeepEqual(cmd.Args, []string{py, "-E", "-s", script, "--cloud-open"}) {
		t.Fatalf("unexpected command %v %v", cmd, e)
	}
	for _, args := range [][]string{{"--listen-once"}, {"other.py"}, {"-c", "x"}} {
		if _, err := command(home, app, args); err == nil {
			t.Fatal("accepted arguments")
		}
	}
	if _, err := command(home, filepath.Join(home, "another.exe"), nil); err == nil {
		t.Fatal("accepted another exe")
	}
	if err := os.Remove(py); err != nil {
		t.Fatal(err)
	}
	if _, err := command(home, app, nil); err == nil {
		t.Fatal("accepted incomplete installation")
	}
}
