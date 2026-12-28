package main

import (
	_ "embed"
	"io"
	"net/http"
	"strings"
)

//go:embed mac_setup.html
var macSetupHTML string

const macBundleName = "web/Nabu-Mac-Assist.zip"

func macSetup(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self' 'unsafe-inline'; img-src 'self'; font-src 'self'; script-src 'unsafe-inline'; frame-ancestors 'none'; form-action 'none'; base-uri 'none'")
	page := hostedSite().mac
	if data, err := webFiles.ReadFile(macBundleName); err == nil {
		page = strings.Replace(page, "BUNDLE_DIGEST", hash(string(data)), 1)
	} else {
		page = strings.Replace(page, "BUNDLE_DIGEST", "GitHub", 1)
		page = strings.ReplaceAll(page, "/?download=mac-assist", "https://github.com/NabuxAi/nabu-desktop-commander/archive/refs/heads/main.zip")
	}
	io.WriteString(w, page)
}
func macBundle(w http.ResponseWriter, r *http.Request) {
	data, err := webFiles.ReadFile(macBundleName)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="Nabu-Mac-Assist.zip"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(data)
}
