package main

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestLifecycle(t *testing.T) {
	g := &Gateway{state: State{Devices: map[string]*Device{}, Jobs: map[string]*Job{}}, path: filepath.Join(t.TempDir(), "state.json"), admin: token(), notify: make(chan struct{})}
	s := httptest.NewServer(g.routes())
	defer s.Close()
	ctx := context.Background()
	a, _ := newClient(s.URL, "", g.admin)
	var credentials map[string]string
	if e := a.call(ctx, "POST", "/v1/devices", map[string]string{"name": "test"}, &credentials); e != nil {
		t.Fatal(e)
	}
	d, _ := newClient(s.URL, credentials["device_id"], credentials["token"])
	if e := d.call(ctx, "POST", "/v1/agent/heartbeat", Heartbeat{ExecEnabled: false}, nil); e != nil {
		t.Fatal(e)
	}
	var queued Job
	if e := a.call(ctx, "POST", "/v1/jobs", map[string]any{"device_id": d.id, "operation": "list", "timeout_seconds": 10}, &queued); e != nil {
		t.Fatal(e)
	}
	var job Job
	if e := d.call(ctx, "POST", "/v1/agent/poll", nil, &job); e != nil || job.ID != queued.ID {
		t.Fatalf("poll %v %v", job, e)
	}
	result := execute(ctx, &job, Config{FileRoot: t.TempDir()})
	if result.ExitCode != 0 {
		t.Fatal(result)
	}
	if e := d.call(ctx, "POST", "/v1/agent/result/"+job.ID, result, nil); e != nil {
		t.Fatal(e)
	}
	if e := a.call(ctx, "GET", "/v1/jobs/"+job.ID, nil, &job); e != nil || job.Status != "completed" {
		t.Fatalf("result %v %v", job, e)
	}
	if e := a.call(ctx, "DELETE", "/v1/devices/"+d.id, nil, nil); e != nil {
		t.Fatal(e)
	}
	if e := d.call(ctx, "POST", "/v1/agent/heartbeat", Heartbeat{}, nil); e == nil {
		t.Fatal("revoked device accepted")
	}
	if _, e := os.Stat(g.path); e != nil {
		t.Fatal(e)
	}
}
func TestLocalPolicy(t *testing.T) {
	r := execute(context.Background(), &Job{Operation: "exec", Argv: []string{"not-allowed"}, Timeout: 1}, Config{})
	if r.ExitCode == 0 || r.Error == "" {
		t.Fatal(r)
	}
	root := t.TempDir()
	outside := t.TempDir()
	if _, e := withinRoot(root, outside); e == nil {
		t.Fatal("outside path accepted")
	}
	if _, e := newClient("http://example.com", "", token()); e == nil {
		t.Fatal("plaintext accepted")
	}
}
