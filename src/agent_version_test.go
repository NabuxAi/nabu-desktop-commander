package main

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentVersionRoundTrip(t *testing.T) {
	key := token()
	d := &Device{ID: "desk", Owner: "owner", TokenHash: hash(key)}
	g := &Gateway{
		state: State{Devices: map[string]*Device{d.ID: d}, Jobs: map[string]*Job{}},
		path:  filepath.Join(t.TempDir(), "state.json"), notify: make(chan struct{}),
	}
	srv := httptest.NewServer(g.routes())
	defer srv.Close()
	c, err := newClient(srv.URL, d.ID, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.call(context.Background(), "POST", "/v1/agent/heartbeat", Heartbeat{OS: "darwin"}, nil); err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	got := d.AgentVersion
	g.mu.Unlock()
	if got != version {
		t.Fatalf("reported %q, want %q", got, version)
	}
	for _, test := range []struct{ header, want string }{
		{"0.7.0-beta.19", "0.7.0-beta.19"},
		{"", ""},
		{"v1.2.3", "v1.2.3"},
		{"unrecognized data", ""},
	} {
		r := httptest.NewRequest("POST", "/v1/agent/heartbeat", strings.NewReader(`{"os":"windows"}`))
		r.Header.Set("X-Device-ID", d.ID)
		r.Header.Set("Authorization", "Bearer "+key)
		r.Header.Set("X-Nabu-Agent-Version", test.header)
		w := httptest.NewRecorder()
		g.heartbeat(w, r)
		if w.Code != 200 || d.AgentVersion != test.want || d.ExecEnabled {
			t.Fatalf("status %d, version %q, exec %v", w.Code, d.AgentVersion, d.ExecEnabled)
		}
	}
}
