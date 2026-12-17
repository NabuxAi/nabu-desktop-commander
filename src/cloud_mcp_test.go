package main

import (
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
	call := func(client string) *httptest.ResponseRecorder {
		sso.client.Transport = mockIntrospection(`{"active":true,"sub":"alice","exp":4102444800,"token_use":"access","scope":"openid profile","aud":"nabu-commander-chatgpt","client_id":"` + client + `"}`)
		req := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"device_status","arguments":{}}}`))
		req.Header.Set("Authorization", "Bearer "+token())
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		return res
	}
	if call("another-client").Code != 401 {
		t.Fatal("accepted unrelated token")
	}
	res := call(cloudClient)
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
			if res.Code != 401 {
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
