// Run from the repository root. Package only reviewed source files.
package main

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}
func main() {
	if len(os.Args) != 2 {
		panic("package-assist.go OUTPUT.zip")
	}
	files := []string{"Install-Nabu-Offline.command", "assets/commander-icon.svg", "Assist-Mac.command", "Nabu-Offline.command", "macos/NabuReview.swift", "macos/MacClick.swift", "macos/DocumentInput.swift", "docs/MAC_ASSIST.md", "LICENSE", "src/go.mod"}
	code, err := filepath.Glob("src/cmd/nabu-assist/*.go")
	check(err)
	if len(code) == 0 {
		panic("missing Mac Assist source")
	}
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	for _, name := range append(files, code...) {
		info, err := os.Lstat(name)
		check(err)
		if !info.Mode().IsRegular() {
			panic("expected a regular source file")
		}
		data, err := os.ReadFile(name)
		check(err)
		h := zip.FileHeader{Name: "Nabu-Mac-Assist/" + filepath.ToSlash(name), Method: zip.Deflate}
		h.SetMode(0644)
		if filepath.Ext(name) == ".command" {
			h.SetMode(0755)
		}
		w, err := archive.CreateHeader(&h)
		check(err)
		_, err = w.Write(data)
		check(err)
	}
	check(archive.Close())
	check(os.WriteFile(os.Args[1], buf.Bytes(), 0644))
}
