package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
	"unsafe"
)

// osConsent says how this computer can ask for approval ("dialog", "terminal"
// or "none") and, when it cannot, why. Cheap, shows nothing.
func osConsent() (kind, problem string) {
	if len(linuxPrompters(confirmSpec{}, detectLinuxSession(os.Getenv), linuxLook)) > 0 {
		return "dialog", ""
	}
	if t := openTerminal(); t != nil {
		t.Close()
		return "terminal", ""
	}
	return "none", linuxNoConsent
}

// osConfirm: see confirmSpec for the answers it may give.
func osConfirm(ctx context.Context, c confirmSpec) string {
	if linuxSessionState() == "protected" {
		return "protected"
	}
	c.Title, c.Body = visibleText(c.Title), visibleText(c.Body)
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	for _, p := range linuxPrompters(c, detectLinuxSession(os.Getenv), linuxLook) {
		if a := askReadably(func() string { return linuxAsk(ctx, p) }); a != "unavailable" {
			return a
		}
	}
	return askReadably(func() string { return terminalAsk(ctx, c) })
}

func linuxAsk(ctx context.Context, p toolCall) string {
	if ctx.Err() != nil {
		return "timeout"
	}
	cmd := exec.CommandContext(ctx, p.Name, p.Args...)
	cmd.Env = helperEnv(os.Environ())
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
	return linuxPromptAnswer(p.Name, code, out.String(), errout.String())
}

// openTerminal opens the terminal this agent runs in, or returns nil. Being a
// character device is not enough for standard input, /dev/null is one too, and
// a background job that reads its terminal is stopped by the kernel.
func openTerminal() *os.File {
	raw, e := os.Stdin.SyscallConn()
	if e != nil {
		return nil
	}
	var foreground int32
	raw.Control(func(fd uintptr) {
		syscall.Syscall(syscall.SYS_IOCTL, fd, syscall.TIOCGPGRP, uintptr(unsafe.Pointer(&foreground)))
	})
	if int(foreground) != syscall.Getpgrp() {
		return nil
	}
	t, e := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if e != nil {
		return nil
	}
	return t
}

// dropTyped forgets the input that already waits in a terminal: it was typed
// before anybody could read the question.
func dropTyped(t *os.File) error {
	const flush = 0x540B // TCFLSH; package syscall does not have it on every platform
	raw, e := t.SyscallConn()
	if e != nil {
		return e
	}
	var failed syscall.Errno
	if e = raw.Control(func(fd uintptr) {
		_, _, failed = syscall.Syscall(syscall.SYS_IOCTL, fd, flush, syscall.TCIFLUSH)
	}); e != nil {
		return e
	}
	if failed != 0 {
		return failed
	}
	return nil
}

func terminalAsk(ctx context.Context, c confirmSpec) string {
	if ctx.Err() != nil {
		return "timeout"
	}
	t := openTerminal()
	if t == nil {
		return "unavailable"
	}
	defer t.Close()
	if e := t.SetReadDeadline(time.Now().Add(c.Timeout)); e != nil {
		return "unavailable" // a read that cannot be ended would outlive the question
	}
	defer context.AfterFunc(ctx, func() { t.SetReadDeadline(time.Now()) })()
	if _, e := t.WriteString(linuxTerminalText(c)); e != nil {
		return "unavailable"
	}
	if dropTyped(t) != nil {
		return "unavailable"
	}
	line, e := bufio.NewReader(t).ReadString('\n')
	switch {
	case ctx.Err() != nil || errors.Is(e, os.ErrDeadlineExceeded):
		t.WriteString("\n")
		return "timeout"
	case e != nil:
		return "no"
	}
	return terminalAnswer(line)
}
