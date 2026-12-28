package main

import (
	"embed"
	"net/http"
	"path"
)

// The self-hosted executable must work without a CDN or working directory.
//
//go:embed web/*
var webFiles embed.FS

func webAsset(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("asset")
	kind := map[string]string{
		".css":   "text/css; charset=utf-8",
		".woff2": "font/woff2",
		".ttf":   "font/ttf",
		".webp":  "image/webp",
		".svg":   "image/svg+xml",
		".txt":   "text/plain; charset=utf-8",
	}[path.Ext(name)]
	data, err := webFiles.ReadFile("web/" + name)
	if err != nil || kind == "" || path.Base(name) != name {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Write(data)
}
