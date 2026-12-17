package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMonthlyUsageAndQuota(t *testing.T) {
	now := time.Now().UTC()
	g := &Gateway{state: State{Devices: map[string]*Device{"a": {ID: "a", Owner: "alice", LastSeen: now, DesktopActions: []string{"open_url"}}, "b": {ID: "b", Owner: "bob", LastSeen: now, DesktopActions: []string{"open_url"}}}, Jobs: map[string]*Job{}, MonthlyUsage: map[string]monthlyUsage{"alice": {Month: now.Format("2006-01"), Used: 9999}}}, path: filepath.Join(t.TempDir(), "state.json"), notify: make(chan struct{})}
	call := func(owner, id string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/v1/workspace/jobs", strings.NewReader(`{"device_id":"`+id+`","operation":"open_url","path":"https://example.com","timeout_seconds":20}`))
		r = r.WithContext(context.WithValue(r.Context(), workspaceSubjectKey{}, owner))
		w := httptest.NewRecorder()
		g.submit(w, r)
		return w
	}
	// The test process has no production service credential.
	if paymentCredential() != "" {
		t.Skip("do not exercise a production billing account")
	}
	if w := call("alice", "a"); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	if g.state.MonthlyUsage["alice"].Used != 10000 {
		t.Fatal(g.state.MonthlyUsage)
	}
	if w := call("alice", "a"); w.Code != 429 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := call("bob", "b"); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	if g.state.MonthlyUsage["bob"].Used != 1 {
		t.Fatal(g.state.MonthlyUsage)
	}
	if u := g.usageFor("alice", now.AddDate(0, 1, 0)); u.Used != 0 {
		t.Fatal(u)
	}
}
func TestCommercialLanding(t *testing.T) {
	w := httptest.NewRecorder()
	landing(w, httptest.NewRequest(http.MethodGet, "/landing", nil))
	for _, s := range []string{"10,000", "$20", "NabuPay", "/connect", "#verify="} {
		if !strings.Contains(w.Body.String(), s) {
			t.Fatal("missing", s)
		}
	}
}
