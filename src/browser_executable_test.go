package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestBrowserExecutableSelection(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "Chromium Stable.exe")
	if err := os.WriteFile(exe, []byte("test only"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"chromium", "--headless", dir, filepath.Join(dir, "missing.exe"), exe + " --other"} {
		t.Setenv("NABU_BROWSER_CHROME_BIN", invalid)
		if _, err := browserExecutable(); err == nil {
			t.Fatal("invalid local browser setting accepted", invalid)
		}
	}
	for _, path := range []string{"", exe} {
		t.Setenv("NABU_BROWSER_CHROME_BIN", path)
		got, err := browserExecutable()
		if err != nil || got != path {
			t.Fatal(got, err)
		}
		cmd := browserCommand(exe, "entry.js", "config.json", dir, got)
		if cmd.Dir != dir || !slices.Contains(cmd.Args, "--isolated") || !slices.Contains(cmd.Args, "--config=config.json") {
			t.Fatal("lost isolated session", cmd.Args)
		}
		if slices.Contains(cmd.Args, "--executablePath="+path) != (path != "") {
			t.Fatal("unexpected browser option", cmd.Args)
		}
	}
}

func TestBrowserErrorPrivacy(t *testing.T) {
	for _, code := range []string{"ERR_PROXY_CONNECTION_FAILED", "ERR_CERT_AUTHORITY_INVALID", "other"} {
		result := browserToolError("new_page", []browserContent{{Text: "Error: net::" + code + " at https://private.example/path"}}).Error()
		if strings.Contains(result, "private") || strings.Contains(result, code) != (code != "other") {
			t.Error(result)
		}
	}
}
