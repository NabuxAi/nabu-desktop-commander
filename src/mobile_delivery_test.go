package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

// Exercise the real poll filters, including all non-mobile policies.
func TestPhoneDelivery(t *testing.T) {
	for _, tc := range []struct{ os, op, capability, target string }{
		{"android", "android_action", "android_action", "battery_status"},
		{"android", "android_tasker", "android_tasker", "open_browser"},
		{"android", "android_file", "android_file", "selected_document"},
		{"android", "mobile_action", "mobile:status", `{"device_id":"phone","action":"status"}`},
		{"ios", "mobile_action", "mobile:status", `{"device_id":"phone","action":"status"}`},
	} {
		t.Run(tc.os+"-"+tc.op, func(t *testing.T) {
			d := &Device{ID: "phone", Owner: "owner", TokenHash: hash("test-key")}
			j := &Job{ID: "1234567890abcdef12345678", DeviceID: d.ID, Owner: d.Owner, Operation: tc.op, Path: tc.target, Created: time.Now().UTC(), Status: "queued", Timeout: 90}
			g := &Gateway{path: filepath.Join(t.TempDir(), "state.json"), notify: make(chan struct{}), state: State{Devices: map[string]*Device{d.ID: d}, Jobs: map[string]*Job{j.ID: j}}}
			router := g.routes()
			post := func(path string, data any) *httptest.ResponseRecorder {
				t.Helper()
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				b, _ := json.Marshal(data)
				r := httptest.NewRequest("POST", "/v1/agent/"+path, bytes.NewReader(b)).WithContext(ctx)
				r.Header.Set("X-Device-ID", d.ID)
				r.Header.Set("Authorization", "Bearer test-key")
				r.Header.Set("X-Nabu-Agent-Version", "0.7.0-beta.4")
				w := httptest.NewRecorder()
				router.ServeHTTP(w, r)
				if w.Code != 200 {
					t.Fatalf("%s failed %d %s", path, w.Code, w.Body.String())
				}
				return w
			}
			post("heartbeat", Heartbeat{OS: tc.os, Host: "phone", Arch: "arm64", DesktopActions: []string{tc.capability}, DesktopApps: []string{tc.target}})
			if d.AgentVersion != "0.7.0-beta.4" {
				t.Fatal("agent version not recorded")
			}
			w := post("poll", nil)
			var got Job
			if json.Unmarshal(w.Body.Bytes(), &got) != nil || got.ID != j.ID || got.Status != "running" {
				t.Fatalf("job was not delivered: %s", w.Body.String())
			}
			post("result/"+j.ID, Result{ExitCode: 1, Error: "Denied locally"})
			if j.Result == nil || j.Result.ExitCode != 1 {
				t.Fatal("phone denial was lost")
			}
			post("disconnect", nil)
			if cloudOnline(d) || mobileDispatchAllowed(d, j) {
				t.Fatal("disconnected device accepted")
			}
		})
	}
}

func TestAndroidDispatchRejectsStaleOrUnapproved(t *testing.T) {
	d := Device{ID: "d", Owner: "owner", OS: "android", LastSeen: time.Now(), DesktopActions: []string{"android_action"}, DesktopApps: []string{"battery_status"}}
	j := Job{Operation: "android_action", DeviceID: d.ID, Owner: d.Owner, Path: "battery_status", Created: time.Now()}
	if !mobileDispatchAllowed(&d, &j) {
		t.Fatal("approved battery request rejected")
	}
	for i, change := range []func(*Device, *Job){
		func(d *Device, j *Job) { j.DeviceID = "other" }, func(d *Device, j *Job) { d.Owner = "other" },
		func(d *Device, j *Job) { d.OS = "ios" }, func(d *Device, j *Job) { j.Path = "media_mute" },
		func(d *Device, j *Job) { d.DesktopActions = nil }, func(d *Device, j *Job) { j.Created = time.Now().Add(-3 * time.Minute) },
		func(d *Device, j *Job) { j.Operation = "exec" }, func(d *Device, j *Job) { d.LastSeen = time.Time{} },
		func(d *Device, j *Job) { j.Path = "invalid"; d.DesktopApps = []string{"invalid"} },
	} {
		phone, job := d, j
		change(&phone, &job)
		if mobileDispatchAllowed(&phone, &job) {
			t.Errorf("invalid request %d accepted", i)
		}
	}
}
