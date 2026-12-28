package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestDeniedAdvancedQueueCancellation(t *testing.T) {
	t.Setenv("NABU_CLOUD_ADVANCED_CONTROL", "1")
	t.Setenv("NABU_CLOUD_MCP_MODE", "")
	t.Setenv("NABU_MCP_SUBJECT_GRANTS", `{"alice":{"devices":["mac"]}}`)
	t.Setenv("NABU_CLOUD_ADVANCED_GRANTS", `{"alice":{"mac":["files"]},"bob":{"other":["files"]}}`)
	now := time.Now()
	d := &Device{ID: "mac", Owner: "alice", OS: "darwin", LastSeen: now, FileEnabled: true, CloudAdvancedOptIns: []CloudAdvancedCapability{cloudFiles}}
	j := &Job{ID: "queued", DeviceID: d.ID, Owner: d.Owner, CloudSubject: d.Owner, Operation: "advanced_file_read", Path: "fixture", Status: "queued", CloudAdvancedScope: cloudFiles.scope(), CloudAdvancedExpires: now.Add(time.Minute)}
	other := *j
	other.ID = "other"
	other.DeviceID = "other"
	other.Owner = "bob"
	other.CloudSubject = "bob"
	running := *j
	running.ID = "running"
	running.Status = "running"
	g := &Gateway{state: State{Devices: map[string]*Device{d.ID: d}, Jobs: map[string]*Job{j.ID: j, other.ID: &other, running.ID: &running}}, path: filepath.Join(t.TempDir(), "state.json")}
	if e := g.cancelDeniedAdvancedQueue(d); e != nil || j.Status != "queued" {
		t.Fatal("valid queue cancelled", e)
	}
	d.CloudAdvancedOptIns = nil
	if e := g.cancelDeniedAdvancedQueue(d); e != nil || j.Status != "cancelled" || j.Finished.IsZero() {
		t.Fatal("revoked queue not cancelled", e)
	}
	if other.Status != "queued" || running.Status != "running" {
		t.Fatal("unrelated request modified")
	}
	d.CloudAdvancedOptIns = []CloudAdvancedCapability{cloudFiles}
	if e := g.cancelDeniedAdvancedQueue(d); e != nil || j.Status != "cancelled" {
		t.Fatal("cancelled job revived", e)
	}
}
