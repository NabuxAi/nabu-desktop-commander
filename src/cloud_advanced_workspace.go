package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

const advancedFileLimit = 256 * 1024

// Use a directory handle, not a check-then-open absolute path. The configured
// root must be a dedicated workspace without untrusted mounts or hard links.
func advancedWorkspaceRead(j *Job, workspace string) Result {
	fail := func(s string) Result { return Result{ExitCode: 1, Error: s} }
	if workspace == "" || !advancedTargetValid(j.Operation, j.Path) {
		return fail("invalid workspace path")
	}
	root, e := os.OpenRoot(workspace)
	if e != nil {
		return fail("workspace unavailable")
	}
	defer root.Close()
	name := filepath.FromSlash(j.Path)
	info, e := root.Stat(name)
	if e != nil {
		return fail("workspace entry unavailable")
	}
	if j.Operation == "advanced_file_list" && !info.IsDir() {
		return fail("not a directory")
	}
	if j.Operation == "advanced_file_read" && !info.Mode().IsRegular() {
		return fail("not a regular file")
	}
	f, e := root.Open(name)
	if e != nil {
		return fail("workspace open denied")
	}
	defer f.Close()
	info, e = f.Stat()
	if e != nil {
		return fail("workspace stat failed")
	}
	if j.Operation == "advanced_file_list" {
		if !info.IsDir() {
			return fail("not a directory")
		}
		entries, e := f.ReadDir(501)
		if e != nil && e != io.EOF {
			return fail("directory read failed")
		}
		truncated := len(entries) > 500
		if truncated {
			entries = entries[:500]
		}
		out := []map[string]any{}
		for _, x := range entries {
			out = append(out, map[string]any{"name": x.Name(), "directory": x.IsDir(), "symlink": x.Type()&os.ModeSymlink != 0})
		}
		b, _ := json.Marshal(out)
		if len(b) > maxOutput {
			return fail("directory listing exceeds limit")
		}
		return Result{Stdout: string(b), Truncated: truncated}
	}
	if j.Operation != "advanced_file_read" || !info.Mode().IsRegular() {
		return fail("not a regular file")
	}
	b, e := io.ReadAll(io.LimitReader(f, maxOutput+1))
	if e != nil {
		return fail("file read failed")
	}
	truncated := len(b) > maxOutput
	if truncated {
		b = b[:maxOutput]
	}
	return Result{Stdout: string(b), Truncated: truncated}
}

// Local primitive only: do not expose this through MCP until ephemeral upload
// storage, explicit per-request consent and dispatch authorization are wired.
func advancedWorkspaceCreate(ctx context.Context, cfg Config, target string, data []byte, expected string) error {
	if !cfg.AllowFileWrite || cfg.FileRoot == "" || target == "." || !advancedTargetValid("advanced_file_read", target) || len(data) > advancedFileLimit {
		return errors.New("file create denied")
	}
	sum := sha256.Sum256(data)
	if expected != hex.EncodeToString(sum[:]) {
		return errors.New("file checksum mismatch")
	}
	if e := ctx.Err(); e != nil {
		return e
	}
	root, e := os.OpenRoot(cfg.FileRoot)
	if e != nil {
		return e
	}
	defer root.Close()
	f, e := root.OpenFile(filepath.FromSlash(target), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	n, e := f.Write(data)
	if e == nil && n != len(data) {
		e = io.ErrShortWrite
	}
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e == nil {
		e = closeErr
	}
	if e != nil {
		return errors.New("file create incomplete; inspect workspace locally")
	}
	return nil
}
