package main

import (
	"context"
	"errors"
	"image"
	"os"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// screenRect is in the OS input coordinate space: physical pixels of the
// virtual desktop on Windows and X11, points on macOS. X and Y can be negative.
type screenRect struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

func (r screenRect) contains(x, y int) bool {
	return x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H
}

type displayInfo struct {
	Index   int        `json:"index"`
	Primary bool       `json:"primary"`
	Rect    screenRect `json:"rect"`
	Scale   int        `json:"scale_percent,omitempty"` // 100, 125, 150; 0 = unknown
	Name    string     `json:"name,omitempty"`
}

type captureFrame struct {
	Image *image.RGBA // may be larger than Area on macOS Retina
	Area  screenRect
}

type nativeStatus struct {
	Backend   string   `json:"backend"` // "win32" | "x11" | "wayland" | "macos" | "none"
	Capture   bool     `json:"capture"`
	Pointer   bool     `json:"pointer"`
	Keyboard  bool     `json:"keyboard"`
	Unicode   bool     `json:"unicode_text"`
	Indicator string   `json:"indicator"`      // "topmost" | "window" | "notification" | "none"
	Consent   string   `json:"consent_prompt"` // "dialog" | "terminal" | "none"
	Hotkey    string   `json:"stop_hotkey,omitempty"`
	Session   string   `json:"session_state"`      // "ok" | "protected" | "no_desktop" | "unknown"
	DPI       string   `json:"dpi_mode,omitempty"` // windows only
	Tools     []string `json:"tools,omitempty"`    // linux: tools picked
	Problems  []string `json:"problems,omitempty"` // exact sentences for the user
}

// nativeBackend is one operating system's hands and eyes. Every method that
// injects input calls inputGate first.
type nativeBackend interface {
	Status() nativeStatus // cheap, no side effects, no prompts
	Displays() ([]displayInfo, error)
	Capture(ctx context.Context, area screenRect) (*captureFrame, error)
	CursorPos() (x, y int, err error)
	MoveTo(ctx context.Context, x, y int) error
	Click(ctx context.Context, x, y int, button string, count int) error
	Drag(ctx context.Context, x1, y1, x2, y2 int, button string) error
	Scroll(ctx context.Context, x, y, dx, dy int) error // notches; +dy down, +dx right
	TypeText(ctx context.Context, text string) error
	KeyChord(ctx context.Context, keys []string) error // normalizeKeys output, see chordKeys
	ReleaseAll(ctx context.Context) error              // lifts everything this adapter still holds down
	ForegroundWindow() (title, app string)
}

// ---- Input gate ----

var inputPauseCount atomic.Int32

// pauseInput blocks every injected click and key until resume is called. It is
// held while a consent prompt is open, so no job can press "Allow" for the user.
func pauseInput() (resume func()) {
	inputPauseCount.Add(1)
	return sync.OnceFunc(func() { inputPauseCount.Add(-1) })
}

func inputGate() error {
	if inputPauseCount.Load() > 0 {
		return errInputPaused
	}
	return nil
}

var inputRunCount atomic.Int32

// runInput runs f, a helper program that sends input, unless a prompt is open.
func runInput(f func() error) error {
	inputRunCount.Add(1) // before the check, so inputSettled cannot miss it
	defer inputRunCount.Add(-1)
	if e := inputGate(); e != nil {
		return e
	}
	return f()
}

// inputSettled waits until no helper program sends input any more. The caller
// holds pauseInput, so no new one starts.
func inputSettled(ctx context.Context) error {
	for inputRunCount.Load() > 0 {
		if e := sleepCtx(ctx, 10*time.Millisecond); e != nil {
			return e
		}
	}
	return nil
}

var (
	errInputPaused   = errors.New("a local approval prompt is open; input is paused until it is answered")
	errProtected     = errors.New("Windows is showing a protected screen (lock screen, sign-in, or an administrator approval prompt). Nabu Commander cannot see or control it and does not try to.")
	errElevated      = errors.New("the active window belongs to a program running as administrator. Windows blocks input from a normal program, and Nabu Commander does not bypass that.")
	errInputBlocked  = errors.New("Windows did not accept the input (another program is blocking input).")
	errCursorBlocked = errors.New("the mouse pointer did not move to the requested position; another program or a protected window is holding it.")
	errModifierHeld  = errors.New("a modifier key (Ctrl, Alt or Windows) is being held down on the keyboard; release it and try again.")
	errStopChord     = errors.New("that key combination is the local Stop shortcut and cannot be sent.")
	errSASChord      = errors.New("Ctrl+Alt+Delete is reserved by Windows and cannot be sent by a program.")
)

// ---- Stop shortcuts ----

var (
	stopChordMu   sync.Mutex
	stopChordList [][]string
)

// registerStopChord tells the backends which shortcut the indicator has
// registered, so KeyChord refuses to send it. The indicator calls unregister
// when it closes. keys is normalizeKeys output.
func registerStopChord(keys []string) (unregister func()) {
	own := slices.Clone(keys)
	stopChordMu.Lock()
	stopChordList = append(stopChordList, own)
	stopChordMu.Unlock()
	return sync.OnceFunc(func() {
		stopChordMu.Lock()
		defer stopChordMu.Unlock()
		i := slices.IndexFunc(stopChordList, func(k []string) bool { return slices.Equal(k, own) })
		stopChordList = slices.Delete(slices.Clone(stopChordList), i, i+1)
	})
}

func stopChords() [][]string {
	stopChordMu.Lock()
	defer stopChordMu.Unlock()
	return slices.Clone(stopChordList)
}

// ---- The Desktop the pilot loop uses ----

// nativeDesktop is a Desktop on top of a native backend: the primary display,
// addressed with 0-1000 coordinates.
type nativeDesktop struct{ backend nativeBackend }

var (
	nativeOnce   sync.Once
	nativeShared *nativeDesktop
)

// nativeDefault is the process-wide adapter, built on first use so commands
// that never touch the screen load nothing. nil when this OS has none.
func nativeDefault() *nativeDesktop {
	nativeOnce.Do(func() {
		if b := newNativeBackend(); b != nil {
			nativeShared = &nativeDesktop{backend: b}
		}
	})
	return nativeShared
}

// sysNative is the adapter sysDesktop uses, or nil for the older helper
// processes. macOS keeps those. NABU_WIN_INPUT=powershell brings them back on
// Windows for diagnosis; the input gate applies either way.
func sysNative() *nativeDesktop {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" && os.Getenv("NABU_WIN_INPUT") == "powershell" {
		return nil
	}
	return nativeDefault()
}

func (n *nativeDesktop) Status() nativeStatus { return n.backend.Status() }

func (n *nativeDesktop) primary() (displayInfo, error) {
	ds, e := n.backend.Displays()
	if e != nil {
		return displayInfo{}, e
	}
	if len(ds) == 0 {
		return displayInfo{}, errors.New("no display found")
	}
	return ds[max(0, slices.IndexFunc(ds, func(d displayInfo) bool { return d.Primary }))], nil
}

// Screenshot is a PNG of the primary display at full resolution.
func (n *nativeDesktop) Screenshot(ctx context.Context) ([]byte, error) {
	d, e := n.primary()
	if e != nil {
		return nil, e
	}
	f, e := n.backend.Capture(ctx, d.Rect)
	if e != nil {
		return nil, e
	}
	b, _, e := encodeFrame(f.Image, "png", 0)
	return b, e
}

// Do runs one action. Opening apps and links is not input and stays with the
// existing per-OS function.
func (n *nativeDesktop) Do(ctx context.Context, a Action) error {
	switch a.Kind {
	case "click", "move", "drag", "scroll", "type", "key":
	default:
		return legacyDo(ctx, a)
	}
	if e := validateAction(&a); e != nil {
		return e
	}
	switch a.Kind {
	case "type":
		return n.backend.TypeText(ctx, a.Text)
	case "key":
		mods, key, e := normalizeKeys(a.Keys)
		if e != nil {
			return e
		}
		return n.backend.KeyChord(ctx, chordKeys(mods, key))
	}
	d, e := n.primary()
	if e != nil {
		return e
	}
	x, y := relToScreen(d.Rect, *a.X, *a.Y)
	switch a.Kind {
	case "click":
		return n.backend.Click(ctx, x, y, a.Button, a.Count)
	case "drag":
		x2, y2 := relToScreen(d.Rect, *a.X2, *a.Y2)
		return n.backend.Drag(ctx, x, y, x2, y2, "left")
	case "scroll":
		return n.backend.Scroll(ctx, x, y, 0, a.DY)
	}
	return n.backend.MoveTo(ctx, x, y)
}

// relToScreen maps 0-1000 pilot coordinates onto a display.
func relToScreen(a screenRect, nx, ny int) (x, y int) {
	return a.X + toPixel(nx, a.W), a.Y + toPixel(ny, a.H)
}

// sleepCtx waits, or returns the context's error as soon as it ends.
func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// dragPath lists the points between the ends of a drag: first one just past
// the distance at which programs start a drag, then steps of at most step
// pixels on either axis.
func dragPath(x1, y1, x2, y2, threshold, step int) (points [][2]int) {
	dx, dy := x2-x1, y2-y1
	length := max(dx, -dx, dy, -dy)
	at := func(d int) [2]int { return [2]int{x1 + dx*d/length, y1 + dy*d/length} }
	for d := threshold; d < length; d += step {
		points = append(points, at(d))
	}
	return points
}
