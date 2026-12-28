package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

// Local opt-in only. The remote client selects a family, never a filesystem path.
const inkFindHelp = "For find_model use exactly pilot, gui-owl, tinyasr or whisper. Only searches locally configured model roots on devices advertising find_model. Returns relative paths, no file contents."

func inkFamily(s string) bool {
	return slices.Contains([]string{"pilot", "gui-owl", "tinyasr", "whisper"}, s)
}
func inkSearchEnabled(cfg Config) bool {
	if !slices.Contains([]string{"darwin", "windows", "linux"}, runtime.GOOS) {
		return false
	}
	for _, name := range cfg.ModelSearchRoots {
		if filepath.IsAbs(name) {
			return true
		}
	}
	return false
}
func inkMatches(family, relative string) bool {
	path := strings.ToLower(filepath.ToSlash(relative))
	flat := strings.NewReplacer("-", "", "_", "", " ", "", "/", "").Replace(path)
	file := filepath.Base(path)
	if !slices.Contains([]string{".gguf", ".safetensors", ".onnx", ".bin", ".pt", ".gz", ".json"}, filepath.Ext(file)) {
		return false
	}
	if strings.HasSuffix(file, ".json") && file != "adapter_config.json" {
		return false
	}
	if strings.HasSuffix(file, ".gz") && !strings.HasSuffix(file, ".tzf.gz") {
		return false
	}
	switch family {
	case "pilot":
		return strings.Contains(flat, "nabupilot")
	case "gui-owl":
		return strings.Contains(flat, "guiowl")
	case "tinyasr":
		return strings.Contains(flat, "tinyasr") || strings.HasSuffix(file, ".tzf.gz")
	case "whisper":
		return strings.Contains(flat, "whisper") || slices.Contains([]string{"ggml-tiny.bin", "ggml-base.bin", "ggml-small.bin"}, file)
	}
	return false
}

type inkMatch struct {
	Root     int    `json:"root"`
	Relative string `json:"relative_path"`
}

// macOS often spells the same temporary directory /var/folders/... in
// TMPDIR and /private/var/folders/... after EvalSymlinks. Accept only that
// exact prefix change (and /tmp), never a different suffix or a user alias.
func inkMacRootAlias(root, resolved string) bool {
	return (strings.HasPrefix(root, "/var/") || strings.HasPrefix(root, "/tmp/")) &&
		resolved == "/private"+root
}

func inkFind(ctx context.Context, j *Job, cfg Config) Result {
	if j.Operation != "find_model" || !inkFamily(j.Path) || !inkSearchEnabled(cfg) {
		return Result{ExitCode: -1, Error: "model search disabled or invalid family"}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	matches := []inkMatch{}
	count, skipped := 0, 0
	limited := false
	for i, root := range cfg.ModelSearchRoots {
		if !filepath.IsAbs(root) {
			skipped++
			continue
		}
		info, err := os.Lstat(root)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			skipped++
			continue
		}
		if runtime.GOOS == "darwin" {
			// Normalize the walk base once. Keep the per-file symlink and
			// containment checks below intact, including for descendants.
			clean := filepath.Clean(root)
			resolved, err := filepath.EvalSymlinks(root)
			if err != nil || (resolved != clean && !inkMacRootAlias(clean, resolved)) {
				skipped++
				continue
			}
			root = resolved
		}
		err = filepath.WalkDir(root, func(path string, d fs.DirEntry, e error) error {
			if ctx.Err() != nil || count >= 60000 || len(matches) >= 40 {
				limited = true
				return fs.SkipAll
			}
			count++
			if e != nil {
				skipped++
				return nil
			}
			if d.Type()&fs.ModeSymlink != 0 {
				return nil
			}
			if d.IsDir() {
				if path != root && (strings.HasPrefix(d.Name(), ".") || slices.Contains([]string{"node_modules", "venv", "__pycache__"}, d.Name())) {
					return fs.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() {
				return nil
			}
			relative, e := filepath.Rel(root, path)
			if e != nil || !filepath.IsLocal(relative) || len(relative) > 600 {
				return nil
			}
			if !inkMatches(j.Path, relative) {
				return nil
			}
			real, e := filepath.EvalSymlinks(path)
			if e != nil || !strings.EqualFold(filepath.Clean(path), filepath.Clean(real)) {
				skipped++
				return nil
			}
			matches = append(matches, inkMatch{i + 1, filepath.ToSlash(relative)})
			return nil
		})
		if err != nil && !errors.Is(err, fs.SkipAll) {
			skipped++
		}
		if limited {
			break
		}
	}
	if count == 0 {
		return Result{ExitCode: -1, Error: "no readable configured model root"}
	}
	raw, _ := json.Marshal(map[string]any{"matches": matches, "limited": limited, "skipped": skipped})
	return Result{ExitCode: 0, Stdout: string(raw)}
}
