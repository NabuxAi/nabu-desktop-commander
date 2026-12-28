package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

//go:embed dashboard.html
var dashboardHTML string

func dashboard(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' blob: data:; font-src 'self'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	page := dashboardHTML
	if r.URL.Path == "/connect" {
		if os.Getenv("NABU_CLOUD_MCP_MODE") == "public" {
			page = hostedSite().dashboard
		}
		page = strings.Replace(page, "<html lang=\"en\">", "<html lang=\"en\" data-interface=\"cloud\">", 1)
	}
	io.WriteString(w, page)
}
func (g *Gateway) jobs(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := []Job{}
	for _, j := range g.state.Jobs {
		if !g.jobVisible(r, j) {
			continue
		}
		c := *j
		if c.Status == "queued" && (time.Since(c.Created) >= time.Hour || (c.Operation=="pilot" && time.Since(c.Created)>=2*time.Minute)) {
			c.Status = "expired"
		}
		if c.Status == "running" && time.Since(c.Started) > time.Duration(c.Timeout+60)*time.Second {
			c.Status = "unknown"
		}
		c.Result = nil
		c.Data = ""
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	if len(out) > 200 {
		out = out[:200]
	}
	write(w, 200, out)
}
func (g *Gateway) cancelJob(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	j := g.state.Jobs[r.PathValue("id")]
	if !g.jobVisible(r, j) {
		fail(w, 404, "not found")
		return
	}
	if j.Status != "queued" {
		fail(w, 409, "only queued jobs can be cancelled")
		return
	}
	j.Status = "cancelled"
	if !g.persist(w) {
		j.Status = "queued"
		return
	}
	g.signal()
	write(w, 200, j)
}

// Only existing paths inside an explicitly configured local root are accepted.
// Symlinks are resolved; this is a convenience restriction, not an OS sandbox.
func withinRoot(root, path string) (string, error) {
	if root == "" {
		return "", errors.New("local file access disabled")
	}
	root, e := filepath.Abs(root)
	if e != nil {
		return "", e
	}
	root, e = filepath.EvalSymlinks(root)
	if e != nil {
		return "", e
	}
	if path == "" {
		path = "."
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	path, e = filepath.EvalSymlinks(path)
	if e != nil {
		return "", e
	}
	rel, e := filepath.Rel(root, path)
	if e != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("path outside configured root")
	}
	return path, nil
}
func fileJob(j *Job, root string) Result {
	r := Result{ExitCode: -1}
	p, e := withinRoot(root, j.Path)
	if e != nil {
		r.Error = e.Error()
		return r
	}
	info, e := os.Stat(p)
	if e != nil {
		r.Error = e.Error()
		return r
	}
	if j.Operation == "list" {
		if !info.IsDir() {
			r.Error = "not a directory"
			return r
		}
		f, e := os.Open(p)
		if e != nil {
			r.Error = e.Error()
			return r
		}
		defer f.Close()
		entries, e := f.ReadDir(501)
		if e != nil && e != io.EOF {
			r.Error = e.Error()
			return r
		}
		if len(entries) > 500 {
			entries = entries[:500]
			r.Truncated = true
		}
		out := []map[string]any{}
		for _, x := range entries {
			out = append(out, map[string]any{"name": x.Name(), "directory": x.IsDir(), "symlink": x.Type()&os.ModeSymlink != 0})
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		if len(b) > maxOutput {
			b = b[:maxOutput]
			r.Truncated = true
		}
		r.Stdout = string(b)
	} else {
		if !info.Mode().IsRegular() {
			r.Error = "only regular files can be read"
			return r
		}
		f, e := os.Open(p)
		if e != nil {
			r.Error = e.Error()
			return r
		}
		defer f.Close()
		b, e := io.ReadAll(io.LimitReader(f, maxOutput+1))
		if e != nil {
			r.Error = e.Error()
			return r
		}
		if len(b) > maxOutput {
			r.Truncated = true
			b = b[:maxOutput]
		}
		r.Stdout = string(b)
	}
	r.ExitCode = 0
	return r
}
