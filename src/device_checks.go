package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"
)

// Newly paired machines can run a closed set of checks. Never use the OS
// command search path or pass request text to a shell in this profile.
const checksOp = "diagnostic"
const checkAlias = "nabu-check"
const checksHelp = "For diagnostic use exactly system, disks or processes. Process I/O includes non-disk I/O."

func newDesktopConfig() Config {
	auto := true
	return Config{AutoUpdate: &auto, Server: nabuOrigin, DeviceID: token()[:24], Token: token(), AllowDesktopNavigation: true,
		AllowExec: true, AllowedExecutables: []string{checkAlias}, ExecutionPolicy: "diagnostics"}
}
func diagnosticsEnabled(c Config) bool {
	return c.AllowExec && c.ExecutionPolicy == "diagnostics" && slices.Equal(c.AllowedExecutables, []string{checkAlias})
}

// The Mac app holds the write end open. This session overrides only execution
// policy, never writes the saved profile and never passes request data to a shell.
// If more grants follow, the final reader owns the pipe lifetime.
func readCheckSession(cfg Config, input io.Reader, more bool, stop func()) (Config, io.Reader, error) {
	reader := bufio.NewReaderSize(input, 128)
	line, err := reader.ReadSlice('\n')
	if err != nil || cfg.Server != nabuOrigin || cfg.DeviceID == "" ||
		(string(line) != "checks\n" && string(line) != "disabled\n") {
		return Config{}, nil, errors.New("invalid local system check session")
	}
	cfg.AllowExec = string(line) == "checks\n"
	cfg.ExecutionPolicy = "diagnostics"
	cfg.AllowedExecutables = []string{checkAlias}
	if !more {
		go func() { _, _ = reader.ReadByte(); stop() }()
	}
	return cfg, reader, nil
}

func validCheck(s string) bool { return s == "system" || s == "disks" || s == "processes" }
func checkDispatchAllowed(d *Device, j *Job) bool {
	if j.Operation != checksOp {
		return true
	}
	return d != nil && j.DeviceID == d.ID && j.Owner != "" && d.Owner == j.Owner && d.ExecEnabled && validCheck(j.Path) &&
		slices.Contains(d.DesktopActions, checksOp) && !checkStale(j)
}
func checkStale(j *Job) bool {
	return j.Operation == checksOp && (time.Since(j.Created) >= time.Minute || time.Until(j.Created) > 5*time.Second)
}
func runDeviceCheck(ctx context.Context, cfg Config, name string) Result {
	denied := Result{ExitCode: 1, Error: "unknown or disabled device check"}
	if !diagnosticsEnabled(cfg) || !validCheck(name) || ctx.Err() != nil {
		return denied
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		script, e := checkScript(name)
		if e != nil {
			return denied
		}
		shell, e := checkPowerShell()
		if e != nil {
			return Result{ExitCode: 1, Error: "Windows PowerShell unavailable"}
		}
		cmd = exec.CommandContext(ctx, shell, "-NoProfile", "-NonInteractive", "-EncodedCommand", psEncoded(script))
	case "darwin", "linux":
		switch name {
		case "system":
			cmd = exec.CommandContext(ctx, "/usr/bin/uptime")
		case "disks":
			cmd = exec.CommandContext(ctx, "/bin/df", "-k", "/")
		case "processes":
			// Report executable names only. Never collect arguments or environments.
			cmd = exec.CommandContext(ctx, "/bin/ps", "-A", "-o", "pid=,pcpu=,rss=,ucomm=")
		}
	default:
		return denied
	}
	var out limited
	cmd.Stdout = &out
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil || out.truncated {
		return Result{ExitCode: 1, Error: "device check failed or exceeded its limit"}
	}
	return Result{Stdout: strings.TrimSpace(out.b.String())}
}
func checkScript(name string) (string, error) {
	const prologue = "$ErrorActionPreference='Stop'\n[Console]::OutputEncoding=[System.Text.UTF8Encoding]::new($false)\n"
	switch name {
	case "system":
		return prologue + `Get-CimInstance Win32_OperatingSystem | Select-Object Version,LastBootUpTime,FreePhysicalMemory,TotalVisibleMemorySize | ConvertTo-Json -Compress`, nil
	case "disks":
		return prologue + `Get-CimInstance Win32_PerfFormattedData_PerfDisk_PhysicalDisk | Where-Object Name -ne '_Total' | Select-Object Name,DiskReadsPerSec,DiskWritesPerSec,DiskReadBytesPerSec,DiskWriteBytesPerSec,CurrentDiskQueueLength | ConvertTo-Json -Compress`, nil
	case "processes":
		return prologue + `Get-CimInstance Win32_PerfFormattedData_PerfProc_Process | Where-Object { $_.Name -notin '_Total','Idle' } | Sort-Object IODataOperationsPersec -Descending | Select-Object -First 12 Name,IDProcess,IOReadOperationsPersec,IOWriteOperationsPersec,IOReadBytesPersec,IOWriteBytesPersec | ConvertTo-Json -Compress`, nil
	}
	return "", errors.New("unknown check")
}

func diagnosticJob(ctx context.Context, j *Job, cfg Config) Result {
	if j.DeviceID == "" || j.DeviceID != cfg.DeviceID || j.Owner == "" || j.Status != "running" || checkStale(j) || j.Created.Before(cfg.checksSince) || j.Cwd != "" || len(j.Argv) > 0 || j.Data != "" || j.ExpectedHash != "" {
		return Result{ExitCode: 1, Error: "invalid or expired device check"}
	}
	return runDeviceCheck(ctx, cfg, j.Path)
}
