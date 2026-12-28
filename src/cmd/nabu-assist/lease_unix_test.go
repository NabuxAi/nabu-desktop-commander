//go:build darwin || linux

package main

import (
	"context"
	"os"
	"testing"
	"time"
)

type ready chan struct{}

func (r ready) Write(b []byte) (int, error) {
	select {
	case r <- struct{}{}:
	default:
	}
	return len(b), nil
}
func TestAttendedLease(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("owner-only Mac workspace")
	}
	s := fixture(t)
	host, stop := context.WithCancel(context.Background())
	defer stop()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if attachLease(ctx, s, cancel) == nil {
		t.Fatal("session opened without host")
	}
	ready := make(ready, 1)
	done := make(chan error, 1)
	go func() { done <- holdLease(host, s.root, ready) }()
	select {
	case <-ready:
	case e := <-done:
		t.Fatal(e)
	case <-time.After(time.Second):
		t.Fatal("host failed")
	}
	if e := attachLease(ctx, s, cancel); e != nil {
		t.Fatal(e)
	}
	if holdLease(ctx, s.root, ready) == nil {
		t.Fatal("duplicate host")
	}
	stop()
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("did not revoke")
	}
	if attachLease(context.Background(), s, cancel) == nil {
		t.Fatal("expired marker reopened session")
	}
}
func TestFixedDiagnostic(t *testing.T) {
	s := fixture(t)
	call(t, s, "mac_terminal", object{"command": "pwd"}, true)
}
