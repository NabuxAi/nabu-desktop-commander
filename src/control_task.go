package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"log"
	"net/http"
	"slices"
	"time"
	"unicode/utf8"
)

// The gateway half of computer_task: a goal goes to the device as one job, progress and pictures
// come back while it runs, and the owner can cancel it without ending the session.

const (
	controlTaskFrameMax  = 300 << 10 // bytes of a progress picture
	controlTaskFrameEdge = 1280
	controlTaskFrameGap  = 1500 * time.Millisecond
)

// controlTaskView is what the gateway knows about a running or just finished task. Memory only.
type controlTaskView struct {
	owner, device string
	p             ControlTaskProgress
	frame         []byte
	frameAt       time.Time
	seq           int // of the newest picture; it only grows
	visionCalls   int
	touched       time.Time
}

// controlTaskViewOf returns the view of a task and creates it on first use. g.mu held.
func (g *Gateway) controlTaskViewOf(j *Job, now time.Time) *controlTaskView {
	h := g.hub()
	v := h.tasks[j.ID]
	if v == nil {
		v = &controlTaskView{owner: j.Owner, device: j.DeviceID}
		h.tasks[j.ID] = v
	}
	v.touched = now
	return v
}

// controlRunningTask is the control_task id names, if this device runs it for its present owner. g.mu held.
func (g *Gateway) controlRunningTask(d *Device, id string) *Job {
	j := g.state.Jobs[id]
	if d == nil || j == nil || j.Operation != opControlTask || j.DeviceID != d.ID || j.Owner != d.Owner || d.Owner == "" || j.Status != "running" {
		return nil
	}
	return j
}

// controlTaskProgress takes the progress part of a sync. g.mu held.
func (g *Gateway) controlTaskProgress(d *Device, p *ControlTaskProgress, now time.Time) {
	j := g.controlRunningTask(d, p.JobID)
	if j == nil {
		return
	}
	n := ControlTaskProgress{JobID: j.ID, State: p.State, Step: max(0, min(p.Step, 1000)), MaxSteps: controlJobSummary(j).MaxSteps,
		Action: controlCleanText(p.Action, 64), Detail: controlCleanText(p.Detail, 200), Tier: controlCleanText(p.Tier, 32), FrameSeq: p.FrameSeq, Updated: now}
	if !slices.Contains([]string{"think", "act", "wait", "done"}, n.State) {
		n.State = "act"
	}
	v := g.controlTaskViewOf(j, now)
	same := v.p.State == n.State && v.p.Step == n.Step && v.p.Action == n.Action && v.p.Detail == n.Detail
	v.p = n
	if !same {
		g.controlChanged()
	}
}

// controlTaskFrame takes one progress picture of a running task.
func (g *Gateway) controlTaskFrame(w http.ResponseWriter, r *http.Request) {
	if controlOff(w) {
		return
	}
	if r.Header.Get("Origin") != "" {
		fail(w, 403, "Unsupported origin")
		return
	}
	now := time.Now()
	g.mu.Lock()
	d := g.authDevice(r)
	j := g.controlRunningTask(d, r.PathValue("job"))
	early := false
	if j != nil {
		v := g.hub().tasks[j.ID]
		early = v != nil && now.Sub(v.frameAt) < controlTaskFrameGap
	}
	g.mu.Unlock()
	switch {
	case d == nil:
		fail(w, 401, "unauthorized")
		return
	case j == nil:
		fail(w, 404, "no such running task")
		return
	case early:
		w.Header().Set("Retry-After", "2")
		fail(w, 429, "too many frames")
		return
	}
	var in struct {
		JPEG string `json:"jpeg_base64"`
		Seq  int    `json:"seq"`
	}
	if e := json.NewDecoder(http.MaxBytesReader(w, r.Body, int64(base64.StdEncoding.EncodedLen(controlTaskFrameMax)+1024))).Decode(&in); e != nil {
		if tooBig := new(http.MaxBytesError); errors.As(e, &tooBig) {
			fail(w, 413, "frame is too large")
			return
		}
		fail(w, 400, "invalid JSON")
		return
	}
	img, e := base64.StdEncoding.DecodeString(in.JPEG)
	if e != nil || len(img) == 0 || len(img) > controlTaskFrameMax {
		fail(w, 400, "invalid frame")
		return
	}
	if cfg, e := jpeg.DecodeConfig(bytes.NewReader(img)); e != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > controlTaskFrameEdge || cfg.Height > controlTaskFrameEdge {
		fail(w, 400, "a frame is a JPEG of at most 1280 pixels")
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if j = g.controlRunningTask(g.authDevice(r), r.PathValue("job")); j == nil {
		fail(w, 404, "no such running task")
		return
	}
	g.controlMakeRoom(len(img), now)
	v := g.controlTaskViewOf(j, now)
	v.frame, v.frameAt, v.seq = img, now, max(v.seq+1, min(in.Seq, 1<<30))
	g.controlChanged()
	w.WriteHeader(204)
}

// controlGoal cleans a goal or says what is wrong with it.
func controlGoal(goal string) (string, *controlGateRefusal) {
	clean := controlCleanText(goal, controlGoalMax+1)
	if n := utf8.RuneCountInString(clean); n < 3 || n > controlGoalMax {
		return "", controlGateRefuse("invalid_arguments", fmt.Sprintf("goal must have 3 to %d characters.", controlGoalMax))
	}
	return clean, nil
}

// controlTaskRefused says why this device can take no task now, or nil. g.mu held.
func (g *Gateway) controlTaskRefused(d *Device, plan controlPlan, now time.Time) *controlGateRefusal {
	if !nabuGateEnabled() && !slices.Contains(d.Control.Caps, "task_local") {
		return controlGateRefuse("unsupported", "Tasks need a vision model, and this server has none.", "Use the tool computer and decide every step yourself.")
	}
	if use := g.controlUsageFor(d.Owner, now); use.Tasks >= plan.TasksPerDay {
		return controlGateRefuse("limit_reached", fmt.Sprintf("The %d tasks of today are used up.", plan.TasksPerDay))
	}
	return g.controlBusy(d, now)
}

// controlQueueTask puts one task into the queue for a session that is live, or that was just asked
// for: the task leaves the queue only when the session is live. The caller ran the sweep and checked
// the device. g.mu held.
func (g *Gateway) controlQueueTask(d *Device, s *ControlSession, plan controlPlan, client, goal string, steps int, now time.Time) (*Job, *controlGateRefusal) {
	if deny := g.controlTaskRefused(d, plan, now); deny != nil {
		return nil, deny
	}
	if steps == 0 {
		steps = controlTaskDefaultSteps
	}
	steps = min(steps, plan.TaskMaxSteps, controlTaskMaxSteps)
	seconds := s.Minutes * 60
	if s.Status == "active" {
		seconds = int(s.Expires.Sub(now) / time.Second)
	}
	j, deny := g.controlNewJob(d, opControlTask, max(1, min(controlTaskMaxSeconds, seconds)), now,
		ControlTaskRequest{SessionID: s.ID, DeviceID: d.ID, Goal: goal, MaxSteps: steps, Vision: nabuGateEnabled()},
		ControlJobSummary{Session: s.ID, Goal: controlCleanText(goal, 200), MaxSteps: steps, Client: client})
	if deny != nil {
		return nil, deny
	}
	undo := g.controlCount(d.Owner, now, func(u *controlUsage) { u.Tasks++ })
	if e := g.persistScopedCommand(j); e != nil { // one unit of the monthly counter
		undo()
		return nil, controlGateRefuse("limit_reached", "The task was not accepted: "+e.Error()+".")
	}
	g.controlChanged()
	log.Printf("control task %s queued for device %s", j.ID, d.ID)
	return j, nil
}

// controlCancelTask ends a task and leaves the session as it is. g.mu held.
func (g *Gateway) controlCancelTask(j *Job, now time.Time) {
	if !controlJobOpen(j) {
		return
	}
	if j.Status == "running" {
		h := g.hub()
		h.cancels[j.DeviceID] = append(h.cancels[j.DeviceID], j.ID)
	}
	j.Status, j.Finished, j.Data = "cancelled", now.UTC(), ""
	g.controlWakePoll()
	_ = g.controlSave()
}

// controlTaskInfo is the state of a task as the workspace and the tool show it. It changes nothing.
// g.mu held.
func (g *Gateway) controlTaskInfo(j *Job, now time.Time) map[string]any {
	sum := controlJobSummary(j)
	out := map[string]any{"task_id": j.ID, "status": "running", "step": 0, "max_steps": sum.MaxSteps, "action": "", "detail": "", "tier": "",
		"frame_seq": 0, "summary": "", "code": "", "seconds": 0}
	v, last := g.hub().tasks[j.ID], g.hub().frames[j.ID]
	if v != nil {
		out["step"], out["action"], out["detail"], out["tier"], out["frame_seq"] = v.p.Step, v.p.Action, v.p.Detail, v.p.Tier, v.seq
	}
	if last != nil { // the picture of the end comes after every progress picture
		out["frame_seq"] = 1
		if v != nil {
			out["frame_seq"] = v.seq + 1
		}
	}
	if !j.Started.IsZero() {
		until := now
		if !j.Finished.IsZero() {
			until = j.Finished
		}
		out["seconds"] = max(0, int(until.Sub(j.Started)/time.Second))
	}
	switch {
	case j.Status == "queued" && now.Sub(j.Created) < controlQueueTTL(j):
		out["status"] = "queued"
	case j.Status == "running" && now.Sub(j.Started) < time.Duration(j.Timeout+60)*time.Second:
	case j.Status == "queued" || j.Status == "running" || j.Status == "expired":
		out["status"], out["code"] = "failed", "timeout"
	case j.Status == "cancelled":
		out["status"], out["code"] = "stopped", "stopped"
		if s := g.state.ControlSessions[sum.Session]; s != nil && s.Status == "ended" && slices.Contains(controlErrorCodes, s.Reason) {
			out["code"] = s.Reason // denied, consent_timeout, expired
		}
	default:
		var done ControlTaskResult
		code := ""
		if j.Result != nil {
			_ = json.Unmarshal([]byte(j.Result.Stdout), &done)
			code = j.Result.Error
		}
		if code == "" {
			code = done.Code
		}
		if code != "" && !slices.Contains(controlErrorCodes, code) {
			code = "adapter_error"
		}
		switch {
		case slices.Contains([]string{"done", "needs_input", "failed", "stopped", "step_limit"}, done.Status):
			out["status"] = done.Status
		case code == "stopped" || code == "expired":
			out["status"] = "stopped"
		default:
			out["status"] = "failed"
		}
		if out["status"] == "done" && j.Status != "completed" {
			out["status"] = "failed"
		}
		out["code"], out["summary"] = code, controlCleanText(done.Summary, 2000)
		if done.Steps > 0 {
			out["step"] = done.Steps
		}
		if done.Seconds > 0 {
			out["seconds"] = done.Seconds
		}
	}
	return out
}

func controlTaskOver(info map[string]any) bool {
	return info["status"] != "queued" && info["status"] != "running"
}

// controlTaskPicture is the newest picture of a task, or nil. g.mu held.
func (g *Gateway) controlTaskPicture(j *Job, now time.Time) []byte {
	if f := g.hub().frames[j.ID]; f != nil && now.Before(f.expires) {
		return f.jpeg
	}
	if v := g.hub().tasks[j.ID]; v != nil && now.Sub(v.frameAt) < controlFrameTTL {
		return v.frame
	}
	return nil
}

var controlTaskNext = map[string]string{
	"queued":      "Call computer_task with action status and this task_id.",
	"running":     "The task goes on. Call computer_task with action status and this task_id, or with action cancel to end it.",
	"done":        "Check the screenshot before you tell the user that it is done.",
	"needs_input": "Read summary, ask the user, then start a new task that contains the answer. Never put a password or code into a goal.",
	"failed":      "Look at the screenshot. Go on with the tool computer, or start a smaller task. If it fails again, tell the user.",
	"stopped":     "Do nothing more on this device and ask the user how to go on.",
	"step_limit":  "The steps were used up. Look at the screenshot and start a new task for the rest, or use the tool computer.",
}

// controlTaskReply is the tool result of a task in whatever state it is. g.mu held.
func (g *Gateway) controlTaskReply(j *Job, now time.Time) map[string]any {
	out := g.controlTaskInfo(j, now)
	delete(out, "frame_seq")
	for _, k := range []string{"action", "detail", "tier", "summary", "code"} {
		if out[k] == "" {
			delete(out, k)
		}
	}
	status, _ := out["status"].(string)
	out["next"] = controlTaskNext[status]
	if s := g.state.ControlSessions[controlJobSummary(j).Session]; s != nil {
		state, reason := g.controlSessionState(s, now)
		out["seconds_left"] = controlSecondsLeft(s, state, now)
		if status == "stopped" && state == "active" { // cancelled, not stopped: the session goes on
			out["next"] = "The task was cancelled. The session is still live."
		} else if status == "stopped" && reason == "expired" {
			out["next"] = controlGateNext["expired"]
		}
	}
	picture := ""
	if img := g.controlTaskPicture(j, now); img != nil {
		picture = base64.StdEncoding.EncodeToString(img)
		if f := g.hub().frames[j.ID]; f != nil {
			out["image"] = controlImageMeta(f)
		} else {
			out["image_note"] = "A picture of the running task. Its pixels are no coordinates for the tool computer."
		}
	}
	return controlResult(out, picture)
}

// controlTaskTool answers the tool computer_task.
func (g *Gateway) controlTaskTool(r *http.Request, owner string, raw json.RawMessage) map[string]any {
	var a struct {
		DeviceID string `json:"device_id"`
		Action   string `json:"action"`
		Goal     string `json:"goal"`
		MaxSteps *int   `json:"max_steps"`
		TaskID   string `json:"task_id"`
		Wait     *int   `json:"wait_seconds"`
	}
	bad := func(message string) map[string]any {
		return controlRefusal("invalid_arguments", message, controlGateNext["invalid_arguments"])
	}
	if pilotDecode(raw, &a) != nil {
		return bad("computer_task takes device_id, action, goal, max_steps, task_id and wait_seconds.")
	}
	wait := controlSyncWait
	if a.Wait != nil {
		if *a.Wait < 0 || *a.Wait > 25 {
			return bad("wait_seconds must be 0 to 25.")
		}
		wait = min(wait, time.Duration(*a.Wait)*time.Second)
	}
	steps := 0
	if a.MaxSteps != nil {
		if steps = *a.MaxSteps; steps < 1 || steps > controlTaskMaxSteps {
			return bad("max_steps must be 1 to 40.")
		}
	}
	id := a.TaskID
	switch a.Action {
	case "start":
		goal, deny := controlGoal(a.Goal)
		if deny == nil {
			plan := g.controlPlanFor(r, owner)
			g.mu.Lock()
			now := time.Now().UTC()
			g.controlSweep(now)
			var d *Device
			var s *ControlSession
			var j *Job
			if d, deny = g.controlDeviceReady(owner, a.DeviceID, toolComputerTask, now); deny == nil {
				if s, deny = g.controlLiveOrRefuse(d, now); deny == nil {
					if j, deny = g.controlQueueTask(d, s, plan, controlClientLabel(r), goal, steps, now); deny == nil {
						id = j.ID
					}
				}
			}
			g.mu.Unlock()
		}
		if deny != nil {
			return controlRefusal(deny.code, deny.message, deny.next)
		}
	case "status", "cancel":
		if id == "" {
			return bad("task_id is required for " + a.Action + ".")
		}
	default:
		return bad("action must be start, status or cancel.")
	}
	mine := func() *Job { // g.mu held
		j := g.state.Jobs[id]
		if j == nil || j.Operation != opControlTask || j.Owner != owner || j.DeviceID != a.DeviceID ||
			g.state.Devices[j.DeviceID] == nil || g.state.Devices[j.DeviceID].Owner != owner {
			return nil
		}
		return j
	}
	g.mu.Lock()
	j := mine()
	if j != nil && a.Action == "cancel" {
		g.controlCancelTask(j, time.Now())
	}
	g.mu.Unlock()
	if j != nil && a.Action != "cancel" {
		g.awaitJob(r.Context(), id, wait)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if j = mine(); j == nil {
		return controlRefusal("not_found", "This device has no task with that id.", "Use the task_id from the answer of start.")
	}
	return g.controlTaskReply(j, time.Now())
}
