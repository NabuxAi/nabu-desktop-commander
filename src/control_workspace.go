package main

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"time"
)

// The control routes of the signed-in owner (table R2). The owner is workspaceSubject(r) and nothing
// else; what belongs to somebody else is 404. No GET route changes the state.

// controlFail is the error body of the workspace control routes.
func controlFail(w http.ResponseWriter, status int, code, message string) {
	write(w, status, map[string]string{"error": message, "code": code})
}

// controlFailRefusal turns a refusal into an HTTP answer.
func controlFailRefusal(w http.ResponseWriter, deny *controlGateRefusal) {
	status := 409
	switch deny.code {
	case "not_found":
		status = 404
	case "invalid_arguments":
		status = 400
	case "limit_reached":
		status = 429
	}
	controlFail(w, status, deny.code, deny.message)
}

// controlBody reads a small strict JSON body or answers 400 in the error form of these routes.
func controlBody(w http.ResponseWriter, r *http.Request, v any) bool {
	raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if e != nil || pilotDecode(raw, v) != nil {
		controlFail(w, 400, "invalid_arguments", "invalid JSON")
		return false
	}
	return true
}

// controlWaitParam reads ?wait=0..20. A long wait has to end before the write limit of the server.
func controlWaitParam(r *http.Request) time.Duration {
	n, _ := strconv.Atoi(r.URL.Query().Get("wait"))
	return min(time.Duration(max(0, min(n, 20)))*time.Second, controlSyncHold)
}

// controlSessionView is the session object of table R2. g.mu held.
func (g *Gateway) controlSessionView(s *ControlSession, now time.Time) map[string]any {
	status, reason := g.controlSessionState(s, now)
	when := func(t time.Time) any {
		if t.IsZero() {
			return nil
		}
		return t
	}
	return map[string]any{"id": s.ID, "device_id": s.DeviceID, "status": status, "reason": reason, "mode": s.Mode, "seconds_left": controlSecondsLeft(s, status, now),
		"steps": s.Steps, "client": s.Client, "requested": when(s.Requested), "granted": when(s.Granted), "ended": when(s.Ended)}
}

func (g *Gateway) workspaceControl(w http.ResponseWriter, r *http.Request) {
	owner := workspaceSubject(r)
	plan := g.controlPlanFor(r, owner)
	now := time.Now()
	g.mu.Lock()
	defer g.mu.Unlock()
	devices := []map[string]any{}
	for _, d := range g.state.Devices {
		if d.Owner != owner {
			continue
		}
		x := map[string]any{"id": d.ID, "name": d.Name, "os": d.OS, "online": cloudOnline(d), "mode": controlModeOff, "caps": []string{}, "reason": "",
			"displays": []map[string]any{}, "session": nil}
		if c := d.Control; c != nil {
			x["mode"], x["reason"], x["displays"] = c.Mode, c.Reason, controlDisplayList(c.Displays)
			if len(c.Caps) > 0 {
				x["caps"] = c.Caps
			}
		} else {
			x["reason"] = "This device has not reported that it can hold control sessions."
		}
		if s := g.controlOpenSession(d, now); s != nil {
			x["session"] = g.controlSessionView(s, now)
		}
		devices = append(devices, x)
	}
	slices.SortFunc(devices, func(a, b map[string]any) int {
		x, y := fmt.Sprint(a["name"], a["id"]), fmt.Sprint(b["name"], b["id"])
		if x < y {
			return -1
		}
		return 1
	})
	use := g.controlUsageFor(owner, now)
	write(w, 200, map[string]any{"enabled": true, "vision": nabuGateEnabled(), "stt": nabuGateEnabled(), "max_minutes": controlPlanMinutes(plan), "plan": plan.Name,
		"usage": map[string]any{"day": use.Day, "sessions": use.Sessions, "seconds": use.Seconds, "tasks": use.Tasks, "vision": use.Vision, "stt_seconds": use.STTSeconds}, "devices": devices})
}

func (g *Gateway) workspaceControlSessions(w http.ResponseWriter, r *http.Request) {
	owner := workspaceSubject(r)
	g.mu.Lock()
	defer g.mu.Unlock()
	list := []*ControlSession{}
	for _, s := range g.state.ControlSessions {
		if s.Owner == owner {
			list = append(list, s)
		}
	}
	slices.SortFunc(list, func(a, b *ControlSession) int { return b.Requested.Compare(a.Requested) })
	out, now := []map[string]any{}, time.Now()
	for _, s := range list[:min(len(list), 50)] {
		out = append(out, g.controlSessionView(s, now))
	}
	write(w, 200, map[string]any{"sessions": out})
}

// controlOwnedSession is the session of the path, if the signed-in owner has it. g.mu held.
func (g *Gateway) controlOwnedSession(r *http.Request) *ControlSession {
	s := g.state.ControlSessions[r.PathValue("id")]
	if owner := workspaceSubject(r); s == nil || owner == "" || s.Owner != owner {
		return nil
	}
	return s
}

// controlSessionAnswer writes the session id or 404. Call without g.mu.
func (g *Gateway) controlSessionAnswer(w http.ResponseWriter, status int, id string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	s := g.state.ControlSessions[id]
	if s == nil {
		controlFail(w, 404, "not_found", "not found")
		return
	}
	write(w, status, g.controlSessionView(s, time.Now()))
}

func (g *Gateway) workspaceControlStart(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DeviceID string `json:"device_id"`
		Minutes  int    `json:"minutes"`
		Purpose  string `json:"purpose"`
	}
	if !controlBody(w, r, &in) {
		return
	}
	if in.Minutes < 0 || in.Minutes > controlMaxMinutes {
		controlFail(w, 400, "invalid_arguments", "minutes must be 1 to 60")
		return
	}
	id, deny := g.controlStart(r, workspaceSubject(r), in.DeviceID, in.Minutes, in.Purpose)
	if deny != nil {
		controlFailRefusal(w, deny)
		return
	}
	// Until the question is on the screen, not until it is answered: the page shows that somebody has
	// to go to the computer, and waits for the answer with its next request.
	g.controlWait(r.Context(), min(10*time.Second, controlSyncWait), func() bool {
		s := g.state.ControlSessions[id]
		if s == nil {
			return true
		}
		status, _ := g.controlSessionState(s, time.Now())
		return status != "requested"
	})
	g.controlSessionAnswer(w, 201, id)
}

func (g *Gateway) workspaceControlSession(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	s := g.controlOwnedSession(r)
	if s == nil {
		g.mu.Unlock()
		controlFail(w, 404, "not_found", "not found")
		return
	}
	id := s.ID
	before, _ := g.controlSessionState(s, time.Now())
	g.mu.Unlock()
	if wait := controlWaitParam(r); wait > 0 && before != "ended" {
		g.controlWait(r.Context(), wait, func() bool {
			s := g.state.ControlSessions[id]
			if s == nil {
				return true
			}
			status, _ := g.controlSessionState(s, time.Now())
			return status != before
		})
	}
	g.controlSessionAnswer(w, 200, id)
}

func (g *Gateway) workspaceControlStop(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	s := g.controlOwnedSession(r)
	if s == nil {
		g.mu.Unlock()
		controlFail(w, 404, "not_found", "not found")
		return
	}
	id := s.ID
	if status, reason := g.controlSessionState(s, time.Now()); status == "ended" {
		g.endControlSession(s, reason)
	} else {
		g.endControlSession(s, "stopped_by_owner")
	}
	g.mu.Unlock()
	g.controlSessionAnswer(w, 200, id)
}

func (g *Gateway) workspaceControlTask(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DeviceID string `json:"device_id"`
		Goal     string `json:"goal"`
		MaxSteps int    `json:"max_steps"`
		Start    bool   `json:"start_session"`
		Minutes  int    `json:"minutes"`
	}
	if !controlBody(w, r, &in) {
		return
	}
	if in.MaxSteps < 0 || in.MaxSteps > controlTaskMaxSteps || in.Minutes < 0 || in.Minutes > controlMaxMinutes {
		controlFail(w, 400, "invalid_arguments", "max_steps must be 1 to 40 and minutes 1 to 60")
		return
	}
	goal, deny := controlGoal(in.Goal)
	if deny != nil {
		controlFailRefusal(w, deny)
		return
	}
	owner := workspaceSubject(r)
	plan := g.controlPlanFor(r, owner)
	now := time.Now().UTC()
	// A task that cannot be queued must not leave a prompt for a session on the screen of the device,
	// so everything about the task is checked before the session is asked for.
	g.mu.Lock()
	g.controlSweep(now)
	d, deny := g.controlDeviceReady(owner, in.DeviceID, toolComputerTask, now)
	var s *ControlSession
	if deny == nil {
		if s, deny = g.controlLiveOrRefuse(d, now); deny != nil && in.Start && (deny.code == "no_session" || deny.code == "expired" || deny.code == "pending_consent") {
			deny = g.controlTaskRefused(d, plan, now)
			s = g.controlOpenSession(d, now)
		}
	}
	g.mu.Unlock()
	asked := false
	id := ""
	if deny == nil && s == nil {
		asked = true
		id, deny = g.controlStart(r, owner, in.DeviceID, in.Minutes, goal)
	} else if s != nil {
		id = s.ID
	}
	if deny != nil {
		controlFailRefusal(w, deny)
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	s, d = g.state.ControlSessions[id], g.state.Devices[in.DeviceID]
	if s == nil || d == nil || s.Status == "ended" || g.controlOwnSession(d, id) == nil || d.Control == nil {
		controlFail(w, 409, "no_session", "the session ended before the task was queued")
		return
	}
	j, deny := g.controlQueueTask(d, s, plan, controlClientLabel(r), goal, in.MaxSteps, now)
	if deny != nil {
		if asked {
			g.endControlSession(s, "stopped_by_owner")
		}
		controlFailRefusal(w, deny)
		return
	}
	write(w, 201, map[string]any{"task_id": j.ID, "session_id": s.ID, "status": "queued"})
}

// controlOwnedTask is the task of the path, if the signed-in owner has it. g.mu held.
func (g *Gateway) controlOwnedTask(r *http.Request) *Job {
	j := g.state.Jobs[r.PathValue("id")]
	if workspaceSubject(r) == "" || !g.jobVisible(r, j) || j.Operation != opControlTask {
		return nil
	}
	return j
}

func (g *Gateway) workspaceControlTaskStatus(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	j := g.controlOwnedTask(r)
	if j == nil {
		g.mu.Unlock()
		controlFail(w, 404, "not_found", "not found")
		return
	}
	before := g.controlTaskInfo(j, time.Now())
	g.mu.Unlock()
	after, e := strconv.Atoi(r.URL.Query().Get("after"))
	if e != nil {
		after, _ = before["frame_seq"].(int)
	}
	if wait := controlWaitParam(r); wait > 0 && !controlTaskOver(before) {
		g.controlWait(r.Context(), wait, func() bool {
			j := g.controlOwnedTask(r)
			if j == nil {
				return true
			}
			now := g.controlTaskInfo(j, time.Now())
			seq, _ := now["frame_seq"].(int)
			return seq > after || now["status"] != before["status"] || now["step"] != before["step"] || now["action"] != before["action"] || now["detail"] != before["detail"]
		})
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if j = g.controlOwnedTask(r); j == nil {
		controlFail(w, 404, "not_found", "not found")
		return
	}
	write(w, 200, g.controlTaskInfo(j, time.Now()))
}

func (g *Gateway) workspaceControlTaskFrame(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	j := g.controlOwnedTask(r)
	var img []byte
	if j != nil {
		img = g.controlTaskPicture(j, time.Now())
	}
	g.mu.Unlock()
	if j == nil {
		controlFail(w, 404, "not_found", "not found")
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	if len(img) == 0 {
		w.WriteHeader(204)
		return
	}
	h.Set("Content-Type", "image/jpeg")
	_, _ = w.Write(img)
}

func (g *Gateway) workspaceControlTaskCancel(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	j := g.controlOwnedTask(r)
	if j == nil {
		controlFail(w, 404, "not_found", "not found")
		return
	}
	g.controlCancelTask(j, time.Now())
	write(w, 200, g.controlTaskInfo(j, time.Now()))
}
