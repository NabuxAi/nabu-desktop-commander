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
			body = map[string]any{"active": true, "sub": owner, "exp": int64(4102444800), "token_use": "access", "scope": scope, "aud": cloudResource, "iss": nabuIssuer, "client_id": cloudClient}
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
		if auth {
			r.Header.Set("Authorization", "Bearer "+token())
		}
		w := httptest.NewRecorder()
		g.cloudMCP(w, r)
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
