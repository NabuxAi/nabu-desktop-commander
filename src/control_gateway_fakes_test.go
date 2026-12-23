package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Fakes of the gateway half. They speak only the wire structs over HTTP: nothing here knows the
// real runtime of the device.

// controlTestGateway is a gateway with control switched on, the owners alice and bob, and no device.
// The mirror stays fresh for the whole test: a loaded computer must not end a session.
func controlTestGateway(t *testing.T) *Gateway {
	t.Helper()
	t.Setenv(envCloudControl, "1")
	t.Setenv(envNabuGateKey, "")
	t.Setenv(envNabuGateURL, "http://127.0.0.1:1")
	t.Setenv(envControlMaxMinutes, "")
	wait, hold, ttl := controlSyncWait, controlSyncHold, controlMirrorTTL
	oldSSO := sso
	t.Cleanup(func() { controlSyncWait, controlSyncHold, controlMirrorTTL, sso = wait, hold, ttl, oldSSO })
	controlSyncWait, controlSyncHold, controlMirrorTTL = 20*time.Second, 15*time.Second, 10*time.Minute
	sso = newNabuSSO()
	sso.secret, sso.allowed = strings.Repeat("s", 32), nil
	for _, who := range []string{"alice", "bob"} {
		sso.sessions["session-"+who] = nabuSession{who, time.Now().Add(time.Hour)}
	}
	return &Gateway{state: State{Devices: map[string]*Device{}, Jobs: map[string]*Job{}}, path: filepath.Join(t.TempDir(), "state.json"), notify: make(chan struct{})}
}

// fakeAgent is a device: an HTTP client of the sync, poll, result, frame and vision routes.
type fakeAgent struct {
	t             *testing.T
	g             *Gateway
	url, id, auth string
	ctx           context.Context
}

// startFakeAgent enrolls a device for owner, serves the gateway and reports the given mode once.
func startFakeAgent(t *testing.T, g *Gateway, id, owner, system, mode string) *fakeAgent {
	t.Helper()
	a := &fakeAgent{t: t, g: g, id: id, auth: token()}
	g.mu.Lock()
	g.state.Devices[id] = &Device{ID: id, Name: "Device " + id, Owner: owner, OS: system, TokenHash: hash(a.auth), LastSeen: time.Now().UTC()}
	g.mu.Unlock()
	srv := httptest.NewServer(g.routes())
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); srv.Close() })
	a.url, a.ctx = srv.URL, ctx
	if mode != "" {
		if _, code := a.sync(a.report(mode)); code != 200 {
			t.Fatalf("first sync: %d", code)
		}
	}
	return a
}

func (a *fakeAgent) report(mode string) ControlAgentState {
	caps := []string{"screenshot", "mouse", "keyboard", "unicode_text", "indicator", "hotkey"}
	a.g.mu.Lock()
	if d := a.g.state.Devices[a.id]; d != nil && (d.OS == "android" || d.OS == "ios") {
		caps = []string{"screenshot", "touch", "unicode_text", "home", "open_app"}
	}
	a.g.mu.Unlock()
	return ControlAgentState{Version: "9.9", Mode: mode, Caps: caps, Displays: []ControlDisplay{{Index: 0, Primary: true, W: 1920, H: 1080, PxW: 1920, PxH: 1080}}}
}

// call sends one request as this device. raw is sent as it is; anything else is encoded as JSON.
func (a *fakeAgent) call(path string, body any, header ...string) (int, []byte, http.Header) {
	return a.callFor(60*time.Second, path, body, header...)
}

func (a *fakeAgent) callFor(d time.Duration, path string, body any, header ...string) (int, []byte, http.Header) {
	raw, ok := body.([]byte)
	if !ok && body != nil { // no body at all for nil: the server notices a gone client only after it read the body
		raw, _ = json.Marshal(body)
	}
	ctx, cancel := context.WithTimeout(a.ctx, d)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", a.url+path, bytes.NewReader(raw))
	req.Header.Set("X-Device-ID", a.id)
	req.Header.Set("Authorization", "Bearer "+a.auth)
	for i := 0; i+1 < len(header); i += 2 {
		if header[i+1] == "" {
			req.Header.Del(header[i])
		} else {
			req.Header.Set(header[i], header[i+1])
		}
	}
	resp, e := http.DefaultClient.Do(req)
	if e != nil {
		return 0, nil, nil
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b, resp.Header
}

func (a *fakeAgent) sync(state ControlAgentState) (s ControlSignal, code int) {
	code, b, _ := a.call(pathAgentControlSync, state)
	_ = json.Unmarshal(b, &s)
	return s, code
}

// poll asks for work once. It returns nil when nothing came within d.
func (a *fakeAgent) poll(d time.Duration) *Job {
	code, b, _ := a.callFor(d, "/v1/agent/poll", nil)
	var j *Job
	if code != 200 || json.Unmarshal(b, &j) != nil {
		return nil
	}
	return j
}

func (a *fakeAgent) result(id string, r Result) int {
	code, _, _ := a.call("/v1/agent/result/"+id, r)
	return code
}

// next takes the next job, checks its operation and decodes the request into out.
func (a *fakeAgent) next(op string, out any) *Job {
	a.t.Helper()
	j := a.poll(60 * time.Second)
	if j == nil || j.Operation != op {
		a.t.Fatalf("expected a %s job, got %+v", op, j)
	}
	b, e := base64.StdEncoding.DecodeString(j.Data)
	if e != nil || pilotDecode(b, out) != nil {
		a.t.Fatalf("job data does not decode: %v", e)
	}
	return j
}

// serve answers jobs in the background until the test ends or answer returns false.
func (a *fakeAgent) serve(answer func(j *Job, data []byte) (Result, bool)) {
	done := make(chan struct{})
	a.t.Cleanup(func() { <-done })
	ctx, cancel := context.WithCancel(a.ctx)
	a.t.Cleanup(cancel)
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			j := a.poll(60 * time.Second)
			if j == nil {
				continue
			}
			b, _ := base64.StdEncoding.DecodeString(j.Data)
			r, more := answer(j, b)
			a.result(j.ID, r)
			if !more {
				return
			}
		}
	}()
}

// grant is the answer of a device whose person pressed Allow.
func (a *fakeAgent) grant(q ControlSessionRequest) Result {
	img := controlTestJPEG(a.t, 1280, 720)
	return controlTestResult(ControlSessionGrant{SessionID: q.SessionID, Granted: true, Mode: controlModeAsk, ExpiresIn: q.Minutes * 60,
		Displays: []ControlDisplay{{Index: 0, Primary: true, W: 1920, H: 1080, PxW: 1920, PxH: 1080}}, Hotkey: "Ctrl+Alt+Shift+Esc",
		Frame: &ControlFrameRef{Seq: 1, W: 1280, H: 720, ScreenW: 1920, ScreenH: 1080}}, img)
}

// session brings the device into a live session through the real tool and returns its id.
func (a *fakeAgent) session(owner string) string {
	a.t.Helper()
	reply := make(chan controlTestReply, 1)
	go func() {
		reply <- controlTestTool(a.g, owner, toolControlSession, map[string]any{"action": "start", "device_id": a.id, "purpose": "test"})
	}()
	var q ControlSessionRequest
	j := a.next(opControlSession, &q)
	if code := a.result(j.ID, a.grant(q)); code != 200 {
		a.t.Fatalf("grant: %d", code)
	}
	r := <-reply
	if r.isError || r.text["status"] != "active" {
		a.t.Fatalf("no session: %s", r.raw)
	}
	return q.SessionID
}

func controlTestResult(v any, img []byte) Result {
	b, _ := json.Marshal(v)
	r := Result{Stdout: string(b)}
	if img != nil {
		sum := sha256.Sum256(img)
		r.Data, r.SHA256 = base64.StdEncoding.EncodeToString(img), hex.EncodeToString(sum[:])
	}
	return r
}

func controlTestJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if e := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, w, h)), nil); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}

// controlTestStep is the answer of a device that did the action.
func controlTestStep(t *testing.T, q ControlStepRequest) Result {
	return controlTestResult(ControlStepResult{SessionID: q.SessionID, Kind: q.Kind, OK: true, SecondsLeft: 100,
		Frame: &ControlFrameRef{Seq: 2, W: 1280, H: 720, ScreenW: 1920, ScreenH: 1080}}, controlTestJPEG(t, 1280, 720))
}

type controlTestReply struct {
	handled, isError bool
	text             map[string]any
	raw              string
	image            []byte
}

func (r controlTestReply) code() string { s, _ := r.text["error"].(string); return s }

// controlTestAs calls a tool as the given principal, the way the public handler will do it.
func controlTestAs(g *Gateway, p *mcpPrincipal, owner, tool string, args any) (r controlTestReply) {
	params, _ := json.Marshal(map[string]any{"name": tool, "arguments": args})
	req := httptest.NewRequest("POST", "/mcp", nil)
	if p != nil {
		req = req.WithContext(withMCPPrincipal(req.Context(), *p))
	}
	res, handled := g.controlCall(req, owner, params)
	if r.handled = handled; !handled {
		return r
	}
	b, _ := json.Marshal(res)
	var x struct {
		IsError bool
		Content []struct{ Type, Text, Data, MimeType string }
	}
	_ = json.Unmarshal(b, &x)
	r.isError = x.IsError
	for _, c := range x.Content {
		if c.Type == "text" {
			r.raw = c.Text
			_ = json.Unmarshal([]byte(c.Text), &r.text)
		}
		if c.Type == "image" && c.MimeType == "image/jpeg" {
			r.image, _ = base64.StdEncoding.DecodeString(c.Data)
		}
	}
	return r
}

// controlTestTool calls a tool as owner with every capability.
func controlTestTool(g *Gateway, owner, tool string, args any) controlTestReply {
	return controlTestAs(g, &mcpPrincipal{Subject: owner, Via: viaOAuth, ClientID: "client-1", Scopes: []string{capRead, capAct, capControl}}, owner, tool, args)
}

// controlTestWeb calls a workspace route as who ("" = not signed in) from the page of the gateway.
func controlTestWeb(g *Gateway, who, method, path string, body any, header ...string) *httptest.ResponseRecorder {
	raw, ok := body.([]byte)
	if !ok && body != nil {
		raw, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	if who != "" {
		req.AddCookie(&http.Cookie{Name: "__Host-nabu-session", Value: "session-" + who})
	}
	req.Header.Set("Origin", nabuOrigin)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Del(header[i])
		if header[i+1] != "" {
			req.Header.Set(header[i], header[i+1])
		}
	}
	w := httptest.NewRecorder()
	g.routes().ServeHTTP(w, req)
	return w
}

func controlTestJSON(t *testing.T, w *httptest.ResponseRecorder, status int) (m map[string]any) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("status %d, want %d: %s", w.Code, status, w.Body.String())
	}
	if e := json.Unmarshal(w.Body.Bytes(), &m); e != nil {
		t.Fatalf("no JSON: %v: %s", e, w.Body.String())
	}
	return m
}

// controlTestFile is the state file as it is on disk now.
func controlTestFile(t *testing.T, g *Gateway) string {
	t.Helper()
	b, e := os.ReadFile(g.path)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}

// controlTestUntil waits for a condition on the gateway state.
func controlTestUntil(t *testing.T, g *Gateway, what string, f func() bool) {
	t.Helper()
	for end := time.Now().Add(60 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		g.mu.Lock()
		ok := f()
		g.mu.Unlock()
		if ok {
			return
		}
	}
	t.Fatal("never happened: " + what)
}

type controlTestCall struct {
	path   string
	header http.Header
	body   []byte
}

// fakeGate is NabuGate: it records every request and answers with reply. It sets the address and a
// key for the test.
func fakeGate(t *testing.T, reply func(w http.ResponseWriter, path string, body []byte)) (calls func() []controlTestCall) {
	t.Helper()
	var mu sync.Mutex
	var seen []controlTestCall
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		seen = append(seen, controlTestCall{r.URL.Path, r.Header.Clone(), b})
		mu.Unlock()
		reply(w, r.URL.Path, b)
	}))
	t.Cleanup(srv.Close)
	t.Setenv(envNabuGateURL, srv.URL)
	t.Setenv(envNabuGateKey, controlTestKey)
	return func() []controlTestCall {
		mu.Lock()
		defer mu.Unlock()
		return append([]controlTestCall{}, seen...)
	}
}

const controlTestKey = "test-gate-key-0123456789"
