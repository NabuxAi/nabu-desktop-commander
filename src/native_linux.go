package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// linuxBackend drives the desktop with the helper programs planLinuxBackend
// picks. The plan is made again for every action, because tools and the
// ydotool daemon come and go; that costs a few file lookups.
type linuxBackend struct {
	input sync.Mutex // one helper sends input at a time
	dirty bool       // a button or key may still be down

	sizeMu sync.Mutex
	size   screenRect // Wayland desktop in input units
	sizeAt time.Time
}

var linuxShared = &linuxBackend{}

func newNativeBackend() nativeBackend { return linuxShared }

func linuxTools() linuxPlan { return planLinuxBackend(os.Getenv, linuxLook) }

func linuxLook(name string) bool {
	if _, e := exec.LookPath(name); e != nil {
		return false
	}
	return name != "ydotool" || ydotoolReady()
}

// ydotoolReady connects to the daemon's socket and sends nothing. Versions
// before 1.0 use another socket type and other arguments, so they fail here.
func ydotoolReady() bool {
	c, e := net.Dial("unixgram", ydotoolSocket(os.Getenv))
	if e != nil {
		return false
	}
	c.Close()
	return true
}

// ---- Lock screen ----

var linuxLock struct {
	sync.Mutex
	state string
	at    time.Time
}

var errLinuxLocked = errors.New("The screen is locked. Nabu Commander does not see or control a locked screen.")

// linuxSessionState is "no_desktop", "protected" (locked), "ok", or "unknown"
// when the desktop does not tell systemd whether it is locked.
func linuxSessionState() string {
	if detectLinuxSession(os.Getenv) == "none" {
		return "no_desktop"
	}
	linuxLock.Lock()
	defer linuxLock.Unlock()
	if time.Since(linuxLock.at) > 2*time.Second {
		linuxLock.state = "unknown"
		id := os.Getenv("XDG_SESSION_ID")
		if id == "" {
			id = "auto"
		}
		switch out, _ := quickTool("loginctl", "show-session", id, "-p", "LockedHint", "--value"); out {
		case "yes":
			linuxLock.state = "protected"
		case "no":
			linuxLock.state = "ok"
		}
		linuxLock.at = time.Now()
	}
	return linuxLock.state
}

func linuxUnlocked() error {
	if linuxSessionState() == "protected" {
		return errLinuxLocked
	}
	return nil
}

// quickTool runs a program that answers a question.
func quickTool(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, e := runTool(ctx, nil, name, args...)
	return strings.TrimSpace(string(out)), e
}

func (b *linuxBackend) Status() nativeStatus {
	p := linuxTools()
	s := nativeStatus{Backend: p.Session, Capture: p.Capture != "", Pointer: p.Pointer != "", Keyboard: p.Text != "" && p.Keys != "",
		Unicode: p.Unicode, Session: linuxSessionState(), Tools: p.tools(), Problems: p.Problems}
	ind := newIndicator()
	s.Indicator = ind.Level()
	if none, ok := ind.(noIndicator); ok && !slices.Contains(s.Problems, none.reason) {
		s.Problems = append(s.Problems, none.reason)
	}
	kind, problem := osConsent()
	s.Consent = kind
	if problem != "" {
		s.Problems = append(s.Problems, problem)
	}
	if s.Session == "protected" {
		s.Problems = append(s.Problems, errLinuxLocked.Error())
	}
	if p.Pointer != "" || p.Keys != "" {
		s.Problems = append(s.Problems, linuxNoHotkey)
	}
	return s
}

// ---- Screen ----

func (b *linuxBackend) Displays() ([]displayInfo, error) {
	p := linuxTools()
	switch p.Session {
	case "none":
		return nil, errors.New(linuxNoSession)
	case "x11":
		if out, e := quickTool("xrandr", "--listactivemonitors"); e == nil {
			if ds := parseMonitors(out); len(ds) > 0 {
				return ds, nil
			}
		}
		out, e := quickTool("xdotool", "getdisplaygeometry")
		if e != nil {
			return nil, e
		}
		d := displayInfo{Primary: true}
		if _, e = fmt.Sscan(out, &d.Rect.W, &d.Rect.H); e != nil {
			return nil, fmt.Errorf("display size: %v", e)
		}
		return []displayInfo{d}, nil
	}
	b.sizeMu.Lock()
	size, at := b.size, b.sizeAt
	b.sizeMu.Unlock()
	if size.W == 0 || time.Since(at) > 30*time.Second {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var e error
		if _, size, e = b.grab(ctx, p); e != nil {
			return nil, e
		}
	}
	return []displayInfo{{Primary: true, Rect: size}}, nil
}

// grab captures the whole desktop and says how large it is in input units.
func (b *linuxBackend) grab(ctx context.Context, p linuxPlan) (image.Image, screenRect, error) {
	if p.Capture == "" {
		return nil, screenRect{}, p.captureProblem()
	}
	if e := linuxUnlocked(); e != nil {
		return nil, screenRect{}, e
	}
	img, e := linuxShot(ctx, p.Capture)
	if e != nil {
		return nil, screenRect{}, e
	}
	size := screenRect{W: img.Bounds().Dx(), H: img.Bounds().Dy()}
	if p.Session != "wayland" {
		return img, size, nil
	}
	if p.Capture == "grim" { // at scale 1 one pixel is one input unit
		out, e := runTool(ctx, nil, "grim", "-s", "1", "-")
		if e != nil {
			return nil, screenRect{}, e
		}
		c, e := png.DecodeConfig(bytes.NewReader(out))
		if e != nil {
			return nil, screenRect{}, fmt.Errorf("grim: %v", e)
		}
		size = screenRect{W: c.Width, H: c.Height}
	}
	b.sizeMu.Lock()
	b.size, b.sizeAt = size, time.Now()
	b.sizeMu.Unlock()
	return img, size, nil
}

func linuxShot(ctx context.Context, tool string) (image.Image, error) {
	dir, e := os.MkdirTemp("", "nabu-shot") // only this user can read it
	if e != nil {
		return nil, e
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "s.png")
	args, toFile := linuxCaptureArgs(tool, file)
	out, e := runTool(ctx, nil, tool, args...)
	if e != nil {
		return nil, e
	}
	// These tools can exit before the file is complete.
	for end := time.Now().Add(3 * time.Second); ; {
		if toFile {
			out, e = os.ReadFile(file)
		}
		var img image.Image
		if e == nil {
			if img, e = png.Decode(bytes.NewReader(out)); e == nil {
				return img, nil
			}
		}
		if !toFile || time.Now().After(end) {
			return nil, fmt.Errorf("%s did not produce a screenshot: %v", tool, e)
		}
		if e = sleepCtx(ctx, 50*time.Millisecond); e != nil {
			return nil, e
		}
	}
}

func (b *linuxBackend) Capture(ctx context.Context, area screenRect) (*captureFrame, error) {
	img, desktop, e := b.grab(ctx, linuxTools())
	if e != nil {
		return nil, e
	}
	return cropFrame(img, desktop, area)
}

func (b *linuxBackend) CursorPos() (x, y int, err error) {
	if detectLinuxSession(os.Getenv) != "x11" {
		return 0, 0, errors.New("the pointer position is not available on this desktop")
	}
	out, e := quickTool("xdotool", "getmouselocation", "--shell")
	if e != nil {
		return 0, 0, e
	}
	v := parseShellInts(out)
	return v["X"], v["Y"], nil
}

func (b *linuxBackend) ForegroundWindow() (title, app string) {
	if detectLinuxSession(os.Getenv) != "x11" {
		return "", ""
	}
	title, _ = quickTool("xdotool", "getactivewindow", "getwindowname")
	if pid, e := quickTool("xdotool", "getactivewindow", "getwindowpid"); e == nil {
		comm, _ := os.ReadFile("/proc/" + filepath.Base(pid) + "/comm")
		app = strings.TrimSpace(string(comm))
	}
	return title, app
}

// ---- Input ----

// act runs the helpers for one action. A failure in the middle, for example of
// a drag, never leaves a button or key down.
func (b *linuxBackend) act(ctx context.Context, build func(linuxPlan) ([]toolCall, error)) error {
	if e := inputGate(); e != nil {
		return e
	}
	p := linuxTools()
	calls, e := build(p)
	if e != nil {
		return e
	}
	b.input.Lock()
	defer b.input.Unlock()
	for _, c := range calls {
		if e = cmp.Or(ctx.Err(), linuxUnlocked()); e != nil {
			break
		}
		if e = runInput(func() error { b.dirty = true; return linuxRun(ctx, c) }); e != nil {
			break
		}
		if e = sleepCtx(ctx, c.Pause); e != nil {
			break
		}
	}
	if e != nil {
		b.release(p)
		return e
	}
	b.dirty = false
	return nil
}

// linuxRun finishes even when the action is cancelled: a helper killed between
// key down and key up leaves the key down.
func linuxRun(ctx context.Context, c toolCall) error {
	_, e := runToolEnv(context.WithoutCancel(ctx), utf8Env(), []byte(c.Stdin), c.Name, c.Args...)
	return e
}

func (b *linuxBackend) release(p linuxPlan) error {
	if !b.dirty {
		return nil
	}
	for _, c := range linuxRelease(p) {
		if e := linuxRun(context.Background(), c); e != nil {
			return e
		}
	}
	b.dirty = false
	return nil
}

// ReleaseAll works after its context has ended and while input is paused: it
// only lifts what an action of ours may have left down.
func (b *linuxBackend) ReleaseAll(context.Context) error {
	b.input.Lock()
	defer b.input.Unlock()
	return b.release(linuxTools())
}

func (b *linuxBackend) MoveTo(ctx context.Context, x, y int) error {
	return b.act(ctx, func(p linuxPlan) ([]toolCall, error) { return linuxMove(p, x, y) })
}

func (b *linuxBackend) Click(ctx context.Context, x, y int, button string, count int) error {
	return b.act(ctx, func(p linuxPlan) ([]toolCall, error) { return linuxClick(p, x, y, button, count) })
}

func (b *linuxBackend) Drag(ctx context.Context, x1, y1, x2, y2 int, button string) error {
	return b.act(ctx, func(p linuxPlan) ([]toolCall, error) { return linuxDrag(p, x1, y1, x2, y2, button) })
}

func (b *linuxBackend) Scroll(ctx context.Context, x, y, dx, dy int) error {
	return b.act(ctx, func(p linuxPlan) ([]toolCall, error) { return linuxScroll(p, x, y, dx, dy) })
}

func (b *linuxBackend) TypeText(ctx context.Context, text string) error {
	return b.act(ctx, func(p linuxPlan) ([]toolCall, error) { return linuxType(p, text) })
}

func (b *linuxBackend) KeyChord(ctx context.Context, keys []string) error {
	return b.act(ctx, func(p linuxPlan) ([]toolCall, error) { return linuxKeys(p, keys) })
}
