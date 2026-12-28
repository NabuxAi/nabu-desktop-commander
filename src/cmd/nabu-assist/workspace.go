package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const documentLimit = 64 << 10

var invalidDoc = errors.New("Choose a private, regular text document in ~/NabuWorkspace, up to 64 KiB")

func workspace() (*os.Root, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(home, "NabuWorkspace")
	info, e := os.Lstat(path)
	if e != nil || !info.IsDir() || !trusted(info) || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("Run Assist-Mac.command with a private ~/NabuWorkspace first")
	}
	root, e := os.OpenRoot(path)
	if e != nil {
		return nil, e
	}
	actual, e := root.Stat(".")
	if e != nil || !os.SameFile(info, actual) {
		root.Close()
		return nil, errors.New("Workspace changed")
	}
	return root, nil
}
func safeName(n string) bool {
	if n == "" || len(n) > 160 || strings.HasPrefix(n, ".") || strings.ContainsAny(n, "/\\:") || !utf8.ValidString(n) || strings.TrimSpace(n) != n {
		return false
	}
	for _, r := range n {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(" ._-()", r) {
			return false
		}
	}
	switch strings.ToLower(filepath.Ext(n)) {
	case ".txt", ".md", ".csv", ".tsv", ".rst", ".json":
		return true
	}
	return false
}
func validDoc(info os.FileInfo) bool {
	return info != nil && info.Mode().IsRegular() && trusted(info) && info.Size() <= documentLimit && info.Mode().Perm()&0133 == 0
}
func digest(data string) string {
	sum := sha256.Sum256([]byte(data))
	return hex.EncodeToString(sum[:])
}
func plain(t string) bool {
	return len(t) <= documentLimit && utf8.ValidString(t) && strings.IndexFunc(t, func(c rune) bool { return c != '\n' && c != '\t' && c != '\r' && !unicode.IsPrint(c) && c != '\u200c' }) == -1
}
func snapshot(root *os.Root, n string) (string, os.FileInfo, error) {
	info, e := root.Lstat(n)
	if !safeName(n) || e != nil || !validDoc(info) {
		return "", nil, invalidDoc
	}
	file, e := root.Open(n)
	if e != nil {
		return "", nil, invalidDoc
	}
	defer file.Close()
	opened, e := file.Stat()
	if e != nil || !validDoc(opened) || !os.SameFile(info, opened) {
		return "", nil, invalidDoc
	}
	data, e := io.ReadAll(io.LimitReader(file, documentLimit+1))
	if e != nil || !plain(string(data)) {
		return "", nil, invalidDoc
	}
	return string(data), info, nil
}
func (s *session) approve(ctx context.Context, title, detail string) error {
	_, err := s.native(ctx, object{"kind": "review", "title": title, "detail": detail})
	if err != nil {
		return err
	}
	return ctx.Err()
}
func (s *session) document(ctx context.Context, op string, raw []byte) (any, error) {
	if s.root == nil {
		return nil, invalidDoc
	}
	if op == "mac_list" {
		dir, e := s.root.Open(".")
		if e != nil {
			return nil, invalidDoc
		}
		defer dir.Close()
		items, e := dir.ReadDir(501)
		if e != nil && e != io.EOF || len(items) > 500 {
			return nil, errors.New("Workspace unavailable or more than 500 entries")
		}
		names := []string{}
		for _, item := range items {
			if !safeName(item.Name()) {
				continue
			}
			fi, e := s.root.Lstat(item.Name())
			if e == nil && validDoc(fi) {
				names = append(names, item.Name())
			}
		}
		sort.Strings(names)
		if err := s.approve(ctx, "Share these document names?", strings.Join(names, "\n")); err != nil {
			return nil, err
		}
		return names, nil
	}
	var request struct {
		Name, SHA256, Find string
		Replace            *string
	}
	if strict(raw, &request) != nil || !safeName(request.Name) {
		return nil, invalidDoc
	}
	name := request.Name
	data, info, e := snapshot(s.root, name)
	if e != nil {
		return nil, e
	}
	if op == "mac_read" {
		if request.SHA256 != "" || request.Find != "" || request.Replace != nil {
			return nil, invalidDoc
		}
		if e = s.approve(ctx, "Share "+name+" with the assistant?", data); e != nil {
			return nil, e
		}
		return object{"name": name, "text": data, "sha256": digest(data)}, nil
	}
	if op != "mac_edit" || request.Replace == nil || digest(data) != request.SHA256 || request.Find == "" || strings.Count(data, request.Find) != 1 || !plain(request.Find) || !plain(*request.Replace) || request.Find == *request.Replace {
		return nil, errors.New("Read the current file and choose one unique, nonempty passage to replace")
	}
	next := strings.Replace(data, request.Find, *request.Replace, 1)
	if !plain(next) || info.Mode().Perm()&0200 == 0 {
		return nil, invalidDoc
	}
	if _, e = s.native(ctx, object{"kind": "edit", "title": name, "before": data, "after": next, "old": request.Find, "new": *request.Replace}); e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	stage := ".assist-" + randomID()
	f, e := s.root.OpenFile(stage, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return nil, errors.New("Could not stage edit")
	}
	defer s.root.Remove(stage)
	_, e = f.WriteString(next)
	if e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e != nil || closeErr != nil {
		return nil, errors.New("Could not save edit")
	}
	current, latest, e := snapshot(s.root, name)
	if e != nil || !os.SameFile(info, latest) || current != data || latest.Mode() != info.Mode() || ctx.Err() != nil {
		return nil, errors.New("Document changed or review expired. Read it again")
	}
	if e = s.root.Rename(stage, name); e != nil {
		return nil, errors.New("Could not replace document")
	}
	return object{"name": name, "sha256": digest(next), "saved": true}, nil
}

func (s *session) command(ctx context.Context, raw []byte) (any, error) {
	var q struct{ Command string }
	cmds := map[string][]string{"sw_vers": {"/usr/bin/sw_vers"}, "uname": {"/usr/bin/uname", "-m"}, "uptime": {"/usr/bin/uptime"}, "df": {"/bin/df", "-h", "."}, "pwd": {"/bin/pwd"}, "date": {"/bin/date"}}
	if strict(raw, &q) != nil || len(cmds[q.Command]) == 0 {
		return nil, errors.New("Unknown diagnostic")
	}
	args := cmds[q.Command]
	if err := s.approve(ctx, "Run this command and share its output?", strings.Join(args, " ")); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, args[0], args[1:]...)
	c.Env = []string{"PATH=/bin:/usr/bin", "LANG=C"}
	c.Dir = s.root.Name()
	output, err := c.Output()
	if err != nil || len(output) > 8192 {
		return nil, errors.New("Diagnostic failed or exceeded its output limit")
	}
	return object{"command": q.Command, "stdout": string(output), "exit_code": 0}, nil
}
