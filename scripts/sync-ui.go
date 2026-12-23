// Copies the shared blocks of src/ui into every page that has their markers.
// Run from the repository root:
//
//	go run scripts/sync-ui.go          write the pages
//	go run scripts/sync-ui.go -check   write nothing, exit 1 when a page is out of date
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type sharedBlock struct{ source, open, close string }

// Keep this list equal to uiBlocks in src/ui_blocks_test.go.
var sharedBlocks = []sharedBlock{
	{"src/ui/nabu-theme.css", "/*<nabu-theme v1>*/", "/*</nabu-theme>*/"},
	{"src/ui/nabu-ui.js", "/*<nabu-ui v1>*/", "/*</nabu-ui>*/"},
	{"src/ui/nabu-early.js", "/*<nabu-early v1>*/", "/*</nabu-early>*/"},
}

// syncBlock replaces what stands between one pair of markers with body, byte for byte.
func syncBlock(page, open, close, body string) (string, error) {
	for _, m := range []string{open, close} {
		if n := strings.Count(page, m); n != 1 {
			return "", fmt.Errorf("marker %s: want it once, found it %d times", m, n)
		}
		if strings.Contains(body, m) {
			return "", fmt.Errorf("the source itself contains the marker %s", m)
		}
	}
	from, to := strings.Index(page, open)+len(open), strings.Index(page, close)
	if to < from {
		return "", fmt.Errorf("marker %s stands before %s", close, open)
	}
	return page[:from] + body + page[to:], nil
}

func syncPages(root string, check bool) (stale int, err error) {
	var pages []string
	for _, glob := range []string{"src/*.html", "src/trust/*.html"} {
		found, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(glob)))
		if err != nil {
			return 0, err
		}
		pages = append(pages, found...)
	}
	if len(pages) == 0 {
		return 0, fmt.Errorf("no pages under %s: run this from the repository root", filepath.Join(root, "src"))
	}
	for _, file := range pages {
		raw, err := os.ReadFile(file)
		if err != nil {
			return 0, err
		}
		page := string(raw)
		for _, b := range sharedBlocks {
			if !strings.Contains(page, b.open) && !strings.Contains(page, b.close) {
				continue // this page does not use the block
			}
			body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(b.source)))
			if err != nil {
				return 0, err
			}
			if page, err = syncBlock(page, b.open, b.close, string(body)); err != nil {
				return 0, fmt.Errorf("%s: %w", file, err)
			}
		}
		if page == string(raw) {
			continue
		}
		stale++
		if check {
			fmt.Println("out of date:", file)
			continue
		}
		if err := os.WriteFile(file, []byte(page), 0o644); err != nil {
			return 0, err
		}
		fmt.Println("updated:", file)
	}
	return stale, nil
}

func main() {
	check := flag.Bool("check", false, "write nothing; exit 1 when a page is out of date")
	flag.Parse()
	stale, err := syncPages(".", *check)
	if err != nil {
		fmt.Fprintln(os.Stderr, "sync-ui:", err)
		os.Exit(1)
	}
	if *check && stale > 0 {
		fmt.Fprintln(os.Stderr, "sync-ui: run go run scripts/sync-ui.go and commit the pages")
		os.Exit(1)
	}
}
