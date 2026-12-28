package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

// The Mac app owns the write end of this pipe. Keep the selected directory
// out of argv, the persisted enrollment, the heartbeat and the file APIs.
type navigationSession struct {
	root  string
	dir   os.FileInfo
	since time.Time
}

func readNavigationSession(cfg Config, r io.Reader, stop func()) (*navigationSession, error) {
	bad := errors.New("invalid navigation folder or navigation disabled")
	if !cfg.AllowDesktopNavigation || cfg.Server != nabuOrigin || cfg.DeviceID == "" {
		return nil, bad
	}
	reader := bufio.NewReaderSize(r, 8192)
	line, err := reader.ReadSlice('\n')
	var dir string
	if err != nil || json.Unmarshal(line, &dir) != nil || !filepath.IsAbs(dir) ||
		filepath.Clean(dir) != dir || strings.HasPrefix(dir, `\\`) || strings.IndexFunc(dir, unicode.IsControl) >= 0 {
		return nil, bad
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, bad
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil || root == filepath.Dir(root) || macApplicationFolder(root) {
		return nil, bad
	}
	// A closed pipe, lost parent or extra input ends the whole session.
	go func() { _, _ = reader.ReadByte(); stop() }()
	return &navigationSession{root: root, dir: info, since: time.Now().UTC()}, nil
}

func macApplicationFolder(path string) bool {
	// An application bundle is a directory, but "open" may execute it.
	switch strings.ToLower(filepath.Ext(path)) {
	case ".app", ".workflow", ".action", ".service", ".bundle", ".prefpane", ".plugin", ".pkg", ".mpkg":
		return true
	}
	return false
}

func navigationDestination(cfg Config, job *Job) (string, error) {
	denied := errors.New("choose an existing folder inside the approved directory; use . for the directory itself")
	root := navigationRoot(cfg)
	if s := cfg.navigation; s != nil {
		// Reject jobs queued before this connection and a replaced selection.
		if job.DeviceID != cfg.DeviceID || job.Owner == "" || job.Status != "running" || job.Created.Before(s.since) ||
			time.Since(job.Created) >= time.Minute || time.Until(job.Created) > 5*time.Second ||
			!filepath.IsLocal(job.Path) || filepath.Clean(job.Path) != job.Path {
			return "", errors.New("a fresh request with a relative folder path is required; use . for the approved folder")
		}
		info, err := os.Lstat(root)
		if err != nil || !info.IsDir() || !os.SameFile(s.dir, info) {
			return "", errors.New("the selected folder changed; reconnect after choosing it again")
		}
	}
	// Do not expose local file paths or OS errors in remote results.
	path, err := withinRoot(root, job.Path)
	if err != nil {
		return "", denied
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return "", denied
	}
	return path, nil
}
