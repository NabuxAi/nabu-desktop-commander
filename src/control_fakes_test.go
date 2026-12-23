package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Fakes of the agent half of remote control. Nothing here shows a window,
// reads the real screen or moves the real pointer, and every file goes into the
// temporary folder of the test.

// fakeControlDesktop behaves like the real adapter: it neither looks nor acts
// unless the bar of its UI is up.
type fakeControlDesktop struct {
	ui *fakeControlUI

	mu       sync.Mutex
	caps     []string
	reason   string
	displays []ControlDisplay
	inputs   []ControlInput
	did      []Action // through Desktop.Do
	captures []int
	released int
	early    int           // looks and inputs without a bar
	inputErr error         // what Input answers
	block    chan struct{} // not nil: Input waits for it or for its context
	entered  chan struct{} // gets a value when Input begins
	looking  func()        // runs inside Capture
}

func newFakeControlDesktop(ui *fakeControlUI) *fakeControlDesktop {
	return &fakeControlDesktop{ui: ui, entered: make(chan struct{}, 64),
		caps: []string{"screenshot", "mouse", "keyboard", "unicode_text", "indicator", "hotkey"},
		displays: []ControlDisplay{
			{Index: 0, Primary: true, W: 1920, H: 1080, PxW: 1920, PxH: 1080, Scale: 1},
			{Index: 1, X: -1280, W: 1280, H: 1024, PxW: 1280, PxH: 1024, Scale: 1},
		}}
}

var errFakeControlNoBar = errors.New("no bar")

func (d *fakeControlDesktop) allowed() error {
	if d.ui == nil || d.ui.visible() {
		return nil
	}
	d.mu.Lock()
	d.early++
	d.mu.Unlock()
	return errFakeControlNoBar
}
func (d *fakeControlDesktop) Probe(context.Context) ControlProbe {
	d.mu.Lock()
	defer d.mu.Unlock()
	return ControlProbe{Caps: slices.Clone(d.caps), Reason: d.reason}
}
func (d *fakeControlDesktop) Displays(context.Context) ([]ControlDisplay, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.displays), nil
}
func (d *fakeControlDesktop) Capture(ctx context.Context, index int) (image.Image, ControlDisplay, error) {
	if e := d.allowed(); e != nil {
		return nil, ControlDisplay{}, e
	}
	if d.looking != nil {
		d.looking()
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, s := range d.displays {
		if s.Index == index {
			d.captures = append(d.captures, index)
			return image.NewRGBA(image.Rect(0, 0, s.PxW, s.PxH)), s, ctx.Err()
		}
	}
	return nil, ControlDisplay{}, errors.New("this display is not connected")
}
func (d *fakeControlDesktop) Input(ctx context.Context, in ControlInput) error {
	if e := d.allowed(); e != nil {
		return e
	}
	d.mu.Lock()
	d.inputs = append(d.inputs, in)
	block, e := d.block, d.inputErr
	d.mu.Unlock()
	select {
	case d.entered <- struct{}{}:
	default:
	}
	if block != nil {
		var stop <-chan struct{}
		if d.ui != nil {
			stop = d.ui.Stopped()
		}
		select {
		case <-block:
		case <-stop: // the real adapter ends a running input by itself on Stop
			return context.Canceled
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return e
}
func (d *fakeControlDesktop) ReleaseAll(context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.released++
	return nil
}
func (d *fakeControlDesktop) Screenshot(context.Context) ([]byte, error) {
	return nil, errors.New("the control runtime uses Capture")
}
func (d *fakeControlDesktop) Do(_ context.Context, a Action) error {
	if e := d.allowed(); e != nil {
		return e
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.did = append(d.did, a)
	return nil
}

func (d *fakeControlDesktop) seen() (inputs []ControlInput, released, early int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.inputs), d.released, d.early
}

// fakeControlUI is the prompt and the bar. While the bar is up, Show only
// changes its text.
type fakeControlUI struct {
	mu        sync.Mutex
	indicator bool
	hotkey    bool
	missing   string
	label     string // what HotkeyLabel answers once the bar is up
	showErr   error
	rising    func() // runs while the first Show brings the bar up
	naming    func() // runs while a later Show changes its text
	checking  func() // runs inside Available
	answer    func(ctx context.Context, p ControlPrompt) (bool, error)
	excluded  bool

	asked  []ControlPrompt
	shown  []ControlBanner
	up     bool
	hidden int
	stop   chan struct{}
	why    string
	log    []string // show, hide, in order
}

func newFakeControlUI() *fakeControlUI {
	return &fakeControlUI{indicator: true, hotkey: true, label: "Ctrl+Alt+Shift+Esc", excluded: true,
		answer: func(context.Context, ControlPrompt) (bool, error) { return true, nil }}
}
func (u *fakeControlUI) visible() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.up
}
func (u *fakeControlUI) Available() (bool, bool, string) {
	if u.checking != nil {
		u.checking()
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.indicator, u.hotkey, u.missing
}
func (u *fakeControlUI) Ask(ctx context.Context, p ControlPrompt) (bool, error) {
	u.mu.Lock()
	u.asked = append(u.asked, p)
	answer := u.answer
	u.mu.Unlock()
	return answer(ctx, p)
}
func (u *fakeControlUI) Show(b ControlBanner) error {
	u.mu.Lock()
	hook := u.naming
	if !u.up {
		hook = u.rising
	}
	if hook != nil {
		u.mu.Unlock()
		hook()
		u.mu.Lock()
	}
	defer u.mu.Unlock()
	if u.showErr != nil {
		return u.showErr
	}
	if u.up && u.why != "" {
		return errors.New("the bar has been stopped")
	}
	if !u.up {
		u.up, u.why, u.stop = true, "", make(chan struct{})
		u.log = append(u.log, "show")
	}
	u.shown = append(u.shown, b)
	return nil
}
func (u *fakeControlUI) Hide() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.up = false
	u.hidden++
	u.log = append(u.log, "hide")
}
func (u *fakeControlUI) Stopped() <-chan struct{} {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.stop
}
func (u *fakeControlUI) StopReason() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.why
}
func (u *fakeControlUI) HotkeyLabel() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.up {
		return ""
	}
	return u.label
}
func (u *fakeControlUI) ExcludedFromCapture() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.excluded
}

// press ends the session at the computer: button, hotkey or indicator_lost.
func (u *fakeControlUI) press(why string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.why = why
	close(u.stop)
}
func (u *fakeControlUI) counts() (asked, shown, hidden int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.asked), len(u.shown), u.hidden
}

// fakeControlGateway speaks the wire of the agent side and nothing else. It
// holds a sync while a session is pending or live, like the real one.
type fakeControlGateway struct {
	srv *httptest.Server

	mu       sync.Mutex
	status   int // of the sync route
	disabled bool
	extra    map[string]any // more fields of every sync answer
	stop     []string
	cancel   []string
	noAck    bool
	hold     time.Duration
	wake     chan struct{}
	states   []ControlAgentState
	vision   []string // answers of the model, in order
	hang     bool     // the model does not answer
	asked    []map[string]any
	keys     []string // bearer of each vision call
	frames   []map[string]any
}

func newFakeControlGateway(t *testing.T) *fakeControlGateway {
	g := &fakeControlGateway{status: 200, hold: 300 * time.Millisecond, wake: make(chan struct{})}
	g.srv = httptest.NewServer(http.HandlerFunc(g.serve))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *fakeControlGateway) serve(w http.ResponseWriter, r *http.Request) {
	reply := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if v != nil {
			_ = json.NewEncoder(w).Encode(v)
		}
	}
	switch {
	case r.URL.Path == pathAgentControlSync:
		var s ControlAgentState
		_ = json.NewDecoder(r.Body).Decode(&s)
		g.mu.Lock()
		g.states = append(g.states, s)
		if g.status == 200 && !g.disabled && (s.Lease != nil || s.Pending != "") && len(s.Ended) == 0 && len(g.stop)+len(g.cancel) == 0 {
			wake, hold := g.wake, g.hold
			g.mu.Unlock()
			select {
			case <-wake:
			case <-time.After(hold):
			case <-r.Context().Done():
			}
			g.mu.Lock()
		}
		if g.status != 200 {
			defer g.mu.Unlock()
			reply(g.status, map[string]string{"error": "x"})
			return
		}
		out := map[string]any{"enabled": !g.disabled, "stop": g.stop, "cancel_jobs": g.cancel, "retry_after": 1}
		g.stop, g.cancel = nil, nil
		if !g.noAck {
			var ack []string
			for _, e := range s.Ended {
				ack = append(ack, e.SessionID)
			}
			out["ack"] = ack
		}
		for k, v := range g.extra {
			out[k] = v
		}
		g.mu.Unlock()
		reply(200, out)
	case strings.HasPrefix(r.URL.Path, pathAgentControlFrame):
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		in["job"] = strings.TrimPrefix(r.URL.Path, pathAgentControlFrame)
		g.mu.Lock()
		g.frames = append(g.frames, in)
		g.mu.Unlock()
		w.WriteHeader(204)
	case strings.HasPrefix(r.URL.Path, pathAgentVision):
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		g.mu.Lock()
		g.asked = append(g.asked, in)
		g.keys = append(g.keys, r.URL.Path+" "+bearer(r))
		n, hang := len(g.asked), g.hang
		answer := `{"action":"done","text":"nothing more to do"}`
		if n <= len(g.vision) {
			answer = g.vision[n-1]
		}
		g.mu.Unlock()
		if hang {
			select {
			case <-r.Context().Done():
			case <-time.After(20 * time.Second):
			}
			return
		}
		reply(200, map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": answer}}}})
	default:
		reply(404, map[string]string{"error": "not found"})
	}
}

// tell gives the next sync answer something to say.
func (g *fakeControlGateway) tell(f func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	f()
	close(g.wake)
	g.wake = make(chan struct{})
}
func (g *fakeControlGateway) synced() []ControlAgentState {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.states)
}
func (g *fakeControlGateway) reported(reason, session string) bool {
	return slices.ContainsFunc(g.synced(), func(s ControlAgentState) bool {
		return slices.ContainsFunc(s.Ended, func(e ControlEnded) bool { return e.Reason == reason && e.SessionID == session })
	})
}

// fakeControlRig is one agent with everything around it replaced.
type fakeControlRig struct {
	t    *testing.T
	path string
	cfg  Config
	gw   *fakeControlGateway
	ui   *fakeControlUI
	desk *fakeControlDesktop
	rt   *controlRuntime
	ctx  context.Context // of the agent, with the runtime
	exit context.CancelFunc
	jobs int
}

const fakeControlToken = "fake-device-token-fake-device-token"

// fakeControlHome sends every file of Nabu Commander into a temporary folder.
func fakeControlHome(t *testing.T) (root string) {
	dir := t.TempDir()
	for _, name := range []string{"APPDATA", "XDG_CONFIG_HOME", "HOME"} {
		t.Setenv(name, dir)
	}
	t.Setenv("NABU_HUD_LANG", "en")
	root, e := os.UserConfigDir()
	if e != nil || !strings.HasPrefix(root, dir) {
		t.Fatalf("the configuration folder %q is not a temporary one (%v)", root, e)
	}
	return filepath.Join(root, "NabuCommander")
}

func fakeControlConfig(t *testing.T, path, mode string, more map[string]any) {
	t.Helper()
	file := map[string]any{"server": "http://127.0.0.1:1", "device_id": "dev1", "token": fakeControlToken}
	if mode != "" {
		file["control"] = map[string]any{"mode": mode}
	}
	for k, v := range more {
		file[k] = v
	}
	b, _ := json.MarshalIndent(file, "", "  ")
	if e := os.WriteFile(path, b, 0o600); e != nil {
		t.Fatal(e)
	}
	fakeControlConfirm(t, path)
}

// fakeControlConfirm makes the mode of a configuration count, like the control command does.
func fakeControlConfirm(t *testing.T, path string) {
	t.Helper()
	if root, e := os.UserConfigDir(); e != nil || !strings.HasPrefix(root, os.TempDir()) {
		t.Fatalf("call fakeControlHome first: %q is not a temporary folder (%v)", root, e)
	}
	b, _ := os.ReadFile(path)
	var cfg Config
	if json.Unmarshal(b, &cfg) != nil {
		return
	}
	if e := controlConfirm(cfg.DeviceID, controlCLISettings(cfg).Mode); e != nil {
		t.Fatal(e)
	}
}

// fakeControlEdit changes the mode in the file the way an editor does.
func fakeControlEdit(t *testing.T, path, mode string) {
	t.Helper()
	b, e := os.ReadFile(path)
	file := map[string]any{}
	if e == nil {
		e = json.Unmarshal(b, &file)
	}
	if e != nil {
		t.Fatal(e)
	}
	file["control"] = map[string]any{"mode": mode}
	b, _ = json.Marshal(file)
	if e := os.WriteFile(path, b, 0o600); e != nil {
		t.Fatal(e)
	}
}

// fakeControlMarker is another agent of this person that has a session.
func fakeControlMarker(t *testing.T) *os.File {
	t.Helper()
	f, e := controlLeaseMarkerTake()
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

// fakeControlSet changes a variable of the package for one test.
func fakeControlSet[T any](t *testing.T, p *T, v T) {
	old := *p
	*p = v
	t.Cleanup(func() { *p = old })
}

func newFakeControlRig(t *testing.T, mode string, more map[string]any, prepare ...func(*fakeControlRig)) *fakeControlRig {
	t.Helper()
	fakeControlHome(t)
	r := &fakeControlRig{t: t, path: filepath.Join(t.TempDir(), "agent.json"), gw: newFakeControlGateway(t), ui: newFakeControlUI()}
	r.desk = newFakeControlDesktop(r.ui)
	if more == nil {
		more = map[string]any{}
	}
	more["server"] = r.gw.srv.URL
	fakeControlConfig(t, r.path, mode, more)
	b, _ := os.ReadFile(r.path)
	if e := json.Unmarshal(b, &r.cfg); e != nil {
		t.Fatal(e)
	}
	fakeControlSet(t, &controlLeaseWatch, 25*time.Millisecond)
	fakeControlSet(t, &controlLeaseSettle, time.Millisecond)
	fakeControlSet(t, &controlLeasePace, time.Millisecond)
	// The defaults are the real screen and the real approval box. Every runtime of
	// these tests is started by this function or by restart, so none meets them.
	fakeControlSet(t, &controlDesktopFactory, func() ControlDesktop { return r.desk })
	fakeControlSet(t, &controlUIFactory, func(string) ControlUI { return r.ui })
	for _, f := range prepare {
		f(r)
	}
	r.restart()
	return r
}

// restart ends the agent, if there is one, and starts it again with the fakes.
func (r *fakeControlRig) restart() {
	r.t.Helper()
	if r.rt != nil {
		r.rt.close()
	}
	c, e := newClient(r.cfg.Server, r.cfg.DeviceID, r.cfg.Token)
	if e != nil {
		r.t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.exit = cancel
	rt := startControlRuntime(ctx, r.path, r.cfg, c)
	r.rt, r.ctx = rt, context.WithValue(ctx, controlRuntimeKey{}, rt)
	r.t.Cleanup(func() { rt.close(); cancel() }) // before the factories are put back
}

// run carries out one job the way agent() does.
func (r *fakeControlRig) run(op string, request any) Result {
	r.jobs++
	return r.runAs(fmt.Sprintf("job%d", r.jobs), op, request)
}
func (r *fakeControlRig) runAs(id, op string, request any) Result {
	b, _ := json.Marshal(request)
	return execute(r.ctx, &Job{ID: id, DeviceID: "dev1", Operation: op, Data: base64.StdEncoding.EncodeToString(b), Created: time.Now()}, r.cfg)
}
func (r *fakeControlRig) start(id string) (Result, ControlSessionGrant) {
	r.t.Helper()
	res := r.run(opControlSession, ControlSessionRequest{SessionID: id, DeviceID: "dev1", Minutes: 5, Client: "pat:abc", Purpose: "tidy up", FirstShot: true})
	return res, fakeControlRead[ControlSessionGrant](r.t, res)
}

// live starts a session that has to begin.
func (r *fakeControlRig) live(id string) ControlSessionGrant {
	r.t.Helper()
	res, g := r.start(id)
	if res.ExitCode != 0 || res.Error != "" || !g.Granted {
		r.t.Fatalf("no session: %+v %+v", res, g)
	}
	return g
}
func (r *fakeControlRig) step(q ControlStepRequest) (Result, ControlStepResult) {
	r.t.Helper()
	q.DeviceID = cmpOrFakeControl(q.DeviceID, "dev1")
	res := r.run(opControlStep, q)
	return res, fakeControlRead[ControlStepResult](r.t, res)
}
func (r *fakeControlRig) click(id string) ControlStepRequest {
	return ControlStepRequest{SessionID: id, DeviceID: "dev1", Kind: "click", X: fakeControlInt(640), Y: fakeControlInt(360)}
}
func cmpOrFakeControl(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
func fakeControlInt(n int) *int { return &n }
func fakeControlRead[T any](t *testing.T, r Result) (v T) {
	t.Helper()
	if r.Stderr != "" || len(r.Stdout) > 16<<10 {
		t.Fatalf("the gateway would refuse this result: %q, %d bytes", r.Stderr, len(r.Stdout))
	}
	if e := json.Unmarshal([]byte(r.Stdout), &v); e != nil {
		t.Fatalf("result %q: %v", r.Stdout, e)
	}
	return v
}

// log returns the lines of the local control log and checks their chain.
func (r *fakeControlRig) log() []ControlAuditEntry {
	r.t.Helper()
	return fakeControlLog(r.t)
}
func fakeControlLog(t *testing.T) (out []ControlAuditEntry) {
	t.Helper()
	root, e := controlAuditHome("dev1")
	if e != nil {
		t.Fatal(e)
	}
	lines, _, broken, e := controlAuditTail(filepath.Join(root, "audit", "dev1"), 1<<20)
	if e != nil || broken != 0 {
		t.Fatalf("log: broken at %d, %v", broken, e)
	}
	for _, line := range lines {
		var x ControlAuditEntry
		if e := json.Unmarshal([]byte(line), &x); e != nil {
			t.Fatal(e)
		}
		out = append(out, x)
	}
	return out
}
func fakeControlFind(es []ControlAuditEntry, event string) (out []ControlAuditEntry) {
	for _, e := range es {
		if e.Event == event {
			out = append(out, e)
		}
	}
	return out
}

// until waits for something another goroutine does. The computer may be busy,
// so the limit is generous; nothing here depends on how long it takes.
func (r *fakeControlRig) until(what string, f func() bool) {
	r.t.Helper()
	for end := time.Now().Add(30 * time.Second); !f(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			r.t.Fatal("never happened: " + what)
		}
	}
}

// gone waits until the session has ended and left the screen.
func (r *fakeControlRig) gone() {
	r.t.Helper()
	r.until("the end of the session", func() bool {
		r.rt.mu.Lock()
		defer r.rt.mu.Unlock()
		return r.rt.lease == nil
	})
}
