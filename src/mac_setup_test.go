package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMacAssistIsDownloadOnly(t *testing.T) {
	t.Setenv("NABU_CLOUD_MCP_MODE", "public")
	h := publicWebHandler()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/?view=mac", nil))
	for _, expected := range []string{"Mac Assist", "/?asset=base.css.", "--chatgpt", "--codex", "mac_status", "NabuWorkspace", "--stdio", "bash Nabu-Offline.command", "Edit documents offline"} {
		if w.Code != 200 || !strings.Contains(w.Body.String(), expected) {
			t.Fatal("missing", expected)
		}
	}
	if strings.Contains(w.Body.String(), "BUNDLE_DIGEST") || !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatal("incomplete setup page")
	}
	for _, path := range []string{"/?download=mac-assist", "/?view=mac", "/mcp", "/mac_terminal", "/mac_input"} {
		w = httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", path, nil))
		if w.Code != 404 && w.Code != 405 {
			t.Fatal("unexpected public method", path, w.Code)
		}
	}
}
