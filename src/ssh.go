package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"time"
)

// Only the local UI or command line can establish a session. Nothing here is
// deserialized from the gateway, persisted on pairing or inherited on restart.
type sshSession struct {
	host   string
	deploy bool
	id     string
}

var sshAlias = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,62}$`)

func (s sshSession) valid() bool {
	return sshAlias.MatchString(s.host) && len(s.id) == 64
}

func (s sshSession) permits(action string) bool {
	return s.valid() && (action == "check" || action == "status" || (action == "deploy" && s.deploy))
}

func (s *sshSession) flags(f *flag.FlagSet) {
	f.StringVar(&s.host, "ssh-host", "", "one trusted local OpenSSH alias for this session")
	f.BoolVar(&s.deploy, "ssh-deploy", false, "also accept locally confirmed releases for that alias")
}

func (s *sshSession) activate() error {
	if s.host == "" && !s.deploy {
		return nil
	}
	if !sshAlias.MatchString(s.host) {
		return errors.New("choose one valid local SSH alias")
	}
	s.id = token()
	return nil
}

func (s sshSession) advertise(hb *Heartbeat) error {
	if !s.valid() {
		return nil
	}
	binary, err := sshExecutable()
	if err != nil {
		return err
	}
	if info, err := os.Stat(binary); err != nil || !info.Mode().IsRegular() {
		return errors.New("system OpenSSH client unavailable")
	}
	hb.SSHProfile, hb.SSHSession = s.host, s.id
	for _, action := range []string{"check", "status", "deploy"} {
		if s.permits(action) {
			hb.DesktopActions = append(hb.DesktopActions, "ssh:"+action)
		}
	}
	return nil
}

func sshExecutable() (string, error) {
	switch runtime.GOOS {
	case "windows":
		shell, err := checkPowerShell()
		if err != nil {
			return "", err
		}
		return filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(shell))), "OpenSSH", "ssh.exe"), nil
	case "darwin", "linux":
		return "/usr/bin/ssh", nil
	}
	return "", errors.New("OpenSSH unsupported on this platform")
}

// No cloud-supplied string is interpolated into an SSH command. A local
// operator can pin a plan for one CLI invocation; remote jobs cannot set it.
func sshCommand(ctx context.Context, s sshSession, action string, plan []byte) (*exec.Cmd, error) {
	if !s.permits(action) {
		return nil, errors.New("invalid or disabled SSH task")
	}
	binary, err := sshExecutable()
	if err != nil {
		return nil, err
	}
	args := []string{"-T", "-oBatchMode=yes", "-oStrictHostKeyChecking=yes", "-oUpdateHostKeys=no",
		"-oClearAllForwardings=yes", "-oForwardAgent=no", "-oForwardX11=no", "-oPermitLocalCommand=no",
		"-oControlMaster=no", "-oControlPath=none", "-oConnectTimeout=10", "-oConnectionAttempts=1", "--", s.host}
	switch action {
	case "check":
		if len(plan) > 0 {
			return nil, errors.New("check does not take a release plan")
		}
		args = append(args, "true")
	case "status", "deploy":
		if len(plan) > 0 {
			args = append(args, "/bin/sh", "-s", "--", action)
		} else {
			args = append(args, "/usr/local/bin/nabu-release", action)
		}
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	if len(plan) > 0 {
		cmd.Stdin = bytes.NewReader(plan)
	}
	cmd.WaitDelay = time.Second
	// Discard banners, diagnostics and remote stdout. Only fixed outcomes leave
	// this computer. Never prompt the user for passwords via SSH_ASKPASS.
	return cmd, nil
}

const (
	sshDenied       = "SSH request denied, unavailable or expired"
	sshFailed       = "SSH task failed"
	sshUnknown      = "SSH outcome unknown; check status before retrying"
	sshMissing      = "release helper unavailable"
	sshUnconfigured = "release target not configured"
	sshMismatch     = "release preconditions failed"
	sshPending      = "release submitted; verify the live version"
)

func runSSH(ctx context.Context, s sshSession, action string, plan []byte) Result {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	cmd, err := sshCommand(ctx, s, action, plan)
	if err != nil || ctx.Err() != nil {
		return Result{ExitCode: 1, Error: sshDenied}
	}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return Result{ExitCode: 1, Error: sshUnknown}
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			switch exit.ExitCode() {
			case 255:
				return Result{ExitCode: 1, Error: sshUnknown}
			case 127:
				return Result{ExitCode: 1, Error: sshMissing}
			case 78:
				return Result{ExitCode: 1, Error: sshUnconfigured}
			case 65:
				return Result{ExitCode: 1, Error: sshMismatch}
			case 75:
				return Result{ExitCode: 1, Error: sshPending}
			}
		}
		return Result{ExitCode: 1, Error: sshFailed}
	}
	return Result{}
}

// The gateway also enforces the output contract for an older or faulty agent.
func validSSHResult(r Result) bool {
	if r == (Result{}) {
		return true
	}
	switch r.Error {
	case sshDenied, sshFailed, sshUnknown, sshMissing, sshUnconfigured, sshMismatch, sshPending:
		return r == (Result{ExitCode: 1, Error: r.Error})
	}
	return false
}

func sshJob(ctx context.Context, j *Job, cfg Config, approve func(context.Context, string) error, run func(context.Context, sshSession, string, []byte) Result) Result {
	denied := Result{ExitCode: 1, Error: sshDenied}
	s := cfg.ssh
	if !validSSHJob(j) || j.Status != "running" || cfg.DeviceID != j.DeviceID || !s.permits(j.Path) || s.host != j.SSHProfile || s.id != j.SSHSession || ctx.Err() != nil {
		return denied
	}
	prompt, cancel := context.WithDeadline(ctx, j.CloudAdvancedExpires)
	defer cancel()
	msg := fmt.Sprintf("Nabu Commander · SSH\nHost alias: %s\nAction: %s\nRequest: %s", s.host, j.Path, j.ID)
	if j.Path == "deploy" {
		msg += "\nThis can change a live service."
	}
	if approve(prompt, msg) != nil || prompt.Err() != nil || !validSSHJob(j) {
		return denied
	}
	return run(ctx, s, j.Path, nil)
}

func sshCLI(args []string) error {
	f := flag.NewFlagSet("ssh", flag.ContinueOnError)
	path := f.String("plan", "", "local release script for this one invocation")
	digest := f.String("sha256", "", "expected SHA-256 of the reviewed local script")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 2 {
		return errors.New("usage: nabu-commander ssh [--plan FILE --sha256 HASH] check|status|deploy HOST_ALIAS")
	}
	action := f.Arg(0)
	s := sshSession{host: f.Arg(1), deploy: action == "deploy"}
	if err := s.activate(); err != nil || !s.permits(action) {
		return errors.New("invalid SSH action or alias")
	}
	var plan []byte
	if *path != "" || *digest != "" {
		if action == "check" || len(*digest) != 64 {
			return errors.New("a release plan requires status or deploy and a pinned SHA-256")
		}
		file, err := os.Open(*path)
		if err != nil {
			return err
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("expected a local release script")
		}
		plan, err = io.ReadAll(io.LimitReader(file, 65537))
		if err != nil || len(plan) == 0 || len(plan) > 65536 || hash(string(plan)) != *digest {
			return errors.New("release plan missing, too large or changed")
		}
	}
	result := runSSH(context.Background(), s, action, plan)
	if result.Error != "" {
		return errors.New(result.Error)
	}
	fmt.Printf("SSH %s on %s returned success.\n", action, s.host)
	return nil
}
