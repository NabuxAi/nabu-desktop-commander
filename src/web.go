package main

import (
	"embed"
	"net/http"
	"path"
	"strings"
	"sync"
)

// The self-hosted executable must work without a CDN or working directory.
//
//go:embed web/*
var webFiles embed.FS

type webResource struct {
	kind string
	data []byte
}

func readWebResource(name string) (webResource, bool) {
	kind := map[string]string{
		".css":   "text/css; charset=utf-8",
		".woff2": "font/woff2",
		".ttf":   "font/ttf",
		".webp":  "image/webp",
		".svg":   "image/svg+xml",
		".txt":   "text/plain; charset=utf-8",
	}[path.Ext(name)]
	if kind == "" || path.Base(name) != name {
		return webResource{}, false
	}
	data, err := webFiles.ReadFile("web/" + name)
	return webResource{kind, data}, err == nil
}

func (a webResource) serve(w http.ResponseWriter, cache string) {
	w.Header().Set("Content-Type", a.kind)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", cache)
	w.Write(a.data)
}

func webAsset(w http.ResponseWriter, r *http.Request) {
	asset, ok := readWebResource(r.PathValue("asset"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	cache := "public, max-age=3600"
	if r.URL.RawQuery != "" {
		cache = "no-store"
	}
	asset.serve(w, cache)
}

// Some hosted proxies only forward / and /connect for the web UI. Keep the
// original paths for private gateways. Build the public aliases once on demand.
type publicSite struct {
	assets                  map[string]webResource
	landing, dashboard, mac string
}

var hostedSite = sync.OnceValue(func() publicSite {
	site := publicSite{assets: make(map[string]webResource)}
	links := []string{`href="/landing"`, `href="/"`, `href="/landing#`, `href="/#`, `href="/pilot"`, `href="/?view=pilot"`}
	// Process font and image references before hashing the final CSS bytes.
	entries, err := webFiles.ReadDir("web")
	if err != nil {
		panic(err) // the embedded directory is part of the executable
	}
	var styles []string
	for _, css := range []bool{false, true} {
		for _, entry := range entries {
			name := entry.Name()
			if (path.Ext(name) == ".css") != css {
				continue
			}
			asset, ok := readWebResource(name)
			if !ok {
				continue
			}
			if css {
				asset.data = []byte(strings.NewReplacer(styles...).Replace(string(asset.data)))
			}
			query := "asset=" + name + "." + hash(string(asset.data))[:16]
			site.assets[query] = asset
			links = append(links, "/web/"+name, "/?"+query)
			if !css {
				styles = append(styles, "url("+name+")", "url(/?"+query+")")
			}
		}
	}
	rewrite := strings.NewReplacer(links...)
	site.landing = rewrite.Replace(landingHTML)
	site.dashboard = rewrite.Replace(dashboardHTML)
	site.mac = rewrite.Replace(macSetupHTML)
	return site
})

// Only known, exact query strings may use an immutable cache policy. Never
// incorporate extra query values (such as sign-in parameters) into a cache key.
func hostedAsset(w http.ResponseWriter, r *http.Request) {
	asset, ok := hostedSite().assets[r.URL.RawQuery]
	if !ok {
		w.Header().Set("Cache-Control", "no-store")
		http.NotFound(w, r)
		return
	}
	asset.serve(w, "public, max-age=31536000, immutable")
}
