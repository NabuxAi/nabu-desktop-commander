package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestAdvancedWorkspaceRootAndCreate(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if e := os.WriteFile(filepath.Join(outside, "secret"), []byte("private"), 0600); e != nil {
		t.Fatal(e)
	}
	cfg := Config{FileRoot: root, AllowFileWrite: true}
	data := []byte("fixture")
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	if e := advancedWorkspaceCreate(context.Background(), cfg, "hello", data, hash); e != nil {
		t.Fatal(e)
	}
	if e := advancedWorkspaceCreate(context.Background(), cfg, "hello", data, hash); e == nil {
		t.Fatal("overwrite accepted")
	}
	if e := advancedWorkspaceCreate(context.Background(), cfg, "../escape", data, hash); e == nil {
		t.Fatal("escape accepted")
	}
	if e := advancedWorkspaceCreate(context.Background(), cfg, "bad", data, "wrong"); e == nil {
		t.Fatal("bad hash accepted")
	}
	cfg.AllowFileWrite = false
	if e := advancedWorkspaceCreate(context.Background(), cfg, "disabled", data, hash); e == nil {
		t.Fatal("disabled write accepted")
	}
	r := advancedWorkspaceRead(&Job{Operation: "advanced_file_read", Path: "hello"}, root)
	if r.ExitCode != 0 || r.Stdout != "fixture" {
		t.Fatal(r)
	}
	if e := os.Symlink(outside, filepath.Join(root, "escape")); e != nil {
		t.Log("symlink fixture unavailable:", e)
		return
	}
	if r := advancedWorkspaceRead(&Job{Operation: "advanced_file_read", Path: "escape/secret"}, root); r.ExitCode == 0 {
		t.Fatal("symlink escape accepted")
	}
	cfg.AllowFileWrite = true
	if e := advancedWorkspaceCreate(context.Background(), cfg, "escape/new", data, hash); e == nil {
		t.Fatal("symlink write escape accepted")
	}
}
