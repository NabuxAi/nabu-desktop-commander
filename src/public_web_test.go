package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublicWebIsStateless(t *testing.T) {
	t.Setenv("NABU_CLOUD_MCP_MODE", "public")
	h := publicWebHandler()
	for path, want := range map[string]string{
		"/": "terminal-start", "/connect": `data-interface="cloud"`, "/health": `"ok"`,
		"/landing": "terminal-start", "/pilot": `id="paper"`, "/?view=pilot": `id="paper"`,
		"/web/base.css": "@font-face",
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) || w.Header().Get("X-Nabu-Web") != "standalone" {
			t.Fatal("public response", path, w.Code)
		}
	}
	for _, path := range []string{"/auth/nabu/login", "/v1/devices", "/auth/nabu/callback", "/v1/agent/poll", "/mcp", "/v1/workspace/devices", "/web/secret.env"} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(method, path, nil))
			if w.Code != 404 && w.Code != 405 {
				t.Fatal("unexpected gateway handler", path, method, w.Code)
			}
		}
	}
}
