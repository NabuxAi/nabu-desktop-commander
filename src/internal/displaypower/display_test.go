package displaypower

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestExactPairOnly(t *testing.T) {
	for _, n := range []int{0, 1, 3, 4} {
		report, err := turnOff(context.Background(), func() (int, error) { return n, nil }, nil, nil)
		if err == nil || report.Sent || report.SessionOff || report.ActiveTargets != n {
			t.Fatal(report, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := turnOff(ctx, nil, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := turnOff(context.Background(), func() (int, error) { return 2, errors.New("topology changed") }, nil, nil); err == nil {
		t.Fatal("uncertain topology")
	}
}

func TestStandbyVerificationAndCleanup(t *testing.T) {
	for _, tc := range []struct {
		name           string
		read           func() bool
		fail, verified bool
	}{
		{"confirmed", func() bool { return true }, false, true},
		{"still on", func() bool { return false }, false, false},
		{"no observer", nil, false, false},
		{"send failed", func() bool { return true }, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
			defer cancel()
			sent, stopped := 0, 0
			report, err := turnOff(ctx, func() (int, error) { return 2, nil }, func() (func() bool, func()) { return tc.read, func() { stopped++ } }, func() error {
				sent++
				if tc.fail {
					return errors.New("timeout")
				}
				return nil
			})
			if sent != 1 || stopped != 1 || report.Sent == tc.fail || report.SessionOff != tc.verified || (err == nil) != tc.verified {
				t.Fatal(report, err, sent, stopped)
			}
		})
	}
}
