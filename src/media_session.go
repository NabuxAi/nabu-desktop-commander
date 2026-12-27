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
	"time"
)

// An independent, opt-in panel grant. No general shell, microphone access,
// filenames or returned library contents. Nothing is read from saved config.
const mediaHelp = "For media use dim, bright, reset, brightness 20..100, mute, unmute, volume 0..80, pause, resume, stop_music or play TITLE. Requires media in device_status and an active local grant. Accepted does not confirm playback."

var mediaPattern = regexp.MustCompile("^(dim|bright|reset|mute|unmute|pause|resume|stop_music|brightness ([2-9][0-9]|100)|volume ([0-9]|[1-7][0-9]|80)|play [\\pL\\pN][\\pL\\pN\\pM _'-]{0,79})$")

func validMedia(s string) bool { return len(s) <= 256 && mediaPattern.MatchString(s) }

var noMedia = errors.New("enable an active media session on this computer")

func mediaSession(cfg Config) (string, error) {
	if !inkNonce.MatchString(cfg.panelMedia) {
		return "", noMedia
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", noMedia
	}
	dir := filepath.Join(home, ".nabu-media")
	d, err := os.Lstat(dir)
	if err != nil || !d.IsDir() || (runtime.GOOS != "windows" && d.Mode().Perm()&0077 != 0) {
		return "", noMedia
	}
	file := filepath.Join(dir, "active")
	f, err := os.Lstat(file)
	if err != nil || !f.Mode().IsRegular() || f.Size() != 32 || time.Since(f.ModTime()) > 6*time.Second {
		return "", noMedia
	}
	raw, err := os.ReadFile(file)
	if err != nil || string(raw) != cfg.panelMedia {
		return "", noMedia
	}
	return filepath.Join(dir, cfg.panelMedia), nil
}
func mediaJob(ctx context.Context, job *Job, cfg Config) Result {
	fail := func(s string) Result { return Result{ExitCode: -1, Error: s} }
	if job.Operation != "media" || !validMedia(job.Path) {
		return fail("invalid media action")
	}
	dir, err := mediaSession(cfg)
	if err != nil {
		return fail(noMedia.Error())
	}
	if ctx.Err() != nil || job.Created.Before(cfg.mediaSince) || time.Since(job.Created) >= inkTTL || time.Until(job.Created) > 5*time.Second {
		return fail("expired media session")
	}
	var id [16]byte
	if _, err = rand.Read(id[:]); err != nil {
		return fail("request ID unavailable")
	}
	stem := dir + "-" + hex.EncodeToString(id[:])
	tmp, req, ack := stem+".tmp", stem+".media", stem+".ok"
	defer os.Remove(tmp)
	defer os.Remove(req)
	defer os.Remove(ack)
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fail("request unavailable")
	}
	_, err = f.WriteString(job.Path)
	if f.Close() != nil || err != nil || os.Rename(tmp, req) != nil {
		return fail("request unavailable")
	}
	clock := time.NewTicker(50 * time.Millisecond)
	defer clock.Stop()
	timeout := time.NewTimer(4 * time.Second)
	defer timeout.Stop()
	for {
		select {
		case <-ctx.Done():
			return fail("media cancelled")
		case <-timeout.C:
			return fail("local media action not confirmed")
		case <-clock.C:
			if info, e := os.Lstat(ack); e == nil && info.Mode().IsRegular() {
				return Result{Stdout: "Pilot accepted the media request. Check output on the device."}
			}
			if _, err := mediaSession(cfg); err != nil {
				return fail(noMedia.Error())
			}
		}
	}
}
