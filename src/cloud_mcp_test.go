package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type mockIntrospection string

func (m mockIntrospection) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(m)))}, nil
}
func TestCloudDevices(t *testing.T) {
	old := sso
	defer func() { sso = old }()
	sso = newNabuSSO()
	sso.allowed = nil
	sso.secret = token()
	g := &Gateway{state: State{Devices: map[string]*Device{"a": {Name: "mine", Owner: "alice"}, "b": {Name: "other", Owner: "bob"}}}}
	h := g.routes()
	call := func(client, audience, issuer string) *httptest.ResponseRecorder {
		sso.client.Transport = mockIntrospection(`{"active":true,"sub":"alice","exp":4102444800,"token_use":"access","scope":"openid profile","aud":"` + audience + `","iss":"` + issuer + `","client_id":"` + client + `"}`)
		req := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"device_status","arguments":{}}}`))
		req.Header.Set("Authorization", "Bearer "+token())
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		return res
	}
	for _, invalid := range [][3]string{
		{"another-client", cloudResource, nabuIssuer},
		{cloudClient, cloudClient, nabuIssuer},
		{cloudClient, "https://other.example/mcp", nabuIssuer},
		{cloudClient, cloudResource, "https://other.example"},
		{cloudClient, cloudResource, ""},
	} {
		if call(invalid[0], invalid[1], invalid[2]).Code != 401 {
			t.Fatal("accepted invalid token binding")
		}
	}
	res := call(cloudClient, cloudResource, nabuIssuer)
	if res.Code != 200 || !strings.Contains(res.Body.String(), "mine") || strings.Contains(res.Body.String(), "other") {
		t.Fatal(res.Body.String())
	}
}

func TestCloudPublicDiscovery(t *testing.T) {
	old := sso
	defer func() { sso = old }()
	sso = newNabuSSO()
	sso.secret = token()
	g := &Gateway{}
	h := g.routes()
	for _, method := range []string{"initialize", "tools/list", "tools/call"} {
		req := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":{"name":"device_status","arguments":{}}}`))
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		if method == "tools/call" {
			if res.Code != 200 || !strings.Contains(res.Body.String(), `"mcp/www_authenticate"`) {
				t.Fatal(res.Code, res.Body.String())
			}
		} else if res.Code != 200 {
			t.Fatal(res.Code, res.Body.String())
		}
		if method == "tools/list" && (!strings.Contains(res.Body.String(), "desktop_action") || !strings.Contains(res.Body.String(), "securitySchemes")) {
			t.Fatal(res.Body.String())
		}
	}
}

func TestCloudLinkingChallenge(t *testing.T) {
	old := sso
	defer func() { sso = old }()
	sso = newNabuSSO()
	sso.secret = token()
	sso.client.Transport = mockIntrospection(`{"active":false}`)
	g := &Gateway{}
	for _, name := range []string{"device_status", "desktop_action", "get_profile", "request_result", "recent_requests"} {
		for _, rejected := range []bool{false, true} {
			body := `{"jsonrpc":"2.0","id":"req-42","method":"tools/call","params":{"name":"` + name + `","arguments":{"path":"never-echo-input"}}}`
			r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
			want := http.StatusOK
			if rejected {
				r.Header.Set("Authorization", "Bearer "+strings.Repeat("never-echo-token", 4))
				want = http.StatusUnauthorized
			}
			w := httptest.NewRecorder()
			g.cloudMCP(w, r)
			var envelope struct {
				JSONRPC string
				ID      string
				Result  struct {
					IsError bool
					Meta    map[string][]string `json:"_meta"`
				}
			}
			if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "never-echo") {
				t.Fatal("unsafe authentication response", name, w.Code)
			}
			if json.Unmarshal(w.Body.Bytes(), &envelope) != nil || envelope.JSONRPC != "2.0" || envelope.ID != "req-42" || !envelope.Result.IsError {
				t.Fatal("expected an MCP tool error", name)
			}
			challenges := envelope.Result.Meta["mcp/www_authenticate"]
			if len(challenges) != 1 || challenges[0] != w.Header().Get("WWW-Authenticate") {
				t.Fatal("missing or inconsistent challenge")
			}
			for _, part := range []string{`Bearer resource_metadata="https://link.nabuxai.com/.well-known/oauth-protected-resource/mcp"`, `scope="openid profile"`, `error="invalid_token"`, `error_description="Sign in`} {
				if !strings.Contains(challenges[0], part) {
					t.Fatal("missing challenge field", part)
				}
			}
		}
	}
}
