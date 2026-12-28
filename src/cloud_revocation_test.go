package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPrivateGrantLifetime(t *testing.T) {
	t.Setenv("NABU_CLOUD_MCP_MODE", "")
	t.Setenv("NABU_CLOUD_ADVANCED_CONTROL", "1")
	t.Setenv("NABU_CLOUD_ADVANCED_GRANTS", `{"alice":{"mac":["files","audio"]}}`)
	const grants = `{"alice":{"devices":["mac"],"allow_device_commands":true}}`
	t.Setenv("NABU_MCP_SUBJECT_GRANTS", grants)
	key := token()
	d := &Device{ID: "mac", Owner: "alice", OS: "darwin", TokenHash: hash(key), FileEnabled: true, LastSeen: time.Now(),
		DesktopActions: []string{"control:set_mute"}, CloudAdvancedOptIns: []CloudAdvancedCapability{cloudFiles, cloudAudio}}
	base := Job{ID: "read", DeviceID: d.ID, Owner: d.Owner, CloudSubject: d.Owner, Operation: "advanced_file_read", Path: "file.txt", Status: "running", Started: time.Now(), Created: time.Now(), Timeout: 60, CloudAdvancedScope: cloudFiles.scope(), CloudAdvancedExpires: time.Now().Add(time.Minute)}
	g := &Gateway{state: State{Devices: map[string]*Device{d.ID: d}, Jobs: map[string]*Job{}}, notify: make(chan struct{}), path: filepath.Join(t.TempDir(), "state.json")}
	handler := g.routes()
	post := func(path, body string, want int) {
		t.Helper()
		req := httptest.NewRequest("POST", "/v1/agent/"+path, strings.NewReader(body))
		req.Header.Set("X-Device-ID", d.ID)
		req.Header.Set("Authorization", "Bearer "+key)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s got %d want %d: %s", path, w.Code, want, w.Body.String())
		}
	}
	const privateResult = `{"stdout":"private bytes"}`
	for _, scenario := range []string{"expired", "revoked", "wrong-user", "audio-revoked", "valid"} {
		j := base
		j.ID = scenario
		g.state.Jobs[j.ID] = &j
		switch scenario {
		case "expired":
			j.CloudAdvancedExpires = time.Now().Add(-time.Second)
		case "revoked":
			t.Setenv("NABU_MCP_SUBJECT_GRANTS", "{}")
		case "wrong-user":
			j.Owner = "mallory"
		case "audio-revoked":
			j.Operation = "desktop_control"
			j.Path = `{"device_id":"mac","action":{"action":"set_mute"},"muted":true}`
			j.CloudAdvancedScope = cloudAudio.scope()
			t.Setenv("NABU_MCP_SUBJECT_GRANTS", `{"alice":{"devices":["mac"]}}`)
		}
		if scenario == "valid" {
			post("result/"+j.ID, privateResult, 200)
			if j.Status != "completed" || g.cloudAdvancedResults[j.ID].result.Stdout != "private bytes" {
				t.Fatal("authorized result missing")
			}
		} else {
			post("result/"+j.ID, privateResult, 409)
			if j.Status != "failed" || j.Result == nil || j.Result.Stdout != "" {
				t.Fatal("discarded result persisted")
			}
		}
		t.Setenv("NABU_MCP_SUBJECT_GRANTS", grants)
		disk, err := os.ReadFile(g.path)
		if err != nil || strings.Contains(string(disk), "private bytes") {
			t.Fatal("sensitive output persisted", err)
		}
	}

	queued := base
	queued.Status = "queued"
	g.state.Jobs[queued.ID] = &queued
	post("heartbeat", `{"os":"darwin","file_enabled":true}`, 200)
	if len(g.cloudAdvancedResults) != 0 || queued.Status != "cancelled" {
		t.Fatal("opt-out retained work or data")
	}
	post("heartbeat", `{"os":"darwin","file_enabled":true,"cloud_advanced_opt_ins":["files"]}`, 200)
	if len(g.cloudAdvancedResults) != 0 || queued.Status != "cancelled" {
		t.Fatal("re-authorization restored a previous session")
	}
	out, _ := json.Marshal(g.readAdvancedResult(cloudClaims{Subject: d.Owner, Scope: "openid commander:files"}, cloudGrant{Devices: []string{d.ID}}, json.RawMessage(`{"request_id":"valid"}`)))
	if !strings.Contains(string(out), "expired") || strings.Contains(string(out), "private bytes") {
		t.Fatal(string(out))
	}
}

func TestPrivateAccountIsolationAndAvailableControls(t *testing.T) {
	t.Setenv("NABU_CLOUD_MCP_MODE", "")
	t.Setenv("NABU_CLOUD_ADVANCED_CONTROL", "1")
	t.Setenv("NABU_CLOUD_ADVANCED_GRANTS", `{"alice":{"mac":["audio","input"]}}`)
	d := &Device{ID: "mac", Name: "Private Mac", Owner: "alice", OS: "darwin", AgentVersion: "0.6.5", ExecEnabled: true, LastSeen: time.Now(), PilotEnabled: true, PilotInputEnabled: true, DesktopActions: []string{"control:set_mute", "control:click"}, CloudAdvancedOptIns: []CloudAdvancedCapability{cloudInput, cloudAudio}}
	j := &Job{ID: "old", DeviceID: d.ID, CloudSubject: "alice", Operation: "exec"}
	g := &Gateway{state: State{Devices: map[string]*Device{d.ID: d}, Jobs: map[string]*Job{j.ID: j}}, path: filepath.Join(t.TempDir(), "state.json")}
	c := cloudClaims{Subject: "alice", Scope: "openid commander:control commander:audio", Exp: time.Now().Add(time.Hour).Unix()}
	grant := cloudGrant{Devices: []string{d.ID}, AllowMute: true, AllowDeviceCommands: true}
	available := privateDeviceStatus(d, c, grant)
	actions := available["available_actions"].([]string)
	if available["agent_version"] != "0.6.5" || !slices.Contains(actions, "set_mute") || slices.Contains(actions, "click") || slices.Contains(actions, "mouse_click") || slices.Contains(actions, "mute") {
		t.Fatal(available)
	}
	mute := json.RawMessage(`{"device_id":"mac","action":"mute"}`)
	if g.cloudCall(c, grant, "desktop_action", mute)["isError"] != true || g.cloudCall(c, grant, "desktop_input", json.RawMessage(`{"device_id":"mac","step":{"action":"set_mute","muted":true}}`))["isError"] != true {
		t.Fatal("legacy path bypassed independent grants")
	}
	t.Setenv("NABU_CLOUD_ADVANCED_CONTROL", "0")
	d.Owner = "bob"
	status, _ := json.Marshal(g.cloudCall(c, grant, "device_status", nil))
	if strings.Contains(string(status), "Private Mac") || g.cloudCall(c, grant, "desktop_action", mute)["isError"] != true || g.cloudCall(c, grant, "request_result", json.RawMessage(`{"request_id":"old"}`))["isError"] != true {
		t.Fatal("stale grant exposed a reassigned device")
	}
}

func TestAdvancedLocalJobEnvelope(t *testing.T) {
	cfg := Config{DeviceID: "mac", FileRoot: t.TempDir(), CloudAdvancedOptIns: []CloudAdvancedCapability{cloudFiles}}
	j := Job{DeviceID: cfg.DeviceID, Owner: "alice", CloudSubject: "alice", Operation: "advanced_file_read", Path: "file.txt", Status: "running", Created: time.Now(), Timeout: 60, CloudAdvancedScope: cloudFiles.scope(), CloudAdvancedExpires: time.Now().Add(time.Minute)}
	if !advancedLocalJobAllowed(cfg, &j) {
		t.Fatal("valid local envelope rejected")
	}
	for _, change := range []func(*Job){
		func(j *Job) { j.Owner = "" },
		func(j *Job) { j.CloudSubject = "bob" },
		func(j *Job) { j.DeviceID = "other" },
		func(j *Job) { j.Status = "queued" },
		func(j *Job) { j.Argv = []string{"unknown"} },
		func(j *Job) { j.CloudAdvancedExpires = time.Now().Add(time.Hour) },
		func(j *Job) { j.CloudAdvancedExpires = time.Now().Add(-time.Second) },
	} {
		bad := j
		change(&bad)
		if advancedLocalJobAllowed(cfg, &bad) {
			t.Fatal("invalid advanced job accepted")
		}
	}
}

func TestStalePollCannotRestoreAdvancedPermission(t *testing.T) {
	t.Setenv("NABU_CLOUD_MCP_MODE", "")
	t.Setenv("NABU_CLOUD_ADVANCED_CONTROL", "1")
	t.Setenv("NABU_CLOUD_ADVANCED_GRANTS", `{"alice":{"mac":["files"]}}`)
	t.Setenv("NABU_MCP_SUBJECT_GRANTS", `{"alice":{"devices":["mac"]}}`)
	key := token()
	d := &Device{ID: "mac", Owner: "alice", OS: "darwin", TokenHash: hash(key), LastSeen: time.Now().Add(-time.Minute), FileEnabled: true, CloudAdvancedOptIns: []CloudAdvancedCapability{cloudFiles}}
	j := &Job{ID: "job", DeviceID: "mac", CloudSubject: "alice", Owner: "alice", Status: "queued", Operation: "advanced_file_list", Path: ".", CloudAdvancedScope: cloudFiles.scope(), CloudAdvancedExpires: time.Now().Add(time.Minute), Created: time.Now()}
	g := &Gateway{state: State{Devices: map[string]*Device{d.ID: d}, Jobs: map[string]*Job{j.ID: j}}, path: filepath.Join(t.TempDir(), "state.json"), notify: make(chan struct{})}
	req := httptest.NewRequest("POST", "/v1/agent/poll", nil)
	req.Header.Set("X-Device-ID", d.ID)
	req.Header.Set("Authorization", "Bearer "+key)
	// No work remains after cancellation. End the long poll without waiting.
	ctx, cancel := context.WithCancel(req.Context())
	cancel()
	w := httptest.NewRecorder()
	g.poll(w, req.WithContext(ctx))
	if cloudOnline(d) || j.Status != "cancelled" || w.Body.Len() != 0 {
		t.Fatal("poll resurrected a previous grant")
	}
}
