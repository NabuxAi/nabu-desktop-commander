package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"nabulink/internal/displaypower"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// Account access is an interactive, locally authorized channel. No command
// interpreter, arbitrary executables, file deletion or remote configuration.
const accessVersion = "0.7.0-beta.17"
const accessLimit = 128 * 1024

type accessRequest struct {
	Op          string  `json:"op"`
	Root        string  `json:"root,omitempty"`
	Path        string  `json:"path,omitempty"`
	Destination string  `json:"destination,omitempty"`
	Query       string  `json:"query,omitempty"`
	Text        string  `json:"text,omitempty"`
	Expected    string  `json:"expected,omitempty"`
	Offset      int     `json:"offset,omitempty"`
	Input       *Action `json:"input,omitempty"`
	Value       *int    `json:"value,omitempty"`
}
type accessOutput map[string]any
type localAccess struct {
	roots  map[string]string
	screen Desktop
	apps   map[string]string
}

func accessFail(s string) accessOutput { return accessOutput{"error": s} }
func validAccessPath(p string) bool {
	if p == "" || p == "." {
		return true
	}
	if len(p) > 2048 || !filepath.IsLocal(filepath.FromSlash(p)) {
		return false
	}
	for _, s := range strings.Split(p, "/") {
		if !validDownloadName(s) || strings.TrimRight(s, ". ") != s || strings.ContainsAny(s, `<>|"?*`) {
			return false
		}
	}
	return true
}
func accessPath(root *os.Root, p string) (string, error) {
	if !validAccessPath(p) {
		return "", errors.New("invalid relative path")
	}
	if p == "" || p == "." {
		return ".", nil
	}
	var path string
	for i, part := range strings.Split(p, "/") {
		path = filepath.Join(path, part)
		st, e := root.Lstat(path)
		if os.IsNotExist(e) && i == strings.Count(p, "/") {
			return path, nil
		}
		if e != nil || st.Mode()&os.ModeSymlink != 0 || (!st.IsDir() && !st.Mode().IsRegular()) {
			return "", errors.New("entry not accessible")
		}
	}
	return path, nil
}
func accessRead(root *os.Root, path string) ([]byte, error) {
	f, e := root.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() > accessLimit {
		return nil, errors.New("not a small file")
	}
	b, e := io.ReadAll(io.LimitReader(f, accessLimit+1))
	if e != nil || len(b) > accessLimit || !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return nil, errors.New("not UTF-8 text")
	}
	return b, nil
}
func accessTextName(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".txt", ".md", ".csv", ".tsv", ".json", ".log", ".srt", ".vtt":
		return true
	}
	return false
}
func writeAccessText(root *os.Root, path string, req accessRequest) accessOutput {
	if !accessTextName(path) || len(req.Text) > accessLimit || strings.ContainsRune(req.Text, 0) {
		return accessFail("use a supported text document up to 128 KiB")
	}
	update := req.Op == "edit"
	var name = path
	mode := os.FileMode(0600)
	if update {
		b, e := accessRead(root, path)
		if e != nil || hash(string(b)) != req.Expected {
			return accessFail("file changed or unreadable")
		}
		st, e := root.Stat(path)
		if e != nil {
			return accessFail("unavailable")
		}
		mode = st.Mode().Perm()
		name = filepath.Join(filepath.Dir(path), ".nabu-"+token()[:24]+".tmp")
	}
	f, e := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if e != nil {
		return accessFail("already exists or cannot create")
	}
	success := false
	defer func() {
		if !success {
			root.Remove(name)
		}
	}()
	_, e = f.WriteString(req.Text)
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil || ce != nil {
		return accessFail("write failed")
	}
	if update {
		before, e := accessRead(root, path)
		if e != nil || hash(string(before)) != req.Expected {
			return accessFail("file changed before update")
		}
		if root.Rename(name, path) != nil {
			return accessFail("replace failed")
		}
	}
	success = true
	return accessOutput{"sha256": hash(req.Text), "bytes": len(req.Text), "written": true}
}
func accessList(ctx context.Context, root *os.Root, path string, req accessRequest) accessOutput {
	search := req.Op == "search"
	needle := strings.ToLower(strings.TrimSpace(req.Query))
	if req.Offset < 0 || req.Offset > 50000 || search && (needle == "" || len(needle) > 240) {
		return accessFail("invalid offset or query")
	}
	type item struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
	}
	entries := []item{}
	pending := []string{path}
	truncated := false
	scanned := 0
	for len(pending) > 0 {
		if ctx.Err() != nil || scanned >= 50000 {
			truncated = true
			break
		}
		dir := pending[0]
		pending = pending[1:]
		f, e := root.Open(dir)
		if e != nil {
			if dir == path {
				return accessFail("folder unavailable")
			}
			truncated = true
			continue
		}
		items, e := f.ReadDir(50001 - scanned)
		f.Close()
		if e != nil && e != io.EOF {
			if dir == path {
				return accessFail("not a folder")
			}
			truncated = true
			continue
		}
		for _, c := range items {
			if scanned >= 50000 {
				truncated = true
				break
			}
			scanned++
			if !validDownloadName(c.Name()) {
				truncated = true
				continue
			}
			kind := "file"
			if c.Type()&os.ModeSymlink != 0 {
				kind = "link"
			} else if c.IsDir() {
				kind = "folder"
			}
			name := c.Name()
			if search {
				name = filepath.ToSlash(filepath.Join(dir, name))
				if len(name) > 2048 {
					truncated = true
					continue
				}
				if kind == "folder" {
					pending = append(pending, filepath.FromSlash(name))
				}
				if !strings.Contains(strings.ToLower(c.Name()), needle) {
					continue
				}
			}
			entries = append(entries, item{name, kind})
		}
		if !search {
			break
		}
	}
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if (a.Kind == "folder") != (b.Kind == "folder") {
			return a.Kind == "folder"
		}
		return a.Name < b.Name
	})
	start := min(req.Offset, len(entries))
	end := start
	used := 0
	for end < len(entries) && end-start < 80 {
		b, _ := json.Marshal(entries[end])
		if used+len(b) > 75000 {
			break
		}
		used += len(b)
		end++
	}
	out := accessOutput{"entries": entries[start:end], "count": len(entries), "truncated": truncated}
	if end < len(entries) {
		out["next_offset"] = end
	}
	return out
}

func (a localAccess) perform(ctx context.Context, req accessRequest) accessOutput {
	if ctx.Err() != nil {
		return accessFail("session ended")
	}
	switch req.Op {
	case displayOffOp:
		if req != (accessRequest{Op: displayOffOp}) {
			return accessFail("unexpected display power arguments")
		}
		state, err := displaypower.Off(ctx)
		report := accessOutput{"active_targets": state.ActiveTargets, "sent": state.Sent, "session_off": state.SessionOff}
		if err != nil {
			report["error"] = err.Error()
		}
		return report
	case "diagnostic":
		return accessDiagnostics(ctx, req.Query)
	case "status":
		roots, apps := []string{}, []string{}
		for k := range a.roots {
			roots = append(roots, k)
		}
		for k := range a.apps {
			apps = append(apps, k)
		}
		sort.Strings(roots)
		sort.Strings(apps)
		host, _ := os.Hostname()
		return accessOutput{"host": host, "version": accessVersion, "roots": roots, "apps": apps}
	case "downloads":
		dir := a.roots["Downloads"]
		r, e := downloadNames(ctx, dir)
		if e != nil || !validDownloadsResult(r) {
			return accessFail("Downloads unavailable")
		}
		var items []downloadEntry
		if json.Unmarshal([]byte(r.Stdout), &items) != nil {
			return accessFail("invalid listing")
		}
		list := make([][2]string, 0, len(items))
		for _, i := range items {
			tag := "f"
			if i.Kind == "folder" {
				tag = "d"
			} else if i.Kind != "file" {
				r.Truncated = true
				continue
			}
			list = append(list, [2]string{tag, i.Name})
		}
		return accessOutput{"list": list, "truncated": r.Truncated}
	case "screen":
		raw, e := a.screen.Screenshot(ctx)
		if e != nil {
			return accessFail("capture unavailable")
		}
		b, e := boundedCloudScreenshot(raw)
		if e != nil {
			return accessFail("invalid screenshot")
		}
		return accessOutput{"jpeg": base64.StdEncoding.EncodeToString(b)}
	case "input":
		if req.Input == nil {
			return accessFail("input required")
		}
		c := ComputerCommand{DeviceID: "local", Action: *req.Input}
		switch c.Action.Kind {
		case "move", "click", "drag", "key", "scroll", "type":
		default:
			return accessFail("unsupported input")
		}
		if validateComputerCommand(&c) != nil || a.screen.Do(ctx, c.Action) != nil {
			return accessFail("input failed")
		}
		return accessOutput{"dispatched": true}
	case "volume", "mute", "sound":
		c := ComputerCommand{DeviceID: "local", Action: Action{Kind: "volume_status"}}
		if req.Op == "volume" {
			c.Action.Kind = "set_volume"
			c.Volume = req.Value
		}
		if req.Op == "mute" {
			if req.Value == nil || (*req.Value != 1 && *req.Value != 0) {
				return accessFail("expected 0 or 1")
			}
			yes := *req.Value == 1
			c.Action.Kind = "set_mute"
			c.Muted = &yes
		}
		if validateComputerCommand(&c) != nil {
			return accessFail("invalid sound setting")
		}
		msg, e := audioCommand(ctx, c)
		if e != nil {
			return accessFail("sound unavailable")
		}
		return accessOutput{"sound": msg, "ok": true}
	case "app", "url":
		job := &Job{Path: req.Path, Operation: "open_app"}
		if req.Op == "url" {
			job.Operation = "open_url"
		}
		r := desktopJob(ctx, job, Config{AllowDesktopNavigation: true, DesktopApps: a.apps})
		if r.ExitCode != 0 {
			return accessFail("navigation unavailable")
		}
		return accessOutput{"dispatched": true}
	}
	dir, ok := a.roots[req.Root]
	if !ok {
		return accessFail("choose a listed root")
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return accessFail("root unavailable")
	}
	defer root.Close()
	path, e := accessPath(root, req.Path)
	if e != nil {
		return accessFail("invalid path or link")
	}
	switch req.Op {
	case "list", "search":
		return accessList(ctx, root, path, req)
	case "read":
		b, e := accessRead(root, path)
		if e != nil {
			return accessFail("expected UTF-8 text up to 128 KiB")
		}
		return accessOutput{"text": string(b), "sha256": hash(string(b))}
	case "create", "edit":
		return writeAccessText(root, path, req)
	case "mkdir":
		if root.Mkdir(path, 0700) != nil {
			return accessFail("cannot create folder")
		}
		return accessOutput{"created": true}
	case "move":
		dest, e := accessPath(root, req.Destination)
		if e != nil || path == "." || dest == "." {
			return accessFail("invalid destination")
		}
		if _, e := root.Lstat(dest); !os.IsNotExist(e) {
			return accessFail("destination already exists or inaccessible")
		}
		if s, e := root.Lstat(path); e != nil || !s.Mode().IsRegular() || !accessTextName(path) || !accessTextName(dest) {
			return accessFail("move expects a supported text document")
		}
		if noClobberMove(root, path, dest) != nil {
			return accessFail("move failed")
		}
		return accessOutput{"moved": true}
	case "folder":
		if s, e := root.Stat(path); e != nil || !s.IsDir() {
			return accessFail("folder unavailable")
		}
		r := desktopJob(ctx, &Job{Operation: "open_folder", Path: path}, Config{DesktopFolderRoot: dir, AllowDesktopNavigation: true})
		if r.ExitCode != 0 {
			return accessFail("navigation failed")
		}
		return accessOutput{"dispatched": true}
	}
	return accessFail("unsupported operation")
}

func noClobberMove(root *os.Root, from, to string) error {
	if err := root.Link(from, to); err != nil {
		return err
	}
	return root.Remove(from)
}

func accessDeadline(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, 25*time.Second)
}
