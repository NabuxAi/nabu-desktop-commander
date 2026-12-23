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
	pageHeaders(w, cspTrust, permStatic)
	w.Write([]byte(controlCopy(string(b))))
}
