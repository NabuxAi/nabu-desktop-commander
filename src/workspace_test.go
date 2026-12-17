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

func TestCloudWorkspaceIsolationAndJobDelivery(t *testing.T) {
	oldSSO := sso
	t.Cleanup(func() { sso = oldSSO })
	sso = newNabuSSO()
	sso.secret = strings.Repeat("s", 32)
	sso.allowed = nil
	expires := time.Now().Add(time.Hour)
	sso.sessions["session-a"] = nabuSession{"account-a", expires}
	sso.sessions["session-b"] = nabuSession{"account-b", expires}
	g := &Gateway{state: State{Devices: map[string]*Device{}, Jobs: map[string]*Job{}}, path: filepath.Join(t.TempDir(), "state.json"), admin: "gateway-test-admin", notify: make(chan struct{})}
	handler := g.routes()
	send := func(method, path, identity, origin, body string, status int, out any) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if strings.HasPrefix(identity, "session-") {
			req.AddCookie(&http.Cookie{Name: "__Host-nabu-session", Value: identity})
		} else if identity != "" {
			req.Header.Set("Authorization", "Bearer "+identity)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s %s: %d, want %d: %s", method, path, res.Code, status, res.Body.String())
		}
		if out != nil {
			if err := json.Unmarshal(res.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	var agent map[string]string
	send("POST", "/v1/devices", g.admin, "", `{"name":"Mac"}`, http.StatusCreated, &agent)
	id := agent["device_id"]
	var pair map[string]any
	send("POST", "/v1/devices/"+id+"/pairing", "session-a", nabuOrigin, "", http.StatusUnauthorized, nil)
	send("POST", "/v1/devices/"+id+"/pairing", g.admin, "", "", http.StatusCreated, &pair)
	payload := `{"code":"` + pair["code"].(string) + `"}`
	send("POST", "/v1/workspace/pair", "session-a", "https://another.example", payload, http.StatusForbidden, nil)
	send("POST", "/v1/workspace/pair", "session-a", nabuOrigin, payload, http.StatusOK, nil)
	send("POST", "/v1/workspace/pair", "session-b", nabuOrigin, payload, http.StatusNotFound, nil)
	send("GET", "/v1/workspace/devices", "", "", "", http.StatusUnauthorized, nil)
	send("GET", "/v1/devices", "session-a", "", "", http.StatusUnauthorized, nil)
	var devices []struct{ Device Device }
	send("GET", "/v1/workspace/devices", "session-a", "", "", http.StatusOK, &devices)
	if len(devices) != 1 || devices[0].Device.ID != id || devices[0].Device.TokenHash != "" || devices[0].Device.PairHash != "" {
		t.Fatalf("bad owner response: %+v", devices)
	}
	send("GET", "/v1/workspace/devices", "session-b", "", "", http.StatusOK, &devices)
	if len(devices) != 0 {
		t.Fatalf("another account can see the agent: %+v", devices)
	}
	send("POST", "/v1/agent/heartbeat", agent["token"], "", `{"os":"darwin","desktop_actions":["open_url"]}`, http.StatusUnauthorized, nil)
	req := httptest.NewRequest("POST", "/v1/agent/heartbeat", strings.NewReader(`{"os":"darwin","desktop_actions":["open_url"]}`))
	req.Header.Set("Authorization", "Bearer "+agent["token"])
	req.Header.Set("X-Device-ID", id)
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("agent heartbeat: %d %s", res.Code, res.Body.String())
	}
	body := `{"device_id":"` + id + `","operation":"open_url","path":"https://example.com/","timeout_seconds":20}`
	send("POST", "/v1/workspace/jobs", "session-b", nabuOrigin, body, http.StatusNotFound, nil)
	send("POST", "/v1/workspace/jobs", "session-a", nabuOrigin, `{"device_id":"`+id+`","operation":"exec","argv":["example"],"timeout_seconds":20}`, http.StatusForbidden, nil)
	var job Job
	send("POST", "/v1/workspace/jobs", "session-a", nabuOrigin, body, http.StatusCreated, &job)
	send("GET", "/v1/workspace/jobs/"+job.ID, "session-b", "", "", http.StatusNotFound, nil)
	send("POST", "/v1/workspace/jobs/"+job.ID+"/cancel", "session-b", nabuOrigin, "", http.StatusNotFound, nil)
	req = httptest.NewRequest("POST", "/v1/agent/poll", nil)
	req.Header.Set("Authorization", "Bearer "+agent["token"])
	req.Header.Set("X-Device-ID", id)
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	var polled Job
	if err := json.Unmarshal(res.Body.Bytes(), &polled); err != nil || polled.ID != job.ID || polled.Status != "running" {
		t.Fatalf("agent poll: %d %s (%v)", res.Code, res.Body.String(), err)
	}
	req = httptest.NewRequest("POST", "/v1/agent/result/"+job.ID, strings.NewReader(`{"exit_code":0,"stdout":"opened"}`))
	req.Header.Set("Authorization", "Bearer "+agent["token"])
	req.Header.Set("X-Device-ID", id)
	req.Header.Set("Content-Type", "application/json")
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("agent result: %d %s", res.Code, res.Body.String())
	}
	send("GET", "/v1/workspace/jobs/"+job.ID, "session-a", "", "", http.StatusOK, &job)
	if job.Status != "completed" || job.Result == nil || job.Result.Stdout != "opened" {
		t.Fatalf("owner did not receive result: %+v", job)
	}
	var history []Job
	send("GET", "/v1/workspace/jobs", "session-b", "", "", http.StatusOK, &history)
	if len(history) != 0 {
		t.Fatalf("another account can see jobs: %+v", history)
	}
}
