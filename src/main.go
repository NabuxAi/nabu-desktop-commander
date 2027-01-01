package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

var version = "0.6.0"
const maxOutput = 128 * 1024
const maxBody = 2 * 1024 * 1024

// Version metadata never grants an action. A header preserves compatibility
// with older gateways that strictly decode the heartbeat body.
var agentVersionPattern = regexp.MustCompile(`^v?[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}(-[A-Za-z0-9.-]{1,32})?$`)

type Device struct {
	studioSession string
	AgentVersion string `json:"agent_version,omitempty"`
	SSHProfile string `json:"ssh_profile,omitempty"`
	SSHSession string `json:"ssh_session,omitempty"`
	CloudAdvancedOptIns []CloudAdvancedCapability `json:"cloud_advanced_opt_ins,omitempty"`
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	TokenHash      string     `json:"token_hash,omitempty"`
	Host           string     `json:"host,omitempty"`
	OS             string     `json:"os,omitempty"`
	Arch           string     `json:"arch,omitempty"`
	LastSeen       time.Time  `json:"last_seen,omitempty"`
	ExecEnabled    bool       `json:"exec_enabled"`
	FileEnabled    bool       `json:"file_enabled"`
	DesktopActions []string   `json:"desktop_actions,omitempty"`
	DesktopApps    []string   `json:"desktop_apps,omitempty"`
	Owner          string     `json:"owner,omitempty"`
	PairHash       string     `json:"pair_hash,omitempty"`
	PairExpires    *time.Time `json:"pair_expires,omitempty"`
	PilotInputEnabled bool       `json:"pilot_input_enabled,omitempty"`
	PilotEnabled      bool       `json:"pilot_enabled,omitempty"`
}
type Job struct {
	Studio *studioEnvelope `json:"studio,omitempty"`
	SSHProfile string `json:"ssh_profile,omitempty"`
	SSHSession string `json:"ssh_session,omitempty"`
	CloudAdvancedScope string `json:"cloud_advanced_scope,omitempty"`
	CloudAdvancedExpires time.Time `json:"cloud_advanced_expires,omitempty"`
	CloudSubject string `json:"cloud_subject,omitempty"`
	PilotSteps []PilotStep `json:"pilot_steps,omitempty"`
	ID           string    `json:"id"`
	DeviceID     string    `json:"device_id"`
	Argv         []string  `json:"argv,omitempty"`
	Operation    string    `json:"operation,omitempty"`
	Path         string    `json:"path,omitempty"`
	Data         string    `json:"data_base64,omitempty"`
	ExpectedHash string    `json:"expected_sha256,omitempty"`
	Cwd          string    `json:"cwd,omitempty"`
	Timeout      int       `json:"timeout_seconds"`
	Status       string    `json:"status"`
	Created      time.Time `json:"created"`
	Started      time.Time `json:"started,omitempty"`
	Finished     time.Time `json:"finished,omitempty"`
	Result       *Result   `json:"result,omitempty"`
	Owner        string    `json:"owner,omitempty"`
}
type Result struct {
	ExitCode  int    `json:"exit_code"`
	Stdout    string `json:"stdout"`
	Stderr    string `json:"stderr"`
	Error     string `json:"error,omitempty"`
	Truncated bool   `json:"truncated"`
	Data      string `json:"data_base64,omitempty"`
	SHA256    string `json:"sha256,omitempty"`
}
type State struct {
	Devices      map[string]*Device      `json:"devices"`
	Jobs         map[string]*Job         `json:"jobs"`
	MonthlyUsage map[string]monthlyUsage `json:"monthly_usage,omitempty"`
}
type Gateway struct {
	studioJobs map[string]*studioEntry
	cloudAdvancedResults map[string]advancedTemporaryResult
	mobileAttachments map[string]mobileAttachment
	androidFiles map[string]*androidFile
 androidInbox map[string]*androidInboxItem
 androidLive map[string]*androidLiveSession
 browserStreams map[string]*browserStream
	links  map[string]linkRequest
	mu     sync.Mutex
	state  State
	path   string
	admin  string
	notify chan struct{}
}
type Config struct {
	studio *studioSession
	navigation *navigationSession
	ssh sshSession
	ExecutionPolicy string `json:"execution_policy,omitempty"`
	AllowQuizReel bool `json:"allow_quiz_reel,omitempty"`
	QuizReelRoot string `json:"quiz_reel_root,omitempty"`
	NabuMotionDir string `json:"nabumotion_dir,omitempty"`
	NabuMotionNode string `json:"nabumotion_node,omitempty"`
	AutoUpdate *bool `json:"auto_update,omitempty"`
	checksSince time.Time
	panelMedia string
	mediaSince time.Time
	AllowDownloadsList bool `json:"allow_downloads_list,omitempty"`
	CloudCommandAliases map[string][]string `json:"cloud_command_aliases,omitempty"`
	AllowRemoteScreenshot bool `json:"allow_remote_screenshot"`
	CloudAdvancedOptIns []CloudAdvancedCapability `json:"cloud_advanced_opt_ins,omitempty"`
	Server                 string            `json:"server"`
	DeviceID               string            `json:"device_id"`
	Token                  string            `json:"token"`
	PilotInputHelper       string            `json:"pilot_input_helper,omitempty"`
	AllowPilot             bool              `json:"allow_pilot"`
	AllowExec              bool              `json:"allow_exec"`
	AllowedExecutables     []string          `json:"allowed_executables,omitempty"`
	WorkspaceRoot          string            `json:"workspace_root,omitempty"`
	FileRoot               string            `json:"file_root,omitempty"`
	AllowFileWrite         bool              `json:"allow_file_write"`
	AllowBrowser bool `json:"allow_browser"`
 BrowserEntry string `json:"browser_entry,omitempty"`
 BrowserAllowedHosts []string `json:"browser_allowed_hosts,omitempty"`
 AllowRemoteInput bool `json:"allow_remote_input"`
	AllowRemoteAudio bool `json:"allow_remote_audio"`
	AllowRemoteBrightness bool `json:"allow_remote_brightness,omitempty"`
	brightnessSince time.Time
	AllowRemoteDisplayOff bool `json:"allow_remote_display_off,omitempty"`
	displayOffSince time.Time
	DesktopFolderRoot string `json:"desktop_folder_root,omitempty"`
	ModelSearchRoots []string `json:"model_search_roots,omitempty"`
	AllowScreenDraw bool `json:"allow_screen_draw,omitempty"`
	AllowDesktopNavigation bool              `json:"allow_desktop_navigation"`
	DesktopApps            map[string]string `json:"desktop_apps,omitempty"`
	AllowDesktop           bool              `json:"allow_desktop_control"`
}
type Heartbeat struct {
	SSHProfile string `json:"ssh_profile,omitempty"`
	SSHSession string `json:"ssh_session,omitempty"`
	CloudAdvancedOptIns []CloudAdvancedCapability `json:"cloud_advanced_opt_ins,omitempty"`
	PilotInputEnabled bool `json:"pilot_input_enabled,omitempty"`
	PilotEnabled      bool `json:"pilot_enabled,omitempty"`
	Host           string   `json:"host"`
	OS             string   `json:"os"`
	Arch           string   `json:"arch"`
	ExecEnabled    bool     `json:"exec_enabled"`
	FileEnabled    bool     `json:"file_enabled"`
	DesktopActions []string `json:"desktop_actions,omitempty"`
	DesktopApps    []string `json:"desktop_apps,omitempty"`
}

func token() string {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}
func hash(s string) string   { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func equal(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
func bearer(r *http.Request) string {
	v := r.Header.Get("Authorization")
	if !strings.HasPrefix(v, "Bearer ") {
		return ""
	}
	return strings.TrimPrefix(v, "Bearer ")
}
func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}
func fail(w http.ResponseWriter, status int, s string) {
	write(w, status, map[string]string{"error": s})
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		fail(w, 400, "invalid JSON")
		return false
	}
	if d.Decode(new(any)) != io.EOF {
		fail(w, 400, "unexpected trailing JSON")
		return false
	}
	return true
}
func (g *Gateway) save() error {
	b, e := json.MarshalIndent(g.state, "", "  ")
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(g.path), 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(g.path), ".state-*")
	if e != nil {
		return e
	}
	name := f.Name()
	defer os.Remove(name)
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(name, g.path)
}
func (g *Gateway) persist(w http.ResponseWriter) bool {
	if e := g.save(); e != nil {
		log.Printf("state persistence failed: %v", e)
		fail(w, 500, "state persistence failed")
		return false
	}
	return true
}
func (g *Gateway) signal() { close(g.notify); g.notify = make(chan struct{}) }
func (g *Gateway) authDevice(r *http.Request) *Device {
	d := g.state.Devices[r.Header.Get("X-Device-ID")]
	if d == nil || !equal(d.TokenHash, hash(bearer(r))) {
		return nil
	}
	return d
}
func (g *Gateway) adminOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if g.admin == "" || !equal(g.admin, bearer(r)) {
			fail(w, 401, "unauthorized")
			return
		}
		h(w, r)
	}
}
func (g *Gateway) routes() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /{$}", gatewayIndex)
	m.HandleFunc("GET /pilot", mobileBoard)
	m.HandleFunc("GET /connect", dashboard)
	m.HandleFunc("GET /landing", landing)
	m.HandleFunc("GET /web/{asset}", webAsset)
 m.HandleFunc("GET /privacy", trustPage)
 m.HandleFunc("GET /terms", trustPage)
 m.HandleFunc("GET /support", trustPage)
	m.HandleFunc("POST /v1/agent/register", g.startLink)
	m.HandleFunc("POST /v1/agent/link", g.startLink)
	m.HandleFunc("POST /v1/agent/link-status", g.linkStatus)
	m.HandleFunc("POST /v1/workspace/preview", workspaceOnly(g.verifyLink))
	m.HandleFunc("POST /v1/workspace/verify", workspaceOnly(g.verifyLink))
	m.HandleFunc("GET /auth/nabu/login", sso.start)
	m.HandleFunc("GET /auth/nabu/callback", sso.callback)
	m.HandleFunc("GET /auth/nabu/status", sso.status)
	m.HandleFunc("POST /auth/nabu/logout", sso.logout)
	m.HandleFunc("POST /auth/nabu/switch", sso.switchAccount)
	m.HandleFunc("GET /v1/workspace/devices", workspaceOnly(g.devices))
	m.HandleFunc("GET /v1/workspace/usage", workspaceOnly(g.usageStatus))
	m.HandleFunc("GET /v1/workspace/billing", workspaceOnly(g.billingStatus))
	m.HandleFunc("POST /v1/workspace/billing/start", workspaceOnly(g.billingStart))
	m.HandleFunc("POST /v1/workspace/billing/cancel", workspaceOnly(g.billingCancel))
	m.HandleFunc("POST /v1/workspace/devices", workspaceOnly(g.enroll))
	m.HandleFunc("POST /v1/workspace/pair", workspaceOnly(g.claimDevice))
	m.HandleFunc("GET /v1/workspace/jobs", workspaceOnly(g.jobs))
	m.HandleFunc("POST /v1/workspace/jobs", workspaceOnly(g.submit))
	m.HandleFunc("POST /v1/workspace/device-command", workspaceOnly(g.workspaceDeviceCommand))
 m.HandleFunc("POST /v1/workspace/android-inbox",workspaceOnly(g.sendAndroidInbox))
 m.HandleFunc("POST /v1/workspace/android-inbox/{device}/{id}/cancel",workspaceOnly(g.cancelAndroidInbox))
 m.HandleFunc("POST /v1/workspace/browser",workspaceOnly(g.workspaceBrowser))
 m.HandleFunc("GET /v1/workspace/browser/{id}/frame",workspaceOnly(g.browserViewFrame))
 m.HandleFunc("POST /v1/workspace/browser/{id}/stop",workspaceOnly(g.browserStopFrame))
 m.HandleFunc("POST /v1/agent/browser/{id}/frame",g.browserReceiveFrame)
 m.HandleFunc("GET /v1/workspace/browser/{id}",workspaceOnly(g.workspaceBrowserResult))
	m.HandleFunc("GET /v1/workspace/jobs/{id}", workspaceOnly(g.job))
	m.HandleFunc("GET /v1/workspace/jobs/{id}/attachment", workspaceOnly(g.workspaceMobileAttachment))
	m.HandleFunc("GET /v1/workspace/jobs/{id}/android-file",workspaceOnly(g.downloadAndroidFile))
	m.HandleFunc("POST /v1/workspace/jobs/{id}/cancel", workspaceOnly(g.cancelJob))
	m.HandleFunc("POST /v1/devices/{id}/pairing", g.adminOnly(g.pairingCode))
	m.HandleFunc("GET /v1/jobs", g.adminOnly(g.jobs))
	m.HandleFunc("POST /v1/jobs/{id}/cancel", g.adminOnly(g.cancelJob))
	m.HandleFunc("GET /v1/mcp/status", g.adminOnly(g.mcpStatus))
	// Preserve the advanced grant-based interface unless public mode is explicitly selected.
 if os.Getenv("NABU_CLOUD_MCP_MODE")=="public" {
  m.HandleFunc("GET /.well-known/oauth-protected-resource", publicProtectedResource)
  m.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", publicProtectedResource)
  m.HandleFunc("POST /mcp", g.publicCloudMCP)
 } else {
  m.HandleFunc("GET /.well-known/oauth-protected-resource", cloudProtectedResource)
	m.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", cloudProtectedResource)
	m.HandleFunc("POST /mcp", g.mcpHTTP)
 }
	m.HandleFunc("GET /mcp", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(405) })
	m.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { write(w, 200, map[string]string{"status": "ok"}) })
	m.HandleFunc("POST /v1/devices", g.adminOnly(g.enroll))
	m.HandleFunc("GET /v1/devices", g.adminOnly(g.devices))
	m.HandleFunc("DELETE /v1/devices/{id}", g.adminOnly(g.revoke))
	m.HandleFunc("POST /v1/jobs", g.adminOnly(g.submit))
	m.HandleFunc("POST /v1/pilot/tasks", g.adminOnly(g.submitPilot))
	m.HandleFunc("GET /v1/jobs/{id}", g.adminOnly(g.job))
	m.HandleFunc("POST /v1/agent/heartbeat", g.heartbeat)
	m.HandleFunc("POST /v1/agent/studio/end", g.endStudio)
	m.HandleFunc("POST /v1/agent/android-disconnect",g.androidDisconnect)
	m.HandleFunc("POST /v1/agent/poll", g.poll)
	m.HandleFunc("POST /v1/agent/disconnect", g.mobileDisconnect)
 m.HandleFunc("POST /v1/agent/android-inbox",g.androidInboxRequest)
 m.HandleFunc("POST /v1/agent/android-live",g.androidLiveStart)
 m.HandleFunc("POST /v1/agent/android-live/{id}/frame",g.androidLiveFrame)
 m.HandleFunc("POST /v1/agent/android-live/{id}/stop",g.androidLiveStop)
 m.HandleFunc("GET /v1/workspace/android-live/{device}",workspaceOnly(g.workspaceAndroidLive))
 m.HandleFunc("POST /v1/agent/android-inbox/{id}",g.androidInboxRequest)
 m.HandleFunc("POST /v1/agent/android-inbox/{id}/{action}",g.androidInboxRequest)
	m.HandleFunc("POST /v1/agent/result/{id}", g.result)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		m.ServeHTTP(w, r)
	})
}
func (g *Gateway) enroll(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Name) == "" || len(in.Name) > 100 {
		fail(w, 400, "invalid name")
		return
	}
	t := token()
	id := token()[:24]
	g.mu.Lock()
	defer g.mu.Unlock()
	owner := workspaceSubject(r)
	if !g.canAddDevice(owner) {
		fail(w, 429, "device limit reached")
		return
	}
	g.state.Devices[id] = &Device{ID: id, Name: strings.TrimSpace(in.Name), TokenHash: hash(t), Owner: owner}
	if !g.persist(w) {
		delete(g.state.Devices, id)
		return
	}
	log.Printf("enrolled device %s", id)
	write(w, 201, map[string]string{"device_id": id, "token": t})
}
func (g *Gateway) devices(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := []map[string]any{}
	for _, d := range g.state.Devices {
		if !deviceVisible(r, d) {
			continue
		}
		c := *d
		c.TokenHash = ""
		c.SSHSession = ""
		c.Owner = ""
		c.PairHash = ""
		c.PairExpires = nil
		out = append(out, map[string]any{"device": c, "online": !d.LastSeen.IsZero() && time.Since(d.LastSeen) < 45*time.Second})
	}
	write(w, 200, out)
}
func (g *Gateway) revoke(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	id := r.PathValue("id")
	d := g.state.Devices[id]
	if d == nil {
		fail(w, 404, "not found")
		return
	}
	delete(g.state.Devices, id)
	changed := []*Job{}
	for _, j := range g.state.Jobs {
		if j.DeviceID == id && j.Status == "queued" {
			j.Status = "cancelled"
			changed = append(changed, j)
		}
	}
	if !g.persist(w) {
		for _, j := range changed {
			j.Status = "queued"
		}
		g.state.Devices[id] = d
		return
	}
	g.purgeRevokedResults(id)
	g.signal()
	log.Printf("revoked device %s", id)
	write(w, 200, map[string]string{"status": "revoked"})
}
func (g *Gateway) submit(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DeviceID     string   `json:"device_id"`
		Argv         []string `json:"argv"`
		Operation    string   `json:"operation"`
		Path         string   `json:"path"`
		Data         string   `json:"data_base64"`
		ExpectedHash string   `json:"expected_sha256"`
		Cwd          string   `json:"cwd"`
		Timeout      int      `json:"timeout_seconds"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Operation == "" {
		in.Operation = "exec"
	}
	if in.Timeout < 1 || in.Timeout > 900 || (in.Operation == "exec" && (len(in.Argv) == 0 || len(in.Argv) > 100 || in.Argv[0] == "")) {
		fail(w, 400, "exec requires argv; timeout must be 1–900 seconds")
		return
	}
	switch in.Operation {
	case "exec", "list", "read", "download", "edit":
	case quizReelOp:
		if _, err := parseQuizReel(in.Path); err != nil {
			fail(w, 400, err.Error())
			return
		}
		if len(in.Argv) != 0 || in.Cwd != "" || in.Data != "" || in.ExpectedHash != "" {
			fail(w, 400, "a quiz reel takes a project and a video only")
			return
		}
	case checksOp, displayOffOp, brightnessOp, "open_url", "search_web", "open_folder", "open_app", "draw", "find_model", "media", "android_tasker", "android_action", "android_file":
		if err := validateDesktopTarget(in.Operation, in.Path); err != nil {
			fail(w, 400, err.Error())
			return
		}
	default:
		fail(w, 400, "unknown operation")
		return
	}
	if e := validateTransfer(in.Operation, in.Data, in.ExpectedHash); e != nil {
		fail(w, 400, e.Error())
		return
	}
	// Never hold the gateway state lock during an external billing request.
	owner := workspaceSubject(r)
	if isAndroidOperation(in.Operation) && owner=="" {fail(w,403,"Android requests require an owner workspace");return}
	pro := false
	if owner != "" {
		g.mu.Lock()
		current := g.usageFor(owner, time.Now())
		g.mu.Unlock()
		if current.Used >= freeMonthlyRequests {
			b, e := payRequest(r, owner, "status")
			pro = e == nil && b.active(time.Now())
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	d := g.state.Devices[in.DeviceID]
	if !deviceVisible(r, d) {
		fail(w, 404, "unknown device")
		return
	}
	if in.Operation == checksOp && (in.Data != "" || in.ExpectedHash != "" || owner == "" || !d.ExecEnabled || len(in.Argv) != 0 || in.Cwd != "") {
		fail(w, 403, "diagnostics require a linked device and a named check")
		return
	}
	if (in.Operation == displayOffOp || in.Operation == brightnessOp) && (owner == "" || d.OS != "windows" || len(in.Argv) != 0 || in.Cwd != "") {
		fail(w, 403, "monitor control requires a linked Windows device and a fixed action")
		return
	}
	if owner != "" && !isDesktopOperation(in.Operation) {
		fail(w, 403, "this operation requires the private administrator console")
		return
	}
	if in.Operation == quizReelOp && (!cloudOnline(d) || !slices.Contains(d.DesktopActions, quizReelOp)) {
		fail(w, 409, "the selected device is offline or does not allow quiz reels")
		return
	}
	if isDesktopOperation(in.Operation) {
		if time.Since(d.LastSeen) > 45*time.Second || !slices.Contains(d.DesktopActions, in.Operation) {
			fail(w, 409, "the selected device is offline or does not allow this desktop action")
			return
		}
		if isAndroidOperation(in.Operation) && (d.OS != "android" || !slices.Contains(d.DesktopApps,in.Path)) {
			fail(w, 409, "Android task is not locally approved")
			return
		}
		if in.Operation == "open_app" && !slices.Contains(d.DesktopApps, in.Path) {
			fail(w, 409, "app is not enabled on this device")
			return
		}
	}
	u := g.usageFor(owner, time.Now())
	if owner != "" && u.Used >= freeMonthlyRequests && !pro {
		fail(w, 429, "Monthly free quota reached. Upgrade to Pro in the workspace.")
		return
	}

	pending := 0
	for _, j := range g.state.Jobs {
		if j.DeviceID == in.DeviceID && j.Status == "queued" && !desktopRequestExpired(j) && time.Since(j.Created) < time.Hour {
			pending++
		}
	}
	if pending >= 50 {
		fail(w, 429, "device queue full")
		return
	}
	// Keep the global state bounded, without making the accounting counter depend on history.
	// Only final jobs can be removed; live/queued work is never discarded.
	removed := map[string]*Job{}
	if len(g.state.Jobs) >= 10000 {
		if g.state.MonthlyUsage == nil {
			g.state.MonthlyUsage = map[string]monthlyUsage{}
		}
		for _, j := range g.state.Jobs {
			if j.Owner != "" {
				if _, ok := g.state.MonthlyUsage[j.Owner]; !ok {
					g.state.MonthlyUsage[j.Owner] = g.usageFor(j.Owner, time.Now())
				}
			}
		}
		candidates := []*Job{}
		for _, j := range g.state.Jobs {
			if j.Status == "completed" || j.Status == "failed" || j.Status == "cancelled" || (j.Status == "queued" && desktopRequestExpired(j)) {
				candidates = append(candidates, j)
			}
		}
		slices.SortFunc(candidates, func(a, b *Job) int { return a.Created.Compare(b.Created) })
		for _, j := range candidates {
			if len(g.state.Jobs) < 9000 {
				break
			}
			removed[j.ID] = j
			delete(g.state.Jobs, j.ID)
		}
		if len(g.state.Jobs) >= 10000 {
			for id, j := range removed {
				g.state.Jobs[id] = j
			}
			fail(w, 429, "Job queue capacity reached")
			return
		}
	}
	j := &Job{ID: token()[:24], DeviceID: in.DeviceID, Argv: in.Argv, Operation: in.Operation, Path: in.Path, Data: in.Data, ExpectedHash: in.ExpectedHash, Cwd: in.Cwd, Timeout: in.Timeout, Status: "queued", Created: time.Now().UTC(), Owner: owner}
	g.state.Jobs[j.ID] = j
	var oldUsage monthlyUsage
	var hadUsage bool
	if owner != "" {
		if g.state.MonthlyUsage == nil {
			g.state.MonthlyUsage = map[string]monthlyUsage{}
		}
		oldUsage, hadUsage = g.state.MonthlyUsage[owner]
		u.Used++
		g.state.MonthlyUsage[owner] = u
	}
	if !g.persist(w) {
		delete(g.state.Jobs, j.ID)
		for id, old := range removed {
			g.state.Jobs[id] = old
		}
		if owner != "" {
			if hadUsage {
				g.state.MonthlyUsage[owner] = oldUsage
			} else {
				delete(g.state.MonthlyUsage, owner)
			}
		}
		return
	}
	g.signal()
	log.Printf("queued job %s device %s", j.ID, j.DeviceID)
	write(w, 201, j)
}
func (g *Gateway) job(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	j := g.state.Jobs[r.PathValue("id")]
	if !g.jobVisible(r, j) {
		fail(w, 404, "not found")
		return
	}
	if j.Status == "queued" && (desktopRequestExpired(j) || time.Since(j.Created) >= time.Hour || ((j.Operation=="pilot" || isAndroidOperation(j.Operation)) && time.Since(j.Created)>=2*time.Minute)) {
		c := *j
		c.Status = "expired"
		write(w, 200, c)
		return
	}
	if j.Status == "running" && time.Since(j.Started) > time.Duration(j.Timeout+60)*time.Second {
		c := *j
		c.Status = "unknown"
		write(w, 200, c)
		return
	}
	write(w, 200, j)
}
func (g *Gateway) heartbeat(w http.ResponseWriter, r *http.Request) {
	var in Heartbeat
	if !decode(w, r, &in) {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	d := g.authDevice(r)
	if d == nil {
		fail(w, 401, "unauthorized")
		return
	}
	wasOffline := !cloudOnline(d)
	d.AgentVersion = ""
	if v := r.Header.Get("X-Nabu-Agent-Version"); agentVersionPattern.MatchString(v) {
		d.AgentVersion = v
	}
	d.Host = in.Host
	d.OS = in.OS
	d.Arch = in.Arch
	d.ExecEnabled = in.ExecEnabled
	d.FileEnabled = in.FileEnabled
	d.DesktopActions = in.DesktopActions
	d.SSHSession, d.SSHProfile = "", ""
	if len(in.SSHSession) == 64 && sshAlias.MatchString(in.SSHProfile) {
		d.SSHSession, d.SSHProfile = in.SSHSession, in.SSHProfile
	}
	d.DesktopApps = in.DesktopApps
	d.PilotEnabled = in.PilotEnabled
	d.PilotInputEnabled = in.PilotInputEnabled
	d.CloudAdvancedOptIns = normalizeCloudAdvancedOptIns(in.CloudAdvancedOptIns)
	d.LastSeen = time.Now().UTC()
	g.studioHeartbeat(d, r.Header.Get(studioHeader))
	g.purgeRevokedResults(d.ID)
	if err := g.cancelDeniedAdvancedQueue(d); err != nil {
		fail(w, 500, "queue cancellation persistence failed")
		return
	}
	if wasOffline && g.notify != nil {
		g.signal()
	}
	write(w, 200, map[string]string{"status": "ok"})
}
func (g *Gateway) poll(w http.ResponseWriter, r *http.Request) {
	deadline := time.NewTimer(20 * time.Second)
	defer deadline.Stop()
	for {
		g.mu.Lock()
		d := g.authDevice(r)
		if d == nil {
			g.mu.Unlock()
			fail(w, 401, "unauthorized")
			return
		}
		if (d.OS == "android" || d.OS == "ios") && (d.LastSeen.IsZero() || len(d.DesktopActions)==0) {
			g.mu.Unlock()
			write(w, 200, nil)
			return
		}
		// Polling is not a fresh capability report. A poll before the first
		// heartbeat must never reactivate a previous agent's permissions.
		if err := g.cancelDeniedAdvancedQueue(d); err != nil {
			g.mu.Unlock()
			fail(w, 500, "queue cancellation persistence failed")
			return
		}
		if task := g.pollStudio(d, r.Header.Get(studioHeader)); task != nil {
			g.mu.Unlock()
			write(w, 200, task)
			return
		}
		var selected *Job
		for _, j := range g.state.Jobs {
			if j.DeviceID == d.ID && j.Status == "queued" && !desktopRequestExpired(j) && time.Since(j.Created) < time.Hour &&
				(j.Operation != "pilot" || time.Since(j.Created) < 2*time.Minute) && mobileDispatchAllowed(d,j) && desktopControlDispatchAllowed(d,j) && advancedJobDispatchAllowed(d,j) && browserDispatchAllowed(d,j) &&
				quizReelDispatchAllowed(d, j) && checkDispatchAllowed(d, j) && displayOffAllowed(d, j) && brightnessDispatchAllowed(d, j) && (!isDesktopOperation(j.Operation) || (cloudOnline(d) && slices.Contains(d.DesktopActions, j.Operation))) &&
				(!isAndroidOperation(j.Operation) || (d.OS=="android" && slices.Contains(d.DesktopApps,j.Path) && time.Since(j.Created)<2*time.Minute)) &&
				(selected == nil || j.Created.Before(selected.Created)) {
				selected = j
			}
		}
		if selected != nil {
			selected.Status = "running"
			selected.Started = time.Now().UTC()
			if !g.persist(w) {
				selected.Status = "queued"
				selected.Started = time.Time{}
				g.mu.Unlock()
				return
			}
			log.Printf("dispatched job %s", selected.ID)
			write(w, 200, selected)
			g.mu.Unlock()
			return
		}
		ch := g.notify
		g.mu.Unlock()
		select {
		case <-r.Context().Done():
			return
		case <-deadline.C:
			write(w, 200, nil)
			return
		case <-ch:
		}
	}
}
func (g *Gateway) result(w http.ResponseWriter, r *http.Request) {
	var in Result
	if !decode(w, r, &in) {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	d := g.authDevice(r)
	if d == nil {
		fail(w, 401, "unauthorized")
		return
	}
	if g.studioResult(w, r, d, in) { return }
	j := g.state.Jobs[r.PathValue("id")]
	if j == nil || j.DeviceID != d.ID {
		fail(w, 404, "not found")
		return
	}
	if j.Result != nil {
		write(w, 200, map[string]string{"status": "already recorded"})
		return
	}
	if j.Status != "running" {
		fail(w, 409, "not dispatched")
		return
	}
	if !advancedUploadAllowed(d, j) {
		// An approval may have elapsed or been withdrawn while the local
		// prompt was visible. Never store this payload or retry it later.
		old := *j
		j.Status = "failed"
		j.Finished = time.Now().UTC()
		j.Result = &Result{ExitCode: -1, Error: "result rejected after authorization changed"}
		j.Data = ""
		if !g.persist(w) {
			*j = old
			return
		}
		fail(w, 409, "authorization expired or revoked")
		return
	}
	if j.Operation == sshOp && (d.Owner != j.Owner || !validSSHResult(in)) {
		fail(w, 409, "invalid SSH task result")
		return
	}
	if j.Operation == downloadsOp {
		if !downloadsDispatchAllowed(d, j) {
			fail(w, 409, "authorization expired or revoked")
			return
		}
		if !validDownloadsResult(in) {
			fail(w, 409, "invalid downloads result")
			return
		}
	}
	advancedResult, err := g.prepareAdvancedResult(j, &in)
	if err != nil {fail(w,400,err.Error());return}
	attachment, err := g.prepareMobileAttachment(j, &in)
	if err != nil { fail(w,400,err.Error());return }
	var androidPayload *androidFile
	if j.Operation=="android_file" {var err error;androidPayload,err=g.stageAndroidFile(j,d,&in);if err!=nil{fail(w,400,err.Error());return}}
	old := *j
	j.Result = &in
	j.Data = ""
	j.Finished = time.Now().UTC()
	j.Status = "completed"
	if j.Operation==browserOperation{delete(g.browserStreams,j.ID)}
	if in.ExitCode != 0 || in.Error != "" {
		j.Status = "failed"
	}
	if !g.persist(w) {
		*j = old
		return
	}
	if attachment!=nil {if g.mobileAttachments==nil{g.mobileAttachments=map[string]mobileAttachment{}};g.mobileAttachments[j.ID]=*attachment; id:=j.ID; expires:=attachment.expires;time.AfterFunc(mobileShareTTL,func(){g.mu.Lock();defer g.mu.Unlock();if a,ok:=g.mobileAttachments[id];ok&&a.expires.Equal(expires){delete(g.mobileAttachments,id)}})}
	g.storeAdvancedResult(j.ID,advancedResult)
	g.keepAndroidFile(j.ID,androidPayload)
	log.Printf("finished job %s status %s", j.ID, j.Status)
	write(w, 200, map[string]string{"status": "recorded"})
}
func gateway(args []string) error {
	f := flag.NewFlagSet("gateway", flag.ContinueOnError)
	listen := f.String("listen", "127.0.0.1:8787", "bind address")
	state := f.String("state", "./data/state.json", "state file")
	if e := f.Parse(args); e != nil {
		return e
	}
	s, e := gatewayServer(*listen, *state, os.Getenv("NABULINK_ADMIN_TOKEN"))
	if e != nil {
		return e
	}
	log.Printf("gateway listening on %s", *listen)
	return s.ListenAndServe()
}

func gatewayServer(listen, state, admin string) (*http.Server, error) {
	if len(admin) < 32 {
		return nil, errors.New("set NABULINK_ADMIN_TOKEN (at least 32 characters)")
	}
	host, _, e := net.SplitHostPort(listen)
	if e != nil {
		return nil, e
	}
	if host != "localhost" && (net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback()) {
		return nil, errors.New("gateway must bind loopback; use HTTPS reverse proxy on same host")
	}
	g := &Gateway{state: State{Devices: map[string]*Device{}, Jobs: map[string]*Job{}}, path: state, admin: admin, notify: make(chan struct{})}
	if b, e := os.ReadFile(state); e == nil {
		if e = json.Unmarshal(b, &g.state); e != nil {
			return nil, e
		}
		for _, d := range g.state.Devices {
			if d == nil {
				return nil, errors.New("invalid device in state")
			}
			d.LastSeen = time.Time{}
		}
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	if g.state.Devices == nil || g.state.Jobs == nil {
		return nil, errors.New("invalid state")
	}
	for _, j := range g.state.Jobs {
		if j == nil {
			return nil, errors.New("invalid job in state")
		}
	}
	return &http.Server{Addr: listen, Handler: g.routes(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}, nil
}

type Client struct {
	base, id, secret string
	http             *http.Client
}

func newClient(base, id, secret string) (*Client, error) {
	u, e := url.Parse(base)
	if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("invalid server URL")
	}
	if u.Scheme != "https" {
		host := u.Hostname()
		if u.Scheme != "http" || (host != "localhost" && (net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback())) {
			return nil, errors.New("HTTPS required except loopback development")
		}
	}
	return &Client{strings.TrimRight(base, "/"), id, secret, &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (c *Client) call(ctx context.Context, method, path string, in, out any) error {
	var b io.Reader
	if in != nil {
		v, e := json.Marshal(in)
		if e != nil {
			return e
		}
		b = bytes.NewReader(v)
	}
	r, e := http.NewRequestWithContext(ctx, method, c.base+path, b)
	if e != nil {
		return e
	}
	r.Header.Set("Authorization", "Bearer "+c.secret)
	r.Header.Set("X-Device-ID", c.id)
	if id, ok := ctx.Value(studioKey{}).(string); ok && (path == "/v1/agent/heartbeat" || path == "/v1/agent/poll" || path == "/v1/agent/studio/end" || strings.HasPrefix(path, "/v1/agent/result/")) {
		r.Header.Set(studioHeader, id)
	}
	if path == "/v1/agent/heartbeat" && agentVersionPattern.MatchString(version) {
		r.Header.Set("X-Nabu-Agent-Version", version)
	}
	r.Header.Set("Content-Type", "application/json")
	res, e := c.http.Do(r)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	data, e := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if e != nil {
		return e
	}
	if len(data) > maxBody {
		return errors.New("response too large")
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(data)))
	}
	if out != nil && len(bytes.TrimSpace(data)) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

type limited struct {
	b         bytes.Buffer
	truncated bool
}

func (l *limited) Write(p []byte) (int, error) {
	n := len(p)
	if l.truncated {
		return n, nil
	}
	remain := maxOutput - l.b.Len()
	if n <= remain {
		_, _ = l.b.Write(p)
		return n, nil
	}
	l.truncated = true
	_, _ = l.b.Write(p[:remain])
	b := l.b.Bytes()
	for i := len(b) - 1; i >= 0 && len(b)-i < utf8.UTFMax; i-- {
		if utf8.RuneStart(b[i]) {
			if !utf8.FullRune(b[i:]) {
				l.b.Truncate(i)
			}
			break
		}
	}
	return n, nil
}
func execute(ctx context.Context, j *Job, cfg Config) Result {
	if j.Operation == studioOp || j.Studio != nil {
		return executeStudio(ctx, j, cfg)
	}
	if j.Operation == quizReelOp {
		return executeQuizReel(ctx, j, cfg)
	}
	if j.Operation == sshOp {
		return sshJob(ctx, j, cfg, approveLocalMessage, runSSH)
	}
	if j.Operation == downloadsOp {
		return executeDownloads(ctx, j, cfg)
	}
	if advancedJobCapability(j.Operation)!="" {return executeAdvancedJob(ctx,j,cfg)}
	if j.Operation == "pilot" { return pilotExecute(ctx,j,cfg) }
	if j.Operation == "desktop_control" { return executeDesktopControl(ctx,j,cfg) }
 if j.Operation == "browser_action" { return executeBrowser(ctx,j,cfg) }
	if isDesktopOperation(j.Operation) {
		return desktopJob(ctx, j, cfg)
	}
	if j.Operation == "download" || j.Operation == "edit" {
		return transferJob(j, cfg)
	}
	if j.Operation == "list" || j.Operation == "read" {
		return fileJob(j, cfg.FileRoot)
	}
	r := Result{ExitCode: -1}
	if !cfg.AllowExec {
		r.Error = "execution disabled in local agent configuration"
		return r
	}
	if cfg.ExecutionPolicy != "" || slices.Contains(cfg.AllowedExecutables, checkAlias) {
		if j.Operation != "exec" || len(j.Argv) != 2 || j.Argv[0] != checkAlias || j.Cwd != "" || j.Timeout < 1 || j.Timeout > 900 {
			return Result{ExitCode: 1, Error: "only named device checks are enabled"}
		}
		bounded, cancel := context.WithTimeout(ctx, time.Duration(j.Timeout)*time.Second)
		defer cancel()
		return runDeviceCheck(bounded, cfg, j.Argv[1])
	}
	if len(j.Argv) == 0 || j.Timeout < 1 || j.Timeout > 900 {
		r.Error = "invalid job"
		return r
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(j.Timeout)*time.Second)
	defer cancel()
	if len(cfg.AllowedExecutables) > 0 {
		permitted := false
		for _, v := range cfg.AllowedExecutables {
			if v == j.Argv[0] {
				permitted = true
			}
		}
		if !permitted {
			r.Error = "executable not permitted by local policy"
			return r
		}
	}
	cwd := j.Cwd
	if cfg.WorkspaceRoot != "" {
		var e error
		cwd, e = withinRoot(cfg.WorkspaceRoot, cwd)
		if e != nil {
			r.Error = e.Error()
			return r
		}
	}
	cmd := exec.CommandContext(ctx, j.Argv[0], j.Argv[1:]...)
	cmd.Dir = cwd
	cmd.WaitDelay = 2 * time.Second
	var out, errout limited
	cmd.Stdout = &out
	cmd.Stderr = &errout
	e := cmd.Run()
	r.Stdout = out.b.String()
	r.Stderr = errout.b.String()
	r.Truncated = out.truncated || errout.truncated
	if cmd.ProcessState != nil {
		r.ExitCode = cmd.ProcessState.ExitCode()
	}
	if e != nil {
		r.Error = e.Error()
	}
	if ctx.Err() != nil {
		r.Error = ctx.Err().Error()
	}
	return r
}
func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
func agent(args []string) error {
	f := flag.NewFlagSet("agent", flag.ContinueOnError)
	var ssh sshSession
	ssh.flags(f)
	panel := f.Bool("panel", false, "restricted local desktop session over stdin")
	checks := f.Bool("checks-stdin", false, "temporary system check setting from the Mac app")
	studio := f.Bool("studio-stdin", false, "temporary Studio permission from the app")
	folder := f.Bool("folder-stdin", false, "temporary Finder navigation grant from the Mac app")
	path := f.String("config", "agent.json", "configuration file")
	if e := f.Parse(args); e != nil {
		return e
	}
	b, e := os.ReadFile(*path)
	if e != nil {
		return e
	}
	var cfg Config
	if e = json.Unmarshal(b, &cfg); e != nil {
		return e
	}
	if cfg.DeviceID == "" || len(cfg.Token) < 32 {
		return errors.New("invalid device configuration")
	}
	c, e := newClient(cfg.Server, cfg.DeviceID, cfg.Token)
	if e != nil {
		return e
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if *panel {
		if *checks {
			return errors.New("panel sessions require a local panel checks grant")
		}
		if *studio { return errors.New("Studio requires a separate session") }
		if *folder {
			return errors.New("folder grants cannot override a panel session")
		}
		if ssh.host != "" || ssh.deploy {
			return errors.New("panel sessions require a local panel SSH grant")
		}
		cfg, e = readPanelGrant(cfg, os.Stdin, cancel)
		if e != nil {
			return e
		}
	} else {
		if e = ssh.activate(); e != nil { return e }
		cfg.ssh = ssh
		var input io.Reader = os.Stdin
		if *checks {
			cfg, input, e = readCheckSession(cfg, input, *studio || *folder, cancel)
			if e != nil {
				return e
			}
		}
		if *studio {
			cfg.studio, input, e = readStudioSession(cfg, input, *folder, cancel)
			if e != nil { return e }
			ctx = context.WithValue(ctx, studioKey{}, cfg.studio.id)
			defer c.stopStudio(ctx)
		}
		if *folder {
			cfg.navigation, e = readNavigationSession(cfg, input, cancel)
			if e != nil {
				return e
			}
		}
	}
 defer closeBrowser()
	if cfg.AllowExec && (cfg.ExecutionPolicy != "" || slices.Contains(cfg.AllowedExecutables, checkAlias)) && !diagnosticsEnabled(cfg) {
		return errors.New("invalid execution policy or diagnostic allowlist")
	}
	host, _ := os.Hostname()
	hb := Heartbeat{Host: host, OS: runtime.GOOS, Arch: runtime.GOARCH, ExecEnabled: cfg.AllowExec, FileEnabled: cfg.FileRoot != ""}
	hb.DesktopActions, hb.DesktopApps = desktopCapabilities(cfg)
	if cfg.studio != nil {
		for _, cap := range cfg.studio.service.enabled {
			hb.DesktopActions = append(hb.DesktopActions, "studio:"+cap)
		}
	}
	if e = cfg.ssh.advertise(&hb); e != nil { return e }
	if diagnosticsEnabled(cfg) {
		cfg.checksSince = time.Now().UTC()
		hb.DesktopActions = append(hb.DesktopActions, checksOp)
	}
	if cfg.AllowRemoteBrightness && runtime.GOOS == "windows" {
		cfg.brightnessSince = time.Now().UTC()
		hb.DesktopActions = append(hb.DesktopActions, brightnessOp)
	}
	if cfg.AllowRemoteDisplayOff && runtime.GOOS == "windows" {
		cfg.displayOffSince = time.Now().UTC()
		hb.DesktopActions = append(hb.DesktopActions, displayOffOp)
	}
	if runtime.GOOS == "windows" && cfg.AllowDownloadsList {
		hb.DesktopActions = append(hb.DesktopActions, downloadsOp)
	}
	hb.DesktopActions = append(hb.DesktopActions, controlCapabilities(cfg)...)
	hb.DesktopActions = append(hb.DesktopActions, quizReelCapabilities(cfg)...)
	hb.CloudAdvancedOptIns = cloudAdvancedLocalOptIns(cfg)
 hb.DesktopActions = append(hb.DesktopActions, browserCapabilities(cfg)...)
	hb.PilotInputEnabled, hb.PilotEnabled = pilotInputConfigured(cfg), cfg.AllowPilot && runtime.GOOS == "darwin"
	log.Printf("agent %s; server %s; remote execution enabled=%v", cfg.DeviceID, cfg.Server, cfg.AllowExec)
	go func() {
		for {
			current := hb
			if _, _, err := inkSession(cfg); err == nil {
				current.DesktopActions = append(slices.Clone(hb.DesktopActions), "draw")
			}
			if _, err := mediaSession(cfg); err == nil {
				current.DesktopActions = append(slices.Clone(current.DesktopActions), "media")
			}
			if inkSearchEnabled(cfg) {
				current.DesktopActions = append(slices.Clone(current.DesktopActions), "find_model")
			}
			if e := c.call(ctx, "POST", "/v1/agent/heartbeat", current, nil); e != nil && ctx.Err() == nil {
				log.Printf("heartbeat: %v", e)
			}
			if !sleep(ctx, 15*time.Second) {
				return
			}
		}
	}()
	updates := agentUpdates(ctx, cfg, *panel || cfg.studio != nil || cfg.ssh.valid() || cfg.navigation != nil)
	delay := time.Second
	for ctx.Err() == nil {
		// No poll is in flight, and any previous result has been delivered.
		select {
		case pkg := <-updates:
			current, err := os.ReadFile(*path)
			if err == nil && bytes.Equal(current, b) && ctx.Err() == nil {
				if err = otaRestartAgent(pkg, *path); err == nil {
					return nil
				}
				log.Printf("automatic update deferred: %v", err)
			}
		default:
		}
		var j *Job
		e := c.call(ctx, "POST", "/v1/agent/poll", nil, &j)
		if e != nil {
			if ctx.Err() != nil {
				break
			}
			if strings.HasPrefix(e.Error(), "HTTP 401:") {
				return errors.New("device authorization revoked or invalid; re-enroll locally")
			}
			log.Printf("poll: %v; reconnect in %s", e, delay)
			if !sleep(ctx, delay) {
				break
			}
			delay *= 2
			if delay > 30*time.Second {
				delay = 30 * time.Second
			}
			continue
		}
		delay = time.Second
		if j == nil {
			continue
		}
		if j.DeviceID != cfg.DeviceID {
			log.Printf("refusing mismatched job")
			continue
		}
		log.Printf("running job %s", j.ID)
		jobCtx:=context.WithValue(ctx,browserFrameSenderKey{},browserFrameSender(func(frameCtx context.Context, frame string)error{return c.call(frameCtx,"POST","/v1/agent/browser/"+url.PathEscape(j.ID)+"/frame",map[string]string{"data":frame},nil)}))
  r := execute(jobCtx, j, cfg)
		for ctx.Err() == nil {
			e = c.call(ctx, "POST", "/v1/agent/result/"+url.PathEscape(j.ID), r, nil)
			if e == nil {
				log.Printf("reported job %s", j.ID)
				break
			}
			if strings.HasPrefix(e.Error(), "HTTP 401:") {
				return errors.New("device authorization revoked or invalid")
			}
			if strings.HasPrefix(e.Error(), "HTTP 400:") || strings.HasPrefix(e.Error(), "HTTP 404:") || strings.HasPrefix(e.Error(), "HTTP 409:") {
				log.Printf("result rejected for job %s: %v", j.ID, e)
				break
			}
			log.Printf("result delivery: %v", e)
			if !sleep(ctx, 5*time.Second) {
				break
			}
		}
	}
	return nil
}
func admin(args []string) error {
	f := flag.NewFlagSet("admin", flag.ContinueOnError)
	server := f.String("server", "http://127.0.0.1:8787", "gateway URL")
	if e := f.Parse(args); e != nil {
		return e
	}
	a := f.Args()
	if len(a) < 1 {
		return errors.New("admin: enroll NAME | devices | revoke ID | run DEVICE_ID COMMAND [ARG...] | job JOB_ID")
	}
	secret := os.Getenv("NABULINK_ADMIN_TOKEN")
	if len(secret) < 32 {
		return errors.New("set NABULINK_ADMIN_TOKEN")
	}
	c, e := newClient(*server, "", secret)
	if e != nil {
		return e
	}
	var method, path string
	var in any
	switch a[0] {
	case "enroll":
		if len(a) != 2 {
			return errors.New("enroll NAME")
		}
		method = "POST"
		path = "/v1/devices"
		in = map[string]string{"name": a[1]}
	case "devices":
		method = "GET"
		path = "/v1/devices"
	case "revoke":
		if len(a) != 2 {
			return errors.New("revoke ID")
		}
		method = "DELETE"
		path = "/v1/devices/" + url.PathEscape(a[1])
	case "run":
		if len(a) < 3 {
			return errors.New("run DEVICE_ID COMMAND [ARG...]")
		}
		method = "POST"
		path = "/v1/jobs"
		in = map[string]any{"device_id": a[1], "argv": a[2:], "timeout_seconds": 120}
	case "job":
		if len(a) != 2 {
			return errors.New("job JOB_ID")
		}
		method = "GET"
		path = "/v1/jobs/" + url.PathEscape(a[1])
	default:
		return errors.New("unknown admin command")
	}
	var out any
	if e = c.call(context.Background(), method, path, in, &out); e != nil {
		return e
	}
	b, e := json.MarshalIndent(out, "", "  ")
	if e == nil {
		fmt.Println(string(b))
	}
	return e
}
func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)
	if len(os.Args) < 2 {
		os.Args = append(os.Args, accessDefault)
	}
	var e error
	switch os.Args[1] {
	case "access":
		e = runAccess()
	case "connect":
		e = connectDesktopProfile(false,os.Args[2:])
	case "verify":
		e = connectDesktopProfile(true,os.Args[2:])
	case displayOffOp:
		e = displayOffCLI(os.Args[2:])
	case brightnessOp:
		e = brightnessCLI(os.Args[2:])
	case "version":
		fmt.Println(version)
	case "update":
		e = update(os.Args[2:])
	case "update-apply":
		e = otaApplyAndResume(os.Args[2:])
	case "access-panel":
		e = runPanelAccess()
	case "ink-mcp":
		e = inkStdio(context.Background(), os.Stdin, os.Stdout)
	case "quiz-reel":
		e = quizReelCLI(os.Args[2:])
	case "studio":
		e = studioServe(os.Args[2:])
	case "studio-check":
		e = studioCheck(os.Args[2:])
	case "mcp-client":
		e = studioClient(os.Args[2:])
	case "context":
		e = contextCLI(os.Args[2:])
	case "mcp":
		e = mcp(os.Args[2:])
	case "public-web":
		e = publicWeb(os.Args[2:])
	case "gateway":
		e = gateway(os.Args[2:])
	case "local":
		if runtime.GOOS == "windows" {
			e = localQA(os.Args[2:])
		} else {
			e = localGateway(os.Args[2:])
		}
	case "agent":
		e = agent(os.Args[2:])
	case "ssh":
		e = sshCLI(os.Args[2:])
	case "admin":
		e = admin(os.Args[2:])
	case "pilot":
		e = pilot(os.Args[2:])
	case "token":
		fmt.Println(token())
	default:
		e = errors.New("unknown command")
	}
	if e != nil {
		log.Print(e)
		os.Exit(1)
	}
}
