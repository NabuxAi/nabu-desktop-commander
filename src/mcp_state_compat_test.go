package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// mcpTestReload reads a state file the way gateway() does.
func mcpTestReload(t *testing.T, path string) *Gateway {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	g := &Gateway{path: path, admin: token(), notify: make(chan struct{})}
	if err := json.Unmarshal(b, &g.state); err != nil {
		t.Fatal(err)
	}
	g.mcpStateLoaded()
	return g
}

// A 0.6 state file loads, serves a request, and is written back without a new key.
func TestMCPStateFromBefore(t *testing.T) {
	g, n := mcpTestGateway(t)
	old := `{"devices":{"d":{"id":"d","name":"Old laptop","token_hash":"h","exec_enabled":true,"file_enabled":false,"owner":"alice"}},` +
		`"jobs":{"j":{"id":"j","device_id":"d","operation":"open_url","status":"done","timeout_seconds":20,"created":"2026-12-01T00:00:00Z"}},"monthly_usage":{"alice":{"month":"2026-12","used":3}}}`
	if err := os.WriteFile(g.path, []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	loaded := mcpTestReload(t, g.path)
	n.g = loaded
	if a := mcpTestSend(t, loaded.publicCloudMCP, n.issue("alice", nil), mcpTestTool("device_status", "{}")); a.Code != 200 || !strings.Contains(a.text(), "Old laptop") {
		t.Fatal(a.Code, a.Body)
	}
	call := mcpTestWorkspace(t, loaded)
	if code, list := call("alice", "GET", "/v1/workspace/tokens", ""); code != 200 || len(list["tokens"].([]any)) != 0 {
		t.Fatal(code, list)
	}
	if err := loaded.save(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(g.path)
	var keys map[string]json.RawMessage
	if json.Unmarshal(b, &keys) != nil || len(keys) != 3 || strings.Contains(string(b), "access_tokens") {
		t.Fatalf("%s", b)
	}
}

// A token survives a restart. Its text is in the answer that created it and nowhere else.
func TestMCPStateKeepsTokensWithoutTheirText(t *testing.T) {
	g, _ := mcpTestGateway(t)
	logs := mcpTestLogs(t)
	call := mcpTestWorkspace(t, g)
	_, made := call("alice", "POST", "/v1/workspace/tokens", `{"label":"Gemini CLI","scopes":["commander:act"],"expires_in_days":10}`)
	plain, _ := made["token"].(string)
	_, ended := call("alice", "POST", "/v1/workspace/tokens", `{"label":"old"}`)
	revoked, _ := ended["token"].(string)
	call("alice", "DELETE", "/v1/workspace/tokens/"+ended["id"].(string), "")
	if a := mcpTestSend(t, g.publicCloudMCP, plain, mcpTestTool("device_status", "{}"), "User-Agent", "gemini-cli/1"); a.Code != 200 {
		t.Fatal(a.Code, a.Body)
	}
	file, err := os.ReadFile(g.path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(file), hash(plain)) || !strings.Contains(string(file), `"gemini-cli/1"`) {
		t.Fatalf("the record is not in the state file: %s", file)
	}
	if !strings.Contains(logs.String(), made["id"].(string)) {
		t.Error("creating a token leaves no trace in the log")
	}
	for _, text := range []string{plain, plain[17:], revoked, revoked[17:]} {
		if len(text) < 64 || strings.Contains(string(file), text) || strings.Contains(logs.String(), text) {
			t.Fatal("the text of a token was stored or logged")
		}
	}

	loaded := mcpTestReload(t, g.path)
	if len(loaded.state.AccessTokens) != 2 {
		t.Fatal(len(loaded.state.AccessTokens))
	}
	p, ok := loaded.accessTokenPrincipal(plain, "", time.Now())
	if !ok || p.Subject != "alice" || !p.can(capAct) || p.can(capControl) || p.Expires.IsZero() {
		t.Fatalf("%v %+v", ok, p)
	}
	if _, ok := loaded.accessTokenPrincipal(revoked, "", time.Now()); ok {
		t.Fatal("a revoked token came back after a restart")
	}
}
