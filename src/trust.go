package main

import (
	"embed"
	"net/http"
)

//go:embed trust/*.html
var trustFiles embed.FS

func trustPage(w http.ResponseWriter, r *http.Request) {
	name := map[string]string{"/privacy": "privacy", "/terms": "terms", "/support": "support"}[r.URL.Path]
	if name == "" {
		http.NotFound(w, r)
		return
	}
	b, e := trustFiles.ReadFile("trust/" + name + ".html")
	if e != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(b)
}
