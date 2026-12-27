package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	downloadsOp       = "list_downloads"
	downloadsResultOp = "downloads_result"
	downloadsLimit    = 1000
	downloadsBytes    = 100 * 1024
)

type downloadEntry struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

func validDownloadName(name string) bool {
	return name != "" && name != "." && name != ".." && len(name) <= 1020 && utf8.ValidString(name) &&
		!strings.ContainsAny(name, `/\:`) && strings.IndexFunc(name, unicode.IsControl) < 0
}

func validDownloadsResult(r Result) bool {
	if r.Data != "" || r.SHA256 != "" || r.Stderr != "" || len(r.Stdout) > downloadsBytes {
		return false
	}
	if r.ExitCode != 0 || r.Error != "" {
		return r.Stdout == "" && !r.Truncated && len(r.Error) <= 256
	}
	var entries []downloadEntry
	if pilotDecode([]byte(r.Stdout), &entries) != nil || entries == nil || len(entries) > downloadsLimit {
		return false
	}
	for _, e := range entries {
		if !validDownloadName(e.Name) || (e.Kind != "file" && e.Kind != "folder" && e.Kind != "link" && e.Kind != "other") {
			return false
		}
	}
	return true
}

// Read only directory entries on a pinned handle. Never open or stat a child.
func downloadNames(ctx context.Context, dir string) (Result, error) {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || filepath.Dir(dir) == dir {
		return Result{}, errors.New("invalid root")
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return Result{}, errors.New("not a directory")
	}
	f, err := os.Open(dir)
	if err != nil {
		return Result{}, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return Result{}, errors.New("directory changed")
	}
	items, err := f.ReadDir(downloadsLimit + 1)
	if err != nil && err != io.EOF {
		return Result{}, err
	}
	entries := make([]downloadEntry, 0, len(items))
	truncated := false
	used := 2
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		if len(entries) >= downloadsLimit {
			truncated = true
			break
		}
		if !validDownloadName(item.Name()) {
			truncated = true
			continue
		}
		e := downloadEntry{Name: item.Name(), Kind: "other"}
		switch {
		case item.Type()&os.ModeSymlink != 0:
			e.Kind = "link"
		case item.IsDir():
			e.Kind = "folder"
		case item.Type().IsRegular():
			e.Kind = "file"
		}
		b, err := json.Marshal(e)
		if err != nil {
			return Result{}, err
		}
		used += len(b) + 1
		if used > downloadsBytes {
			truncated = true
			break
		}
		entries = append(entries, e)
	}
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if (a.Kind == "folder") != (b.Kind == "folder") {
			return a.Kind == "folder"
		}
		return a.Name < b.Name
	})
	b, err := json.Marshal(entries)
	return Result{Stdout: string(b), Truncated: truncated}, err
}

func validDownloadsJob(j *Job) bool {
	return j != nil && j.Operation == downloadsOp && j.DeviceID != "" && j.Owner != "" && j.CloudSubject == j.Owner &&
		j.CloudAdvancedScope == cloudFiles.scope() && time.Now().Before(j.CloudAdvancedExpires) &&
		j.Path == "" && len(j.Argv) == 0 && j.Data == "" && j.Cwd == "" && j.ExpectedHash == "" && len(j.PilotSteps) == 0
}

func approvedDownloads(ctx context.Context, j *Job, cfg Config, resolve func() (string, error), approve func(context.Context, string) error) Result {
	deny := func(msg string) Result { return Result{ExitCode: 1, Error: msg} }
	if !cfg.AllowDownloadsList || !validDownloadsJob(j) || cfg.DeviceID != j.DeviceID {
		return deny("downloads unavailable")
	}
	ctx, cancel := context.WithDeadline(ctx, minTimeForDownloads(j.CloudAdvancedExpires, time.Now().Add(45*time.Second)))
	defer cancel()
	if ctx.Err() != nil || approve(ctx, "Share the names and types of up to 1,000 items in your Windows Downloads folder with your Nabu account for this request? No file contents or subfolder listings will be shared.") != nil || ctx.Err() != nil {
		return deny("approval declined or expired")
	}
	dir, err := resolve()
	if err != nil || ctx.Err() != nil {
		return deny("downloads unavailable")
	}
	r, err := downloadNames(ctx, dir)
	if err != nil || ctx.Err() != nil {
		return deny("downloads unavailable")
	}
	return r
}

func minTimeForDownloads(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func executeDownloads(ctx context.Context, j *Job, cfg Config) Result {
	if runtime.GOOS != "windows" {
		return Result{ExitCode: 1, Error: "Windows required"}
	}
	return approvedDownloads(ctx, j, cfg, windowsDownloads, approveLocalMessage)
}
