package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

type profileTransport func(*http.Request) (*http.Response, error)

func (f profileTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCommanderAccountPrompts(t *testing.T) {
	a := newNabuSSO()
	a.secret = strings.Repeat("x", 32)
	for path, want := range map[string]string{"/auth/nabu/login": "consent", "/auth/nabu/login?add=1": "login"} {
		w := httptest.NewRecorder()
		a.start(w, httptest.NewRequest("GET", path, nil))
		u, err := url.Parse(w.Header().Get("Location"))
		if w.Code != 303 || err != nil || u.Scheme+"://"+u.Host+u.Path != nabuIssuer+"/oauth/authorize" {
			t.Fatal("wrong authorize endpoint")
		}
		q := u.Query()
		if q.Get("prompt") != want || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("state") == "" || q.Get("redirect_uri") != nabuCallback {
			t.Fatal("wrong OAuth request")
		}
	}
}

func TestCommanderProfileConnection(t *testing.T) {
	old := sso
	defer func() { sso = old }()
	sso = newNabuSSO()
	sso.secret = strings.Repeat("x", 32)
	sso.allowed = nil
	owner, subject, label, scope := "101", "101", "Ali", "openid profile"
	infoStatus := 200
	sso.client.Transport = profileTransport(func(r *http.Request) (*http.Response, error) {
		status := 200
		var body any
		switch r.URL.String() {
		case nabuIssuer + "/oauth/introspect":
			body = map[string]any{"active": true, "sub": owner, "exp": int64(4102444800), "token_use": "access", "scope": scope, "aud": cloudClient, "client_id": cloudClient}
		case nabuIssuer + "/oauth/userinfo":
			if r.Method != "GET" || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
				t.Fatal("missing bearer")
			}
			body = map[string]any{"sub": subject, "name": label, "preferred_username": "account", "phone": "private-field", "email": "private-field", "client_id": cloudClient}
			status = infoStatus
		default:
			t.Fatal("unexpected network destination")
		}
		b, _ := json.Marshal(body)
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
	})
	g := &Gateway{}
	call := func(method, args string, auth bool, status int) string {
		t.Helper()
		r := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":{"name":"get_profile","arguments":`+args+`}}`))
		r.Header.Set("User-Agent", "openai-mcp/1.0.0")
		if auth {
			r.Header.Set("Authorization", "Bearer "+token())
		}
		w := httptest.NewRecorder()
		g.publicCloudMCP(w, r)
		if w.Code != status || (status == 401 && w.Header().Get("WWW-Authenticate") == "") || strings.Contains(w.Body.String(), "private-field") {
			t.Fatal("unexpected response", w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	list := call("tools/list", "{}", false, 200)
	if strings.Count(list, `"openai/profile":true`) != 1 || !strings.Contains(list, `"outputSchema"`) || !strings.Contains(list, `"name":"get_profile"`) {
		t.Fatal("profile discovery failed")
	}
	if !strings.Contains(call("tools/call", "{}", false, 200), `"mcp/www_authenticate"`) {
		t.Fatal("missing sign-in prompt")
	}
	for _, args := range []string{`{"account":"202"}`, `null`, `[]`} {
		if !strings.Contains(call("tools/call", args, true, 200), "-32602") {
			t.Fatal("accepted a selector or invalid input")
		}
	}
	check := func() {
		t.Helper()
		var response struct {
			Result struct {
				StructuredContent map[string]string
				Content           []struct{ Text string }
			}
		}
		data := call("tools/call", "{}", true, 200)
		if json.Unmarshal([]byte(data), &response) != nil || len(response.Result.Content) != 1 {
			t.Fatal(data)
		}
		got := response.Result.StructuredContent
		var text map[string]string
		if json.Unmarshal([]byte(response.Result.Content[0].Text), &text) != nil || !reflect.DeepEqual(got, text) || got["id"] != owner || got["name"] != label || got["nickname"] != "account" {
			t.Fatal("profile does not match connection", data)
		}
	}
	check()
	label = "Renamed"
	check()
	owner = "202"
	call("tools/call", "{}", true, 401)
	subject = owner
	check()
	infoStatus = 403
	call("tools/call", "{}", true, 401)
	infoStatus = 503
	if !strings.Contains(call("tools/call", "{}", true, 200), "-32603") {
		t.Fatal("identity provider failure was hidden")
	}
	scope = "openid"
	call("tools/call", "{}", true, 401)
}

func TestPublicCloudLinkingChallenge(t *testing.T) {
	old := sso
	defer func() { sso = old }()
	sso = newNabuSSO()
	sso.secret = token()
	sso.client.Transport = publicMockIntrospection(`{"active":false}`)
	g := &Gateway{}
	for _, name := range []string{"device_status", "desktop_action", "get_profile", "request_result", "recent_requests"} {
		for _, rejected := range []bool{false, true} {
			body := `{"jsonrpc":"2.0","id":"req-42","method":"tools/call","params":{"name":"` + name + `","arguments":{"path":"never-echo-input"}}}`
			r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
			r.Header.Set("User-Agent", "openai-mcp/1.0.0")
			want := http.StatusOK
			if rejected {
				r.Header.Set("Authorization", "Bearer "+strings.Repeat("never-echo-token", 4))
				want = http.StatusUnauthorized
			}
			w := httptest.NewRecorder()
			g.publicCloudMCP(w, r)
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
