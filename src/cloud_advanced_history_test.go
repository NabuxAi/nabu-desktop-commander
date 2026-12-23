package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestAdvancedHistoryRequiresCurrentScopeAndOwner(t *testing.T) {
	t.Setenv("NABU_CLOUD_ADVANCED_CONTROL", "1")
	t.Setenv("NABU_CLOUD_MCP_MODE", "")
	t.Setenv("NABU_CLOUD_ADVANCED_GRANTS", `{"alice":{"mac":["audio"]},"bob":{"mac":["audio"]}}`)
	d := &Device{ID: "mac", Owner: "alice", OS: "darwin", LastSeen: time.Now(),
		CloudAdvancedOptIns: []CloudAdvancedCapability{cloudAudio},
		DesktopActions: []string{"control:volume_status"}}
	j := &Job{ID: "audio-job", DeviceID: d.ID, Owner: "alice", CloudSubject: "alice",
		Operation: "desktop_control", Path: `{"device_id":"mac","action":{"action":"volume_status"}}`,
		CloudAdvancedScope: cloudAudio.scope(), Status: "completed", Created: time.Now(),
		Result: &Result{Stdout: "private-audio-fixture"}}
	g := &Gateway{state: State{Devices: map[string]*Device{d.ID: d}, Jobs: map[string]*Job{j.ID: j}}}
	grant := cloudGrant{Devices: []string{d.ID}}
	claims := cloudClaims{Subject: "alice", Scope: "openid commander:audio"}
	args := json.RawMessage(`{"request_id":"audio-job"}`)
	visible := func(c cloudClaims) bool {
		result := g.cloudCall(c, grant, "request_result", args)
		history, _ := json.Marshal(g.cloudCall(c, grant, "recent_requests", nil))
		return result["isError"] != true && strings.Contains(string(history), "audio-job")
	}
	hidden := func(c cloudClaims) bool {
		result := g.cloudCall(c, grant, "request_result", args)
		history, _ := json.Marshal(g.cloudCall(c, grant, "recent_requests", nil))
		return result["isError"] == true && !strings.Contains(string(history), "audio-job")
	}
	if !visible(claims) {
		t.Fatal("authorized history unavailable")
	}
	if !hidden(cloudClaims{Subject: "alice", Scope: "openid commander:files"}) ||
		!hidden(cloudClaims{Subject: "bob", Scope: claims.Scope}) {
		t.Fatal("history visible without matching scope or account")
	}
	d.Owner = "bob"
	if !hidden(claims) {
		t.Fatal("history exposed after device ownership changed")
	}
	d.Owner = "alice"
	t.Setenv("NABU_CLOUD_ADVANCED_GRANTS", "{}")
	if !hidden(claims) {
		t.Fatal("history exposed after grant revoked")
	}
}
