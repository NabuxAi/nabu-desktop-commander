package main

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// quizReelFixture is a device with one project and a stand-in for Node that
// prints its arguments and environment and leaves with the given code.
func quizReelFixture(t *testing.T, code string) Config {
	t.Helper()
	dir := t.TempDir()
	app, root := filepath.Join(dir, "app"), filepath.Join(dir, "quizzes")
	for _, d := range []string{filepath.Join(app, "src", "quiz-reel"), filepath.Join(root, "سری فضا")} {
		if e := os.MkdirAll(d, 0755); e != nil {
			t.Fatal(e)
		}
	}
	node := filepath.Join(dir, "node")
	for path, text := range map[string]string{
		filepath.Join(app, "src", "quiz-reel", "cli.ts"): "",
		filepath.Join(root, "سری فضا", "quiz.json"):      "{}",
		node: "#!/bin/sh\nprintf '%s\\n' \"$@\"\nenv | sed 's/^/ENV /'\nexit " + code + "\n",
	} {
		if e := os.WriteFile(path, []byte(text), 0755); e != nil {
			t.Fatal(e)
		}
	}
	return Config{AllowQuizReel: true, NabuMotionNode: node, NabuMotionDir: app, QuizReelRoot: root}
}

func TestQuizReelRequests(t *testing.T) {
	for _, raw := range []string{`{"project":"space","preview":true}`, `{"project":"سری فضا","video":10}`, `{"project":"a.b-c_1","video":1,"generated_background":true}`} {
		if _, e := parseQuizReel(raw); e != nil {
			t.Error(raw, e)
		}
	}
	for _, raw := range []string{
		`{"project":"space"}`, `{"project":"space","preview":true,"video":1}`, `{"project":"space","video":51}`, `{"project":"space","video":-1}`,
		`{"project":"","preview":true}`, `{"project":"..","preview":true}`, `{"project":"../x","preview":true}`, `{"project":"a/b","preview":true}`, `{"project":"a\\b","preview":true}`,
		`{"project":"/etc","preview":true}`, `{"project":"C:","preview":true}`, `{"project":"--out","preview":true}`, `{"project":"x.","preview":true}`, `{"project":"x\n","preview":true}`,
		`{"project":"space","preview":true,"out":"/tmp"}`, `{"project":"space","preview":true} {}`, `[]`, ``,
	} {
		if _, e := parseQuizReel(raw); e == nil {
			t.Error("accepted", raw)
		}
	}
}

func TestQuizReelLocalPolicy(t *testing.T) {
	good := quizReelFixture(t, "0")
	if !slices.Equal(quizReelCapabilities(good), []string{quizReelOp}) {
		t.Fatal("configured device does not offer quiz reels")
	}
	for name, change := range map[string]func(*Config){
		"off":              func(c *Config) { c.AllowQuizReel = false },
		"relative program": func(c *Config) { c.NabuMotionNode = "node" },
		"no program":       func(c *Config) { c.NabuMotionNode += "-missing" },
		"no renderer":      func(c *Config) { c.NabuMotionDir = t.TempDir() },
		"no root":          func(c *Config) { c.QuizReelRoot = "" },
	} {
		c := good
		change(&c)
		if quizReelCapabilities(c) != nil {
			t.Error("offered with", name)
		}
		if r := execute(context.Background(), &Job{Operation: quizReelOp, Path: `{"project":"سری فضا","preview":true}`, Timeout: 5}, c); r.Error == "" {
			t.Error("ran with", name)
		}
	}
	// General command execution stays off and is not needed.
	if r := execute(context.Background(), &Job{Operation: "exec", Argv: []string{good.NabuMotionNode}, Timeout: 5}, good); r.Error == "" {
		t.Fatal("quiz reels opened general execution")
	}
}

func TestQuizReelStaysInItsFolders(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a privilege on Windows")
	}
	c := quizReelFixture(t, "0")
	outside := t.TempDir()
	if e := os.WriteFile(filepath.Join(outside, "quiz.json"), []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	link := func(from, to string) {
		t.Helper()
		if e := os.Symlink(from, to); e != nil {
			t.Fatal(e)
		}
	}
	link(outside, filepath.Join(c.QuizReelRoot, "linked"))
	if _, e := quizReelArgs(c, QuizReelCommand{Project: "linked", Preview: true}); e == nil {
		t.Fatal("followed a project link out of the root")
	}
	project := filepath.Join(c.QuizReelRoot, "سری فضا")
	link(outside, filepath.Join(project, "OUTPUT"))
	if _, e := quizReelArgs(c, QuizReelCommand{Project: "سری فضا", Video: 1}); e == nil {
		t.Fatal("wrote through an OUTPUT link")
	}
	if e := os.Remove(filepath.Join(project, "quiz.json")); e != nil {
		t.Fatal(e)
	}
	link(filepath.Join(outside, "quiz.json"), filepath.Join(project, "quiz.json"))
	if _, e := quizReelArgs(c, QuizReelCommand{Project: "سری فضا", Preview: true}); e == nil {
		t.Fatal("read quiz.json through a link")
	}
}

func TestQuizReelRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in program is a shell script")
	}
	t.Setenv("NABULINK_ADMIN_TOKEN", "must-stay-here")
	t.Setenv("NODE_OPTIONS", "--require=/tmp/x.js")
	c := quizReelFixture(t, "0")
	r := runQuizReel(context.Background(), c, QuizReelCommand{Project: "سری فضا", Video: 7}, nil)
	if r.Error != "" || r.ExitCode != 0 {
		t.Fatal(r)
	}
	project, _ := filepath.EvalSymlinks(filepath.Join(c.QuizReelRoot, "سری فضا"))
	want := strings.Join([]string{filepath.Join(c.NabuMotionDir, "src", "quiz-reel", "cli.ts"), "--project", project, "--data", filepath.Join(project, "quiz.json"), "--only", "7", "--out", filepath.Join(project, "OUTPUT"), ""}, "\n")
	if !strings.HasPrefix(r.Stdout, want) {
		t.Fatalf("arguments\n%s\nwant\n%s", r.Stdout, want)
	}
	if strings.Contains(r.Stdout, "must-stay-here") || strings.Contains(r.Stdout, "NODE_OPTIONS") || !strings.Contains(r.Stdout, "ENV ELECTRON_RUN_AS_NODE=1") {
		t.Fatal("wrong environment", r.Stdout)
	}
	if r = runQuizReel(context.Background(), quizReelFixture(t, "2"), QuizReelCommand{Project: "سری فضا", Preview: true}, nil); r.ExitCode != 2 || !strings.Contains(r.Error, "needs a look") {
		t.Fatal(r)
	}
}

func TestQuizReelLifecycle(t *testing.T) {
	g := &Gateway{state: State{Devices: map[string]*Device{}, Jobs: map[string]*Job{}}, path: filepath.Join(t.TempDir(), "state.json"), admin: token(), notify: make(chan struct{})}
	s := httptest.NewServer(g.routes())
	defer s.Close()
	ctx := context.Background()
	a, _ := newClient(s.URL, "", g.admin)
	var credentials map[string]string
	if e := a.call(ctx, "POST", "/v1/devices", map[string]string{"name": "studio"}, &credentials); e != nil {
		t.Fatal(e)
	}
	d, _ := newClient(s.URL, credentials["device_id"], credentials["token"])
	beat := func(actions []string) {
		t.Helper()
		if e := d.call(ctx, "POST", "/v1/agent/heartbeat", Heartbeat{DesktopActions: actions}, nil); e != nil {
			t.Fatal(e)
		}
	}
	body, e := quizReelJob(map[string]any{"device_id": d.id, "project": "سری فضا", "video": 2})
	if e != nil {
		t.Fatal(e)
	}
	beat(nil)
	if a.call(ctx, "POST", "/v1/jobs", body, nil) == nil {
		t.Fatal("queued on a device that does not offer it")
	}
	beat([]string{quizReelOp})
	extra := map[string]any{"device_id": d.id, "operation": quizReelOp, "path": body["path"], "argv": []string{"rm"}, "timeout_seconds": 10}
	if a.call(ctx, "POST", "/v1/jobs", extra, nil) == nil {
		t.Fatal("accepted a command beside the quiz reel")
	}
	var queued, job Job
	if e = a.call(ctx, "POST", "/v1/jobs", body, &queued); e != nil {
		t.Fatal(e)
	}
	if e = d.call(ctx, "POST", "/v1/agent/poll", nil, &job); e != nil || job.ID != queued.ID {
		t.Fatal("poll", job, e)
	}
	if runtime.GOOS == "windows" {
		return // the stand-in program is a shell script
	}
	r := execute(ctx, &job, quizReelFixture(t, "0"))
	if e = d.call(ctx, "POST", "/v1/agent/result/"+job.ID, r, nil); e != nil {
		t.Fatal(e)
	}
	if e = a.call(ctx, "GET", "/v1/jobs/"+job.ID, nil, &job); e != nil || job.Status != "completed" || !strings.Contains(job.Result.Stdout, "--only\n2") {
		t.Fatal(job, e)
	}
	if _, e = quizReelJob(map[string]any{"device_id": d.id, "project": "../x", "preview": true}); e == nil {
		t.Fatal("tool accepted a path")
	}
}
