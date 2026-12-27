package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func testSSHSession(t *testing.T) sshSession {
	t.Helper()
	s := sshSession{host: "stage", deploy: true}
	if err := s.activate(); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSSHSessionIsExplicitAndEphemeral(t *testing.T) {
	base := newDesktopConfig()
	base.DeviceID = "mac"
	var hb Heartbeat
	if err := base.ssh.advertise(&hb); err != nil || hb.SSHSession != "" || len(hb.DesktopActions) != 0 {
		t.Fatal("implicit SSH grant")
	}
	base.ssh = testSSHSession(t)
	b, _ := json.Marshal(base)
	if strings.Contains(string(b), "stage") || strings.Contains(string(b), base.ssh.id) {
		t.Fatal("SSH session persisted")
	}
	for _, bad := range []string{"", "-oProxyCommand=id", "user@host", "dev;echo", "foo bar", "host\n", "host:22", "x/y", strings.Repeat("x", 64)} {
		s := sshSession{host: bad, deploy: true}
		if s.activate() == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	noGrant, err := panelConfig(base, []byte(`{"device":"mac"}`))
	if err != nil || noGrant.ssh.valid() {
		t.Fatal("inherited SSH permission")
	}
	for _, raw := range []string{`{"device":"mac","ssh_deploy":true}`, `{"device":"mac","ssh_host":"--help"}`, `{"device":"mac","ssh_host":"safe","plan":"echo"}`} {
		if _, err := panelConfig(base, []byte(raw)); err == nil {
			t.Fatal(raw)
		}
	}
	cfg, err := panelConfig(base, []byte(`{"device":"mac","ssh_host":"stage"}`))
	if err != nil || cfg.ssh.id == base.ssh.id || cfg.ssh.permits("deploy") || !cfg.ssh.permits("status") || !cfg.ssh.permits("check") || cfg.AllowExec || cfg.AllowRemoteInput {
		t.Fatal("wrong panel grants", err)
	}
}

func TestSSHCommandIsClosed(t *testing.T) {
	s := testSSHSession(t)
	for _, action := range []string{"check", "status", "deploy"} {
		cmd, err := sshCommand(context.Background(), s, action, nil)
		if err != nil || !filepath.IsAbs(cmd.Path) || cmd.Stdin != nil || cmd.Stdout != nil || cmd.Stderr != nil {
			t.Fatal("unsafe command", err)
		}
		for _, opt := range []string{"-T", "-oBatchMode=yes", "-oStrictHostKeyChecking=yes", "-oForwardAgent=no", "-oClearAllForwardings=yes", "-oControlPath=none", "-oPermitLocalCommand=no"} {
			if !slices.Contains(cmd.Args, opt) {
				t.Error("missing", opt)
			}
		}
		want := []string{"--", "stage", "/usr/local/bin/nabu-release", action}
		if action == "check" {
			want = []string{"--", "stage", "true"}
		}
		if !slices.Equal(cmd.Args[len(cmd.Args)-len(want):], want) {
			t.Fatal(cmd.Args)
		}
	}
	for _, bad := range []string{"", "ssh", "deploy;pwd", "deploy --force", "status\n", "/usr/bin/id"} {
		if _, err := sshCommand(context.Background(), s, bad, nil); err == nil {
			t.Fatal(bad)
		}
	}
	plan := filepath.Join(t.TempDir(), "plan")
	if err := os.WriteFile(plan, []byte("exit 1"), 0600); err != nil {
		t.Fatal(err)
	}
	if sshCLI([]string{"--plan", plan, "--sha256", hash("exit 0"), "deploy", "stage"}) == nil {
		t.Fatal("changed plan accepted")
	}
	if sshCLI([]string{"status", "stage", "extra"}) == nil {
		t.Fatal("extra argument accepted")
	}
}

func TestSSHApprovalAndSessionBinding(t *testing.T) {
	s := testSSHSession(t)
	now := time.Now()
	cfg := Config{ssh: s, DeviceID: "pc"}
	j := Job{ID: token()[:24], Owner: "me", CloudSubject: "me", DeviceID: "pc", Operation: sshOp, Status: "running",
		SSHSession: s.id, SSHProfile: s.host, Path: "deploy", Created: now, Started: now, CloudAdvancedScope: cloudSSH.scope(), CloudAdvancedExpires: now.Add(time.Minute), Timeout: sshTimeout}
	prompts, runs := 0, 0
	approve := func(ctx context.Context, msg string) error {
		prompts++
		if _, ok := ctx.Deadline(); !ok || !strings.Contains(msg, "stage") || !strings.Contains(msg, "deploy") || !strings.Contains(msg, j.ID) {
			t.Fatal("incomplete approval")
		}
		return nil
	}
	run := func(_ context.Context, session sshSession, action string, plan []byte) Result {
		runs++
		if session != s || action != "deploy" || plan != nil {
			t.Fatal("unexpected remote command")
		}
		return Result{}
	}
	for _, mutate := range []func(*Job){
		func(v *Job) { v.DeviceID = "other" }, func(v *Job) { v.Status = "queued" }, func(v *Job) { v.CloudSubject = "other" },
		func(v *Job) { v.SSHSession = token() }, func(v *Job) { v.SSHProfile = "live" }, func(v *Job) { v.CloudAdvancedScope = "commander:terminal" },
		func(v *Job) { v.CloudAdvancedExpires = now }, func(v *Job) { v.Created = now.Add(time.Minute) }, func(v *Job) { v.CloudAdvancedExpires = now.Add(time.Hour) },
		func(v *Job) { v.Path = "deploy --force" }, func(v *Job) { v.Argv = []string{"ls"} }, func(v *Job) { v.Data = "text" }, func(v *Job) { v.Cwd = "/tmp" },
		func(v *Job) { v.ExpectedHash = token() }, func(v *Job) { v.ID = "injected\nnote" },
	} {
		bad := j
		mutate(&bad)
		if r := sshJob(context.Background(), &bad, cfg, approve, run); r.Error != sshDenied {
			t.Fatal("invalid SSH job accepted")
		}
	}
	cfg.ssh.deploy = false
	if sshJob(context.Background(), &j, cfg, approve, run).Error != sshDenied {
		t.Fatal("deployment disabled")
	}
	cfg.ssh = s
	deny := func(context.Context, string) error { return errors.New("no") }
	if sshJob(context.Background(), &j, cfg, deny, run).Error != sshDenied || prompts != 0 || runs != 0 {
		t.Fatal("denial failed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	if sshJob(ctx, &j, cfg, func(context.Context, string) error { cancel(); return nil }, run).Error != sshDenied || runs != 0 {
		t.Fatal("cancel ignored")
	}
	if r := sshJob(context.Background(), &j, cfg, approve, run); r.ExitCode != 0 || runs != 1 || prompts != 1 {
		t.Fatal("valid action failed", r)
	}
}
