package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestMCPClientAllowlist(t *testing.T) {
	logs := mcpTestLogs(t)
	for env, want := range map[string][]string{
		"":                               {"nabu-commander-chatgpt"},
		" , ":                            {"nabu-commander-chatgpt"},
		"nabu-commander-claude":          {"nabu-commander-claude"}, // replaces the default
		"a-one,b.two c_three\nd-4,a-one": {"a-one", "b.two", "c_three", "d-4"},
		"ok-id,x,bad/id,\"quoted\"":      {"ok-id"},
		"bad/id-only":                    {"nabu-commander-chatgpt"},
	} {
		t.Setenv(envMCPClientIDs, env)
		if got := mcpOAuthClientIDs(); !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", env, got, want)
		}
	}
	t.Setenv(envMCPClientIDs, "ok-id,bad/value-to-hide")
	mcpOAuthClientIDs()
	mcpOAuthClientIDs()
	if s := logs.String(); strings.Contains(s, "value-to-hide") || strings.Count(s, "ignored 1 malformed") != 2 { // two different values above and here
		t.Error("malformed entries are reported once each and never printed:", s)
	}
	if mcpClientAllowed("") || mcpClientAllowed(cloudClient) || !mcpClientAllowed("ok-id") {
		t.Error("wrong client decision")
	}
}

func TestMCPAudienceRule(t *testing.T) {
	table := []struct {
		aud                  []string
		public, bound, grant bool
	}{
		{[]string{cloudResource}, true, true, true},
		{[]string{"x", cloudResource}, true, true, true},
		{[]string{cloudClient}, true, false, false},
		{[]string{cloudClient, "x"}, false, false, false},
		{[]string{cloudResource + "/oauth"}, false, false, false},
		{[]string{cloudResource + "/"}, false, false, false},
		{[]string{"another-client"}, false, false, false},
		{[]string{""}, false, false, false},
		{nil, false, false, false},
	}
	for _, x := range table {
		if mcpAudienceOK(x.aud, cloudClient, surfacePublic) != x.public || mcpAudienceOK(x.aud, cloudClient, surfaceGrant) != x.grant {
			t.Errorf("wrong decision for %q", x.aud)
		}
	}
	t.Setenv(envMCPResourceAud, "1")
	for _, x := range table {
		if mcpAudienceOK(x.aud, cloudClient, surfacePublic) != x.bound {
			t.Errorf("resource required: wrong decision for %q", x.aud)
		}
	}
	for in, want := range map[string]int{`{"aud":"a"}`: 1, `{"aud":["a","b"]}`: 2, `{"aud":null}`: 0, `{"aud":""}`: 0, `{}`: 0} {
		var x mcpIntrospection
		if err := json.Unmarshal([]byte(in), &x); err != nil || len(x.Audience) != want {
			t.Errorf("%s: %v %v", in, x.Audience, err)
		}
	}
}

func TestMCPToolCapability(t *testing.T) {
	want := map[string]string{"device_status": capRead, "recent_requests": capRead, "request_result": capRead, "get_profile": capRead,
		"browser_result": capRead, "browser_action": capAct, "desktop_action": capAct, "control_session": capControl, "computer": capControl,
		"computer_task": capControl, "phone": capControl, "computer_action": capControl, "desktop_input": capControl, "mobile_action": capControl,
		"advanced_terminal": capControl, "advanced_file_list": capControl, "advanced_file_read": capControl, "advanced_screenshot": capControl,
		"advanced_result": capControl, "": capAct, "a_tool_added_later": capAct, "Device_Status": capAct}
	for tool, capability := range want {
		if got := mcpToolCapability(tool); got != capability {
			t.Errorf("%q needs %s, want %s", tool, got, capability)
		}
	}
	t.Setenv("NABU_PUBLIC_BROWSER_ENABLED", "true")
	b, _ := json.Marshal(publicCloudTools())
	var tools []struct {
		Name        string
		Annotations struct{ ReadOnlyHint bool }
	}
	if err := json.Unmarshal(b, &tools); err != nil || len(tools) != 7 {
		t.Fatal(err, len(tools))
	}
	for _, tool := range tools {
		if _, listed := want[tool.Name]; !listed || (want[tool.Name] == capRead) != tool.Annotations.ReadOnlyHint {
			t.Errorf("%s: the capability and the read-only hint disagree", tool.Name)
		}
	}
}

func TestMCPPublicScopes(t *testing.T) {
	if got := mcpPublicScopes(); !slices.Equal(got, []string{"openid", "profile"}) {
		t.Fatal(got)
	}
	t.Setenv(envMCPControlScope, "commander:control")
	if got := mcpPublicScopes(); !slices.Equal(got, []string{"openid", "profile", "commander:control"}) {
		t.Fatal(got)
	}
}
