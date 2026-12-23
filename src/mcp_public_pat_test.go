package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// A personal access token needs nothing from NabuAuth.
func TestMCPPersonalTokenWithNabuAuthDown(t *testing.T) {
	g, n := mcpTestGateway(t)
	n.down = true
	plain, _ := mcpTestPAT(t, g, "alice", capAct)
	send := func(body string) mcpTestAnswer {
		t.Helper()
		a := mcpTestSend(t, g.publicCloudMCP, plain, body)
		if a.Code != 200 || a.Result.IsError || a.Error.Code != 0 {
			t.Fatal(body, a.Code, a.Body)
		}
		return a
	}
	if a := send(mcpTestInitialize("2025-11-25")); a.Result.ProtocolVersion != "2025-11-25" {
		t.Fatal(a.Body)
	}
	if a := send(mcpTestMethod("tools/list")); len(a.Result.Tools) != 5 {
		t.Fatal(a.Body)
	}
	if a := send(mcpTestTool("get_profile", "{}")); a.text() != `{"id":"alice"}` {
		t.Fatal(a.Body)
	}
	if a := send(mcpTestTool("device_status", "{}")); !strings.Contains(a.text(), "Alice laptop") || strings.Contains(a.text(), "Bob") {
		t.Fatal(a.Body)
	}
	var job Job
	a := send(mcpTestTool("desktop_action", `{"device_id":"dev-a","operation":"open_url","path":"https://example.com/"}`))
	if json.Unmarshal([]byte(a.text()), &job) != nil || g.state.Jobs[job.ID] == nil || g.state.Jobs[job.ID].Owner != "alice" {
		t.Fatal(a.Body)
	}
	if a = send(mcpTestTool("request_result", `{"id":"`+job.ID+`"}`)); !strings.Contains(a.text(), job.ID) {
		t.Fatal(a.Body)
	}
	if a = send(mcpTestTool("recent_requests", "{}")); !strings.Contains(a.text(), job.ID) || strings.Contains(a.text(), "job-b") {
		t.Fatal(a.Body)
	}
	// Some clients send the configured value without the scheme. That works for these tokens only.
	r := httptest.NewRequest("POST", "/mcp", strings.NewReader(mcpTestTool("device_status", "{}")))
	r.Header.Set("Authorization", plain)
	w := httptest.NewRecorder()
	g.publicCloudMCP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Alice laptop") {
		t.Fatal(w.Code, w.Body)
	}
	if n.asked+n.profile != 0 {
		t.Fatal("NabuAuth was called")
	}
}

// Every tool compares the device or the request with the caller, whatever kind of credential it has.
func TestMCPCallerSeesOwnDevicesOnly(t *testing.T) {
	g, n := mcpTestGateway(t)
	pat, _ := mcpTestPAT(t, g, "alice", capAct, capControl)
	for kind, bearer := range map[string]string{"personal token": pat, "OAuth": n.issue("alice", nil)} {
		before := len(g.state.Jobs)
		for _, body := range []string{mcpTestTool("device_status", "{}"), mcpTestTool("recent_requests", "{}"), mcpTestTool("request_result", `{"id":"job-b"}`), mcpTestTool("request_result", `{"id":"job-old"}`),
			mcpTestTool("desktop_action", `{"device_id":"dev-b","operation":"open_url","path":"https://example.com/"}`),
			mcpTestTool("desktop_action", `{"device_id":"","operation":"open_url","path":"https://example.com/"}`)} {
			a := mcpTestSend(t, g.publicCloudMCP, bearer, body)
			if a.Code != 200 || strings.Contains(strings.ToLower(a.Body.String()), "bob") {
				t.Errorf("%s: %s -> %d %s", kind, body, a.Code, a.Body)
			}
			if (strings.Contains(body, "desktop_action") || strings.Contains(body, "request_result")) != a.Result.IsError {
				t.Errorf("%s: %s -> %s", kind, body, a.Body)
			}
		}
		if len(g.state.Jobs) != before {
			t.Errorf("%s: a job for another owner's computer exists", kind)
		}
	}
}

func TestMCPPersonalTokenEnded(t *testing.T) {
	g, _ := mcpTestGateway(t)
	past := time.Now().Add(-time.Minute)
	for name, end := range map[string]func(*AccessToken){"revoked": func(r *AccessToken) { r.Revoked = &past }, "expired": func(r *AccessToken) { r.Expires = &past }} {
		plain, rec := mcpTestPAT(t, g, "alice", capAct)
		end(rec)
		for _, body := range []string{mcpTestTool("device_status", "{}"), mcpTestMethod("tools/list"), mcpTestInitialize("2025-06-18")} {
			if a := mcpTestSend(t, g.publicCloudMCP, plain, body); a.Code != 401 || a.Header().Get("WWW-Authenticate") != mcpPublicChallenge || strings.Contains(a.Body.String(), "laptop") {
				t.Errorf("%s: %d %s", name, a.Code, a.Body)
			}
		}
	}
}

func TestMCPPersonalTokenNeedsCapability(t *testing.T) {
	g, _ := mcpTestGateway(t)
	reader, _ := mcpTestPAT(t, g, "alice")
	actor, _ := mcpTestPAT(t, g, "alice", capAct)
	jobs := maps.Clone(g.state.Jobs)
	for _, control := range []string{"", "1"} {
		t.Setenv(envCloudControl, control)
		for _, x := range [][3]string{
			{actor, "control_session", `{"action":"start","device_id":"dev-a"}`}, {actor, "computer", "{}"}, {actor, "computer_task", "{}"}, {actor, "phone", "{}"},
			{reader, "control_session", `{"action":"start","device_id":"dev-a"}`},
			{reader, "desktop_action", `{"device_id":"dev-a","operation":"open_url","path":"https://example.com/"}`}, {reader, "browser_action", "{}"}} {
			a := mcpTestSend(t, g.publicCloudMCP, x[0], mcpTestTool(x[1], x[2]))
			if a.Code != 200 || !a.Result.IsError || !strings.Contains(a.text(), "does not include the permission "+mcpToolCapability(x[1])) {
				t.Errorf("%s: %d %s", x[1], a.Code, a.Body)
			}
			if a.Header().Get("WWW-Authenticate") != "" || a.Result.Meta != nil { // such a token cannot ask for more
				t.Errorf("%s: a personal token was sent to sign in", x[1])
			}
		}
	}
	if !maps.Equal(jobs, g.state.Jobs) || len(g.state.ControlSessions) != 0 {
		t.Fatal("a refused call left something behind")
	}
}

func TestMCPControlScopeStepUp(t *testing.T) {
	g, n := mcpTestGateway(t)
	t.Setenv(envMCPControlScope, "commander:control")
	a := mcpTestSend(t, g.publicCloudMCP, n.issue("alice", nil), mcpTestTool("control_session", "{}"))
	challenge := a.Header().Get("WWW-Authenticate")
	if a.Code != 200 || !a.Result.IsError || !slices.Equal(a.Result.Meta["mcp/www_authenticate"], []string{challenge}) ||
		!strings.Contains(challenge, `error="insufficient_scope"`) || !strings.Contains(challenge, `scope="openid profile commander:control"`) || !strings.Contains(challenge, cloudMetadata) {
		t.Fatal(a.Code, challenge, a.Body)
	}
	a = mcpTestSend(t, g.publicCloudMCP, n.issue("alice", map[string]any{"scope": "openid profile commander:control"}), mcpTestTool("control_session", "{}"))
	if a.Code != 200 || a.Header().Get("WWW-Authenticate") != "" || a.text() != "Unknown tool" { // allowed here; the tool itself comes with the control package
		t.Fatal(a.Code, a.Body)
	}
}

func TestMCPTokensSwitchedOff(t *testing.T) {
	g, _ := mcpTestGateway(t)
	call := mcpTestWorkspace(t, g)
	plain, rec := mcpTestPAT(t, g, "alice", capAct)
	t.Setenv(envMCPTokens, "0")
	if a := mcpTestSend(t, g.publicCloudMCP, plain, mcpTestTool("device_status", "{}")); a.Code != 401 {
		t.Fatal(a.Code, a.Body)
	}
	for _, x := range [][3]string{{"GET", "/v1/workspace/tokens", ""}, {"POST", "/v1/workspace/tokens", `{"label":"x"}`}, {"DELETE", "/v1/workspace/tokens/" + rec.ID, ""}} {
		if code, _ := call("alice", x[0], x[1], x[2]); code != 404 {
			t.Errorf("%s %s: %d", x[0], x[1], code)
		}
	}
	if code, _ := call("alice", "GET", "/v1/workspace/mcp/status", ""); code != 200 {
		t.Error("the connect status must stay", code)
	}
}

const mcpTestAnonymousCall = `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"device_status","arguments":{}}}`

// mcpTestSignInRefusal checks everything about an anonymous refusal but its status.
func mcpTestSignInRefusal(t *testing.T, a mcpTestAnswer) {
	t.Helper()
	if !a.Result.IsError || a.Header().Get("WWW-Authenticate") != mcpPublicChallenge || a.Header().Get("Cache-Control") != "no-store" ||
		!slices.Equal(a.Result.Meta["mcp/www_authenticate"], []string{mcpPublicChallenge}) || strings.Contains(a.Body.String(), "laptop") {
		t.Fatal(a.Code, a.Header(), a.Body)
	}
}

func TestMCPAnonymousCallIs401ForOtherClients(t *testing.T) {
	g, _ := mcpTestGateway(t)
	chatgpt := mcpTestSend(t, g.publicCloudMCP, "", mcpTestAnonymousCall, "User-Agent", "openai-mcp/1.0.0")
	for _, agent := range []string{"Claude-User", "", "my-openai-mcp", "OpenAI-MCP/1.0.0", "gemini-cli", "codex", "Cursor/2.0"} {
		a := mcpTestSend(t, g.publicCloudMCP, "", mcpTestAnonymousCall, "User-Agent", agent)
		if a.Code != 401 {
			t.Errorf("%q: %d", agent, a.Code)
		}
		mcpTestSignInRefusal(t, a)
		if a.Body.String() != chatgpt.Body.String() {
			t.Errorf("%q: the body differs from the one ChatGPT gets", agent)
		}
		for body, want := range map[string]int{mcpTestInitialize("2025-06-18"): 200, mcpTestMethod("ping"): 200, mcpTestMethod("tools/list"): 200, `{"jsonrpc":"2.0","method":"notifications/initialized"}`: 202} {
			if a := mcpTestSend(t, g.publicCloudMCP, "", body, "User-Agent", agent); a.Code != want {
				t.Errorf("%q: %s answers %d", agent, body, a.Code)
			}
		}
	}
}

// The User-Agent picks the status of a refusal and nothing else.
func TestMCPAnonymousCallIs200ForChatGPT(t *testing.T) {
	g, n := mcpTestGateway(t)
	for _, agent := range []string{"openai-mcp/1.0.0", "openai-mcp"} {
		a := mcpTestSend(t, g.publicCloudMCP, "", mcpTestAnonymousCall, "User-Agent", agent)
		if a.Code != 200 {
			t.Errorf("%q: %d", agent, a.Code)
		}
		mcpTestSignInRefusal(t, a)
	}
	personal, _ := mcpTestPAT(t, g, "alice")
	for _, bearer := range []string{token(), accessTokenPrefix + "x", personal[:80]} {
		if a := mcpTestSend(t, g.publicCloudMCP, bearer, mcpTestAnonymousCall, "User-Agent", "openai-mcp/1.0.0"); a.Code != 401 {
			t.Errorf("a rejected bearer from ChatGPT answers %d", a.Code)
		}
	}
	if a := mcpTestSend(t, g.publicCloudMCP, personal, mcpTestTool("desktop_action", "{}"), "User-Agent", "openai-mcp/1.0.0"); !strings.Contains(a.text(), "permission") {
		t.Error("the User-Agent gave a capability", a.Body)
	}
	if n.profile != 0 {
		t.Error("a refused caller reached NabuAuth's profile")
	}
}

func TestMCPChallengeStatusSwitch(t *testing.T) {
	g, _ := mcpTestGateway(t)
	for value, want := range map[string]int{"200": 200, "": 401, "401": 401, "1": 401} {
		t.Setenv(envMCPChallengeStatus, value)
		a := mcpTestSend(t, g.publicCloudMCP, "", mcpTestAnonymousCall, "User-Agent", "Claude-User")
		if a.Code != want {
			t.Errorf("%q: %d, want %d", value, a.Code, want)
		}
		mcpTestSignInRefusal(t, a)
		if a = mcpTestSend(t, g.publicCloudMCP, token(), mcpTestAnonymousCall, "User-Agent", "Claude-User"); a.Code != 401 {
			t.Errorf("%q: a rejected bearer answers %d", value, a.Code)
		}
	}
}

func TestMCPChallengeLiteral(t *testing.T) {
	const literal = `Bearer resource_metadata="https://link.nabuxai.com/.well-known/oauth-protected-resource/mcp", scope="openid profile", error="invalid_token", error_description="Sign in to Nabu Commander Cloud to continue"`
	if mcpPublicChallenge != literal {
		t.Fatal("the challenge that ChatGPT knows has changed")
	}
}

// A rejected bearer is refused on every method. No answer repeats it, says it is a newer kind of
// server, or hides the address (404), which would send a client down the wrong path.
func TestMCPRejectedBearerOnEveryMethod(t *testing.T) {
	g, n := mcpTestGateway(t)
	logs := mcpTestLogs(t)
	personal, _ := mcpTestPAT(t, g, "alice")
	bad := []string{token(), "short-credential", personal[:80] + map[bool]string{true: "1", false: "0"}[personal[80] == '0'], accessTokenPrefix + "malformed-credential"}
	check := func(bearer string, w *httptest.ResponseRecorder, want ...int) {
		t.Helper()
		all := fmt.Sprint(w.Header(), w.Body)
		if !slices.Contains(want, w.Code) || strings.Contains(all, bearer) || strings.Contains(all, bearer[len(bearer)/2:]) || strings.Contains(all, "-32022") || strings.Contains(all, "-32020") {
			t.Errorf("%d %s", w.Code, all)
		}
	}
	for _, bearer := range bad {
		for _, body := range []string{mcpTestInitialize("2025-06-18"), mcpTestMethod("ping"), mcpTestMethod("tools/list"), mcpTestMethod("server/discover"), mcpTestAnonymousCall} {
			a := mcpTestSend(t, g.publicCloudMCP, bearer, body)
			check(bearer, a.ResponseRecorder, 401)
			if a.Header().Get("WWW-Authenticate") != mcpPublicChallenge || a.Header().Get("Cache-Control") != "no-store" || (body != mcpTestAnonymousCall && a.Error.Code != -32001) {
				t.Error(body, a.Header(), a.Body)
			}
		}
		w := mcpTestRaw(g.publicCloudMCP, bearer, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
		if check(bearer, w, 401); w.Body.Len() != 0 {
			t.Error("a notification got a body", w.Body)
		}
		for range 2 * mcpFailLimit {
			check(bearer, mcpTestRaw(g.publicCloudMCP, bearer, mcpTestMethod("ping"), "X-Real-IP", mcpTestIP), 401, 429)
		}
	}
	n.down = true
	fresh := token()
	check(fresh, mcpTestRaw(g.publicCloudMCP, fresh, mcpTestMethod("ping")), 503)
	for _, bearer := range append(bad, fresh, personal, personal[17:]) {
		if strings.Contains(logs.String(), bearer) {
			t.Error("a credential was logged")
		}
	}
}
