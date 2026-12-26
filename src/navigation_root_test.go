package main

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
)

func TestOpenFolderWithoutFileGrant(t *testing.T) {
	t.Setenv("DISPLAY", ":1")
	dir := t.TempDir()
	cfg := Config{AllowDesktopNavigation: true, DesktopFolderRoot: dir}
	actions, _ := desktopCapabilities(cfg)
	if !slices.Contains(actions, "open_folder") {
		t.Fatal(actions)
	}
	if _, err := desktopCommand(context.Background(), &Job{Operation: "open_folder", Path: "."}, cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := desktopCommand(context.Background(), &Job{Operation: "open_folder", Path: filepath.Dir(dir)}, cfg); err == nil {
		t.Fatal("outside navigation folder")
	}
	for _, op := range []string{"list", "read", "edit", "download"} {
		if res := execute(context.Background(), &Job{Operation: op, Path: "."}, cfg); res.ExitCode == 0 {
			t.Fatal(op)
		}
	}
	cfg.AllowDesktopNavigation = false
	if _, err := desktopCommand(context.Background(), &Job{Operation: "open_folder", Path: "."}, cfg); err == nil {
		t.Fatal("navigation disabled")
	}
	if navigationRoot(Config{FileRoot: dir}) != dir {
		t.Fatal("legacy root unavailable")
	}
}
