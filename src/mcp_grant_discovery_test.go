package main

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// Grant mode is the default: static tokens of the environment, or a signed-in subject that
// NABU_MCP_SUBJECT_GRANTS lists. These tests go through the routes.
func mcpTestGrantGateway(t *testing.T) (*Gateway, *mcpTestNabu) {
	g, n := mcpTestGateway(t)
	t.Setenv("NABU_CLOUD_MCP_MODE", "")
	t.Setenv("NABU_MCP_INTROSPECTION_CLIENT_ID", "gateway-test")
	t.Setenv("NABU_MCP_INTROSPECTION_CLIENT_SECRET", token())
	t.Setenv("NABU_MCP_SUBJECT_GRANTS", `{"alice":{"devices":["dev-a"],"allow_device_commands":true}}`)
	return g, n
}

func TestMCPGrantDiscovery(t *testing.T) {
	g, n := mcpTestGrantGateway(t)
	h := g.routes().ServeHTTP
	for v, want := range map[string]string{"2025-03-26": "2025-03-26", "2025-06-18": "2025-06-18", "2025-11-25": "2025-11-25", "2024-11-05": "2025-06-18"} {
		if a := mcpTestSend(t, h, "", mcpTestInitialize(v)); a.Code != 200 || a.Result.ProtocolVersion != want {
			t.Errorf("%s: %d %s", v, a.Code, a.Body)
		}
	}
	if w := mcpTestRaw(h, "", `{"jsonrpc":"2.0","method":"notifications/initialized"}`); w.Code != 202 || w.Body.Len() != 0 {
		t.Error(w.Code, w.Body)
	}
	if n.count() != 0 {
		t.Error("discovery asked NabuAuth")
	}
	for _, path := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest("GET", path, nil))
		var m struct {
			Resource string
			Servers  []string `json:"authorization_servers"`
			Scopes   []string `json:"scopes_supported"`
			Methods  []string `json:"bearer_methods_supported"`
		}
		if json.Unmarshal(w.Body.Bytes(), &m) != nil || w.Code != 200 || m.Resource != cloudResource || !slices.Equal(m.Servers, []string{nabuIssuer}) ||
			!slices.Equal(m.Scopes, []string{"openid", "profile", "commander:control"}) || !slices.Equal(m.Methods, []string{"header"}) {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
}

func TestMCPGrantChallenge(t *testing.T) {
	g, n := mcpTestGrantGateway(t)
	h := g.routes().ServeHTTP
	const anonymous = `Bearer resource_metadata="` + cloudMetadata + `"`
	refused := func(bearer, body, challenge string) {
		t.Helper()
		w := mcpTestRaw(h, bearer, body, "User-Agent", "openai-mcp/1.0.0") // means nothing in this mode
		if w.Code != 401 || w.Header().Get("WWW-Authenticate") != challenge || strings.TrimSpace(w.Body.String()) != `{"error":"NabuAuth access token required"}` {
			t.Errorf("%s: %d %v %s", body, w.Code, w.Header(), w.Body)
		}
	}
	list, call := mcpTestMethod("tools/list"), mcpTestTool("device_status", "{}")
	refused("", call, anonymous)
	revoked, rec := mcpTestPAT(t, g, "alice")
	rec.Revoked = &rec.Created
	stranger, _ := mcpTestPAT(t, g, "bob")
	bound := map[string]any{"aud": cloudResource}
	for name, bearer := range map[string]string{"unknown": token(), "revoked": revoked, "token without a grant": stranger, "subject without a grant": n.issue("bob", bound),
		"not bound to this resource": n.issue("alice", nil), "administrator": g.admin} {
		t.Run(name, func(t *testing.T) {
			refused(bearer, list, anonymous+`, error="invalid_token"`)
			refused(bearer, call, anonymous+`, error="invalid_token"`)
		})
	}
	n.down = true
	if a := mcpTestSend(t, h, n.issue("alice", bound), call); a.Code != 503 || a.Header().Get("Retry-After") != "5" {
		t.Error("outage:", a.Code, a.Body)
	}
}

func TestMCPGrantAccess(t *testing.T) {
	g, n := mcpTestGrantGateway(t)
	h := g.routes().ServeHTTP
	reader, _ := mcpTestPAT(t, g, "alice")
	actor, _ := mcpTestPAT(t, g, "alice", capAct)
	for name, bearer := range map[string]string{"OAuth": n.issue("alice", map[string]any{"aud": cloudResource, "scope": "openid commander:control"}), "reader": reader, "actor": actor} {
		a := mcpTestSend(t, h, bearer, mcpTestTool("device_status", "{}"))
		if a.Code != 200 || !strings.Contains(a.text(), "Alice laptop") || strings.Contains(a.text(), "Bob") {
			t.Errorf("%s: %d %s", name, a.Code, a.Body)
		}
		if a = mcpTestSend(t, h, bearer, mcpTestTool("mobile_action", `{"device_id":"dev-b","action":"volume_up"}`)); !a.Result.IsError {
			t.Errorf("%s reached a device outside its grant: %s", name, a.Body)
		}
	}
	if n.basic != "gateway-test" {
		t.Error("grant mode must introspect with its own client:", n.basic)
	}
	if n.count() != 1 {
		t.Error("NabuAuth was asked", n.count(), "times for one OAuth token")
	}
	// Reading does not become acting on the way through the older claims.
	for bearer, want := range map[string]bool{reader: false, actor: true} {
		p, _ := g.resolveMCPPrincipal(mcpTestRequest(bearer), surfaceGrant)
		if hasCloudScope(p.claims().Scope, "commander:control") != want {
			t.Error("wrong claims for", p.actor())
		}
	}
}

// A token that may act opens pages and apps. It must not reach the mouse, the keyboard, the screen of a
// phone or an advanced tool, although grant mode has a single scope for all of them.
func TestGrantModePATInputNeedsControl(t *testing.T) {
	input := map[string]string{
		"computer_action": `{"device_id":"mac","action":{"action":"click","x":10,"y":10}}`,
		"desktop_input":   `{"device_id":"mac","step":{"action":"mouse_click","x":10,"y":10}}`,
		"mobile_action":   `{"device_id":"phone","action":"tap","target":"com.example.app|200,400"}`,
	}
	advanced := []string{"advanced_terminal", "advanced_file_list", "advanced_file_read", "advanced_screenshot", "advanced_result"}
	// call sends one tools/call to a fresh gateway and reports the answer and the jobs it left.
	call := func(t *testing.T, tool, args string, bearer func(*Gateway, *mcpTestNabu) string) (mcpTestAnswer, []*Job) {
		t.Helper()
		g, n := mcpTestGrantGateway(t)
		t.Setenv("NABU_MCP_SUBJECT_GRANTS", `{"alice":{"devices":["mac","phone"],"allow_mute":true,"allow_device_commands":true,"allow_android":true,"allow_browser":true}}`)
		now := time.Now()
		g.state.Devices["mac"] = &Device{ID: "mac", Name: "Alice Mac", Owner: "alice", OS: "darwin", LastSeen: now, ExecEnabled: true, PilotEnabled: true,
			PilotInputEnabled: true, DesktopActions: []string{"control:click"}}
		g.state.Devices["phone"] = &Device{ID: "phone", Name: "Alice phone", Owner: "alice", OS: "android", LastSeen: now, DesktopActions: []string{"mobile:tap"}}
		g.state.Jobs = map[string]*Job{}
		a := mcpTestSend(t, g.routes().ServeHTTP, bearer(g, n), mcpTestTool(tool, args))
		jobs := []*Job{}
		for _, j := range g.state.Jobs {
			jobs = append(jobs, j)
		}
		return a, jobs
	}
	pat := func(scopes ...string) func(*Gateway, *mcpTestNabu) string {
		return func(g *Gateway, _ *mcpTestNabu) string {
			bearer, _ := mcpTestPAT(t, g, "alice", scopes...)
			return bearer
		}
	}
	oauth := func(_ *Gateway, n *mcpTestNabu) string {
		return n.issue("alice", map[string]any{"aud": cloudResource, "scope": "openid commander:control"})
	}
	const denied = "does not include the permission commander:control"

	for tool, args := range input {
		t.Run(tool, func(t *testing.T) {
			for name, bearer := range map[string]func(*Gateway, *mcpTestNabu) string{"read": pat(), "read and act": pat(capAct)} {
				if a, jobs := call(t, tool, args, bearer); a.Code != 200 || !a.Result.IsError || !strings.Contains(a.text(), denied) || len(jobs) != 0 {
					t.Errorf("%s: %d %s, jobs %d", name, a.Code, a.Body, len(jobs))
				}
			}
			_, want := call(t, tool, args, oauth)
			a, got := call(t, tool, args, pat(capAct, capControl))
			if len(want) != 1 || len(got) != 1 || a.Result.IsError {
				t.Fatalf("OAuth queued %d, token with control %d: %s", len(want), len(got), a.Body)
			}
			if got[0].Operation != want[0].Operation || got[0].DeviceID != want[0].DeviceID || got[0].Path != want[0].Path || got[0].Owner != "alice" {
				t.Errorf("token queued %+v, OAuth %+v", got[0], want[0])
			}
		})
	}
	for _, tool := range advanced {
		if a, jobs := call(t, tool, `{"device_id":"mac"}`, pat(capAct)); !a.Result.IsError || !strings.Contains(a.text(), denied) || len(jobs) != 0 {
			t.Errorf("%s: %d %s, jobs %d", tool, a.Code, a.Body, len(jobs))
		}
	}
	// Acting itself still works with such a token.
	mute := `{"device_id":"mac","action":"mute"}`
	if a, jobs := call(t, "desktop_action", mute, pat(capAct)); a.Result.IsError || len(jobs) != 1 {
		t.Errorf("act was refused: %s, jobs %d", a.Body, len(jobs))
	}
	if a, jobs := call(t, "desktop_action", mute, pat()); !a.Result.IsError || len(jobs) != 0 {
		t.Errorf("a reader acted: %s, jobs %d", a.Body, len(jobs))
	}
}
