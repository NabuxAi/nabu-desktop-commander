package main

import (
	"errors"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// FROZEN after wave 0: a change here is a contract change that the lead merges alone.
// Job.Operation values of control jobs. The grant-mode names computer_action and mobile_action are never reused.
const opControlSession, opControlStep, opControlTask = "control_session", "control_step", "control_task"

// Public MCP tool names. Listed only when controlEnabled(); computer_task only when nabuGateEnabled().
const toolControlSession, toolComputer, toolComputerTask, toolPhone = "control_session", "computer", "computer_task", "phone"

// control.mode values. Only the local CLI (controlCLI) ever writes the mode.
const controlModeOff, controlModeAsk, controlModeUnattended = "off", "ask", "unattended"

// Environment names read by the gateway.
const (
	envCloudControl      = "NABU_CLOUD_CONTROL"       // "1" enables every control tool and route; default off
	envNabuGateKey       = "NABUGATE_API_KEY"         // >= 16 chars enables vision proxy, computer_task, transcription
	envNabuGateURL       = "NABUGATE_URL"             // default nabuGateDefaultURL; http only for loopback hosts
	envControlMaxMinutes = "NABU_CONTROL_MAX_MINUTES" // 1..60, default 60
	nabuGateDefaultURL   = "https://gate.nabuxai.com"
)

// Agent-facing paths. The gateway registers them with string literals (table R2); the agent calls them.
const (
	pathAgentControlSync  = "/v1/agent/control/sync"   // POST, device auth, tolerant JSON decode
	pathAgentControlFrame = "/v1/agent/control/frame/" // POST + job id
	pathAgentVision       = "/v1/agent/vision/"        // POST + device id + "/v1/chat/completions"
)

// Tunables. Tests shorten the vars; the consts are fixed.
var (
	controlConsentWait     = 60 * time.Second // local prompt timeout
	controlSyncWait        = 25 * time.Second // longest synchronous MCP wait (gateway write timeout is 35 s)
	controlSyncHold        = 20 * time.Second // long-poll hold of the sync route
	controlMirrorTTL       = 40 * time.Second // a session without an agent sync for this long is not live
	controlStepDispatchTTL = 30 * time.Second // a queued control_step older than this is never dispatched
	// The same for control_session and control_task. The consent wait starts after dispatch, so it is not part of this.
	controlSessionDispatchTTL = 2 * time.Minute
	// After controlDenyLimit prompts were declined or timed out within controlDenyWindow, the agent
	// refuses further session requests without a prompt for controlDenyWindow (code limit_reached).
	controlDenyLimit  = 3
	controlDenyWindow = 10 * time.Minute
)

const (
	controlDefaultMinutes, controlMaxMinutes   = 15, 60
	controlStepTimeout                         = 30 // seconds: Job.Timeout of a control_step
	controlEdgeNormal, controlEdgeHigh         = 1280, 1568
	controlBytesNormal, controlBytesHigh       = 400 << 10, 600 << 10
	controlFrameTTL                            = 5 * time.Minute
	controlFrameBudget                         = 32 << 20 // bytes of JPEG the gateway keeps in memory
	controlTaskDefaultSteps                    = 25
	controlTaskMaxSteps, controlTaskMaxSeconds = 40, 600
	visionMaxBody                              = 8 << 20
	sttMaxBytes, sttMaxSeconds                 = 2 << 20, 60
	// argument limits in runes: computer text, phone text, keys, goal, purpose
	controlTextMax, controlPhoneTextMax, controlKeysMax, controlGoalMax, controlPurposeMax = 2000, 512, 64, 1000, 200
)

// Closed vocabularies. A value outside these lists is a contract change.
var (
	controlCapNames      = []string{"screenshot", "mouse", "keyboard", "unicode_text", "ascii_text_only", "touch", "multi_display", "indicator", "hotkey", "task_local", "home", "back", "open_app"}
	controlComputerKinds = []string{"screenshot", "click", "double_click", "right_click", "move", "drag", "scroll", "type", "key", "wait"}
	controlPhoneKinds    = []string{"screenshot", "tap", "swipe", "type", "home", "back", "open_app", "wait"}
	controlErrorCodes    = []string{"not_found", "offline", "unsupported", "control_off", "no_session", "pending_consent", "denied", "consent_timeout", "expired", "stopped", "busy", "invalid_arguments", "stale_frame", "limit_reached", "no_indicator", "adapter_error", "audit_error", "timeout"}
	controlEndReasons    = []string{"stopped_by_owner", "stopped_on_device", "expired", "denied", "consent_timeout", "agent_exit", "device_offline", "control_disabled", "indicator_lost"}
)

func isControlOperation(op string) bool {
	return op == opControlSession || op == opControlStep || op == opControlTask
}

// controlEnabled is the one server-side switch for every control tool and route.
func controlEnabled() bool { return os.Getenv(envCloudControl) == "1" }

// nabuGateEnabled gates the vision proxy, computer_task and the transcription route.
func nabuGateEnabled() bool { return controlEnabled() && len(os.Getenv(envNabuGateKey)) >= 16 }

// Payload placement in the existing Job and Result records:
//
//	Job.Data = base64(JSON request)   Job.Path = JSON ControlJobSummary   Job.Timeout = seconds
//	Result.Stdout = JSON result       Result.Data = base64 JPEG           Result.SHA256 = hex of the raw JPEG
//	Result.ExitCode 0 done, 1 refused, 2 failed                           Result.Error = a controlErrorCodes value
type ControlDisplay struct {
	Index   int     `json:"index"`
	Primary bool    `json:"primary,omitempty"`
	X       int     `json:"x"`
	Y       int     `json:"y"`
	W       int     `json:"w"`
	H       int     `json:"h"` // input units on the virtual desktop
	PxW     int     `json:"px_w"`
	PxH     int     `json:"px_h"`
	Scale   float64 `json:"scale,omitempty"` // capture pixels
}
type ControlSessionRequest struct { // Job.Data of control_session
	SessionID string `json:"session_id"`
	DeviceID  string `json:"device_id"`
	Minutes   int    `json:"minutes"`
	Client    string `json:"client,omitempty"`
	Purpose   string `json:"purpose,omitempty"`
	FirstShot bool   `json:"first_shot,omitempty"`
}
type ControlFrameRef struct { // W x H is the JPEG the caller sees; click coordinates use that space
	Seq     int    `json:"seq"`
	Display int    `json:"display"`
	W       int    `json:"width"`
	H       int    `json:"height"`
	ScreenW int    `json:"screen_width"`
	ScreenH int    `json:"screen_height"`
	MIME    string `json:"mime"`
	Bytes   int    `json:"bytes"`
}
type ControlSessionGrant struct { // Result.Stdout of control_session
	SessionID string           `json:"session_id"`
	Granted   bool             `json:"granted"`
	Reason    string           `json:"reason,omitempty"`
	Mode      string           `json:"mode,omitempty"`
	ExpiresIn int              `json:"expires_in,omitempty"` // seconds
	Displays  []ControlDisplay `json:"displays,omitempty"`
	Caps      []string         `json:"caps,omitempty"`
	Hotkey    string           `json:"stop_hotkey,omitempty"`
	Frame     *ControlFrameRef `json:"frame,omitempty"`
}
type ControlStepRequest struct { // Job.Data of control_step
	SessionID string `json:"session_id"`
	DeviceID  string `json:"device_id"`
	Kind      string `json:"kind"`
	X         *int   `json:"x,omitempty"`
	Y         *int   `json:"y,omitempty"`
	ToX       *int   `json:"to_x,omitempty"`
	ToY       *int   `json:"to_y,omitempty"`
	Direction string `json:"direction,omitempty"`
	Amount    int    `json:"amount,omitempty"`
	Text      string `json:"text,omitempty"`
	Keys      string `json:"keys,omitempty"`
	App       string `json:"app,omitempty"`
	MS        int    `json:"ms,omitempty"`
	Display   *int   `json:"display,omitempty"`
	Detail    string `json:"detail,omitempty"` // "" | "high"
}
type ControlStepResult struct { // Result.Stdout of control_step
	SessionID   string           `json:"session_id"`
	Kind        string           `json:"kind"`
	OK          bool             `json:"ok"`
	Code        string           `json:"code,omitempty"`
	Message     string           `json:"message,omitempty"`
	Frame       *ControlFrameRef `json:"frame,omitempty"`
	SecondsLeft int              `json:"seconds_left"`
	ElapsedMS   int              `json:"elapsed_ms"`
}
type ControlTaskRequest struct { // Job.Data of control_task
	SessionID string `json:"session_id"`
	DeviceID  string `json:"device_id"`
	Goal      string `json:"goal"`
	MaxSteps  int    `json:"max_steps"`
	Display   *int   `json:"display,omitempty"`
	Vision    bool   `json:"vision"` // true: use the gateway vision proxy
}
type ControlTaskProgress struct {
	JobID    string    `json:"job_id"`
	State    string    `json:"state"`
	Step     int       `json:"step"`
	MaxSteps int       `json:"max_steps"` // state: think | act | wait | done
	Action   string    `json:"action,omitempty"`
	Detail   string    `json:"detail,omitempty"`
	Tier     string    `json:"tier,omitempty"`
	FrameSeq int       `json:"frame_seq,omitempty"`
	Updated  time.Time `json:"updated"`
}
type ControlTaskResult struct { // Result.Stdout of control_task
	SessionID string           `json:"session_id"`
	Status    string           `json:"status"` // done | needs_input | failed | stopped | step_limit
	Summary   string           `json:"summary,omitempty"`
	Code      string           `json:"code,omitempty"`
	Steps     int              `json:"steps"`
	Seconds   int              `json:"seconds"`
	Frame     *ControlFrameRef `json:"frame,omitempty"`
}
type ControlLeaseState struct {
	SessionID   string `json:"session_id"`
	Mode        string `json:"mode"`
	SecondsLeft int    `json:"seconds_left"`
	Steps       int    `json:"steps"`
}
type ControlEnded struct {
	SessionID string `json:"session_id"`
	Reason    string `json:"reason"`
	Steps     int    `json:"steps"`
	Seconds   int    `json:"seconds"`
}

// ControlAgentState is the body of the sync route (agent to gateway).
type ControlAgentState struct {
	Version  string               `json:"version"`
	Mode     string               `json:"mode"`
	Caps     []string             `json:"caps,omitempty"`
	Reason   string               `json:"reason,omitempty"`
	Displays []ControlDisplay     `json:"displays,omitempty"`
	Apps     []string             `json:"apps,omitempty"`
	Pending  string               `json:"pending,omitempty"` // session id waiting for local consent
	Lease    *ControlLeaseState   `json:"lease,omitempty"`
	Ended    []ControlEnded       `json:"ended,omitempty"`
	Task     *ControlTaskProgress `json:"task,omitempty"`
}

// ControlSignal is the answer to a sync (gateway to agent). It has no field that can change
// control.mode: the gateway can stop and cancel, never enable.
type ControlSignal struct {
	Enabled    bool     `json:"enabled"`
	Vision     bool     `json:"vision,omitempty"`
	Stop       []string `json:"stop,omitempty"`
	CancelJobs []string `json:"cancel_jobs,omitempty"`
	Ack        []string `json:"ack,omitempty"`
	RetryAfter int      `json:"retry_after,omitempty"`
}

// ControlJobSummary is Job.Path: what history shows. It never holds the typed text.
type ControlJobSummary struct {
	Session  string `json:"session"`
	Kind     string `json:"kind,omitempty"`
	X        *int   `json:"x,omitempty"`
	Y        *int   `json:"y,omitempty"`
	ToX      *int   `json:"to_x,omitempty"`
	ToY      *int   `json:"to_y,omitempty"`
	Keys     string `json:"keys,omitempty"`
	TextLen  int    `json:"text_len,omitempty"`
	Goal     string `json:"goal,omitempty"`
	MaxSteps int    `json:"max_steps,omitempty"`
	Minutes  int    `json:"minutes,omitempty"`
	Client   string `json:"client,omitempty"`
	Display  *int   `json:"display,omitempty"`
}

// ControlSession is the gateway mirror of an agent lease (State.ControlSessions, key = ID).
// The lease itself lives only in agent memory. Status: requested | pending_consent | active | ended.
type ControlSession struct {
	ID        string    `json:"id"`
	DeviceID  string    `json:"device_id"`
	Owner     string    `json:"owner"`
	Client    string    `json:"client,omitempty"`
	Purpose   string    `json:"purpose,omitempty"`
	Status    string    `json:"status"`
	Reason    string    `json:"reason,omitempty"`
	Mode      string    `json:"mode,omitempty"`
	Plan      string    `json:"plan,omitempty"`
	Minutes   int       `json:"minutes"`
	Steps     int       `json:"steps,omitempty"`
	JobID     string    `json:"job_id,omitempty"`
	Requested time.Time `json:"requested"`
	Granted   time.Time `json:"granted,omitempty"`
	Expires   time.Time `json:"expires,omitempty"`
	Synced    time.Time `json:"synced,omitempty"`
	Ended     time.Time `json:"ended,omitempty"`
}

// DeviceControl is what the agent last reported (Device.Control). Only the sync handler writes it.
type DeviceControl struct {
	Mode     string           `json:"mode"`
	Caps     []string         `json:"caps,omitempty"`
	Reason   string           `json:"reason,omitempty"`
	Displays []ControlDisplay `json:"displays,omitempty"`
	Apps     []string         `json:"apps,omitempty"`
	Version  string           `json:"version,omitempty"`
	Synced   time.Time        `json:"synced"`
}

// controlUsage is one owner's usage on one UTC day (State.ControlUsage, key = owner).
type controlUsage struct {
	Day        string `json:"day"`
	Sessions   int    `json:"sessions,omitempty"`
	Seconds    int    `json:"seconds,omitempty"` // Day: 2006-01-02
	Tasks      int    `json:"tasks,omitempty"`
	Vision     int    `json:"vision,omitempty"`
	STTSeconds int    `json:"stt_seconds,omitempty"`
}

// ControlConfig is the "control" object of the agent configuration file (Config.Control). Missing = off.
type ControlTaskConfig struct {
	LocalURL     string `json:"local_url,omitempty"`
	LocalModel   string `json:"local_model,omitempty"`
	LocalDialect string `json:"local_dialect,omitempty"`
	Record       bool   `json:"record,omitempty"`
}
type ControlConfig struct {
	Mode       string             `json:"mode"`
	MaxMinutes int                `json:"max_minutes,omitempty"`
	StopHotkey string             `json:"stop_hotkey,omitempty"`
	EnabledAt  string             `json:"enabled_at,omitempty"`
	Task       *ControlTaskConfig `json:"task,omitempty"`
}

// controlKeysLogged is what a history says about a key press. Text typed one key at a time is text,
// and no text is kept: only shortcuts and keys that write nothing are named.
func controlKeysLogged(keys string) string {
	mods, key, e := normalizeKeys([]string{keys})
	if e != nil || slices.ContainsFunc(mods, func(m string) bool { return m != "shift" }) {
		return keys
	}
	if len(key) == 1 || key == "space" {
		return "(character)"
	}
	return keys
}

// validateControlStep is the one validator of a control step. The gateway runs it before a job
// exists; the agent runs it again before any input, whatever the gateway checked. deviceOS is the
// device OS: "android" and "ios" take controlPhoneKinds, everything else controlComputerKinds.
// It checks shape and limits only. What depends on the device report (the multi_display and
// ascii_text_only caps, the open_app allow-list) or on the last frame (controlPoint) is the caller's.
// Detail is "" or "high" here: the tool handler maps "normal" to "".
func validateControlStep(deviceOS string, q *ControlStepRequest) error {
	if q == nil || q.SessionID == "" || q.DeviceID == "" {
		return errors.New("session_id and device_id are required")
	}
	kinds, textMax := controlComputerKinds, controlTextMax
	if deviceOS == "android" || deviceOS == "ios" {
		kinds, textMax = controlPhoneKinds, controlPhoneTextMax
	}
	if !slices.Contains(kinds, q.Kind) {
		return errors.New("unknown action for this device: " + q.Kind)
	}
	if q.Detail != "" && q.Detail != "high" {
		return errors.New("detail must be empty or high")
	}
	var need, may []string // required and optional fields; every other field must be absent
	lo, hi := 0, 0         // range of ms where the action takes it
	switch q.Kind {
	case "screenshot":
		may = []string{"display"}
	case "click", "double_click", "right_click", "move", "tap":
		need = []string{"x", "y"}
	case "drag":
		need, may, lo, hi = []string{"x", "y", "to_x", "to_y"}, []string{"ms"}, 200, 2000
	case "swipe":
		need, may, lo, hi = []string{"x", "y", "to_x", "to_y"}, []string{"ms"}, 200, 1000
	case "scroll":
		need, may = []string{"x", "y", "direction"}, []string{"amount"}
	case "type":
		need = []string{"text"}
	case "key":
		need = []string{"keys"}
	case "open_app":
		need = []string{"app"}
	case "wait":
		need, lo, hi = []string{"ms"}, 50, 5000
	}
	have := map[string]bool{"x": q.X != nil, "y": q.Y != nil, "to_x": q.ToX != nil, "to_y": q.ToY != nil,
		"direction": q.Direction != "", "amount": q.Amount != 0, "text": q.Text != "", "keys": q.Keys != "",
		"app": q.App != "", "ms": q.MS != 0, "display": q.Display != nil}
	for _, f := range []string{"x", "y", "to_x", "to_y", "direction", "amount", "text", "keys", "app", "ms", "display"} {
		switch {
		case !have[f] && slices.Contains(need, f):
			return errors.New(q.Kind + " needs " + f)
		case have[f] && !slices.Contains(need, f) && !slices.Contains(may, f):
			return errors.New(q.Kind + " does not take " + f)
		}
	}
	for _, p := range []*int{q.X, q.Y, q.ToX, q.ToY} {
		if p != nil && (*p < 0 || *p > 32767) {
			return errors.New("coordinates are pixels of the last screenshot")
		}
	}
	if q.Display != nil && (*q.Display < 0 || *q.Display > 15) {
		return errors.New("display must be 0-15")
	}
	if q.Direction != "" && !slices.Contains([]string{"up", "down", "left", "right"}, q.Direction) {
		return errors.New("direction must be up, down, left or right")
	}
	if q.Amount < 0 || q.Amount > 30 {
		return errors.New("amount must be 1-30")
	}
	if q.MS != 0 && (q.MS < lo || q.MS > hi) {
		return errors.New("ms is out of range for " + q.Kind)
	}
	if !utf8.ValidString(q.Text) || utf8.RuneCountInString(q.Text) > textMax {
		return errors.New("text is not valid UTF-8 or is too long")
	}
	for _, c := range q.Text {
		if c != '\n' && c != '\t' && unicode.IsControl(c) {
			return errors.New("text holds a control character")
		}
	}
	if q.Keys != "" {
		if utf8.RuneCountInString(q.Keys) > controlKeysMax {
			return errors.New("keys is too long")
		}
		if _, _, e := normalizeKeys([]string{q.Keys}); e != nil {
			return errors.New("keys: " + e.Error())
		}
	}
	if utf8.RuneCountInString(q.App) > 128 {
		return errors.New("app is too long")
	}
	return nil
}

// controlCleanText makes caller text safe to show in a prompt, a banner or an audit line: one line,
// no control and no direction-override characters, at most max runes. The gateway applies it to
// the purpose before a job exists; the agent applies it again before it shows or logs anything.
func controlCleanText(s string, max int) string {
	var b strings.Builder
	n := 0
	for _, c := range strings.TrimSpace(s) {
		switch {
		case c == '\n' || c == '\r' || c == '\t':
			c = ' '
		case unicode.IsControl(c) || c == utf8.RuneError || c == 0x061C || c == 0x200E || c == 0x200F ||
			(c >= 0x202A && c <= 0x202E) || (c >= 0x2066 && c <= 0x2069):
			continue
		}
		if n == max {
			break
		}
		b.WriteRune(c)
		n++
	}
	return b.String()
}
