package main

import (
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// What one owner may use. The numbers are proposals until the owner of the service confirms them.
// Fixed whatever the plan: one session per device, one control job at a time per device, no
// session longer than controlMaxMinutes.
type controlPlan struct { // the field order is the order of the values in controlPlans
	Name                                                                 string
	SessionMinutes, SessionsPerDay, MinutesPerDay, StepsPerSession       int
	TasksPerDay, TaskMaxSteps, VisionPerDay, STTSecondsPerDay, Computers int // Computers: sessions at the same time
}

var controlPlans = map[string]controlPlan{
	"free": {"free", 15, 10, 60, 400, 10, 25, 150, 600, 1},
	"pro":  {"pro", 60, 100, 600, 3000, 200, 40, 3000, 7200, 3},
}

// controlPlanLookup names the plan of an owner. It may call the billing service, so it runs
// without g.mu, once per session or task, and its answer is kept for controlPlanKeep.
var controlPlanLookup = func(r *http.Request, owner string) string { return "free" }

const controlPlanKeep = 10 * time.Minute

type controlPlanEntry struct {
	plan  controlPlan
	until time.Time
}

func controlPlanNamed(name string) controlPlan {
	if p, ok := controlPlans[name]; ok {
		return p
	}
	return controlPlans["free"]
}

// controlPlanFor returns the plan of owner. Call without g.mu.
func (g *Gateway) controlPlanFor(r *http.Request, owner string) controlPlan {
	now := time.Now()
	g.mu.Lock()
	known, ok := g.hub().plans[owner]
	g.mu.Unlock()
	if ok && now.Before(known.until) {
		return known.plan
	}
	p := controlPlanNamed(controlPlanLookup(r, owner))
	g.mu.Lock()
	g.hub().plans[owner] = controlPlanEntry{p, now.Add(controlPlanKeep)}
	g.mu.Unlock()
	return p
}

// controlPlanMinutes is the longest session this server allows under a plan.
func controlPlanMinutes(p controlPlan) int {
	limit := controlMaxMinutes
	if n, e := strconv.Atoi(strings.TrimSpace(os.Getenv(envControlMaxMinutes))); e == nil && n >= 1 && n < limit {
		limit = n
	}
	return min(limit, p.SessionMinutes)
}

// controlUsageFor returns today's counters of owner and changes nothing. A new UTC day starts at
// zero. g.mu held.
func (g *Gateway) controlUsageFor(owner string, now time.Time) controlUsage {
	day := now.UTC().Format("2006-01-02")
	if u := g.state.ControlUsage[owner]; u != nil && u.Day == day {
		return *u
	}
	return controlUsage{Day: day}
}

// controlCount changes today's counters of owner and returns the way back, for a caller whose
// save fails. g.mu held.
func (g *Gateway) controlCount(owner string, now time.Time, change func(u *controlUsage)) (undo func()) {
	old, had := g.state.ControlUsage[owner]
	u := g.controlUsageFor(owner, now)
	change(&u)
	if g.state.ControlUsage == nil {
		g.state.ControlUsage = map[string]*controlUsage{}
	}
	g.state.ControlUsage[owner] = &u
	return func() {
		if had {
			g.state.ControlUsage[owner] = old
		} else {
			delete(g.state.ControlUsage, owner)
		}
	}
}

// controlSecondsToMidnight is the Retry-After of a daily limit.
func controlSecondsToMidnight(now time.Time) int {
	now = now.UTC()
	next := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.UTC)
	return max(1, int(next.Sub(now)/time.Second))
}

type controlRateWindow struct {
	start time.Time
	n     int
}

// controlRate counts one use of key in a window of one minute. It returns 0 when the use is
// allowed and otherwise the seconds until the window ends. g.mu held.
func (g *Gateway) controlRate(key string, limit int, now time.Time) int {
	h := g.hub()
	w := h.rates[key]
	if w == nil || now.Sub(w.start) >= time.Minute {
		w = &controlRateWindow{start: now}
		h.rates[key] = w
	}
	if w.n >= limit {
		return max(1, int((time.Minute-now.Sub(w.start))/time.Second))
	}
	w.n++
	return 0
}

// controlSave writes the state file. A gateway without a path (bare values in tests) keeps
// everything in memory. g.mu held.
func (g *Gateway) controlSave() error {
	h := g.hub()
	h.dirty, h.saved = false, time.Now()
	if g.path == "" {
		return nil
	}
	e := g.save()
	if e != nil {
		h.dirty = true
		log.Printf("state persistence failed: %v", e)
	}
	return e
}

// controlSaveSoon notes changed counters and writes them at most every 30 s: a vision or
// transcription call must not rewrite the whole state file each time. g.mu held.
func (g *Gateway) controlSaveSoon(now time.Time) {
	h := g.hub()
	h.dirty = true
	if now.Sub(h.saved) >= 30*time.Second {
		_ = g.controlSave()
	}
}
