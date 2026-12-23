package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func historyFill(g *Gateway, n int, owner, name, status string, age time.Duration, result *Result) {
	for i := range n {
		at := time.Now().Add(-age).Add(time.Duration(i) * time.Millisecond)
		id := fmt.Sprintf("%s-%d", name, i)
		g.state.Jobs[id] = &Job{ID: id, DeviceID: name, Owner: owner, CloudSubject: owner, Operation: opControlStep, Path: `{"session":"x","kind":"click"}`,
			Status: status, Created: at, Started: at, Finished: at, Result: result}
	}
}

func TestJobRoom(t *testing.T) {
	now := time.Now()
	owned := func(g *Gateway, owner string) (n int) {
		for _, j := range g.state.Jobs {
			if j.Owner == owner {
				n++
			}
		}
		return n
	}
	t.Run("one account", func(t *testing.T) {
		g := controlTestGateway(t)
		historyFill(g, jobsOwnerMax, "mallory", "m", "completed", time.Hour, nil)
		historyFill(g, 50, "alice", "a", "completed", 48*time.Hour, nil)
		if !g.makeJobRoom("mallory", now) || owned(g, "mallory") >= jobsOwnerPruned || owned(g, "alice") != 50 {
			t.Fatalf("mallory %d, alice %d", owned(g, "mallory"), owned(g, "alice"))
		}
		if g.state.Jobs["m-0"] != nil || g.state.Jobs[fmt.Sprintf("m-%d", jobsOwnerMax-1)] == nil {
			t.Fatal("not the oldest were dropped")
		}
		if u := g.state.MonthlyUsage["mallory"]; u.Used < jobsOwnerMax-1 {
			t.Fatalf("the counter of the month shrank with the history: %+v", u)
		}
	})
	t.Run("bytes", func(t *testing.T) {
		g := controlTestGateway(t)
		historyFill(g, 60, "mallory", "m", "completed", time.Hour, &Result{Stdout: strings.Repeat("x", maxOutput)})
		size := 0
		if !g.makeJobRoom("mallory", now) {
			t.Fatal("no room")
		}
		for _, j := range g.state.Jobs {
			size += jobBytes(j)
		}
		if size > jobsOwnerBytes || size == 0 {
			t.Fatal(size)
		}
	})
	t.Run("all accounts", func(t *testing.T) {
		g := controlTestGateway(t)
		for i := range 25 {
			historyFill(g, 400, fmt.Sprintf("owner%d", i), fmt.Sprintf("d%d", i), "completed", time.Hour, nil)
		}
		if !g.makeJobRoom("alice", now) || len(g.state.Jobs) >= jobsPruned {
			t.Fatal(len(g.state.Jobs))
		}
	})
	t.Run("open work stays", func(t *testing.T) {
		g := controlTestGateway(t)
		historyFill(g, jobsOwnerMax, "mallory", "m", "queued", time.Minute, nil)
		historyFill(g, 1, "mallory", "grant", "completed", 72*time.Hour, nil)
		g.state.ControlSessions = map[string]*ControlSession{"s": {ID: "s", Owner: "mallory", Status: "active", JobID: "grant-0"}}
		if g.makeJobRoom("mallory", now) || owned(g, "mallory") != jobsOwnerMax+1 {
			t.Fatal("open work or the start of a live session was dropped", owned(g, "mallory"))
		}
		if !g.makeJobRoom("alice", now) {
			t.Fatal("another account pays for it")
		}
		for _, j := range g.state.Jobs {
			j.Created = now.Add(-2 * time.Hour) // no device gets these any more
		}
		if !g.makeJobRoom("mallory", now) || g.state.Jobs["grant-0"] == nil {
			t.Fatal("stale requests block the account")
		}
	})
}

// Finished requests of others must not keep anybody from using control.
func TestFullHistoryDoesNotStopControl(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	a.session("alice")
	g.mu.Lock()
	for i := range 50 {
		historyFill(g, controlStepsKept, fmt.Sprintf("owner%d", i/2), fmt.Sprintf("other%d", i), "completed", time.Hour, &Result{})
	}
	full := len(g.state.Jobs)
	_, deny := g.controlNewJob(g.state.Devices["pc"], opControlStep, 30, time.Now(), ControlStepRequest{}, ControlJobSummary{})
	left := len(g.state.Jobs)
	g.mu.Unlock()
	if full < jobsMax || deny != nil || left >= jobsPruned+1 {
		t.Fatalf("%d requests, then %d: %+v", full, left, deny)
	}
}

func TestOldStepsLeaveTheHistory(t *testing.T) {
	g := controlTestGateway(t)
	historyFill(g, 3, "alice", "old", "completed", controlEndedMaxAge+time.Hour, &Result{})
	historyFill(g, 3, "alice", "new", "completed", time.Hour, &Result{})
	g.controlSweep(time.Now())
	if len(g.state.Jobs) != 3 || g.state.Jobs["new-0"] == nil {
		t.Fatal(len(g.state.Jobs))
	}
}

// What an account or its device sends for an operation that only opens something is not a store.
func TestStateFileStaysSmall(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "mallory", "windows", controlModeAsk)
	big := strings.Repeat("ی", 700<<10)
	heart := func(apps []string) {
		t.Helper()
		if code, b, _ := a.call("/v1/agent/heartbeat", map[string]any{"host": big[:1<<20], "os": "windows", "arch": "amd64", "desktop_actions": []string{"open_url"}, "desktop_apps": apps}); code != 200 {
			t.Fatalf("heartbeat: %d %s", code, b)
		}
	}
	heart(append([]string{big[:400<<10], "Notes"}, strings.Split(strings.Repeat("app,", 9999), ",")...))
	for i, body := range []string{
		`{"device_id":"pc","operation":"open_url","path":"https://example.com/","timeout_seconds":20}`,
		`{"device_id":"pc","operation":"open_url","path":"https://example.com/","timeout_seconds":20,"cwd":"` + big[:1<<20] + `","argv":["` + big[:200<<10] + `"]}`,
	} {
		req := httptest.NewRequest("POST", "/v1/workspace/jobs", strings.NewReader(body))
		rec := httptest.NewRecorder()
		g.submit(rec, req.WithContext(context.WithValue(req.Context(), workspaceSubjectKey{}, "mallory")))
		if rec.Code != 201 {
			t.Fatalf("submit %d: %d %.200s", i, rec.Code, rec.Body)
		}
		j := a.poll(30 * time.Second)
		if j == nil || len(j.Argv) != 0 || j.Cwd != "" {
			t.Fatalf("job %d: %+v", i, j)
		}
		if code := a.result(j.ID, Result{Stdout: big, Data: strings.Repeat("x", 300<<10)}); code != 200 {
			t.Fatalf("result %d: %d", i, code)
		}
		r := g.state.Jobs[j.ID].Result
		if len(r.Stdout) > desktopResultMax || !r.Truncated || r.Data != "" || !strings.HasPrefix(big, r.Stdout) {
			t.Fatalf("stored %d and %d bytes, truncated %v", len(r.Stdout), len(r.Data), r.Truncated)
		}
	}
	d := g.state.Devices["pc"]
	if d.Host != "" || len(d.DesktopApps) != heartbeatEntries || d.DesktopApps[0] != "Notes" {
		t.Fatalf("host %d bytes, %d apps", len(d.Host), len(d.DesktopApps))
	}
	if info, e := os.Stat(g.path); e != nil || info.Size() > 100<<10 {
		t.Fatalf("the state file has %d bytes (%v)", info.Size(), e)
	}
}

type countingReader struct {
	r    io.Reader
	read int
}

func (c *countingReader) Read(b []byte) (int, error) {
	n, e := c.r.Read(b)
	c.read += n
	return n, e
}

func TestVisionReadsNothingWithoutATask(t *testing.T) {
	g := controlTestGateway(t)
	t.Setenv(envNabuGateKey, controlTestKey)
	secret := token()
	g.state.Devices["idle"] = &Device{ID: "idle", Owner: "mallory", TokenHash: hash(secret), OS: "windows", LastSeen: time.Now()}
	for auth, want := range map[string]int{secret: 403, "wrong": 401} {
		body := &countingReader{r: strings.NewReader(strings.Repeat(" ", 1<<20))}
		req := httptest.NewRequest("POST", pathAgentVision+"idle/v1/chat/completions", body)
		req.Header.Set("Authorization", "Bearer "+auth)
		w := httptest.NewRecorder()
		g.routes().ServeHTTP(w, req)
		if w.Code != want || body.read != 0 {
			t.Errorf("status %d, want %d; %d bytes read", w.Code, want, body.read)
		}
	}
}

func TestVisionIsNoTextRelay(t *testing.T) {
	g := controlTestGateway(t)
	calls := fakeGate(t, func(w http.ResponseWriter, _ string, _ []byte) { io.WriteString(w, controlTestAnswer) })
	a, _, path := controlTestVisionTask(t, g)
	half := strings.Repeat("a", visionTextMax/2)
	parts := []any{map[string]any{"type": "text", "text": half}, map[string]any{"type": "text", "text": half + "a"}}
	for name, body := range map[string]any{"one text": controlTestChat(half + half + "a"), "in parts": controlTestChat(parts)} {
		if code, b, _ := a.call(path, body); code != 400 {
			t.Errorf("%s: %d %s", name, code, b)
		}
	}
	if code, b, _ := a.call(path, controlTestChat(half+half)); code != 200 || len(calls()) != 1 {
		t.Fatalf("the largest text: %d %s, %d calls", code, b, len(calls()))
	}
	b, _ := json.Marshal(g.state)
	if strings.Contains(string(b), half) {
		t.Fatal("the text is in the state")
	}
}
