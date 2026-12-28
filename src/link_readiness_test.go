package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLinkReadinessRequiresLiveAgentAndPermission(t *testing.T) {
	key := token()
	d := &Device{ID: "mac", Owner: "owner", TokenHash: hash(key)}
	g := &Gateway{state: State{Devices: map[string]*Device{d.ID: d}}}
	check := func(secret string, linked, online, diagnostic bool) {
		t.Helper()
		r := httptest.NewRequest("POST", "/v1/agent/link-status", nil)
		r.Header.Set("X-Device-ID", d.ID)
		r.Header.Set("Authorization", "Bearer "+secret)
		w := httptest.NewRecorder()
		g.linkStatus(w, r)
		var data map[string]bool
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &data) != nil || len(data) != 3 ||
			data["linked"] != linked || data["online"] != online || data["diagnostic"] != diagnostic {
			t.Fatalf("wrong link status %s", w.Body.String())
		}
	}
	d.LastSeen = time.Now()
	d.ExecEnabled = true
	check(key, true, true, false)
	d.DesktopActions = []string{checksOp}
	check(key, true, true, true)
	check(token(), false, false, false)
	d.ExecEnabled = false
	check(key, true, true, false)
	d.ExecEnabled = true
	d.LastSeen = time.Now().Add(-time.Minute)
	check(key, true, false, false)
	d.LastSeen, d.Owner = time.Now(), ""
	check(key, false, false, false)
}

func TestWaitForLinkRequiresConfirmation(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			http.Error(w, "temporary", 503)
		case 2:
			write(w, 200, map[string]bool{"linked": false})
		case 3:
			write(w, 200, map[string]bool{"linked": true})
		default:
			http.Error(w, "denied", 401)
		}
	}))
	defer server.Close()
	c, err := newClient(server.URL, "mac", token())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err = waitForLink(ctx, c, time.Millisecond); err != nil || calls.Load() != 3 {
		t.Fatalf("unexpected result after %d attempts: %v", calls.Load(), err)
	}
	if err = waitForLink(ctx, c, time.Millisecond); err == nil || !strings.HasPrefix(err.Error(), "HTTP 401") || calls.Load() != 4 {
		t.Fatal("rejected verification should stop")
	}
	cancel()
	if waitForLink(ctx, c, time.Hour) == nil || calls.Load() != 4 {
		t.Fatal("cancelled verification should stop")
	}
}
