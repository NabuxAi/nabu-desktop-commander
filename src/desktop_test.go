package main

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopJobPolicy(t *testing.T) {
	ctx := context.Background()
	g := &Gateway{state: State{Devices: map[string]*Device{}, Jobs: map[string]*Job{}}, path: filepath.Join(t.TempDir(), "state.json"), admin: token(), notify: make(chan struct{})}
	s := httptest.NewServer(g.routes())
	defer s.Close()
	admin, _ := newClient(s.URL, "", g.admin)
	var credentials map[string]string
	if err := admin.call(ctx, "POST", "/v1/devices", map[string]string{"name": "test"}, &credentials); err != nil {
		t.Fatal(err)
	}
	device, _ := newClient(s.URL, credentials["device_id"], credentials["token"])
	body := map[string]any{"device_id": device.id, "operation": "open_url", "path": "https://example.com", "timeout_seconds": 20}
	if err := admin.call(ctx, "POST", "/v1/jobs", body, nil); err == nil || !strings.HasPrefix(err.Error(), "HTTP 409:") {
		t.Fatalf("expected an offline device to be rejected, got %v", err)
	}
	hb := Heartbeat{DesktopActions: []string{"open_url", "open_app"}, DesktopApps: []string{"Chrome"}}
	if err := device.call(ctx, "POST", "/v1/agent/heartbeat", hb, nil); err != nil {
		t.Fatal(err)
	}
	for _, badURL := range []string{"file:///etc/hosts", "https://user:password@example.com", "https://example.com\nother"} {
		body["path"] = badURL
		if err := admin.call(ctx, "POST", "/v1/jobs", body, nil); err == nil || !strings.HasPrefix(err.Error(), "HTTP 400:") {
			t.Fatalf("expected unsafe URL to be rejected, got %v", err)
		}
	}
	body["operation"], body["path"] = "open_app", "Unknown"
	if err := admin.call(ctx, "POST", "/v1/jobs", body, nil); err == nil || !strings.HasPrefix(err.Error(), "HTTP 409:") {
		t.Fatalf("expected unlisted app to be rejected, got %v", err)
	}
	body["operation"], body["path"] = "open_url", "https://example.com"
	var queued, job Job
	if err := admin.call(ctx, "POST", "/v1/jobs", body, &queued); err != nil {
		t.Fatal(err)
	}
	if err := device.call(ctx, "POST", "/v1/agent/poll", nil, &job); err != nil || queued.ID != job.ID || job.Path != body["path"] {
		t.Fatalf("expected the selected device to receive the queued job, got %v %v", job, err)
	}
	if result := execute(ctx, &job, Config{}); result.Error == "" || result.ExitCode == 0 {
		t.Fatalf("expected agent to enforce its own policy, got %+v", result)
	}
}
