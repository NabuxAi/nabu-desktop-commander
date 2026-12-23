package main

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"time"
)

// osConsent says how this computer can ask for approval ("dialog", "terminal"
// or "none") and, when it cannot, why. Cheap, shows nothing.
func osConsent() (kind, problem string) {
	if !fileExists(osascript) {
		return "none", "No way to ask for approval on this Mac: " + osascript + " is missing."
	}
	return "dialog", ""
}

// osConfirm: see confirmSpec for the answers it may give.
func osConfirm(ctx context.Context, c confirmSpec) string {
	c.Title, c.Body = visibleText(c.Title), visibleText(c.Body)
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	return askReadably(func() string { return macConfirm(ctx, c) })
}

func macConfirm(ctx context.Context, c confirmSpec) string {
	if ctx.Err() != nil {
		return "timeout"
	}
	cmd := exec.CommandContext(ctx, osascript, macConfirmArgs(c)...)
	cmd.WaitDelay = time.Second
	var out, errout bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errout
	e := cmd.Run()
	if ctx.Err() != nil { // the dialog was taken down, whatever it answered
		return "timeout"
	}
	code := 0
	if exit := (*exec.ExitError)(nil); errors.As(e, &exit) {
		code = exit.ExitCode()
	} else if e != nil {
		return "unavailable"
	}
	return macConfirmAnswer(code, out.String(), errout.String())
}
