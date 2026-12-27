package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"time"

	"nabulink/internal/displaypower"
)

const displayOffOp = "display_off"
const displayOffHelp = "Use display_off with path 'both' only for an explicit request to turn off both monitors on an opted-in Windows PC. Check exit_code and session_off in the result. A sent request alone does not confirm standby."
const displayOffTTL = 20 * time.Second

func displayOffExpired(j *Job) bool {
	return j.Operation == displayOffOp && (j.Created.IsZero() || time.Since(j.Created) >= displayOffTTL || time.Until(j.Created) > 5*time.Second)
}

func displayOffAllowed(d *Device, j *Job) bool {
	if j.Operation != displayOffOp {
		return true
	}
	return d != nil && d.OS == "windows" && d.ID == j.DeviceID && j.Owner != "" && j.Owner == d.Owner &&
		slices.Contains(d.DesktopActions, displayOffOp) && !displayOffExpired(j) && j.Path == "both"
}

func displayOffJob(ctx context.Context, j *Job, cfg Config) Result {
	if runtime.GOOS != "windows" || !cfg.AllowRemoteDisplayOff || cfg.displayOffSince.IsZero() ||
		j.Created.Before(cfg.displayOffSince) || displayOffExpired(j) || cfg.DeviceID == "" || j.DeviceID != cfg.DeviceID ||
		j.Status != "running" || j.Owner == "" || j.Operation != displayOffOp || j.Path != "both" || len(j.Argv) != 0 ||
		j.Cwd != "" || j.Data != "" || j.ExpectedHash != "" || len(j.PilotSteps) != 0 || ctx.Err() != nil {
		return Result{ExitCode: 1, Error: "display power request disabled, invalid or expired"}
	}
	deadline, cancel := context.WithDeadline(ctx, j.Created.Add(displayOffTTL))
	defer cancel()
	return runDisplayOff(deadline)
}

func runDisplayOff(ctx context.Context) Result {
	report, err := displaypower.Off(ctx)
	b, _ := json.Marshal(report)
	result := Result{Stdout: string(b)}
	if err != nil {
		result.ExitCode = 1
		result.Error = err.Error()
	}
	return result
}

func displayOffCLI(args []string) error {
	if len(args) != 1 || args[0] != "both" {
		return errors.New(displayOffHelp)
	}
	r := runDisplayOff(context.Background())
	fmt.Println(r.Stdout)
	if r.ExitCode != 0 {
		return errors.New(r.Error)
	}
	return nil
}
