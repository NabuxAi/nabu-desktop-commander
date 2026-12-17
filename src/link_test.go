package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVerifyComputer(t *testing.T) {
	old := sso
	t.Cleanup(func() { sso = old })
	sso = newNabuSSO()
	sso.secret = token()
	sso.allowed = nil
	sso.sessions["test"] = nabuSession{"owner", time.Now().Add(time.Hour)}
	g := &Gateway{state: State{Devices: map[string]*Device{}, Jobs: map[string]*Job{}}, path: filepath.Join(t.TempDir(), "state.json"), admin: token(), notify: make(chan struct{})}
	h := g.routes()
	key := token()
	id := token()[:24]
	post := func(path, body string, status int) map[string]any {
		t.Helper()
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if strings.HasPrefix(path, "/v1/agent/") {
			req.Header.Set("X-Device-ID", id)
			req.Header.Set("Authorization", "Bearer "+key)
		} else {
			req.AddCookie(&http.Cookie{Name: "__Host-nabu-session", Value: "test"})
			req.Header.Set("Origin", nabuOrigin)
		}
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s: %d %s", path, res.Code, res.Body.String())
		}
		var result map[string]any
		if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	name := `{"name":"Test computer"}`
	for _, existing := range []bool{false, true} {
		if existing {
			g.state.Devices[id] = &Device{ID: id, TokenHash: hash(key), Name: "Test computer"}
		}
		start := post("/v1/agent/register", name, 201)
		code := start["verify"].(string)
		if code == key || len(code) != 64 {
			t.Fatal("bad verification link")
		}
		body := `{"verify":"` + code + `"}`
		post("/v1/workspace/preview", body, 200)
		if post("/v1/agent/link-status", "", 200)["linked"] != false {
			t.Fatal("linked before confirmation")
		}
		post("/v1/workspace/verify", body, 200)
		post("/v1/workspace/verify", body, 410)
		if post("/v1/agent/link", name, 200)["linked"] != true || g.state.Devices[id].Owner != "owner" {
			t.Fatal("link missing")
		}
	}
}
