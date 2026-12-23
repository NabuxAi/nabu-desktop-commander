package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"slices"
	"time"
)

// The gateway's mirror of control sessions. The lease itself lives only in the memory of the
// device: the gateway can ask for a session, show it, stop it and refuse work without it.

// controlGateRefusal is one refused request, before it becomes a tool result or an HTTP answer.
type controlGateRefusal struct{ code, message, next string }

// controlGateRefuse builds a refusal. Without a next step of its own it takes the one of the code.
func controlGateRefuse(code, message string, next ...string) *controlGateRefusal {
	r := &controlGateRefusal{code, message, controlGateNext[code]}
	if len(next) > 0 {
		r.next = next[0]
	}
	return r
}

// controlGateNext tells an AI what to do after a refusal. A code that needs a person says so.
var controlGateNext = map[string]string{
	"not_found":         "Call device_status and use a device_id from its answer.",
	"offline":           "Tell the user that the device cannot be reached. Ask them to switch it on and open Nabu Commander there, then try again.",
	"unsupported":       "Tell the user. Do not try again before something changed on the device.",
	"control_off":       "Only a person at the device can switch control on, by running: nabu-commander control ask. Ask the user to do it. No tool can do it for them.",
	"no_session":        "Call control_session with action start and tell the user to approve on the device.",
	"pending_consent":   "Tell the user to approve the request on the screen of the device, then call control_session with action status.",
	"denied":            "The person at the device said no. Do not ask again unless the user tells you to.",
	"consent_timeout":   "Nobody answered the request on the device. Ask the user to be at the device before you start again.",
	"expired":           "The time of the session is over. Ask the user whether to go on before you start a new session.",
	"stopped":           "The session was stopped. Do nothing more on this device and ask the user how to go on.",
	"busy":              "Wait for the running action to finish, then try again.",
	"invalid_arguments": "Correct the arguments and call again.",
	"stale_frame":       "The screen changed since your last screenshot. Use the new screenshot, or take one, and read the coordinates from it.",
	"limit_reached":     "Tell the user that a limit is used up. Do not repeat the call.",
	"no_indicator":      "The device cannot show its Stop bar, so it allows no control. Tell the user.",
	"adapter_error":     "The device could not do this. Take a screenshot to see where it stands. If it fails again, tell the user.",
	"audit_error":       "The device could not write its activity log, so it did nothing. Tell the user.",
	"timeout":           "The device did not answer in time. Take a screenshot before you repeat anything: the action may have been done.",
}

// controlDeviceReady returns the device id if owner may control it now. tool is the tool that asks,
// or empty for a session. The answer for an unknown device and for somebody else's is the same.
// g.mu held.
func (g *Gateway) controlDeviceReady(owner, id, tool string, now time.Time) (*Device, *controlGateRefusal) {
	d := g.state.Devices[id]
	if d == nil || owner == "" || d.Owner != owner {
		return nil, controlGateRefuse("not_found", "This account has no device with that id.")
	}
	name := controlCleanText(d.Name, 60)
	if !cloudOnline(d) {
		return nil, controlGateRefuse("offline", name+" is offline.")
	}
	phone := d.OS == "android" || d.OS == "ios"
	switch {
	case phone && (tool == toolComputer || tool == toolComputerTask):
		return nil, controlGateRefuse("unsupported", name+" is a phone or tablet.", "Use the tool phone for this device.")
	case !phone && tool == toolPhone:
		return nil, controlGateRefuse("unsupported", name+" is a computer.", "Use the tool computer for this device.")
	case d.Control == nil:
		return nil, controlGateRefuse("unsupported", name+" has not reported that it can hold control sessions.",
			"Ask the user to update Nabu Commander on that device and to restart it. If it is a phone, control is not available there yet.")
	case now.Sub(d.Control.Synced) >= controlMirrorTTL:
		return nil, controlGateRefuse("offline", name+" has not reported its control state for a while.", "Try again in half a minute. If it stays like this, ask the user to restart Nabu Commander on the device.")
	}
	why := ""
	if d.Control.Reason != "" {
		why = " The device says: " + d.Control.Reason
	}
	if !controlModeOn(d) {
		return nil, controlGateRefuse("control_off", "Control is switched off on "+name+"."+why)
	}
	can := func(caps ...string) bool {
		return slices.ContainsFunc(caps, func(c string) bool { return slices.Contains(d.Control.Caps, c) })
	}
	if !can("screenshot") || (phone && !can("touch")) || (!phone && !can("mouse", "keyboard")) {
		return nil, controlGateRefuse("unsupported", name+" cannot be controlled as it is now."+why)
	}
	return d, nil
}

// controlSessionState is the state of a mirrored session at now. It changes nothing, so a GET route
// may use it; controlSweep makes the same judgement permanent. g.mu held.
func (g *Gateway) controlSessionState(s *ControlSession, now time.Time) (status, reason string) {
	if s.Status == "ended" {
		return "ended", s.Reason
	}
	if d := g.state.Devices[s.DeviceID]; d == nil || d.Owner != s.Owner {
		return "ended", "device_offline"
	}
	if s.Status == "active" {
		switch {
		case !now.Before(s.Expires):
			return "ended", "expired"
		case now.Sub(s.Synced) >= 3*controlMirrorTTL:
			return "ended", "device_offline"
		}
		return "active", ""
	}
	j := g.state.Jobs[s.JobID]
	switch {
	case j == nil || j.Status == "cancelled":
		return "ended", "stopped_by_owner"
	case j.Status == "queued" && now.Sub(j.Created) < controlQueueTTL(j):
		return s.Status, ""
	case j.Status == "running" && now.Sub(j.Started) < time.Duration(j.Timeout+60)*time.Second:
		return s.Status, ""
	}
	return "ended", "device_offline" // never picked up, or picked up and never answered
}

// controlOpenSession is the session of a device that has not ended yet, or nil. g.mu held.
func (g *Gateway) controlOpenSession(d *Device, now time.Time) *ControlSession {
	for _, s := range g.state.ControlSessions {
		if s.DeviceID == d.ID && s.Owner == d.Owner {
			if status, _ := g.controlSessionState(s, now); status != "ended" {
				return s
			}
		}
	}
	return nil
}

// controlLastSession is the newest session of a device and owner, ended or not. g.mu held.
func (g *Gateway) controlLastSession(d *Device) (last *ControlSession) {
	for _, s := range g.state.ControlSessions {
		if s.DeviceID == d.ID && s.Owner == d.Owner && (last == nil || s.Requested.After(last.Requested)) {
			last = s
		}
	}
	return last
}

// controlLiveOrRefuse returns the live session of a ready device or says why there is none. g.mu held.
func (g *Gateway) controlLiveOrRefuse(d *Device, now time.Time) (*ControlSession, *controlGateRefusal) {
	if s := g.liveControlSession(d, now); s != nil {
		return s, nil
	}
	name := controlCleanText(d.Name, 60)
	none := controlGateRefuse("no_session", "There is no control session on "+name+".")
	last := g.controlLastSession(d)
	if last == nil {
		return nil, none
	}
	status, reason := g.controlSessionState(last, now)
	switch status {
	case "requested", "pending_consent":
		return nil, controlGateRefuse("pending_consent", "The request for "+name+" waits for a person at the device.")
	case "active":
		return nil, controlGateRefuse("offline", name+" has not confirmed the session for a while.", "Try again in half a minute.")
	}
	if ended := last.Ended; !ended.IsZero() && now.Sub(ended) > 15*time.Minute {
		return nil, none
	}
	switch reason {
	case "expired":
		return nil, controlGateRefuse("expired", "The control session on "+name+" is over: its time ran out.")
	case "stopped_on_device", "stopped_by_owner":
		return nil, controlGateRefuse("no_session", "The control session on "+name+" was stopped by a person.",
			"Do not start a new session on your own. Ask the user how to go on.")
	case "denied", "consent_timeout":
		return nil, controlGateRefuse("no_session", "The last request for "+name+" was not approved.", controlGateNext[reason])
	}
	return nil, none
}

// controlStart asks the device for a session. A device that already has one, in any state but
// ended, keeps it: the second start returns it and queues nothing. Call without g.mu.
func (g *Gateway) controlStart(r *http.Request, owner, device string, minutes int, purpose string) (id string, deny *controlGateRefusal) {
	plan, client := g.controlPlanFor(r, owner), controlClientLabel(r)
	now := time.Now().UTC()
	g.mu.Lock()
	defer g.mu.Unlock()
	g.controlSweep(now)
	d, deny := g.controlDeviceReady(owner, device, "", now)
	if deny != nil {
		return "", deny
	}
	if s := g.controlOpenSession(d, now); s != nil {
		return s.ID, nil
	}
	use := g.controlUsageFor(owner, now)
	open, reserved := 0, 0
	for _, s := range g.state.ControlSessions {
		if s.Owner == owner {
			if status, _ := g.controlSessionState(s, now); status != "ended" {
				open++
				reserved += s.Minutes
			}
		}
	}
	left := plan.MinutesPerDay - (use.Seconds+59)/60 - reserved
	switch {
	case open >= plan.Computers:
		return "", controlGateRefuse("limit_reached", fmt.Sprintf("The plan allows %d control session(s) at the same time.", plan.Computers), "Stop the session on the other device first, with control_session stop.")
	case use.Sessions >= plan.SessionsPerDay:
		return "", controlGateRefuse("limit_reached", fmt.Sprintf("The %d control sessions of today are used up.", plan.SessionsPerDay))
	case left < 1:
		return "", controlGateRefuse("limit_reached", fmt.Sprintf("The %d control minutes of today are used up.", plan.MinutesPerDay))
	}
	if minutes == 0 {
		minutes = controlDefaultMinutes
	}
	s := &ControlSession{ID: token()[:24], DeviceID: d.ID, Owner: owner, Client: client, Purpose: controlCleanText(purpose, controlPurposeMax),
		Status: "requested", Plan: plan.Name, Minutes: max(1, min(minutes, controlPlanMinutes(plan), left)), Requested: now}
	j, deny := g.controlNewJob(d, opControlSession, controlSessionJob, now,
		ControlSessionRequest{SessionID: s.ID, DeviceID: d.ID, Minutes: s.Minutes, Client: s.Client, Purpose: s.Purpose, FirstShot: true},
		ControlJobSummary{Session: s.ID, Minutes: s.Minutes, Client: s.Client})
	if deny != nil {
		return "", deny
	}
	s.JobID = j.ID
	if g.state.ControlSessions == nil {
		g.state.ControlSessions = map[string]*ControlSession{}
	}
	g.state.ControlSessions[s.ID] = s
	undo := g.controlCount(owner, now, func(u *controlUsage) { u.Sessions++ })
	if e := g.persistScopedCommand(j); e != nil { // one unit of the monthly counter
		undo()
		delete(g.state.ControlSessions, s.ID)
		return "", controlGateRefuse("limit_reached", "The request was not accepted: "+e.Error()+".")
	}
	g.controlChanged()
	log.Printf("control session %s requested for device %s", s.ID, d.ID)
	return s.ID, nil
}

// controlNewJob builds a control job that is not in the state yet. g.mu held.
func (g *Gateway) controlNewJob(d *Device, op string, timeout int, now time.Time, request any, summary ControlJobSummary) (*Job, *controlGateRefusal) {
	if !g.makeJobRoom(d.Owner, now) {
		return nil, controlGateRefuse("limit_reached", "The request history of this server is full.")
	}
	data, e := json.Marshal(request)
	if e != nil {
		return nil, controlGateRefuse("invalid_arguments", "The request cannot be encoded.")
	}
	path, _ := json.Marshal(summary)
	return &Job{ID: token()[:24], DeviceID: d.ID, Owner: d.Owner, CloudSubject: d.Owner, Operation: op, Path: string(path),
		Data: base64.StdEncoding.EncodeToString(data), Timeout: timeout, Status: "queued", Created: now}, nil
}

// controlApplyGrant moves the mirror after the device answered a session request. g.mu held.
func (g *Gateway) controlApplyGrant(j *Job, now time.Time) {
	s := g.state.ControlSessions[controlJobSummary(j).Session]
	if s == nil || s.Status == "ended" || j.Result == nil {
		return // a lease for an ended session gets its Stop with the next sync
	}
	grant := controlGrantOf(j)
	if j.Result.ExitCode != 0 || j.Result.Error != "" || !grant.Granted {
		reason := "agent_exit"
		switch j.Result.Error {
		case "denied", "consent_timeout", "expired":
			reason = j.Result.Error
		case "stopped":
			reason = "stopped_on_device"
		case "control_off":
			reason = "control_disabled"
		case "no_indicator":
			reason = "indicator_lost"
		}
		g.endControlSession(s, reason)
		return
	}
	seconds := s.Minutes * 60
	if grant.ExpiresIn > 0 {
		seconds = min(seconds, grant.ExpiresIn)
	}
	expires := now.Add(time.Duration(seconds) * time.Second)
	if s.Status != "active" {
		s.Status, s.Granted, s.Expires = "active", now, expires
	} else if expires.Before(s.Expires) {
		s.Expires = expires
	}
	if grant.Mode == controlModeAsk || grant.Mode == controlModeUnattended {
		s.Mode = grant.Mode
	}
	s.Synced = now
	_ = g.controlSave()
}

// controlGrantOf reads what the device answered to a session request.
func controlGrantOf(j *Job) (grant ControlSessionGrant) {
	if j != nil && j.Result != nil {
		_ = json.Unmarshal([]byte(j.Result.Stdout), &grant)
	}
	return grant
}

// endControlSession ends the mirror: new work is refused from this moment, open jobs of the
// session are cancelled and lose their payload, pictures are dropped, whoever waits is woken. The
// device hears of it through its next or held sync, because it still reports the lease. g.mu held.
func (g *Gateway) endControlSession(s *ControlSession, reason string) {
	if s == nil || s.Status == "ended" {
		return
	}
	now := time.Now().UTC()
	if !slices.Contains(controlEndReasons, reason) {
		reason = "agent_exit"
	}
	if s.Status == "active" {
		until := now
		if s.Expires.Before(until) {
			until = s.Expires
		}
		if reason == "device_offline" && s.Synced.Before(until) {
			until = s.Synced
		}
		if used := int(until.Sub(s.Granted) / time.Second); used > 0 {
			g.controlCount(s.Owner, now, func(u *controlUsage) { u.Seconds += used })
		}
	}
	s.Status, s.Reason, s.Ended = "ended", reason, now
	h := g.hub()
	for _, j := range g.state.Jobs {
		if isControlOperation(j.Operation) && j.DeviceID == s.DeviceID && controlJobOpen(j) && controlJobSummary(j).Session == s.ID {
			j.Status, j.Finished, j.Data = "cancelled", now, ""
		}
	}
	for id, f := range h.frames { // one session per device: these are pictures of this session or of older ones
		if f.device == s.DeviceID {
			delete(h.frames, id)
		}
	}
	for id, v := range h.tasks {
		if v.device == s.DeviceID {
			delete(h.tasks, id)
		}
	}
	g.controlChanged()
	_ = g.controlSave()
	log.Printf("control session %s on device %s ended: %s", s.ID, s.DeviceID, reason)
}

// How long the answer about a session waits for the rest of what the device has to say.
const controlGrantRest = 5 * time.Second

// controlAwaitSession waits until the session is active or ended. The sync of the device can say
// "active" before its answer to the request is here, and only that answer holds the first picture
// and the stop key, so it gets a moment too. Call without g.mu.
func (g *Gateway) controlAwaitSession(ctx context.Context, id string, d time.Duration) {
	status := ""
	g.controlWait(ctx, d, func() bool {
		s := g.state.ControlSessions[id]
		if s == nil {
			return true
		}
		status, _ = g.controlSessionState(s, time.Now())
		return status == "active" || status == "ended"
	})
	if status == "active" {
		g.controlWait(ctx, min(d, controlGrantRest), func() bool {
			s := g.state.ControlSessions[id]
			return s == nil || s.Status == "ended" || !controlJobOpen(g.state.Jobs[s.JobID])
		})
	}
}

func controlSecondsLeft(s *ControlSession, status string, now time.Time) int {
	if s == nil || status != "active" {
		return 0
	}
	return max(0, int(s.Expires.Sub(now)/time.Second))
}

// controlSessionReply is the answer of the tool control_session about one session. asked is true
// when the caller wanted a new session: a refused request is an error then. g.mu held.
func (g *Gateway) controlSessionReply(s *ControlSession, asked bool, now time.Time) map[string]any {
	status, reason := g.controlSessionState(s, now)
	d, j := g.state.Devices[s.DeviceID], g.state.Jobs[s.JobID]
	grant := controlGrantOf(j)
	out := map[string]any{"session_id": s.ID, "device_id": s.DeviceID, "status": status, "seconds_left": controlSecondsLeft(s, status, now)}
	if status == "requested" { // the device has not picked the request up or not said so yet
		out["status"] = "pending_consent"
	}
	if s.Mode != "" {
		out["mode"] = s.Mode
	}
	if text := controlCleanText(grant.Reason, 300); text != "" && !grant.Granted {
		out["message"] = text
	}
	picture := ""
	switch out["status"] {
	case "active":
		phone := d != nil && (d.OS == "android" || d.OS == "ios")
		tool := toolComputer
		if phone {
			tool = toolPhone
		}
		out["next"] = "Call " + tool + " with action screenshot, then work in small steps and look at every new screenshot. Call control_session with action stop when you are finished."
		if grant.Hotkey != "" {
			out["stop_hotkey"] = controlCleanText(grant.Hotkey, 40)
		}
		if d != nil && d.Control != nil {
			out["displays"], out["capabilities"] = controlDisplayList(d.Control.Displays), d.Control.Caps
		}
		if len(grant.Displays) > 0 {
			out["displays"] = controlDisplayList(grant.Displays[:min(len(grant.Displays), 16)])
		}
		if f := g.hub().frames[s.JobID]; f != nil && s.Steps == 0 {
			out["image"], picture = controlImageMeta(f), base64.StdEncoding.EncodeToString(f.jpeg)
		}
	case "pending_consent":
		out["next"] = controlGateNext["pending_consent"] + " Without an answer the request closes after about a minute."
	case "ended":
		out["reason"] = reason
		code := reason
		if j != nil && j.Result != nil && j.Result.Error != "" {
			code = j.Result.Error
		}
		switch code {
		case "stopped_on_device", "stopped_by_owner", "stopped":
			code = "stopped"
		case "device_offline", "agent_exit":
			code = "offline"
		case "control_disabled":
			code = "control_off"
		case "indicator_lost":
			code = "no_indicator"
		}
		out["next"] = controlGateNext[code]
		if asked {
			out["error"] = code
		}
	}
	res := controlResult(out, picture)
	res["isError"] = asked && status == "ended"
	return res
}

func controlDisplayList(list []ControlDisplay) []map[string]any {
	out := []map[string]any{}
	for _, d := range list {
		w, h := d.PxW, d.PxH
		if w == 0 || h == 0 {
			w, h = d.W, d.H
		}
		out = append(out, map[string]any{"index": d.Index, "width": w, "height": h, "primary": d.Primary})
	}
	return out
}

// controlSessionTool answers the tool control_session.
func (g *Gateway) controlSessionTool(r *http.Request, owner string, raw json.RawMessage) map[string]any {
	var a struct {
		Action   string `json:"action"`
		DeviceID string `json:"device_id"`
		Minutes  *int   `json:"minutes"`
		Purpose  string `json:"purpose"`
	}
	if e := pilotDecode(raw, &a); e != nil {
		return controlRefusal("invalid_arguments", "control_session takes action, device_id, minutes and purpose.", controlGateNext["invalid_arguments"])
	}
	if a.DeviceID == "" {
		return controlRefusal("invalid_arguments", "device_id is required.", "Call device_status to see the devices.")
	}
	minutes := 0
	if a.Minutes != nil {
		if minutes = *a.Minutes; minutes < 1 || minutes > controlMaxMinutes {
			return controlRefusal("invalid_arguments", "minutes must be 1 to 60.", controlGateNext["invalid_arguments"])
		}
	}
	if a.Action == "start" {
		id, deny := g.controlStart(r, owner, a.DeviceID, minutes, a.Purpose)
		if deny != nil {
			return controlRefusal(deny.code, deny.message, deny.next)
		}
		g.controlAwaitSession(r.Context(), id, controlSyncWait)
		g.mu.Lock()
		defer g.mu.Unlock()
		if s := g.state.ControlSessions[id]; s != nil {
			return g.controlSessionReply(s, true, time.Now())
		}
		return controlRefusal("no_session", "The session is gone.", controlGateNext["no_session"])
	}
	if a.Action != "status" && a.Action != "stop" {
		return controlRefusal("invalid_arguments", "action must be start, status or stop.", controlGateNext["invalid_arguments"])
	}
	g.mu.Lock()
	d := g.state.Devices[a.DeviceID]
	if d == nil || d.Owner != owner {
		g.mu.Unlock()
		return controlRefusal("not_found", "This account has no device with that id.", controlGateNext["not_found"])
	}
	s := g.controlOpenSession(d, time.Now())
	if s == nil {
		s = g.controlLastSession(d)
	} else if a.Action == "stop" {
		g.endControlSession(s, "stopped_by_owner")
	}
	if s == nil {
		g.mu.Unlock()
		return controlResult(map[string]any{"device_id": a.DeviceID, "status": "none", "seconds_left": 0, "next": controlGateNext["no_session"]}, "")
	}
	id := s.ID
	g.mu.Unlock()
	if a.Action == "status" {
		g.controlAwaitSession(r.Context(), id, min(controlSyncHold, controlSyncWait))
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if s = g.state.ControlSessions[id]; s == nil {
		return controlResult(map[string]any{"device_id": a.DeviceID, "status": "none", "seconds_left": 0, "next": controlGateNext["no_session"]}, "")
	}
	res := g.controlSessionReply(s, false, time.Now())
	if a.Action == "stop" {
		res = controlResult(map[string]any{"session_id": s.ID, "device_id": s.DeviceID, "status": "ended", "reason": s.Reason, "seconds_left": 0,
			"next": "The session is over. Tell the user what was done."}, "")
	}
	return res
}
