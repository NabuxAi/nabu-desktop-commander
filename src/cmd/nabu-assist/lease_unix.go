//go:build darwin || linux

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
	"time"
)

// The lock, not the contents of a file, is the authority. Killing or
// interrupting the visible host drops it even after an unclean shutdown.
const marker = ".nabu-assist.lock"

func leaseFile(root *os.Root, create bool) (*os.File, error) {
	flags := os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	if create {
		flags = os.O_CREATE | os.O_RDWR | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	}
	f, err := root.OpenFile(marker, flags, 0600)
	if err != nil {
		return nil, errors.New("Start Assist-Mac.command on this Mac first")
	}
	st, e := f.Stat()
	if e != nil || !validDoc(st) || st.Mode().Perm() != 0600 {
		f.Close()
		return nil, errors.New("Invalid session lock")
	}
	return f, nil
}
func holdLease(ctx context.Context, root *os.Root, out io.Writer) error {
	f, err := leaseFile(root, true)
	if err != nil {
		return err
	}
	defer f.Close()
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errors.New("An assistance window is already open")
	}
	until := time.Now().Add(20 * time.Minute)
	if f.Truncate(0) != nil {
		return errors.New("Cannot start session")
	}
	if _, err = fmt.Fprintln(f, randomID(), until.Unix()); err != nil {
		return err
	}
	fmt.Fprintln(out, "Mac Assist • waiting for your private MCP client until", until.Format("15:04:05"))
	fmt.Fprintln(out, "Every action needs approval on this Mac. Press Control+C here to end access.")
	select {
	case <-ctx.Done():
	case <-time.After(time.Until(until)):
	}
	fmt.Fprintln(out, "Mac Assist closed.")
	return nil
}
func attachLease(ctx context.Context, s *session, cancel context.CancelFunc) error {
	f, err := leaseFile(s.root, false)
	if err != nil {
		return err
	}
	active := func() bool {
		e := syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
		if e == nil {
			syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		}
		return errors.Is(e, syscall.EWOULDBLOCK)
	}
	var id string
	var end int64
	if _, e := fmt.Fscan(f, &id, &end); e != nil || len(id) != 32 || !active() || end <= time.Now().Unix() {
		f.Close()
		return errors.New("Start Assist-Mac.command on this Mac first")
	}
	s.until = minTime(time.Unix(end, 0), s.until)
	go func() {
		defer f.Close()
		defer cancel()
		tick := time.NewTicker(150 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				var b [32]byte
				if _, e := f.ReadAt(b[:], 0); e != nil || string(b[:]) != id || !active() {
					return
				}
			}
		}
	}()
	return nil
}
