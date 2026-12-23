package main

import (
	"context"
	"time"
)

// W0 stub, owned by W1-gateway-control.
// controlHub is the in-memory side of control (Gateway.control): waiters, frames, signals, task
// views, rate windows. Nothing in it reaches the state file. Guarded by g.mu.
type controlHub struct{}

// controlFrame is one screenshot, held in memory only.
type controlFrame struct {
	owner, device string
	jpeg          []byte
	ref           ControlFrameRef
	expires       time.Time
}

// hub returns the lazily created hub. Call with g.mu held.
func (g *Gateway) hub() *controlHub {
	if g.control == nil {
		g.control = &controlHub{}
	}
	return g.control
}

// liveControlSession returns the device's active, unexpired, recently synced session, or nil. g.mu held.
func (g *Gateway) liveControlSession(d *Device, now time.Time) *ControlSession { return nil }

// controlDispatchAllowed is one term of the poll predicate (g.mu held). It must stay true for every
// job that is not a control job. In wave 0 no control job is ever dispatched.
func (g *Gateway) controlDispatchAllowed(d *Device, j *Job) bool {
	return !isControlOperation(j.Operation)
}

// endControlSession marks the mirror ended, queues a stop signal, cancels its queued jobs. g.mu held.
func (g *Gateway) endControlSession(s *ControlSession, reason string) {}

// awaitJob waits until job id is finished, ctx ends or d passes. Call without g.mu.
func (g *Gateway) awaitJob(ctx context.Context, id string, d time.Duration) bool { return false }

// prepareControlResult validates the result of a control job and moves its image out of in
// (in.Data and in.SHA256 are empty afterwards). (nil, nil) for every other job.
// Called by result() with g.mu held, before the job record changes.
func (g *Gateway) prepareControlResult(j *Job, in *Result) (*controlFrame, error) { return nil, nil }

// finishControlJob stores the frame, updates the session mirror and wakes waiters.
// Called by result() with g.mu held, after the state was persisted. f may be nil.
func (g *Gateway) finishControlJob(j *Job, f *controlFrame) {}

// controlStateLoaded runs once after the state file was read: every mirrored session that is not
// ended becomes ended with reason "device_offline", and Data of unfinished control jobs is cleared.
func (g *Gateway) controlStateLoaded() {}
