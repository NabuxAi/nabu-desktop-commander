package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// Both halves of remote control together: the real gateway behind HTTP and the
// real runtime of the device. Only the screen, the bar and the model are fakes.
// Every call of an AI goes through POST /mcp with a personal access token.

const jointDevice = "dev1" // the id fakeControlConfig writes

type jointRig struct {
	*fakeControlRig // the device; its gw is not used
	g               *Gateway
	srv             *httptest.Server
	full, read, bob string // access tokens: every scope, reading only, somebody else's
	fullID          string
}

// jointStart is a gateway and an agent of the same owner, both running.
func jointStart(t *testing.T, mode string) *jointRig {
	t.Helper()
	return jointStartOn(t, mode, true, nil)
}

// jointStartOn can leave the feature out of the gateway and put another screen in front of the fake one.
func jointStartOn(t *testing.T, mode string, control bool, screen func(*fakeControlDesktop) ControlDesktop) *jointRig {
	t.Helper()
	g := controlTestGateway(t)
	t.Setenv("NABU_CLOUD_MCP_MODE", "public")
	if !control {
		t.Setenv(envCloudControl, "")
	}
	fakeControlHome(t)
	now := time.Now()
	r := &jointRig{fakeControlRig: &fakeControlRig{t: t, path: filepath.Join(t.TempDir(), "agent.json"), ui: newFakeControlUI()}, g: g}
	r.desk = newFakeControlDesktop(r.ui)
	add := func(owner string, scopes ...string) (string, string) {
		plain, rec := newAccessToken(owner, "joint", scopes, nil, now)
		if g.state.AccessTokens == nil {
			g.state.AccessTokens = map[string]*AccessToken{}
		}
		g.state.AccessTokens[rec.ID] = rec
		return plain, rec.ID
	}
	r.full, r.fullID = add("alice", capRead, capAct, capControl)
	r.read, _ = add("alice", capRead)
	r.bob, _ = add("bob", capRead, capAct, capControl)
	g.state.Devices[jointDevice] = &Device{ID: jointDevice, Name: "Desk", Owner: "alice", OS: runtime.GOOS, TokenHash: hash(fakeControlToken), LastSeen: now.UTC()}
	r.srv = httptest.NewServer(g.routes())
	t.Cleanup(r.srv.Close)

	fakeControlConfig(t, r.path, mode, map[string]any{"server": r.srv.URL})
	b, _ := os.ReadFile(r.path)
	if e := json.Unmarshal(b, &r.cfg); e != nil {
		t.Fatal(e)
	}
	fakeControlSet(t, &controlLeaseWatch, 25*time.Millisecond)
	fakeControlSet(t, &controlLeaseSettle, time.Millisecond)
	fakeControlSet(t, &controlLeasePace, time.Millisecond)
	fakeControlSet(t, &controlDesktopFactory, func() ControlDesktop {
		if screen != nil {
			return screen(r.desk)
		}
		return r.desk
	})
	fakeControlSet(t, &controlUIFactory, func(string) ControlUI { return r.ui })
	r.restart()

	done := make(chan struct{})
	t.Cleanup(func() { r.exit(); <-done })
	go func() { defer close(done); r.agentLoop() }()
	if control {
		controlTestUntil(t, g, "the first report of the device", func() bool { return g.state.Devices[jointDevice].Control != nil })
	}
	return r
}

// agentLoop takes jobs and delivers results the way agent() does.
func (r *jointRig) agentLoop() {
	for r.ctx.Err() == nil {
		var j *Job
		if e := r.rt.client.call(r.ctx, "POST", "/v1/agent/poll", nil, &j); e != nil || j == nil {
			sleep(r.ctx, 5*time.Millisecond)
			continue
		}
		res := execute(r.ctx, j, r.cfg)
		for r.ctx.Err() == nil {
			e := r.rt.client.call(r.ctx, "POST", "/v1/agent/result/"+url.PathEscape(j.ID), res, nil)
			if e == nil || strings.HasPrefix(e.Error(), "HTTP 4") {
				break
			}
			sleep(r.ctx, 5*time.Millisecond)
		}
	}
}

// rpc is one request of an AI client.
func (r *jointRig) rpc(token, method string, params any) (status int, result json.RawMessage) {
	r.t.Helper()
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	req, _ := http.NewRequest("POST", r.srv.URL+"/mcp", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, e := http.DefaultClient.Do(req)
	if e != nil {
		r.t.Fatal(e)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var out struct{ Result json.RawMessage }
	_ = json.Unmarshal(raw, &out)
	return res.StatusCode, out.Result
}

type jointAnswer struct {
	status  int
	isError bool
	types   []string
	text    map[string]any
	raw     string
	image   []byte
}

func (a jointAnswer) str(key string) string { s, _ := a.text[key].(string); return s }

func (r *jointRig) tool(token, name string, args map[string]any) (a jointAnswer) {
	r.t.Helper()
	status, raw := r.rpc(token, "tools/call", map[string]any{"name": name, "arguments": args})
	a.status = status
	var x struct {
		IsError bool
		Content []struct{ Type, Text, Data string }
	}
	_ = json.Unmarshal(raw, &x)
	a.isError = x.IsError
	for _, c := range x.Content {
		a.types = append(a.types, c.Type)
		if c.Type == "text" {
			a.raw = c.Text
			_ = json.Unmarshal([]byte(c.Text), &a.text)
		} else {
			a.image, _ = base64.StdEncoding.DecodeString(c.Data)
		}
	}
	return a
}

func (r *jointRig) session(action string) jointAnswer {
	r.t.Helper()
	return r.tool(r.full, toolControlSession, map[string]any{"action": action, "device_id": jointDevice, "purpose": "joint test"})
}

func (r *jointRig) computer(action string, more map[string]any) jointAnswer {
	r.t.Helper()
	args := map[string]any{"device_id": jointDevice, "action": action}
	for k, v := range more {
		args[k] = v
	}
	return r.tool(r.full, toolComputer, args)
}

// begin starts a session that has to become live and returns its id.
func (r *jointRig) begin() string {
	r.t.Helper()
	a := r.session("start")
	if a.isError || a.str("status") != "active" || a.str("session_id") == "" {
		r.t.Fatalf("no session: %d %s", a.status, a.raw)
	}
	return a.str("session_id")
}

// ended waits until both sides agree that the session is over.
func (r *jointRig) ended(id string, reasons ...string) {
	r.t.Helper()
	controlTestUntil(r.t, r.g, "the end at the gateway", func() bool { return r.g.state.ControlSessions[id].Status == "ended" })
	r.gone()
	r.g.mu.Lock()
	reason := r.g.state.ControlSessions[id].Reason
	r.g.mu.Unlock()
	if !slices.Contains(reasons, reason) {
		r.t.Fatalf("the gateway says %q, want one of %q", reason, reasons)
	}
	if _, _, hidden := r.ui.counts(); hidden != 1 || r.ui.visible() {
		r.t.Fatalf("the bar was hidden %d times, visible %v", hidden, r.ui.visible())
	}
	if _, released, _ := r.desk.seen(); released == 0 {
		r.t.Fatal("keys and buttons were not released")
	}
}

func (r *jointRig) noInput() {
	r.t.Helper()
	if inputs, _, early := r.desk.seen(); len(inputs) != 0 || early != 0 {
		r.t.Fatalf("the screen was touched: %+v, %d without a bar", inputs, early)
	}
}

func TestJointSessionStepFrame(t *testing.T) {
	r := jointStart(t, controlModeUnattended)
	id := r.begin()
	r.session("stop")
	r.ended(id, "stopped_by_owner")
	// The answer to start is complete, however fast the sync of the device was.
	first := r.session("start")
	if first.str("status") != "active" || !slices.Equal(first.types, []string{"text", "image"}) || first.str("stop_hotkey") != "Ctrl+Alt+Shift+Esc" {
		t.Fatalf("%v %s", first.types, first.raw)
	}
	id = first.str("session_id")
	shot := r.computer("screenshot", nil)
	if shot.isError || !slices.Equal(shot.types, []string{"text", "image"}) || !bytes.HasPrefix(shot.image, []byte{0xff, 0xd8}) {
		t.Fatalf("%d %v %s", shot.status, shot.types, shot.raw)
	}
	picture := shot.text["image"].(map[string]any)
	w, h := picture["width"].(float64), picture["height"].(float64)
	if w != 1280 || h != 720 {
		t.Fatalf("picture %v x %v", w, h)
	}
	a := r.computer("click", map[string]any{"x": int(w / 4), "y": int(h / 2)})
	if a.isError || a.text["ok"] != true || !slices.Equal(a.types, []string{"text", "image"}) {
		t.Fatalf("%v %s", a.types, a.raw)
	}
	inputs, _, early := r.desk.seen()
	if len(inputs) != 1 || early != 0 {
		t.Fatalf("%+v %d", inputs, early)
	}
	// A quarter of 1920 and half of 1080, give or take the middle of a pixel.
	if in := inputs[0]; in.Kind != "click" || in.Button != "left" || in.Count != 1 || in.X < 479 || in.X > 481 || in.Y < 539 || in.Y > 541 {
		t.Fatalf("%+v", in)
	}
	if asked, _, _ := r.ui.counts(); asked != 0 {
		t.Fatal("unattended mode asked")
	}
	if a = r.session("status"); a.str("status") != "active" || a.str("session_id") != id || a.str("stop_hotkey") != "Ctrl+Alt+Shift+Esc" {
		t.Fatal(a.raw)
	}
	log := fakeControlFind(r.log(), "session_granted")
	if len(log) != 2 || log[0].Client != "pat:"+r.fullID {
		t.Fatalf("%+v", log)
	}
}

func TestJointAskConsentDeniedAndGranted(t *testing.T) {
	r := jointStart(t, controlModeAsk)
	fakeControlSet(t, &controlSyncWait, 50*time.Millisecond)
	fakeControlSet(t, &controlSyncHold, 50*time.Millisecond)
	press := make(chan bool)
	r.ui.answer = func(ctx context.Context, p ControlPrompt) (bool, error) {
		if p.Client != "pat:"+r.fullID || p.Purpose != "joint test" || p.Minutes < 1 {
			t.Errorf("the prompt says %+v", p)
		}
		select {
		case yes := <-press:
			return yes, nil
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}
	for _, x := range []struct {
		yes  bool
		want string
	}{{false, "ended"}, {true, "active"}} {
		a := r.session("start")
		if a.isError || a.str("status") != "pending_consent" {
			t.Fatal(a.raw)
		}
		if step := r.computer("screenshot", nil); !step.isError || step.str("error") != "pending_consent" {
			t.Fatal(step.raw)
		}
		r.noInput()
		press <- x.yes
		r.until(x.want, func() bool { a = r.session("status"); return a.str("status") != "pending_consent" })
		if a.str("status") != x.want || !x.yes && a.str("reason") != "denied" {
			t.Fatal(a.raw)
		}
		if !x.yes {
			r.gone()
			if _, shown, _ := r.ui.counts(); shown != 0 {
				t.Fatal("a denied session showed the bar")
			}
		}
	}
	if a := r.computer("key", map[string]any{"keys": "enter"}); a.isError {
		t.Fatal(a.raw)
	}
}

func TestJointThreeChecksIndependent(t *testing.T) {
	refused := func(t *testing.T, a jointAnswer, code string) {
		t.Helper()
		if a.status == 200 && !a.isError || code != "" && a.str("error") != code {
			t.Fatalf("%d, want %q: %s", a.status, code, a.raw)
		}
	}
	key := map[string]any{"device_id": jointDevice, "action": "key", "keys": "enter"}
	start := map[string]any{"device_id": jointDevice, "action": "start"}
	t.Run("token", func(t *testing.T) {
		r := jointStart(t, controlModeUnattended)
		r.begin() // it is live, and it still is not theirs
		refused(t, r.tool(r.bob, toolComputer, key), "not_found")
		refused(t, r.tool(r.bob, toolControlSession, start), "not_found")
		refused(t, r.tool(r.read, toolComputer, key), "")
		refused(t, r.tool(r.read, toolControlSession, map[string]any{"device_id": jointDevice, "action": "stop"}), "")
		refused(t, r.tool("", toolComputer, key), "")
		r.noInput()
		if a := r.session("status"); a.str("status") != "active" {
			t.Fatal("somebody else ended the session: " + a.raw)
		}
	})
	t.Run("mode", func(t *testing.T) {
		r := jointStart(t, controlModeOff)
		refused(t, r.session("start"), "control_off")
		refused(t, r.computer("key", map[string]any{"keys": "enter"}), "")
		r.noInput()
		if asked, shown, _ := r.ui.counts(); asked+shown != 0 {
			t.Fatal("something was shown")
		}
	})
	t.Run("session", func(t *testing.T) {
		r := jointStart(t, controlModeUnattended)
		refused(t, r.computer("key", map[string]any{"keys": "enter"}), "no_session")
		r.noInput()
	})
}

func TestJointDeviceRefusesForgedStep(t *testing.T) {
	r := jointStart(t, controlModeUnattended)
	forge := func(id, session string) *Job {
		b, _ := json.Marshal(ControlStepRequest{SessionID: session, DeviceID: jointDevice, Kind: "key", Keys: "enter"})
		return &Job{ID: id, DeviceID: jointDevice, Operation: opControlStep, Status: "queued", Timeout: 30, Created: time.Now().UTC(), Data: base64.StdEncoding.EncodeToString(b)}
	}
	check := func(name, session, code string) {
		t.Helper()
		j := forge("forged-"+name, session)
		r.g.mu.Lock()
		r.g.state.Jobs[j.ID] = j
		r.g.signal()
		r.g.mu.Unlock()
		time.Sleep(200 * time.Millisecond) // the loop of the device asks for work all the time
		r.g.mu.Lock()
		started := !j.Started.IsZero()
		r.g.mu.Unlock()
		if started {
			t.Errorf("%s: the gateway handed the job out", name)
		}
		// And if it had: the device decides for itself.
		if res := executeControl(r.ctx, forge("direct-"+name, session), r.cfg); res.ExitCode == 0 || res.Error != code {
			t.Errorf("%s: %+v", name, res)
		}
	}
	check("nothing-live", "made-up", "no_session")
	id := r.begin()
	check("other-session", "made-up", "no_session")
	r.noInput()
	if a := r.session("stop"); a.isError {
		t.Fatal(a.raw)
	}
	r.ended(id, "stopped_by_owner")
	check("over", id, "stopped")
	r.noInput()
}

func TestJointRevokedTokenEndsSession(t *testing.T) {
	r := jointStart(t, controlModeUnattended)
	id := r.begin()
	if w := controlTestWeb(r.g, "alice", "DELETE", "/v1/workspace/tokens/"+r.fullID, nil); w.Code/100 != 2 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if a := r.computer("screenshot", nil); a.status != 401 {
		t.Fatalf("%d %s", a.status, a.raw)
	}
	r.ended(id, "stopped_by_owner")
	r.noInput()
}

func TestJointModeOffEndsSession(t *testing.T) {
	r := jointStart(t, controlModeUnattended)
	id := r.begin()
	if e := saveControlMode(r.path, controlModeOff, time.Now()); e != nil {
		t.Fatal(e)
	}
	r.ended(id, "control_disabled")
	r.until("the new mode at the gateway", func() bool { return r.session("start").str("error") == "control_off" })
	r.noInput()
}

func TestJointStopFromEitherSide(t *testing.T) {
	for name, x := range map[string]struct {
		stop   func(r *jointRig, id string)
		reason string
	}{
		"button": {func(r *jointRig, _ string) { r.ui.press("button") }, "stopped_on_device"},
		"hotkey": {func(r *jointRig, _ string) { r.ui.press("hotkey") }, "stopped_on_device"},
		"tool": {func(r *jointRig, _ string) {
			if a := r.session("stop"); a.isError || a.str("status") != "ended" {
				r.t.Error(a.raw)
			}
		}, "stopped_by_owner"},
		"dashboard": {func(r *jointRig, id string) {
			if w := controlTestWeb(r.g, "alice", "POST", "/v1/workspace/control/sessions/"+id+"/stop", map[string]any{}); w.Code != 200 {
				r.t.Errorf("%d %s", w.Code, w.Body)
			}
		}, "stopped_by_owner"},
	} {
		t.Run(name, func(t *testing.T) {
			r := jointStart(t, controlModeUnattended)
			id := r.begin()
			// Stop has to work in the middle of an input too.
			r.desk.mu.Lock()
			r.desk.block = make(chan struct{})
			r.desk.mu.Unlock()
			answer := make(chan jointAnswer, 1)
			go func() { answer <- r.computer("key", map[string]any{"keys": "enter"}) }()
			select {
			case <-r.desk.entered:
			case <-time.After(30 * time.Second):
				t.Fatal("the input never began")
			}
			x.stop(r, id)
			r.ended(id, x.reason)
			if a := <-answer; !a.isError || a.str("error") != "stopped" {
				t.Errorf("the running step: %s", a.raw)
			}
			if a := r.computer("screenshot", nil); !a.isError || a.image != nil {
				t.Errorf("after the stop: %s", a.raw)
			}
		})
	}
}

func TestJointFlagOffAgentHoldsNoLease(t *testing.T) {
	r := jointStartOn(t, controlModeUnattended, false, nil)
	r.until("the answer 404 at the device", func() bool { r.rt.mu.Lock(); defer r.rt.mu.Unlock(); return r.rt.disabled })
	_, raw := r.rpc(r.full, "tools/list", map[string]any{})
	var list struct{ Tools []struct{ Name string } }
	if json.Unmarshal(raw, &list) != nil || len(list.Tools) == 0 {
		t.Fatalf("%s", raw)
	}
	for _, x := range list.Tools {
		if slices.Contains([]string{toolControlSession, toolComputer, toolComputerTask, toolPhone}, x.Name) {
			t.Error("the list offers " + x.Name)
		}
	}
	if a := r.session("start"); a.str("status") == "active" {
		t.Fatal(a.raw)
	}
	res := r.run(opControlSession, ControlSessionRequest{SessionID: "s1", DeviceID: jointDevice, Minutes: 5})
	if res.Error != "control_off" {
		t.Fatalf("%+v", res)
	}
	state, _ := r.rt.state()
	if state.Lease != nil || state.Pending != "" {
		t.Fatalf("%+v", state)
	}
	r.noInput()
}

func TestJointIndicatorNeverHidden(t *testing.T) {
	r := jointStart(t, controlModeUnattended)
	answers := []string{`{"action":"click","x":500,"y":500}`, `{"action":"done","text":"it is done"}`}
	n := 0
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		content := answers[min(n, len(answers)-1)]
		n++
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": content}}}})
	}))
	defer model.Close()
	t.Setenv(envNabuGateURL, model.URL)
	t.Setenv(envNabuGateKey, controlTestKey)
	id := r.begin()
	for _, a := range []jointAnswer{
		r.computer("screenshot", nil),
		r.computer("click", map[string]any{"x": 5, "y": 5}),
		r.computer("type", map[string]any{"text": "سلام"}),
		r.computer("scroll", map[string]any{"x": 5, "y": 5, "direction": "down"}),
		r.computer("wait", map[string]any{"ms": 100}),
	} {
		if a.isError {
			t.Fatal(a.raw)
		}
	}
	a := r.tool(r.full, toolComputerTask, map[string]any{"device_id": jointDevice, "action": "start", "goal": "press the button", "wait_seconds": 25})
	if a.isError || a.str("status") != "done" || !strings.Contains(a.raw, "it is done") {
		t.Fatalf("%d %s", a.status, a.raw)
	}
	if inputs, _, early := r.desk.seen(); len(inputs) != 4 || early != 0 {
		t.Fatalf("%d inputs, %d without a bar", len(inputs), early)
	}
	if _, _, hidden := r.ui.counts(); hidden != 0 || !r.ui.visible() {
		t.Fatalf("hidden %d times during the session", hidden)
	}
	r.session("stop")
	r.ended(id, "stopped_by_owner")
	if !slices.Equal(r.ui.log, []string{"show", "hide"}) {
		t.Fatal(r.ui.log)
	}
}

func TestJointTypedTextNotAtRest(t *testing.T) {
	r := jointStart(t, controlModeUnattended)
	id := r.begin()
	const secret = "correct horse battery staple رمز"
	if a := r.computer("type", map[string]any{"text": secret}); a.isError || strings.Contains(a.raw, secret) {
		t.Fatal(a.raw)
	}
	if inputs, _, _ := r.desk.seen(); len(inputs) != 1 || inputs[0].Text != secret {
		t.Fatalf("%+v", inputs)
	}
	r.session("stop")
	r.ended(id, "stopped_by_owner")
	quoted, _ := json.Marshal(secret)
	needles := []string{"horse battery", strings.Trim(string(quoted), `"`)}
	for shift := range 3 { // the text inside a longer base64 text, at every alignment
		b := base64.StdEncoding.EncodeToString([]byte(strings.Repeat(" ", shift) + "correct horse battery"))
		needles = append(needles, b[4:len(b)-4])
	}
	looked := 0
	root, _ := os.UserConfigDir()
	for _, dir := range []string{filepath.Dir(r.g.path), root} {
		e := filepath.WalkDir(dir, func(p string, d fs.DirEntry, e error) error {
			if e != nil || d.IsDir() {
				return e
			}
			b, e := os.ReadFile(p)
			looked++
			for _, x := range needles {
				if bytes.Contains(b, []byte(x)) {
					t.Errorf("%s holds the typed text (%s)", p, x)
				}
			}
			return e
		})
		if e != nil {
			t.Fatal(e)
		}
	}
	if looked < 2 {
		t.Fatalf("only %d files were there", looked)
	}
	if log := fakeControlFind(r.log(), "action"); len(log) == 0 || log[0].TextLen != len([]rune(secret)) {
		t.Fatalf("%+v", log)
	}
}
