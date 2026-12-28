package main

import (
	"context"
	"encoding/json"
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

func TestInkMacRootAlias(t *testing.T) {
	for _, tt := range []struct {
		root, resolved string
		allow          bool
	}{
		{"/var/folders/ab/T/test/001", "/private/var/folders/ab/T/test/001", true},
		{"/tmp/nabu", "/private/tmp/nabu", true},
		{"/var/folders/link", "/private/var/folders/other", false},
		{"/var/folders/model", "/private/var/folders/Model", false},
		{"/tmpX/project", "/private/tmpX/project", false},
		{"/variable/project", "/private/variable/project", false},
		{"/Users/me/alias", "/private/Users/me/alias", false},
		{"/tmp/model", "/Users/me/model", false},
		{"/var/model", "/private/var/model/extra", false},
	} {
		if inkMacRootAlias(tt.root, tt.resolved) != tt.allow {
			t.Errorf("unexpected root decision for %q -> %q", tt.root, tt.resolved)
		}
	}
}

func TestInkFindOnlyReturnsApprovedRelativeNames(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "models")
	outside := filepath.Join(base, "other")
	for _, dir := range []string{root, outside} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{filepath.Join(root, "whisper-tiny.bin"), filepath.Join(outside, "whisper-other.bin")} {
		if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(root, "redirect")); err != nil {
		t.Skipf("directory symlinks unavailable: %v", err)
	}
	job := &Job{Operation: "find_model", Path: "whisper"}
	result := inkFind(context.Background(), job, Config{ModelSearchRoots: []string{root}})
	var data struct {
		Matches []inkMatch `json:"matches"`
		Skipped int        `json:"skipped"`
	}
	if result.ExitCode != 0 || json.Unmarshal([]byte(result.Stdout), &data) != nil ||
		data.Skipped != 0 || len(data.Matches) != 1 || data.Matches[0] != (inkMatch{1, "whisper-tiny.bin"}) {
		t.Fatalf("unexpected model search result: %+v", result)
	}
	bad := Config{ModelSearchRoots: []string{filepath.Join(root, "redirect")}}
	if got := inkFind(context.Background(), job, bad); got.ExitCode == 0 {
		t.Fatal("accepted a symbolic link as a model root")
	}
}
