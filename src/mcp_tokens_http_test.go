package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// mcpTestWorkspace returns a caller for the workspace routes. who is an account with a session, or "".
func mcpTestWorkspace(t *testing.T, g *Gateway) func(who, method, path, body string, headers ...string) (int, map[string]any) {
	t.Helper()
	for _, who := range []string{"alice", "bob"} {
		sso.sessions["session-"+who] = nabuSession{who, time.Now().Add(time.Hour)}
	}
	h := g.routes()
	return func(who, method, path, body string, headers ...string) (int, map[string]any) {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if who != "" {
			r.AddCookie(&http.Cookie{Name: "__Host-nabu-session", Value: "session-" + who})
		}
		r.Header.Set("Origin", nabuOrigin)
		for i := 0; i+1 < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s %s may be cached", method, path)
		}
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
}

func TestAccessTokenRoutesNeedOwnerSession(t *testing.T) {
	g, _ := mcpTestGateway(t)
	call := mcpTestWorkspace(t, g)
	plain, rec := mcpTestPAT(t, g, "alice", capAct, capControl)
	for _, x := range [][3]string{{"GET", "/v1/workspace/tokens", ""}, {"POST", "/v1/workspace/tokens", `{"label":"x"}`},
		{"DELETE", "/v1/workspace/tokens/" + rec.ID, ""}, {"GET", "/v1/workspace/mcp/status", ""}} {
		if code, _ := call("", x[0], x[1], x[2]); code != 401 {
			t.Errorf("%s %s without a session: %d", x[0], x[1], code)
		}
		if code, _ := call("", x[0], x[1], x[2], "Authorization", "Bearer "+plain); code != 401 { // a token cannot manage tokens
			t.Errorf("%s %s with a personal token: %d", x[0], x[1], code)
		}
		if code, _ := call("alice", x[0], x[1], x[2], "X-Nabu-Account", "bob"); code != 409 {
			t.Errorf("%s %s after an account switch: %d", x[0], x[1], code)
		}
		if x[0] != "GET" {
			if code, _ := call("alice", x[0], x[1], x[2], "Origin", "https://other.example"); code != 403 {
				t.Errorf("%s %s from another site: %d", x[0], x[1], code)
			}
		}
	}
	if len(g.state.AccessTokens) != 1 || rec.Revoked != nil {
		t.Fatal("a refused request changed something")
	}
}

func TestAccessTokenCreateListRevoke(t *testing.T) {
	g, _ := mcpTestGateway(t)
	call := mcpTestWorkspace(t, g)
	code, made := call("alice", "POST", "/v1/workspace/tokens", `{"label":"  Claude \u202eCode\n ","scopes":["commander:act"],"expires_in_days":30}`)
	plain, _ := made["token"].(string)
	id, ok := parseAccessToken(plain)
	if code != 201 || !ok || made["id"] != id || made["prefix"] != "nbc_"+id || made["label"] != "Claude Code" || made["status"] != "active" || made["last_used"] != nil || made["revoked"] != nil {
		t.Fatal(code, made["id"], made["prefix"], made["label"], made["status"])
	}
	if end := time.Until(*g.state.AccessTokens[id].Expires); end < 29*24*time.Hour || end > 30*24*time.Hour {
		t.Fatal("wrong expiry", end)
	}
	_, list := call("alice", "GET", "/v1/workspace/tokens", "")
	b, _ := json.Marshal(list)
	views, _ := list["tokens"].([]any)
	if len(views) != 1 || list["limit"] != 10.0 || list["enabled"] != true || list["control_available"] != false {
		t.Fatalf("%s", b)
	}
	if s := string(b); strings.Contains(s, plain) || strings.Contains(s, plain[17:]) || strings.Contains(s, hash(plain)) || strings.Contains(s, `"token":`) || strings.Contains(s, `"owner"`) {
		t.Fatalf("the list shows more than it may: %s", s)
	}
	keys := []string{}
	for k := range views[0].(map[string]any) {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if want := []string{"created", "expires", "id", "label", "last_agent", "last_used", "prefix", "revoked", "scopes", "status"}; !slices.Equal(keys, want) {
		t.Fatalf("view %v, want %v", keys, want)
	}
	// Another account sees nothing and learns nothing.
	_, list = call("bob", "GET", "/v1/workspace/tokens", "")
	if len(list["tokens"].([]any)) != 0 {
		t.Fatal("another account sees the token")
	}
	foreign, a := call("bob", "DELETE", "/v1/workspace/tokens/"+id, "")
	unknown, b2 := call("bob", "DELETE", "/v1/workspace/tokens/000000000000", "")
	if foreign != 404 || unknown != 404 || a["error"] != b2["error"] || g.state.AccessTokens[id].Revoked != nil {
		t.Fatal(foreign, unknown, a, b2)
	}
	for range 2 { // revoking twice is not an error and keeps the first time
		if code, out := call("alice", "DELETE", "/v1/workspace/tokens/"+id, ""); code != 200 || out["revoked"] != true {
			t.Fatal(code, out)
		}
	}
	_, list = call("alice", "GET", "/v1/workspace/tokens", "")
	if v := list["tokens"].([]any)[0].(map[string]any); v["status"] != "revoked" || v["revoked"] == nil {
		t.Fatal(v)
	}
}

// The request right after the revoke fails: there is no cache in between.
func TestAccessTokenRevokedRejectedAtOnce(t *testing.T) {
	g, n := mcpTestGateway(t)
	call := mcpTestWorkspace(t, g)
	_, made := call("alice", "POST", "/v1/workspace/tokens", `{"label":"x"}`)
	plain := made["token"].(string)
	for range 3 {
		if a := mcpTestSend(t, g.publicCloudMCP, plain, mcpTestTool("device_status", "{}")); a.Code != 200 || a.Result.IsError {
			t.Fatal(a.Code, a.Body)
		}
	}
	if code, _ := call("alice", "DELETE", "/v1/workspace/tokens/"+made["id"].(string), ""); code != 200 {
		t.Fatal(code)
	}
	a := mcpTestSend(t, g.publicCloudMCP, plain, mcpTestTool("device_status", "{}"))
	if a.Code != 401 || !a.Result.IsError || strings.Contains(a.Body.String(), "laptop") || a.Header().Get("WWW-Authenticate") != mcpPublicChallenge {
		t.Fatal(a.Code, a.Body)
	}
	if n.count() != 0 {
		t.Fatal("NabuAuth was asked about a personal token")
	}
}

func TestAccessTokenCreateValidation(t *testing.T) {
	g, _ := mcpTestGateway(t)
	call := mcpTestWorkspace(t, g)
	for body, want := range map[string]string{
		`{"label":""}`:     "label required",
		`{"label":" \n "}`: "label required",
		`{"scopes":[]}`:    "label required",
		`{"label":"` + strings.Repeat("ب", 61) + `"}`:   "label too long",
		`{"label":"x","scopes":["openid"]}`:             "unknown scope",
		`{"label":"x","expires_in_days":-1}`:            "expiry must be 0 to 365 days",
		`{"label":"x","expires_in_days":366}`:           "expiry must be 0 to 365 days",
		`{"label":"x","scopes":["commander:control"]}`:  "remote control is not enabled on this server",
		`{"label":"x","owner":"bob"}`:                   "invalid JSON",
		`{"label":"x","token":"nbc_chosen_by_caller"}`:  "invalid JSON",
		`{"label":"x","expires_in_days":"never"}`:       "invalid JSON",
		`{"label":"x","scopes":["commander:act"]} junk`: "unexpected trailing JSON",
	} {
		if code, out := call("alice", "POST", "/v1/workspace/tokens", body); code != 400 || out["error"] != want {
			t.Errorf("%s: %d %v", body, code, out)
		}
	}
	if len(g.state.AccessTokens) != 0 {
		t.Fatal("a refused request created a token")
	}
	if code, out := call("alice", "POST", "/v1/workspace/tokens", `{"label":"`+strings.Repeat("ب", 60)+`"}`); code != 201 || out["expires"] != nil {
		t.Fatal(code)
	}
	t.Setenv(envCloudControl, "1")
	code, out := call("alice", "POST", "/v1/workspace/tokens", `{"label":"x","scopes":["commander:control"],"expires_in_days":365}`)
	if scopes, _ := out["scopes"].([]any); code != 201 || len(scopes) != 2 || scopes[0] != capControl || scopes[1] != capRead {
		t.Fatal(code, out["scopes"])
	}
	if _, list := call("alice", "GET", "/v1/workspace/tokens", ""); list["control_available"] != true {
		t.Fatal("control is not offered although it is on")
	}
}

func TestAccessTokenLimits(t *testing.T) {
	g, _ := mcpTestGateway(t)
	call := mcpTestWorkspace(t, g)
	create := func(who string) (int, map[string]any) {
		return call(who, "POST", "/v1/workspace/tokens", `{"label":"x"}`)
	}
	ids := []string{}
	for range accessTokenMaxPerOwner {
		code, made := create("alice")
		if code != 201 {
			t.Fatal(code)
		}
		ids = append(ids, made["id"].(string))
	}
	if code, out := create("alice"); code != 409 || out["error"] != "token limit reached" {
		t.Fatal(code, out)
	}
	if code, _ := create("bob"); code != 201 {
		t.Fatal("one account's limit stopped another", code)
	}
	call("alice", "DELETE", "/v1/workspace/tokens/"+ids[0], "")
	if code, _ := create("alice"); code != 201 {
		t.Fatal("revoking did not free a place", code)
	}
	// 20 in an hour, also when each is revoked at once; and at most 100 records of one account.
	for _, rec := range g.state.AccessTokens {
		if rec.Owner == "alice" && rec.Revoked == nil {
			now := time.Now()
			rec.Revoked = &now
		}
	}
	code := 201
	made := 11
	for ; code == 201 && made < 50; made++ {
		var out map[string]any
		if code, out = create("alice"); code == 201 {
			call("alice", "DELETE", "/v1/workspace/tokens/"+out["id"].(string), "")
		}
	}
	if code != 429 || made != accessTokenPerHour+1 {
		t.Fatal("wrong hourly limit", code, made)
	}
	for _, rec := range g.state.AccessTokens {
		rec.Created = rec.Created.Add(-2 * time.Hour)
	}
	if code, _ := create("alice"); code != 201 {
		t.Fatal("the hourly limit does not end", code)
	}
	for len(g.state.AccessTokens) < accessTokenRecordsPerOwner+1 {
		_, rec := mcpTestPAT(t, g, "alice")
		rec.Created, rec.Revoked = rec.Created.Add(-2*time.Hour), &rec.Created
	}
	if code, _ := create("alice"); code != 429 {
		t.Fatal("one account may fill the store", code)
	}
}

func TestAccessTokenPersistFailureRollsBack(t *testing.T) {
	g, _ := mcpTestGateway(t)
	call := mcpTestWorkspace(t, g)
	_, rec := mcpTestPAT(t, g, "alice")
	g.path = mcpTestBrokenPath(t)
	code, out := call("alice", "POST", "/v1/workspace/tokens", `{"label":"x"}`)
	if code != 500 || out["token"] != nil || len(g.state.AccessTokens) != 1 {
		t.Fatal(code, len(g.state.AccessTokens))
	}
	if code, _ = call("alice", "DELETE", "/v1/workspace/tokens/"+rec.ID, ""); code != 500 || rec.Revoked != nil {
		t.Fatal("a revoke that was not stored must not look done", code)
	}
}

func TestMCPConnectStatus(t *testing.T) {
	g, _ := mcpTestGateway(t)
	call := mcpTestWorkspace(t, g)
	read := func() map[string]any {
		t.Helper()
		code, out := call("alice", "GET", "/v1/workspace/mcp/status", "")
		c, _ := out["connect"].(map[string]any)
		if code != 200 || len(out) != 1 || len(c) != 10 {
			t.Fatal(code, out)
		}
		return c
	}
	c := read()
	b, _ := json.Marshal(c)
	want := `{"control_available":false,"endpoint":"https://link.nabuxai.com/mcp","oauth_client_ids":["nabu-commander-chatgpt"],` +
		`"protocol_versions":["2025-03-26","2025-06-18","2025-11-25"],"public_mode":false,"stt_available":false,"task_available":false,` +
		`"token_limit":10,"tokens_enabled":true,"version":"` + version + `"}`
	if string(b) != want {
		t.Fatalf("%s\nwant %s", b, want)
	}
	t.Setenv("NABU_CLOUD_MCP_MODE", "public")
	t.Setenv(envCloudControl, "1")
	t.Setenv(envMCPTokens, "0")
	if c = read(); c["public_mode"] != true || c["control_available"] != true || c["tokens_enabled"] != false || c["task_available"] != false {
		t.Fatal(c)
	}
	t.Setenv(envNabuGateKey, strings.Repeat("k", 16))
	if c = read(); c["task_available"] != true || c["stt_available"] != true || strings.Contains(string(b), "kkkk") {
		t.Fatal(c)
	}
}

func TestRoutesRegisterInEveryMode(t *testing.T) {
	for _, mode := range []string{"", "public", "other"} {
		for _, tokens := range []string{"", "0"} {
			for _, control := range []string{"", "1"} {
				t.Setenv("NABU_CLOUD_MCP_MODE", mode)
				t.Setenv(envMCPTokens, tokens)
				t.Setenv(envCloudControl, control)
				h := (&Gateway{}).routes() // panics when two patterns collide
				for path, want := range map[string]int{"GET /v1/workspace/tokens": 401, "POST /v1/workspace/tokens": 401, "DELETE /v1/workspace/tokens/abc": 401,
					"GET /v1/workspace/mcp/status": 401, "GET /mcp": 405, "POST /mcp/oauth": 404, "GET /.well-known/oauth-protected-resource/mcp": 200} {
					method, target, _ := strings.Cut(path, " ")
					w := httptest.NewRecorder()
					h.ServeHTTP(w, httptest.NewRequest(method, target, nil))
					if w.Code != want {
						t.Errorf("mode %q: %s answers %d, want %d", mode, path, w.Code, want)
					}
				}
			}
		}
	}
	b, err := os.ReadFile("mcp_tokens_http.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{`"GET /v1/workspace/tokens"`, `"POST /v1/workspace/tokens"`, `"DELETE /v1/workspace/tokens/{id}"`, `"GET /v1/workspace/mcp/status"`} {
		if !strings.Contains(string(b), pattern) {
			t.Errorf("the pattern %s is not a literal", pattern)
		}
	}
}
