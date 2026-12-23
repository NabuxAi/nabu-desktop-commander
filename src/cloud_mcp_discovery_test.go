package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Exercise the public discovery path without relying on live DNS, OAuth or devices.
func TestCloudMCPDiscoveryContract(t *testing.T) {
	g := &Gateway{}
	call := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("User-Agent", "openai-mcp/1.0.0")
		w := httptest.NewRecorder()
		g.publicCloudMCP(w, r)
		return w
	}
	for _, version := range []string{"2025-03-26", "2025-06-18", "2025-11-25"} {
		w := call(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"` + version + `"}}`)
		var res struct {
			Result struct {
				ProtocolVersion string `json:"protocolVersion"`
			} `json:"result"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &res) != nil || res.Result.ProtocolVersion != version {
			t.Fatalf("initialize %s: %d %s", version, w.Code, w.Body.String())
		}
	}
	if w := call(`{"jsonrpc":"2.0","method":"notifications/initialized"}`); w.Code != http.StatusAccepted || w.Body.Len() != 0 {
		t.Fatalf("notification: %d %s", w.Code, w.Body.String())
	}
	w := call(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	var res struct {
		Result struct {
			Tools []struct {
				Name            string `json:"name"`
				SecuritySchemes []struct {
					Type string `json:"type"`
				} `json:"securitySchemes"`
			} `json:"tools"`
		} `json:"result"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &res) != nil {
		t.Fatalf("discovery: %d %s", w.Code, w.Body.String())
	}
	names := map[string]bool{}
	for _, tool := range res.Result.Tools {
		if len(tool.SecuritySchemes) == 0 || tool.SecuritySchemes[0].Type != "oauth2" {
			t.Fatalf("tool %s does not advertise OAuth", tool.Name)
		}
		names[tool.Name] = true
	}
	for _, name := range []string{"device_status", "recent_requests", "request_result", "desktop_action"} {
		if !names[name] {
			t.Errorf("missing tool %s", name)
		}
	}
	w = call(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"device_status","arguments":{}}}`)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"isError":true`) || !strings.Contains(w.Body.String(), "mcp/www_authenticate") || !strings.Contains(w.Body.String(), "resource_metadata=") {
		t.Fatalf("unauthenticated tool call: %d %s", w.Code, w.Body.String())
	}
}

func TestCloudMCPResourceMetadata(t *testing.T) {
	w := httptest.NewRecorder()
	publicProtectedResource(w, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-protected-resource/mcp", nil))
	var res struct {
		Resource             string   `json:"resource"`
		AuthorizationServers []string `json:"authorization_servers"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &res) != nil || res.Resource != nabuOrigin+"/mcp" || len(res.AuthorizationServers) != 1 || res.AuthorizationServers[0] != nabuIssuer {
		t.Fatalf("invalid protected resource metadata: %d %s", w.Code, w.Body.String())
	}
}
