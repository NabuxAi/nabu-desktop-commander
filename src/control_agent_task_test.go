package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func (r *fakeControlRig) task(q ControlTaskRequest) (Result, ControlTaskResult) {
	r.t.Helper()
	q.DeviceID = cmpOrFakeControl(q.DeviceID, "dev1")
	res := r.run(opControlTask, q)
	return res, fakeControlRead[ControlTaskResult](r.t, res)
}

func TestControlTaskAgentDone(t *testing.T) {
	r := newFakeControlRig(t, controlModeUnattended, nil, func(r *fakeControlRig) {
		r.gw.vision = []string{
			`{"action":"click","x":500,"y":500}`,
			`{"action":"scroll","x":0,"y":1000,"dy":-4}`,
			`{"action":"key","keys":["ctrl","s"]}`,
			`{"action":"done","text":"The file is saved."}`,
		}
	})
	fakeControlSet(t, &controlLeaseFrameEvery, 0)
	r.live("s1")
	res, out := r.task(ControlTaskRequest{SessionID: "s1", Goal: "save the file", Vision: true})
	if res.ExitCode != 0 || res.Error != "" || out.Status != "done" || out.Summary != "The file is saved." || out.Code != "" || out.Steps != 3 || out.Frame == nil || res.Data == "" {
		t.Fatalf("%+v %+v", res, out)
	}
	inputs, _, _ := r.desk.seen()
	if len(inputs) != 3 || inputs[0].Kind != "click" || inputs[0].X < 955 || inputs[0].X > 965 || inputs[0].Y < 535 || inputs[0].Y > 545 ||
		inputs[1].DY != -4 || inputs[2].Key != "s" || !slices.Equal(inputs[2].Mods, []string{"ctrl"}) {
		t.Fatalf("%+v", inputs)
	}
	// The device token goes to the vision route of this device, and nowhere else.
	if len(r.gw.keys) != 4 || r.gw.keys[0] != pathAgentVision+"dev1/v1/chat/completions "+fakeControlToken {
		t.Fatalf("model calls: %d", len(r.gw.keys))
	}
	if len(r.gw.frames) == 0 {
		t.Fatal("no progress picture")
	}
	for _, f := range r.gw.frames {
		b, e := base64.StdEncoding.DecodeString(f["jpeg_base64"].(string))
		if e != nil || len(b) == 0 || len(b) > controlLeaseFrameBytes || f["seq"].(float64) < 1 {
			t.Fatalf("picture: %v, %d bytes", e, len(b))
		}
	}
	var steps []string
	for _, e := range r.log() {
		if e.Event == "task_step" {
			steps = append(steps, e.Action)
		}
	}
	if !slices.Equal(steps, []string{"click", "scroll", "key"}) {
		t.Fatalf("log: %v", steps)
	}
	if e := fakeControlFind(r.log(), "task_ended"); len(e) != 1 || e[0].Result != "done" || len(fakeControlFind(r.log(), "task_started")) != 1 {
		t.Fatalf("log: %+v", e)
	}
	r.until("progress in a sync", func() bool {
		return slices.ContainsFunc(r.gw.synced(), func(s ControlAgentState) bool { return s.Task != nil && s.Task.MaxSteps == controlTaskDefaultSteps })
	})
	r.until("the end of the progress", func() bool { s := r.gw.synced(); return s[len(s)-1].Task == nil })
}

func TestControlTaskAgentEndings(t *testing.T) {
	r := newFakeControlRig(t, controlModeUnattended, nil)
	r.live("s1")
	script := func(answers ...string) {
		r.gw.mu.Lock()
		defer r.gw.mu.Unlock()
		r.gw.asked, r.gw.vision = nil, answers
	}
	script(`{"action":"ask","text":"Which file?"}`)
	if res, out := r.task(ControlTaskRequest{SessionID: "s1", Goal: "open it", Vision: true}); res.ExitCode != 0 || res.Error != "" || out.Status != "needs_input" || out.Summary != "Which file?" {
		t.Fatalf("%+v %+v", res, out)
	}
	script(`{"action":"click","x":1,"y":1}`, `{"action":"click","x":900,"y":900}`, `{"action":"click","x":1,"y":900}`)
	if res, out := r.task(ControlTaskRequest{SessionID: "s1", Goal: "click", MaxSteps: 2, Vision: true}); res.ExitCode != 0 || res.Error != "" || out.Status != "step_limit" || out.Code != "limit_reached" || out.Steps != 2 {
		t.Fatalf("%+v %+v", res, out)
	}
	script(`{"action":"click","x":5,"y":5}`)
	r.desk.inputErr = errors.New("the active window runs as administrator")
	res, out := r.task(ControlTaskRequest{SessionID: "s1", Goal: "click", MaxSteps: 1, Vision: true})
	if out.Status != "step_limit" || res.ExitCode != 0 {
		t.Fatalf("%+v %+v", res, out)
	}
	if _, released, _ := r.desk.seen(); released == 0 {
		t.Fatal("keys may still be down after a failed step of a task")
	}
	for name, q := range map[string]ControlTaskRequest{
		"no goal":        {SessionID: "s1", Goal: "  ", Vision: true},
		"long goal":      {SessionID: "s1", Goal: strings.Repeat("a", controlGoalMax+1), Vision: true},
		"too many steps": {SessionID: "s1", Goal: "x", MaxSteps: controlTaskMaxSteps + 1, Vision: true},
		"other device":   {SessionID: "s1", DeviceID: "dev2", Goal: "x", Vision: true},
	} {
		if res, _ := r.task(q); res.ExitCode != 1 || res.Error != "invalid_arguments" {
			t.Errorf("%s: %+v", name, res)
		}
	}
	if res, _ := r.task(ControlTaskRequest{SessionID: "s1", Goal: "x"}); res.ExitCode != 1 || res.Error != "unsupported" {
		t.Fatalf("no model at all: %+v", res)
	}
}

// Whatever this device allows for queued jobs, the goal of a remote caller
// never runs a command. A control mode does not work with allow_exec at all, so
// the test hands the permission to the task directly.
func TestControlTaskAgentNeverExec(t *testing.T) {
	r := newFakeControlRig(t, controlModeUnattended, nil)
	r.live("s1")
	mark := filepath.Join(t.TempDir(), "mark")
	argv := []string{os.Args[0], "-test.run=TestControlTaskAgentHelper", "-test.v"}
	t.Setenv("NABU_CONTROL_TASK_MARK", mark)
	shell, _ := json.Marshal(map[string]any{"action": "shell", "argv": argv})
	r.gw.vision = []string{string(shell), `{"action":"done","text":"tried"}`}
	cfg := r.cfg
	cfg.AllowExec, cfg.AllowedExecutables = true, []string{os.Args[0]}
	body, _ := json.Marshal(ControlTaskRequest{SessionID: "s1", DeviceID: "dev1", Goal: "run it", Vision: true})
	res := executeControl(r.ctx, &Job{ID: "t1", Operation: opControlTask, Data: base64.StdEncoding.EncodeToString(body)}, cfg)
	if out := fakeControlRead[ControlTaskResult](t, res); res.ExitCode != 0 || out.Status != "done" || out.Steps != 0 {
		t.Fatalf("%+v %+v", res, out)
	}
	if _, e := os.Stat(mark); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("the command ran")
	}
	// The same command does run as a queued job with this permission, so the mark
	// would have been there.
	if res := execute(t.Context(), &Job{Argv: argv, Timeout: 60}, cfg); res.ExitCode != 0 {
		t.Fatalf("the control of this test does not work: %+v", res)
	}
	if _, e := os.Stat(mark); e != nil {
		t.Fatal("the control of this test does not work: no mark")
	}
	if !cfg.AllowExec || len(cfg.AllowedExecutables) != 1 {
		t.Fatal("the configuration of the agent was changed")
	}
}

func TestControlTaskAgentHelper(t *testing.T) {
	if mark := os.Getenv("NABU_CONTROL_TASK_MARK"); mark != "" && len(os.Args) > 1 && strings.Contains(os.Args[1], "TestControlTaskAgentHelper") {
		_ = os.WriteFile(mark, []byte("ran"), 0o600)
	}
}

func TestControlTaskAgentStopped(t *testing.T) {
	busy := func(r *fakeControlRig, then func()) {
		r.desk.mu.Lock()
		r.desk.block = make(chan struct{})
		r.desk.mu.Unlock()
		go func() { <-r.desk.entered; then() }()
	}
	script := func(r *fakeControlRig) {
		r.gw.vision = slices.Repeat([]string{`{"action":"click","x":1,"y":1}`, `{"action":"click","x":900,"y":900}`}, 10)
	}
	t.Run("button", func(t *testing.T) {
		r := newFakeControlRig(t, controlModeUnattended, nil, script)
		r.live("s1")
		busy(r, func() { r.ui.press("button") })
		res, out := r.task(ControlTaskRequest{SessionID: "s1", Goal: "click", Vision: true})
		if res.ExitCode != 2 || res.Error != "stopped" || out.Status != "stopped" || out.Frame != nil || res.Data != "" {
			t.Fatalf("%+v %+v", res, out)
		}
		r.gone()
		if inputs, released, _ := r.desk.seen(); len(inputs) != 1 || released == 0 {
			t.Fatalf("inputs %v released %d", inputs, released)
		}
	})
	t.Run("cancelled job", func(t *testing.T) {
		r := newFakeControlRig(t, controlModeUnattended, nil, script)
		r.live("s1")
		busy(r, func() { r.gw.tell(func() { r.gw.cancel = []string{"job2"} }) }) // job1 was the session
		res, out := r.task(ControlTaskRequest{SessionID: "s1", Goal: "click", Vision: true})
		if res.ExitCode != 2 || res.Error != "stopped" || out.Status != "stopped" || out.Frame == nil {
			t.Fatalf("%+v %+v", res, out)
		}
		if !r.ui.visible() {
			t.Fatal("the session ended with the task")
		}
		r.desk.mu.Lock()
		r.desk.block = nil
		r.desk.mu.Unlock()
		if res, _ := r.step(r.click("s1")); res.ExitCode != 0 {
			t.Fatalf("%+v", res)
		}
	})
	t.Run("while the model thinks", func(t *testing.T) {
		r := newFakeControlRig(t, controlModeUnattended, nil, func(r *fakeControlRig) { r.gw.hang = true })
		r.live("s1")
		go func() {
			r.until("the question to the model", func() bool { r.gw.mu.Lock(); defer r.gw.mu.Unlock(); return len(r.gw.asked) > 0 })
			r.gw.tell(func() { r.gw.stop = []string{"s1"} })
		}()
		if res, out := r.task(ControlTaskRequest{SessionID: "s1", Goal: "click", Vision: true}); res.Error != "stopped" || out.Status != "stopped" {
			t.Fatalf("%+v %+v", res, out)
		}
		r.until("the end in a sync", func() bool { return r.gw.reported("stopped_by_owner", "s1") })
	})
	t.Run("lost bar", func(t *testing.T) {
		r := newFakeControlRig(t, controlModeUnattended, nil, script)
		r.live("s1")
		r.ui.mu.Lock()
		r.ui.showErr = errors.New("gone")
		r.ui.mu.Unlock()
		res, _ := r.task(ControlTaskRequest{SessionID: "s1", Goal: "click", Vision: true})
		if inputs, _, _ := r.desk.seen(); res.Error != "stopped" || len(inputs) != 0 {
			t.Fatalf("%+v %v", res, inputs)
		}
		r.gone()
		if e := fakeControlFind(r.log(), "session_ended"); len(e) != 1 || e[0].Reason != "indicator_lost" {
			t.Fatalf("%+v", e)
		}
	})
	t.Run("time is up", func(t *testing.T) {
		r := newFakeControlRig(t, controlModeUnattended, nil, func(r *fakeControlRig) { r.gw.hang = true })
		r.live("s1")
		body, _ := json.Marshal(ControlTaskRequest{SessionID: "s1", DeviceID: "dev1", Goal: "x", Vision: true})
		res := executeControl(r.ctx, &Job{ID: "t1", Operation: opControlTask, Timeout: 1, Data: base64.StdEncoding.EncodeToString(body)}, r.cfg)
		if out := fakeControlRead[ControlTaskResult](t, res); res.ExitCode != 2 || res.Error != "timeout" || out.Status != "failed" {
			t.Fatalf("%+v %+v", res, out)
		}
	})
	t.Run("no log", func(t *testing.T) {
		r := newFakeControlRig(t, controlModeUnattended, nil, script)
		r.live("s1")
		root, _ := controlAuditHome("dev1")
		dir := filepath.Join(root, "audit", "dev1")
		if e := os.RemoveAll(dir); e != nil {
			t.Fatal(e)
		}
		if res, _ := r.task(ControlTaskRequest{SessionID: "s1", Goal: "x", Vision: true}); res.Error != "audit_error" {
			t.Fatalf("%+v", res)
		}
		if inputs, _, _ := r.desk.seen(); len(inputs) != 0 {
			t.Fatalf("%v", inputs)
		}
	})
}

// A text the model types is seen by the program it goes to and by nobody else:
// not in the log, not on the bar, not in the progress.
func TestControlTaskAgentTypedTextStaysHere(t *testing.T) {
	const secret = "correct horse battery staple"
	r := newFakeControlRig(t, controlModeUnattended, nil, func(r *fakeControlRig) {
		r.gw.vision = []string{
			`{"action":"type","text":"` + secret + `"}`,
			`{"action":"type","text":"` + secret + `", broken`, // the error quotes the answer
			`{"action":"open_url","url":"https://example.com/reset?token=` + strings.ReplaceAll(secret, " ", "-") + `"}`,
			`{"action":"done","text":"ok"}`,
		}
	})
	r.live("s1")
	if res, out := r.task(ControlTaskRequest{SessionID: "s1", Goal: "sign in", Vision: true}); res.ExitCode != 0 || out.Steps != 2 {
		t.Fatalf("%+v %+v", res, out)
	}
	if inputs, _, _ := r.desk.seen(); len(inputs) != 1 || inputs[0].Text != secret {
		t.Fatalf("%+v", inputs)
	}
	if len(r.desk.did) != 1 || r.desk.did[0].Kind != "open_url" {
		t.Fatalf("%+v", r.desk.did)
	}
	log := r.log()
	for where, v := range map[string]any{"the log": log, "the bar": r.ui.shown, "the progress": r.gw.synced()} {
		if s := fakeControlJSON(v); strings.Contains(s, "horse") {
			t.Errorf("typed text in %s: %s", where, s)
		}
	}
	steps := fakeControlFind(log, "task_step")
	if len(steps) != 2 || steps[0].TextLen != len(secret) || steps[1].Reason != "example.com" {
		t.Fatalf("%+v", steps)
	}
	if !slices.ContainsFunc(r.ui.shown, func(b ControlBanner) bool { return strings.Contains(b.Detail, "28 characters") }) {
		t.Fatalf("the bar does not say that text is typed: %s", fakeControlJSON(r.ui.shown))
	}
}

// With a model on the owner's own computer nothing is asked of the server.
func TestControlTaskAgentLocalModel(t *testing.T) {
	var auth []string
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		auth = append(auth, q.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"action\":\"done\",\"text\":\"local\"}"}}]}`))
	}))
	defer local.Close()
	r := newFakeControlRig(t, "", map[string]any{"control": map[string]any{"mode": "unattended", "task": map[string]any{"local_url": local.URL, "local_model": "m", "local_dialect": "nabu"}}})
	if g := r.live("s1"); !slices.Contains(g.Caps, "task_local") {
		t.Fatalf("%v", g.Caps)
	}
	res, out := r.task(ControlTaskRequest{SessionID: "s1", Goal: "x"})
	if res.ExitCode != 0 || out.Summary != "local" || len(auth) != 1 || auth[0] != "" || len(r.gw.asked) != 0 {
		t.Fatalf("%+v %+v, %d local calls, %d to the server", res, out, len(auth), len(r.gw.asked))
	}
}
