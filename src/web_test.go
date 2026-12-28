package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWorkspaceEntryPointsAndOfflineAssets(t *testing.T) {
	for _, mode := range []string{"", "public"} {
		t.Setenv("NABU_CLOUD_MCP_MODE", mode)
		h := (&Gateway{}).routes()
		fetch := func(path string) *httptest.ResponseRecorder {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
			return w
		}
		for path, mime := range map[string]string{"/web/base.css": "text/css", "/web/landing.css": "text/css", "/web/dashboard.css": "text/css", "/web/space.woff2": "font/woff2", "/web/Vazirmatn.ttf": "font/ttf", "/web/nabu.svg": "image/svg+xml", "/web/commander.webp": "image/webp"} {
			w := fetch(path)
			if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), mime) || w.Body.Len() == 0 || w.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Fatal("asset", path, w.Code)
			}
		}
		if w := fetch("/web/main.go"); w.Code != 404 {
			t.Fatal("served non-public file")
		}
		for _, path := range []string{"/", "/landing", "/connect"} {
			w := fetch(path)
			if w.Code != 200 || !strings.Contains(w.Body.String(), "/web/base.css") {
				t.Fatal(path, mode)
			}
			policy := w.Header().Get("Content-Security-Policy")
			for _, clause := range []string{"font-src 'self'", "img-src 'self'", "frame-ancestors 'none'", "base-uri 'none'"} {
				if !strings.Contains(policy, clause) {
					t.Fatal(path, policy)
				}
			}
		}
		target := "/"
		if mode == "public" {
			target = "/connect"
		}
		if !strings.Contains(fetch("/landing").Body.String(), `class="button primary" href="`+target+`"`) {
			t.Fatal("incorrect dashboard destination", mode)
		}
	}
}
