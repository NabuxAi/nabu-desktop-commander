package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const inkTTL = 20 * time.Second
const inkHelp = "For draw use 'shape color x y size [fill]', e.g. 'circle red 800 200 medium'. Shapes: circle, box, arrow, line, heart, star, house, sun, flower, tree, smile, alien. Colors: red, blue, green, yellow, purple, white, orange, pink, teal, black, brown, gray. Optional fill is a second color for closed shapes. x and y are integers 0-1000 from top left on the primary display, at the shape center or arrow tip. Size: small, medium, large. 'clear' removes remote marks only. Marks expire after 60 seconds. Requires draw in device_status and a local Ink session."

const inkColor = "(red|blue|green|yellow|purple|white|orange|pink|teal|black|brown|gray)"
const inkAt = " " + inkColor + " (0|[1-9][0-9]{0,2}|1000) (0|[1-9][0-9]{0,2}|1000) (small|medium|large)"

var inkPattern = regexp.MustCompile("^(clear|(arrow|line)" + inkAt + "|(circle|box|heart|star|house|sun|flower|tree|smile|alien)" + inkAt + "( " + inkColor + ")?)$")
var inkNonce = regexp.MustCompile("^[a-f0-9]{32}$")
var errInk = errors.New("open Nabu Ink and enable the cloud button on this computer")

func inkExpired(j *Job) bool { return (j.Operation == "draw" || j.Operation == "media") && time.Since(j.Created) >= inkTTL }

// Never send microphone control, arbitrary text, paths, or OS input to the helper.
// The owner must enable both this agent and the active overlay session.
func inkSession(cfg Config) (string, int64, error) {
	if !cfg.AllowScreenDraw {
		return "", 0, errors.New("screen drawing disabled by local policy")
	}
	home, e := os.UserHomeDir()
	if e != nil {
		return "", 0, errInk
	}
	dir := filepath.Join(home, ".nabu-ink")
	info, e := os.Lstat(dir)
	if e != nil || !info.IsDir() || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		return "", 0, errInk
	}
	file := filepath.Join(dir, "active")
	info, e = os.Lstat(file)
	if e != nil || !info.Mode().IsRegular() || info.Size() > 64 || time.Since(info.ModTime()) > 6*time.Second {
		return "", 0, errInk
	}
	raw, e := os.ReadFile(file)
	nonce, started, ok := strings.Cut(string(raw), " ")
	if e != nil || !ok || !inkNonce.MatchString(nonce) {
		return "", 0, errInk
	}
	ms, e := strconv.ParseInt(started, 10, 64)
	if e != nil || ms <= 0 {
		return "", 0, errInk
	}
	return filepath.Join(dir, nonce), ms, nil
}

func inkJob(ctx context.Context, j *Job, cfg Config) Result {
	fail := func(message string) Result { return Result{ExitCode: -1, Error: message} }
	if j.Operation != "draw" || !inkPattern.MatchString(j.Path) {
		return fail("invalid drawing")
	}
	session, ms, e := inkSession(cfg)
	if e != nil {
		return fail(e.Error())
	}
	if ctx.Err() != nil || inkExpired(j) || j.Created.UnixMilli() < ms || time.Until(j.Created) > 5*time.Second {
		return fail("drawing expired or from another session")
	}
	var id [16]byte
	if _, e = rand.Read(id[:]); e != nil {
		return fail("cannot create drawing ID")
	}
	base := session + "-" + hex.EncodeToString(id[:])
	part, req, ack := base+".tmp", base+".ink", base+".ok"
	defer os.Remove(part)
	defer os.Remove(ack)
	defer os.Remove(req)
	if os.WriteFile(part, []byte(j.Path), 0600) != nil || os.Rename(part, req) != nil {
		return fail("cannot queue drawing locally")
	}
	timer := time.NewTimer(3500 * time.Millisecond)
	defer timer.Stop()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return fail("drawing cancelled")
		case <-timer.C:
			return fail("Nabu Ink did not confirm drawing")
		case <-tick.C:
			if s, e := os.Lstat(ack); e == nil && s.Mode().IsRegular() {
				return Result{ExitCode: 0, Stdout: "Nabu Ink accepted the drawing on the primary display."}
			}
		}
	}
}
