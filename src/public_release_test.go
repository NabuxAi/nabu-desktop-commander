package main

import (
	"context"
	"encoding/json"
 "io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPublicReleaseMCPActionLifecycle(t *testing.T) {
	t.Setenv("NABU_CLOUD_MCP_MODE", "public")
 old := sso
	defer func() { sso = old }()
	sso = newNabuSSO()
	sso.secret = token()
	sso.allowed = nil
	devkey := token()
	now := time.Now().UTC()
	g := &Gateway{state: State{Devices: map[string]*Device{"demo": {ID: "demo", Name: "Review computer", Owner: "review-alice", TokenHash: hash(devkey), OS: "darwin", LastSeen: now, DesktopActions: []string{"open_url", "search_web"}}, "private": {ID: "private", Name: "Private fixture", Owner: "review-bob", LastSeen: now, DesktopActions: []string{"open_url"}}}, Jobs: map[string]*Job{}}, path: filepath.Join(t.TempDir(), "state.json"), notify: make(chan struct{})}
	h := g.routes()
	claims := func(sub, scope, aud, use string) {
		b, _ := json.Marshal(map[string]any{"active": true, "sub": sub, "scope": scope, "aud": aud, "client_id": cloudClient, "token_use": use, "exp": now.Add(time.Hour).Unix()})
		sso.client.Transport = publicMockIntrospection(b)
	}
	mcp := func(name, args string, status int) (string, bool) {
		r := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+name+`","arguments":`+args+`}}`))
		r.Header.Set("Authorization", "Bearer "+token())
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body.String())
		}
		if status != 200 {
			return "", true
		}
		var x struct {
			Result struct {
				IsError bool
				Content []struct{ Text string }
			}
		}
		if json.Unmarshal(w.Body.Bytes(), &x) != nil || len(x.Result.Content) != 1 {
			t.Fatal(w.Body.String())
		}
		return x.Result.Content[0].Text, x.Result.IsError
	}
	claims("review-alice", "openid", cloudClient, "access")
	mcp("device_status", "{}", 401)
	claims("review-alice", "openid profile", "another-client", "access")
	mcp("device_status", "{}", 401)
	claims("review-alice", "openid profile", cloudClient, "id")
	mcp("device_status", "{}", 401)
	claims("review-alice", "openid profile", cloudClient, "access")
	if data, bad := mcp("device_status", "{}", 200); bad || !strings.Contains(data, "Review computer") || strings.Contains(data, "Private fixture") {
		t.Fatal(data)
	}
	if _, bad := mcp("desktop_action", `{"device_id":"private","operation":"open_url","path":"https://example.com/"}`, 200); !bad {
		t.Fatal("other account allowed")
	}
	if _, bad := mcp("desktop_action", `{"device_id":"demo","operation":"open_url","path":"https://example.com/","argv":"ignored"}`, 200); !bad {
		t.Fatal("unexpected argument accepted")
	}
	if _, bad := mcp("desktop_action", `{"device_id":"demo","operation":"exec","path":"echo"}`, 200); !bad {
		t.Fatal("unsupported action accepted")
	}
	data, bad := mcp("desktop_action", `{"device_id":"demo","operation":"open_url","path":"https://example.com/"}`, 200)
	var job Job
	if bad || json.Unmarshal([]byte(data), &job) != nil || job.Status != "queued" {
		t.Fatal(data)
	}
	agent := func(path string, body []byte) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(string(body)))
		r.Header.Set("Authorization", "Bearer "+devkey)
		r.Header.Set("X-Device-ID", "demo")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		return w
	}
	w := agent("/v1/agent/poll", nil)
	var polled Job
	if json.Unmarshal(w.Body.Bytes(), &polled) != nil || polled.ID != job.ID || polled.Status != "running" {
		t.Fatal(w.Body.String())
	}
	// Only the explicitly requested local QA run launches a real browser. Default CI uses a fixture result.
	result := Result{ExitCode: 0, Stdout: "fixture result"}
	if os.Getenv("NABU_PUBLIC_NATIVE_QA") == "1" {
		result = desktopJob(context.Background(), &polled, Config{AllowDesktopNavigation: true})
		if result.ExitCode != 0 || result.Error != "" {
			t.Fatal("native open failed:", result.Error)
		}
		t.Log("Native Nabu desktopJob opened example.com: exit code 0 (test OAuth fixture, not ChatGPT)")
	}
	b, _ := json.Marshal(result)
	agent("/v1/agent/result/"+job.ID, b)
	data, bad = mcp("request_result", `{"id":"`+job.ID+`"}`, 200)
	if bad || json.Unmarshal([]byte(data), &job) != nil || job.Status != "completed" || job.Result == nil || job.Result.ExitCode != 0 {
		t.Fatal(data)
	}
	if g.state.MonthlyUsage["review-alice"].Used != 1 {
		t.Fatal("MCP action did not count toward quota")
	}
	claims("review-bob", "openid profile", cloudClient, "access")
	if _, bad = mcp("request_result", `{"id":"`+job.ID+`"}`, 200); !bad {
		t.Fatal("other account read result")
	}
}
func TestPublicTrustPages(t *testing.T) {
	for _, p := range []string{"/privacy", "/terms", "/support"} {
		w := httptest.NewRecorder()
		trustPage(w, httptest.NewRequest(http.MethodGet, p, nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), "Nabu Commander") {
			t.Fatal(p, w.Code)
		}
	}
}

type publicMockIntrospection string
func(m publicMockIntrospection) RoundTrip(r *http.Request)(*http.Response,error){
 return &http.Response{StatusCode:200,Body:io.NopCloser(strings.NewReader(string(m)))},nil
}
func TestPublicModeSchemaIsolated(t *testing.T){
 t.Setenv("NABU_CLOUD_MCP_MODE","public")
 g:=&Gateway{}
 w:=httptest.NewRecorder()
 g.routes().ServeHTTP(w,httptest.NewRequest("POST","/mcp",strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)))
 var x struct{Result struct{Tools []struct{Name string}}}
 if w.Code!=200||json.Unmarshal(w.Body.Bytes(),&x)!=nil||len(x.Result.Tools)!=5{t.Fatal(w.Code,w.Body.String())}
 for _,tool:=range x.Result.Tools {if tool.Name=="computer_action"||tool.Name=="mobile_action"{t.Fatal("advanced tool exposed")}}
}

func TestCloudPublicDiscovery(t *testing.T) {
	t.Setenv("NABU_CLOUD_MCP_MODE", "public")
	old := sso
	defer func() { sso = old }()
	sso = newNabuSSO()
	sso.secret = token()
	g := &Gateway{}
	h := g.routes()
	for _, method := range []string{"initialize", "tools/list", "tools/call"} {
		req := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":{"name":"device_status","arguments":{}}}`))
		req.Header.Set("User-Agent", "openai-mcp/1.0.0")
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
