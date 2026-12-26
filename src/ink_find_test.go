package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInkFind(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "Nabu-Pilot-2B")
	if e := os.Mkdir(home, 0700); e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"adapter_model.safetensors", "unrelated.json", "report.txt"} {
		if e := os.WriteFile(filepath.Join(home, name), []byte("private contents"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	_ = os.Symlink(filepath.Join(home, "report.txt"), filepath.Join(home, "bad.gguf"))
	ctx := context.Background()
	j := &Job{Operation: "find_model", Path: "pilot"}
	if r := execute(ctx, j, Config{AllowDesktopNavigation: true, FileRoot: root}); r.ExitCode == 0 {
		t.Fatal("unrelated grant")
	}
	cfg := Config{ModelSearchRoots: []string{root}}
	if r := execute(ctx, j, cfg); r.ExitCode != 0 || !strings.Contains(r.Stdout, "adapter_model.safetensors") || strings.Contains(r.Stdout, "bad.gguf") || strings.Contains(r.Stdout, "report") || strings.Contains(r.Stdout, "unrelated") || strings.Contains(r.Stdout, "private contents") || strings.Contains(r.Stdout, root) {
		t.Fatalf("bad result %v", r)
	}
	for _, path := range []string{"..", "*", "foo/bar", "C:\\", "pilot x"} {
		j.Path = path
		if validateDesktopTarget(j.Operation, j.Path) == nil || execute(ctx, j, cfg).ExitCode == 0 {
			t.Fatal("invalid family")
		}
	}
	if !inkMatches("gui-owl", "GUI-Owl/model.gguf") || !inkMatches("whisper", "whisper-tiny/model.bin") || !inkMatches("tinyasr", "fa.tzf.gz") {
		t.Fatal("missed model")
	}
}
