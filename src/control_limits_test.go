package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestControlPlanLimits(t *testing.T) {
	g := controlTestGateway(t)
	t.Setenv(envNabuGateKey, controlTestKey)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	startFakeAgent(t, g, "second", "alice", "windows", controlModeAsk)
	id := a.session("alice")
	start := func(device string) controlTestReply {
		return controlTestTool(g, "alice", toolControlSession, map[string]any{"action": "start", "device_id": device})
	}
	if r := start("second"); r.code() != "limit_reached" || !strings.Contains(r.text["next"].(string), "other device") {
		t.Fatalf("two computers at once: %s", r.raw)
	}
	g.state.ControlSessions[id].Steps = controlPlans["free"].StepsPerSession
	if r := controlTestTool(g, "alice", toolComputer, map[string]any{"device_id": "pc", "action": "screenshot"}); r.code() != "limit_reached" {
		t.Fatalf("steps: %s", r.raw)
	}
	today := time.Now().UTC().Format("2006-01-02")
	g.state.ControlUsage["alice"] = &controlUsage{Day: today, Tasks: 10}
	if r := controlTestTool(g, "alice", toolComputerTask, map[string]any{"device_id": "pc", "action": "start", "goal": "open the editor"}); r.code() != "limit_reached" {
		t.Fatalf("tasks: %s", r.raw)
	}
	controlTestTool(g, "alice", toolControlSession, map[string]any{"action": "stop", "device_id": "pc"})
	jobs := len(g.state.Jobs)
	for name, use := range map[string]controlUsage{"sessions": {Day: today, Sessions: 10}, "minutes": {Day: today, Seconds: 3600}} {
		g.state.ControlUsage["alice"] = &use
		if r := start("pc"); r.code() != "limit_reached" || len(g.state.Jobs) != jobs {
			t.Fatalf("%s: %s", name, r.raw)
		}
	}
	// Five minutes of the day are left: the session is five minutes long.
	g.state.ControlUsage["alice"] = &controlUsage{Day: today, Seconds: 55 * 60}
	out := controlTestStart(g, "alice", "pc")
	var q ControlSessionRequest
	j := a.next(opControlSession, &q)
	a.result(j.ID, a.grant(q))
	if <-out; q.Minutes != 5 {
		t.Fatal("minutes", q.Minutes)
	}
}

func TestControlUsageNewDay(t *testing.T) {
	g := controlTestGateway(t)
	now := time.Date(2026, 12, 23, 23, 59, 30, 0, time.UTC)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.controlCount("alice", now, func(u *controlUsage) { u.Tasks = 9 })
	if g.controlUsageFor("alice", now).Tasks != 9 || g.controlUsageFor("alice", now.Add(time.Minute)).Tasks != 0 || g.controlUsageFor("bob", now).Tasks != 0 {
		t.Fatal("usage is per owner and UTC day")
	}
	undo := g.controlCount("alice", now, func(u *controlUsage) { u.Tasks++ })
	if undo(); g.controlUsageFor("alice", now).Tasks != 9 {
		t.Fatal("undo")
	}
	if controlSecondsToMidnight(now) != 30 {
		t.Fatal(controlSecondsToMidnight(now))
	}
	for i := 0; i < 3; i++ {
		if g.controlRate("k", 3, now) != 0 {
			t.Fatal("refused too early")
		}
	}
	if g.controlRate("k", 3, now.Add(20*time.Second)) != 40 || g.controlRate("other", 3, now) != 0 || g.controlRate("k", 3, now.Add(time.Minute)) != 0 {
		t.Fatal("window")
	}
}

func TestControlStepsDoNotUseMonthlyCounter(t *testing.T) {
	g := controlTestGateway(t)
	t.Setenv(envNabuGateKey, controlTestKey)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	id := a.session("alice")
	used := func() int { return g.state.MonthlyUsage["alice"].Used }
	session := used()
	for i := 0; i < 3; i++ {
		out := controlTestStepCall(g, "alice", toolComputer, map[string]any{"device_id": "pc", "action": "screenshot"})
		var q ControlStepRequest
		j := a.next(opControlStep, &q)
		a.result(j.ID, controlTestStep(t, q))
		<-out
	}
	if session != 1 || used() != session {
		t.Fatalf("a session costs %d, three steps %d", session, used()-session)
	}
	_, j, out := controlTestTask(a, "alice", nil)
	a.result(j.ID, controlTestResult(ControlTaskResult{SessionID: id, Status: "done"}, nil))
	if <-out; used() != session+1 {
		t.Fatal("a task costs one unit")
	}
}

// The plan may be looked up at a billing service, so it is asked without the lock and only once.
func TestControlPlanLookupOutsideTheLock(t *testing.T) {
	g := controlTestGateway(t)
	old := controlPlanLookup
	t.Cleanup(func() { controlPlanLookup = old })
	asked := 0
	controlPlanLookup = func(_ *http.Request, owner string) string {
		if !g.mu.TryLock() {
			t.Error("g.mu is held during the lookup")
		} else {
			g.mu.Unlock()
		}
		asked++
		return "pro"
	}
	for i := 0; i < 3; i++ {
		if p := g.controlPlanFor(nil, "alice"); p.Name != "pro" {
			t.Fatal(p)
		}
	}
	if asked != 1 {
		t.Fatal(asked)
	}
}

func TestControlPlanSurvivesBillingOutage(t *testing.T) {
	g := controlTestGateway(t)
	old := controlPlanLookup
	t.Cleanup(func() { controlPlanLookup = old })
	answer := "pro"
	controlPlanLookup = func(*http.Request, string) string { return answer }
	later := func() { // the kept answer gets old
		g.mu.Lock()
		defer g.mu.Unlock()
		for k, e := range g.hub().plans {
			e.until = time.Now().Add(-time.Minute)
			g.hub().plans[k] = e
		}
		g.controlSweep(time.Now())
	}
	for _, x := range []struct{ answer, want string }{{"pro", "pro"}, {"", "pro"}, {"free", "free"}, {"", "free"}, {"pro", "pro"}} {
		answer = x.answer
		if p := g.controlPlanFor(nil, "alice"); p.Name != x.want {
			t.Errorf("billing says %q: plan %s, want %s", x.answer, p.Name, x.want)
		}
		later()
	}
	answer = ""
	if p := g.controlPlanFor(nil, "bob"); p.Name != "free" {
		t.Error("an unknown account got", p.Name)
	}
	if p := old(httptest.NewRequest("GET", "/", nil), "alice"); p != "" { // no billing credential here
		t.Errorf("without billing the plan must be unknown, got %q", p)
	}
}
