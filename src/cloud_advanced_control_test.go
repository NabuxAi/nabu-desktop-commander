package main

import (
	"testing"
	"time"
)

func TestAdvancedComputerScopeChecks(t *testing.T) {
	t.Setenv("NABU_CLOUD_ADVANCED_CONTROL", "1")
	t.Setenv("NABU_CLOUD_MCP_MODE", "")
	t.Setenv("NABU_MCP_SUBJECT_GRANTS", `{"alice":{"devices":["mac"],"allow_device_commands":true}}`)
	t.Setenv("NABU_CLOUD_ADVANCED_GRANTS", `{"alice":{"mac":["audio"]}}`)
	d := &Device{ID: "mac", OS: "darwin", Owner: "alice", LastSeen: time.Now(), CloudAdvancedOptIns: []CloudAdvancedCapability{cloudAudio, cloudInput}, DesktopActions: []string{"control:set_mute", "control:click"}}
	if !advancedComputerAllowed(d, "alice", "openid commander:audio", "set_mute") {
		t.Fatal("matching audio grant denied")
	}
	if advancedComputerAllowed(d, "alice", "openid commander:control", "set_mute") {
		t.Fatal("legacy scope implies audio")
	}
	if advancedComputerAllowed(d, "alice", "openid commander:input", "click") {
		t.Fatal("audio grant implies input")
	}
	if advancedComputerAllowed(d, "bob", "openid commander:audio", "set_mute") {
		t.Fatal("cross-owner access")
	}
	d.OS = "ios"
	if advancedComputerAllowed(d, "alice", "openid commander:audio", "set_mute") {
		t.Fatal("unsupported OS accepted")
	}
	d.OS = "darwin"
	j := &Job{Owner: "alice", DeviceID: "mac", Created: time.Now(), Status: "running", Timeout: 90, Operation: "desktop_control", CloudSubject: "alice", CloudAdvancedScope: cloudAudio.scope(), CloudAdvancedExpires: time.Now().Add(time.Minute)}
	if !advancedComputerDispatchAllowed(d, j, "set_mute") {
		t.Fatal("valid tagged job denied")
	}
	if advancedComputerDispatchAllowed(d, j, "click") {
		t.Fatal("job scope changed")
	}
	cfg := Config{DeviceID: "mac", AllowRemoteAudio: true, CloudAdvancedOptIns: []CloudAdvancedCapability{cloudAudio}}
	if !advancedComputerLocalAllowed(cfg, j, "set_mute") {
		t.Fatal("valid local opt-in denied")
	}
	cfg.DeviceID = "other"
	if advancedComputerLocalAllowed(cfg, j, "set_mute") {
		t.Fatal("mismatched profile allowed")
	}
	cfg.DeviceID = "mac"
	cfg.AllowRemoteAudio = false
	if advancedComputerLocalAllowed(cfg, j, "set_mute") {
		t.Fatal("local opt-out ignored")
	}
	t.Setenv("NABU_CLOUD_ADVANCED_GRANTS", "{}")
	if advancedComputerDispatchAllowed(d, j, "set_mute") {
		t.Fatal("revoked device grant accepted")
	}
	j.CloudAdvancedExpires = time.Now().Add(-time.Second)
	cfg.AllowRemoteAudio = true
	if advancedComputerLocalAllowed(cfg, j, "set_mute") {
		t.Fatal("expired local job accepted")
	}
	t.Setenv("NABU_CLOUD_MCP_MODE", "public")
	if cloudAdvancedControlEnabled() {
		t.Fatal("public mode must stay isolated")
	}
}
