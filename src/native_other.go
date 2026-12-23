//go:build !windows && !linux && !darwin

package main

import (
	"context"
	"runtime"
)

func newNativeBackend() nativeBackend { return nil }

func newIndicator() Indicator {
	return noIndicator{"the on-screen indicator is not supported on " + runtime.GOOS}
}

func osConfirm(ctx context.Context, c confirmSpec) string { return "unavailable" }

func osConsent() (kind, problem string) {
	return "none", "asking for approval is not supported on " + runtime.GOOS
}
