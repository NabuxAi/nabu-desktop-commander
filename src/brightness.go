package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A fixed operation, independent of desktop navigation, input and shell access.
const brightnessOp = "brightness"
const brightnessHelp = "For brightness on opted-in Windows devices use 'status', 'both 0' for minimum, '1 30' or '2 70'. Levels are integer percentages 0-100. Monitors are ordered left to right, then top to bottom. Check each monitor's verified result."

type brightnessRequest struct {
	monitor int // 0 selects both
	percent int // -1 is read-only
}

func parseBrightness(path string) (brightnessRequest, error) {
	if path == "status" {
		return brightnessRequest{percent: -1}, nil
	}
	name, value, ok := strings.Cut(path, " ")
	n, err := strconv.Atoi(value)
	if !ok || err != nil || n < 0 || n > 100 || strconv.Itoa(n) != value {
		return brightnessRequest{}, errors.New(brightnessHelp)
	}
	switch name {
	case "both":
		return brightnessRequest{0, n}, nil
	case "1":
		return brightnessRequest{1, n}, nil
	case "2":
		return brightnessRequest{2, n}, nil
	}
	return brightnessRequest{}, errors.New(brightnessHelp)
}

func desktopRequestExpired(j *Job) bool {
	return inkExpired(j) || brightnessExpired(j) || displayOffExpired(j) || checkStale(j) || (j.Operation == sshOp && !time.Now().Before(j.CloudAdvancedExpires))
}

func brightnessExpired(j *Job) bool {
	return j.Operation == brightnessOp && (j.Created.IsZero() || time.Since(j.Created) >= time.Minute || time.Until(j.Created) > 5*time.Second)
}
func brightnessDispatchAllowed(d *Device, j *Job) bool {
	if j.Operation != brightnessOp {
		return true
	}
	return d != nil && d.OS == "windows" && j.Owner != "" && d.Owner == j.Owner && d.ID == j.DeviceID &&
		slices.Contains(d.DesktopActions, brightnessOp) && !brightnessExpired(j)
}

type lightRange struct{ min, current, max uint32 }

func (r lightRange) valid() bool { return r.min < r.max && r.current >= r.min && r.current <= r.max }
func (r lightRange) percent() int {
	span := uint64(r.max - r.min)
	return int((100*uint64(r.current-r.min) + span/2) / span)
}

type physicalDisplay struct {
	read func() (lightRange, bool)
	set  func(uint32) bool
}
type brightnessReading struct {
	Monitor  int     `json:"monitor"`
	Before   *int    `json:"before_percent,omitempty"`
	Percent  *int    `json:"percent,omitempty"`
	Raw      *uint32 `json:"raw,omitempty"`
	Verified bool    `json:"verified"`
	Error    string  `json:"error,omitempty"`
}

func adjustDisplay(ctx context.Context, index int, d physicalDisplay, level int) brightnessReading {
	out := brightnessReading{Monitor: index}
	if ctx.Err() != nil {
		out.Error = "cancelled"
		return out
	}
	if d.read == nil {
		out.Error = "monitor unavailable"
		return out
	}
	first, ok := d.read()
	if !ok || !first.valid() {
		out.Error = "brightness unreadable; check DDC/CI"
		return out
	}
	old := first.percent()
	out.Before = &old
	// Round to the nearest supported step, including nonzero hardware minima.
	target := first.current
	if level >= 0 {
		target = first.min + uint32((uint64(first.max-first.min)*uint64(level)+50)/100)
	}
	if first.current == target {
		out.Percent = &old
		out.Raw = &first.current
		out.Verified = true
		return out
	}
	if ctx.Err() != nil {
		out.Error = "cancelled"
		return out
	}
	if d.set == nil || !d.set(target) {
		out.Error = "brightness write failed"
		return out
	}
	// A driver may accept the command before the panel changes. Never repeat a write.
	for _, delay := range []time.Duration{0, 150 * time.Millisecond, 350 * time.Millisecond} {
		if delay > 0 {
			select {
			case <-ctx.Done():
				out.Error = "readback cancelled"
				return out
			case <-time.After(delay):
			}
		}
		if ctx.Err() != nil {
			out.Error = "readback cancelled"
			return out
		}
		r, ok := d.read()
		if !ok || !r.valid() || first.min != r.min || first.max != r.max {
			continue
		}
		pct := r.percent()
		out.Percent = &pct
		out.Raw = &r.current
		if r.current == target {
			out.Verified = true
			return out
		}
	}
	out.Error = "requested level not verified"
	return out
}

func measureDisplays(ctx context.Context, r brightnessRequest, panels []physicalDisplay) Result {
	if len(panels) == 0 || len(panels) > 2 {
		return Result{ExitCode: 1, Error: "expected one or two physical displays"}
	}
	if r.percent >= 0 && r.monitor == 0 && len(panels) != 2 {
		return Result{ExitCode: 1, Error: "both requires two displays; no change made"}
	}
	if r.monitor > len(panels) {
		return Result{ExitCode: 1, Error: "selected display not found"}
	}
	var result Result
	var rows []brightnessReading
	for i, d := range panels {
		if r.monitor != 0 && r.monitor != i+1 {
			continue
		}
		row := adjustDisplay(ctx, i+1, d, r.percent)
		rows = append(rows, row)
		if !row.Verified {
			result.ExitCode = 1
			result.Error = "one or more monitors could not be verified"
		}
	}
	data, _ := json.Marshal(rows)
	result.Stdout = string(data)
	return result
}

func brightness(ctx context.Context, path string) Result {
	r, err := parseBrightness(path)
	if err != nil {
		return Result{ExitCode: 1, Error: err.Error()}
	}
	panels, release, err := openDisplays()
	if err != nil {
		return Result{ExitCode: 1, Error: err.Error()}
	}
	defer release()
	return measureDisplays(ctx, r, panels)
}

func brightnessJob(ctx context.Context, j *Job, cfg Config) Result {
	if runtime.GOOS != "windows" || !cfg.AllowRemoteBrightness || j.DeviceID != cfg.DeviceID || cfg.DeviceID == "" ||
		cfg.brightnessSince.IsZero() || j.Created.Before(cfg.brightnessSince) ||
		j.Owner == "" || j.Status != "running" || j.Operation != brightnessOp || brightnessExpired(j) ||
		j.Cwd != "" || len(j.Argv) != 0 || j.Data != "" || j.ExpectedHash != "" || ctx.Err() != nil {
		return Result{ExitCode: 1, Error: "brightness request expired or disabled on this device"}
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return brightness(ctx, j.Path)
}

// The local Pilot menu invokes this subcommand directly, without a shell.
func brightnessCLI(args []string) error {
	if len(args) != 1 && len(args) != 2 {
		return errors.New(brightnessHelp)
	}
	result := brightness(context.Background(), strings.Join(args, " "))
	if result.Stdout != "" {
		fmt.Println(result.Stdout)
	}
	if result.ExitCode != 0 {
		return errors.New(result.Error)
	}
	return nil
}
