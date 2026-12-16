package main

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
)

const maxTransfer = 512 * 1024

func validateTransfer(op, data, expected string) error {
	if op != "edit" {
		if data != "" || expected != "" {
			return errors.New("unexpected transfer fields")
		}
		return nil
	}
	if len(expected) != 64 {
		return errors.New("expected SHA-256 is required")
	}
	if _, e := hex.DecodeString(expected); e != nil {
		return errors.New("invalid SHA-256")
	}
	if len(data) > base64.StdEncoding.EncodedLen(maxTransfer) {
		return errors.New("file exceeds 512 KiB")
	}
	if b, e := base64.StdEncoding.DecodeString(data); e != nil || len(b) > maxTransfer {
		return errors.New("invalid file payload")
	}
	return nil
}
func transferJob(j *Job, cfg Config) Result {
	r := Result{ExitCode: -1}
	bad := func(e error) Result { r.Error = e.Error(); return r }
	if j.Operation == "edit" && !cfg.AllowFileWrite {
		return bad(errors.New("file editing disabled locally"))
	}
	if e := validateTransfer(j.Operation, j.Data, j.ExpectedHash); e != nil {
		return bad(e)
	}
	p, e := withinRoot(cfg.FileRoot, j.Path)
	if e != nil {
		return bad(e)
	}
	f, e := os.Open(p)
	if e != nil {
		return bad(e)
	}
	info, e := f.Stat()
	if e != nil {
		f.Close()
		return bad(e)
	}
	if !info.Mode().IsRegular() {
		f.Close()
		return bad(errors.New("regular files only"))
	}
	b, e := io.ReadAll(io.LimitReader(f, maxTransfer+1))
	f.Close()
	if e != nil {
		return bad(e)
	}
	if len(b) > maxTransfer {
		return bad(errors.New("file exceeds 512 KiB"))
	}
	r.SHA256 = hash(string(b))
	if j.Operation == "download" {
		r.Data = base64.StdEncoding.EncodeToString(b)
		r.ExitCode = 0
		return r
	}
	if r.SHA256 != j.ExpectedHash {
		return bad(errors.New("file changed; download again before editing"))
	}
	next, _ := base64.StdEncoding.DecodeString(j.Data)
	tmp, e := os.CreateTemp(filepath.Dir(p), ".nabu-edit-*")
	if e != nil {
		return bad(e)
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if e = tmp.Chmod(info.Mode().Perm()); e != nil {
		return bad(e)
	}
	if _, e = tmp.Write(next); e != nil {
		return bad(e)
	}
	if e = tmp.Sync(); e != nil {
		return bad(e)
	}
	if e = tmp.Close(); e != nil {
		return bad(e)
	}
	// Recheck before replacing. This is not protection against a hostile local process racing the filesystem.
	check, e := withinRoot(cfg.FileRoot, j.Path)
	if e != nil || check != p {
		return bad(errors.New("path changed"))
	}
	current, e := os.ReadFile(p)
	if e != nil || hash(string(current)) != j.ExpectedHash {
		return bad(errors.New("file changed before replacement"))
	}
	if e = os.Rename(tmp.Name(), p); e != nil {
		return bad(e)
	}
	r.SHA256 = hash(string(next))
	r.ExitCode = 0
	return r
}
