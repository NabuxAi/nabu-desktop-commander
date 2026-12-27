// Package displaypower implements a one-shot Windows monitor power request.
// It never alters the power plan, brightness or sleep settings.
package displaypower

import (
	"context"
	"errors"
	"time"
)

type Report struct {
	ActiveTargets int  `json:"active_targets"`
	Sent          bool `json:"sent"`
	SessionOff    bool `json:"session_off"`
}

// Windows reports the power state for the session, not per-panel telemetry.
func Off(ctx context.Context) (Report, error) {
	return turnOff(ctx, activeTargets, watchSession, sendOff)
}

func turnOff(ctx context.Context, count func() (int, error), watch func() (func() bool, func()), send func() error) (Report, error) {
	var r Report
	if err := ctx.Err(); err != nil {
		return r, err
	}
	n, err := count()
	if err != nil {
		return r, err
	}
	r.ActiveTargets = n
	if n != 2 {
		return r, errors.New("expected exactly two active display targets; no change made")
	}
	off, stop := watch()
	defer stop()
	if err := ctx.Err(); err != nil {
		return r, err
	}
	if err := send(); err != nil {
		return r, err
	}
	r.Sent = true
	// Read only after the command. Never resend on a missing notification.
	if off != nil {
		deadline, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		stable := 0
		for {
			select {
			case <-deadline.Done():
				return r, errors.New("display power request sent; session off not confirmed")
			case <-tick.C:
				if off() {
					stable++
				} else {
					stable = 0
				}
				if stable >= 3 {
					r.SessionOff = true
					return r, nil
				}
			}
		}
	}
	return r, errors.New("display power request sent; session state unavailable")
}
