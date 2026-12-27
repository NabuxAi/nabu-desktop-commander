package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"sort"
	"strings"

	"unicode"
	"unicode/utf8"
)

const (
	downloadsLimit = 1000
	downloadsBytes = 100 * 1024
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
