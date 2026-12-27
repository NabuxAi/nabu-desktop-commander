package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestDefaultChecksAndLocalControl(t *testing.T) {
	c := newDesktopConfig()
	if !diagnosticsEnabled(c) || c.DeviceID == "" {
		t.Fatal("new desktop missing diagnostic execution")
	}
	c.CloudAdvancedOptIns = []CloudAdvancedCapability{cloudTerminal}
	c.WorkspaceRoot = t.TempDir()
	if len(cloudAdvancedLocalOptIns(c)) != 0 {
		t.Fatal("unexpected terminal")
	}
	for _, on := range []bool{false, true} {
		raw, _ := json.Marshal(panelGrant{Device: c.DeviceID, Checks: on})
		got, e := panelConfig(c, raw)
		if e != nil || got.AllowExec != on || diagnosticsEnabled(got) != on {
			t.Fatal("wrong session grant", e)
		}
	}
	for _, args := range [][]string{{"powershell", "Get-Process"}, {checkAlias, "system; calc"}, {checkAlias, "disks", "more"}, {checkAlias, ""}, {checkAlias, "processes\n"}} {
		if r := execute(context.Background(), &Job{Operation: "exec", Timeout: 10, Argv: args}, c); r.Error == "" {
			t.Fatal("accepted", args)
		}
	}
	c.AllowExec = false
	if r := execute(context.Background(), &Job{Operation: "exec", Timeout: 10, Argv: []string{checkAlias, "system"}}, c); r.Error == "" {
		t.Fatal("ignored disabled execution")
	}
	c.AllowExec = true
	c.ExecutionPolicy = "unknown"
	if diagnosticsEnabled(c) || runDeviceCheck(context.Background(), c, "system").Error == "" {
		t.Fatal("unknown policy")
	}
}

func TestCheckPublicLifecycle(t *testing.T) {
	c := newDesktopConfig()
	d := &Device{ID: c.DeviceID, OS: runtime.GOOS, Owner: "owner", LastSeen: time.Now(), DesktopActions: []string{checksOp}}
	g := &Gateway{state: State{Devices: map[string]*Device{d.ID: d}, Jobs: map[string]*Job{}}, path: filepath.Join(t.TempDir(), "state.json"), notify: make(chan struct{})}
	call := func(owner, name string, fail bool) Job {
		t.Helper()
		p, _ := json.Marshal(map[string]any{"name": "desktop_action", "arguments": map[string]string{"device_id": d.ID, "operation": checksOp, "path": name}})
		x := g.publicCloudCall(httptest.NewRequest("POST", "/mcp", nil), owner, p).(map[string]any)
		data := x["content"].([]map[string]string)[0]["text"]
		var j Job
		if x["isError"] != fail || (!fail && json.Unmarshal([]byte(data), &j) != nil) {
			t.Fatal(data)
		}
		return j
	}
	call("owner", "system", true)
	d.ExecEnabled = true
	call("stranger", "system", true)
	call("owner", "system; calc", true)
	j := call("owner", "system", false)
	if !checkDispatchAllowed(d, &j) {
		t.Fatal("expected diagnostic")
	}
	j.Status = "running"
	if runtime.GOOS == "linux" {
		if r := execute(context.Background(), &j, c); r.Error != "" || r.Stdout == "" {
			t.Fatal("local check failed", r.Error)
		}
	}
	d.ExecEnabled = false
	if checkDispatchAllowed(d, &j) {
		t.Fatal("revocation ignored")
	}
	d.ExecEnabled = true
	j.Created = time.Now().Add(-time.Minute)
	if checkDispatchAllowed(d, &j) || execute(context.Background(), &j, c).Error == "" {
		t.Fatal("expired")
	}
	j.Created = time.Now()
	c.checksSince = j.Created.Add(time.Second)
	if execute(context.Background(), &j, c).Error == "" {
		t.Fatal("old session")
	}
}
