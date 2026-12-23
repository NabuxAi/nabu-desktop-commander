package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A finished request stays readable after the device goes to sleep. Only a
// lost scope, owner or grant hides it (see TestAdvancedHistoryRequiresCurrentScopeAndOwner).
func TestAdvancedHistorySurvivesOfflineDevice(t *testing.T) {
	t.Setenv("NABU_CLOUD_ADVANCED_CONTROL", "1")
	t.Setenv("NABU_CLOUD_MCP_MODE", "")
	t.Setenv("NABU_CLOUD_ADVANCED_GRANTS", `{"alice":{"mac":["audio","files"]}}`)
	d := &Device{ID: "mac", Owner: "alice", OS: "darwin", LastSeen: time.Now().Add(-time.Hour), FileEnabled: true,
		CloudAdvancedOptIns: []CloudAdvancedCapability{cloudAudio, cloudFiles},
		DesktopActions:      []string{"control:volume_status"}}
	audio := &Job{ID: "audio-job", DeviceID: d.ID, Owner: "alice", CloudSubject: "alice",
		Operation: "desktop_control", Path: `{"device_id":"mac","action":{"action":"volume_status"}}`,
		CloudAdvancedScope: cloudAudio.scope(), Status: "completed", Created: time.Now(), Result: &Result{Stdout: "ok"}}
	files := &Job{ID: "files-job", DeviceID: d.ID, Owner: "alice", CloudSubject: "alice",
		Operation: "advanced_file_list", Path: "docs",
		CloudAdvancedScope: cloudFiles.scope(), Status: "completed", Created: time.Now(), Result: &Result{Stdout: "[]"}}
	g := &Gateway{state: State{Devices: map[string]*Device{d.ID: d}, Jobs: map[string]*Job{audio.ID: audio, files.ID: files}}}
	grant := cloudGrant{Devices: []string{d.ID}}
	claims := cloudClaims{Subject: "alice", Scope: "openid commander:audio commander:files", Exp: time.Now().Add(time.Hour).Unix()}

	history, _ := json.Marshal(g.cloudCall(claims, grant, "recent_requests", nil))
	for _, id := range []string{audio.ID, files.ID} {
		if out := g.cloudCall(claims, grant, "request_result", json.RawMessage(`{"request_id":"`+id+`"}`)); out["isError"] == true {
			t.Errorf("%s unreadable while the device is offline", id)
		}
		if !strings.Contains(string(history), id) {
			t.Errorf("%s missing from history while the device is offline", id)
		}
	}
	// Reading the past must not make an offline device a target for new work.
	if out := g.cloudCall(claims, grant, "advanced_file_list", json.RawMessage(`{"device_id":"mac","target":"docs"}`)); out["isError"] != true {
		t.Fatal("new request accepted for an offline device")
	}
}

// "Nobody picked it up in time" and "you lost the grant" are different answers.
func TestAdvancedQueueSeparatesExpiryFromDenial(t *testing.T) {
	t.Setenv("NABU_CLOUD_ADVANCED_CONTROL", "1")
	t.Setenv("NABU_CLOUD_MCP_MODE", "")
	t.Setenv("NABU_CLOUD_ADVANCED_GRANTS", `{"alice":{"mac":["files"]}}`)
	now := time.Now()
	d := &Device{ID: "mac", Owner: "alice", OS: "darwin", LastSeen: now, FileEnabled: true, CloudAdvancedOptIns: []CloudAdvancedCapability{cloudFiles}}
	queued := func(id string) *Job {
		return &Job{ID: id, DeviceID: d.ID, Owner: d.Owner, CloudSubject: d.Owner, Operation: "advanced_file_read", Path: "fixture",
			Status: "queued", Created: now.Add(-2 * time.Minute), CloudAdvancedScope: cloudFiles.scope(), CloudAdvancedExpires: now.Add(-time.Second)}
	}
	late := queued("late")
	g := &Gateway{state: State{Devices: map[string]*Device{d.ID: d}, Jobs: map[string]*Job{late.ID: late}}, path: filepath.Join(t.TempDir(), "state.json")}
	if e := g.cancelDeniedAdvancedQueue(d); e != nil || late.Status != "expired" || late.Finished.IsZero() {
		t.Fatalf("timed-out request: status %q, finished %v, err %v", late.Status, late.Finished, e)
	}
	if got := cloudJobStatus(late)["status"]; got != "expired" {
		t.Fatalf("reported status %v", got)
	}
	denied := queued("denied")
	g.state.Jobs[denied.ID] = denied
	d.CloudAdvancedOptIns = nil
	if e := g.cancelDeniedAdvancedQueue(d); e != nil || denied.Status != "cancelled" {
		t.Fatalf("late and denied request: status %q, err %v", denied.Status, e)
	}
}
