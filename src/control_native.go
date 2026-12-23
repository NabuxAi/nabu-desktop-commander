package main

import (
	"cmp"
	"context"
	"errors"
	"image"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// This file connects control sessions (control_adapter.go) to the real screen,
// mouse and keyboard (native.go), the control bar (indicator.go) and the
// approval prompt (consent_prompt.go).

func init() {
	controlDesktopFactory = func() ControlDesktop {
		if n := nativeDefault(); n != nil {
			return nativeControlDesktop{n}
		}
		return legacyControlDesktop{}
	}
	controlUIFactory = func(hotkey string) ControlUI { return newNativeControlUI(hotkey) }
}

// nativeControlBar is the bar of the running session. Without one the desktop
// below neither looks at the screen nor touches mouse and keyboard, whatever
// its caller believes about the session.
var nativeControlBar atomic.Pointer[nativeBar]

type nativeBar struct {
	Indicator
	session context.Context // ends with Stop, with the bar, or with Hide
}

var errNativeNoBar = errors.New("the control bar is not on the screen, so nothing is seen or controlled")

// ---- Desktop ----

type nativeControlDesktop struct{ *nativeDesktop }

func (n nativeControlDesktop) Probe(context.Context) ControlProbe {
	s := n.backend.Status()
	p := ControlProbe{Reason: strings.Join(s.Problems, " ")}
	add := func(on bool, name string) {
		if on {
			p.Caps = append(p.Caps, name)
		}
	}
	add(s.Capture, "screenshot")
	add(s.Pointer, "mouse")
	add(s.Keyboard, "keyboard")
	add(s.Keyboard && s.Unicode, "unicode_text")
	add(s.Keyboard && !s.Unicode, "ascii_text_only")
	ds, _ := n.backend.Displays()
	add(len(ds) > 1, "multi_display")
	if len(p.Caps) == 0 {
		p.Reason = cmp.Or(p.Reason, "this desktop can be neither seen nor controlled")
		return p
	}
	bar, hotkey, why := newNativeControlUI("").Available()
	add(bar, "indicator")
	add(hotkey, "hotkey")
	p.Reason = strings.TrimSpace(p.Reason + " " + why)
	return p
}

// controlDisplay describes a display before anything was captured from it.
// Only a Mac has more pixels than input units.
func (d displayInfo) controlDisplay() ControlDisplay {
	c := ControlDisplay{Index: d.Index, Primary: d.Primary, X: d.Rect.X, Y: d.Rect.Y, W: d.Rect.W, H: d.Rect.H,
		PxW: d.Rect.W, PxH: d.Rect.H, Scale: float64(d.Scale) / 100}
	if runtime.GOOS == "darwin" && d.Scale > 100 {
		c.PxW, c.PxH = c.W*d.Scale/100, c.H*d.Scale/100
	}
	return c
}

func (n nativeControlDesktop) Displays(context.Context) ([]ControlDisplay, error) {
	ds, e := n.backend.Displays()
	if e != nil {
		return nil, e
	}
	var out []ControlDisplay
	for _, d := range ds {
		out = append(out, d.controlDisplay())
	}
	return out, nil
}

func (n nativeControlDesktop) display(index int) (displayInfo, error) {
	ds, e := n.backend.Displays()
	if e != nil {
		return displayInfo{}, e
	}
	for _, d := range ds {
		if d.Index == index {
			return d, nil
		}
	}
	return displayInfo{}, errors.New("this display is not connected")
}

// Capture returns the display at full resolution with the pointer drawn in:
// the operating systems leave it out, and the AI could not tell where it is.
func (n nativeControlDesktop) Capture(ctx context.Context, index int) (image.Image, ControlDisplay, error) {
	if nativeControlBar.Load() == nil {
		return nil, ControlDisplay{}, errNativeNoBar
	}
	d, e := n.display(index)
	if e != nil {
		return nil, ControlDisplay{}, e
	}
	f, e := n.backend.Capture(ctx, d.Rect)
	if e != nil {
		return nil, ControlDisplay{}, e
	}
	c, size := d.controlDisplay(), f.Image.Rect
	c.PxW, c.PxH = size.Dx(), size.Dy()
	if x, y, e := n.backend.CursorPos(); e == nil && d.Rect.contains(x, y) {
		drawCursorMarker(f.Image, size.Min.X+(x-c.X)*c.PxW/c.W, size.Min.Y+(y-c.Y)*c.PxH/c.H)
	}
	return f.Image, c, nil
}

// act runs one input while a session is running, and ends it halfway when the
// person presses Stop. First the bar moves away from the points about to be
// used: it is not in the picture the AI sees, so the AI cannot avoid it.
func (n nativeControlDesktop) act(ctx context.Context, input func(context.Context) error, points ...[2]int) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	if e := inputGate(); e != nil {
		return e
	}
	bar := nativeControlBar.Load()
	if bar == nil {
		return errNativeNoBar
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(bar.session, cancel)()
	for _, p := range points {
		bar.Dodge(p[0], p[1])
	}
	if len(points) > 0 && runtime.GOOS != "windows" { // there the bar belongs to another program
		if e := sleepCtx(ctx, 60*time.Millisecond); e != nil {
			return e
		}
	}
	return input(ctx)
}

func (n nativeControlDesktop) Input(ctx context.Context, in ControlInput) error {
	var points [][2]int
	switch in.Kind {
	case "type", "key":
	case "drag":
		points = [][2]int{{in.X, in.Y}, {in.X2, in.Y2}}
	case "move", "click", "scroll":
		points = [][2]int{{in.X, in.Y}}
	default:
		return errors.New("unknown input " + in.Kind)
	}
	if len(points) > 0 {
		d, e := n.display(in.Display)
		if e != nil {
			return e
		}
		for _, p := range points {
			if !d.Rect.contains(p[0], p[1]) {
				return errors.New("the point is outside the display")
			}
		}
	}
	return n.act(ctx, func(ctx context.Context) error {
		button := cmp.Or(in.Button, "left")
		switch in.Kind {
		case "move":
			return n.backend.MoveTo(ctx, in.X, in.Y)
		case "click":
			return n.backend.Click(ctx, in.X, in.Y, button, max(in.Count, 1))
		case "drag":
			return n.backend.Drag(ctx, in.X, in.Y, in.X2, in.Y2, button)
		case "scroll":
			return n.backend.Scroll(ctx, in.X, in.Y, in.DX, in.DY)
		case "type":
			return n.backend.TypeText(ctx, in.Text)
		}
		return n.backend.KeyChord(ctx, chordKeys(in.Mods, in.Key))
	}, points...)
}

func (n nativeControlDesktop) ReleaseAll(ctx context.Context) error { return n.backend.ReleaseAll(ctx) }

func (n nativeControlDesktop) ForegroundWindow() (title, app string) {
	return n.backend.ForegroundWindow()
}
func (n nativeControlDesktop) CursorPos() (x, y int, err error) { return n.backend.CursorPos() }

// Screenshot and Do are what a computer_task uses.
func (n nativeControlDesktop) Screenshot(ctx context.Context) ([]byte, error) {
	if nativeControlBar.Load() == nil {
		return nil, errNativeNoBar
	}
	return n.nativeDesktop.Screenshot(ctx)
}

func (n nativeControlDesktop) Do(ctx context.Context, a Action) error {
	var points [][2]int
	if d, e := n.primary(); e == nil {
		for _, p := range [][2]*int{{a.X, a.Y}, {a.X2, a.Y2}} {
			if p[0] != nil && p[1] != nil {
				x, y := relToScreen(d.Rect, *p[0], *p[1])
				points = append(points, [2]int{x, y})
			}
		}
	}
	return n.act(ctx, func(ctx context.Context) error { return n.nativeDesktop.Do(ctx, a) }, points...)
}

// ---- Prompt and bar ----

type nativeControlUI struct {
	keys   []string         // the stop shortcut the owner wants
	newBar func() Indicator // tests replace this

	showing sync.Mutex // one Show or Hide at a time
	mu      sync.Mutex
	bar     *nativeBar
	end     context.CancelFunc // of bar.session
	stopped chan struct{}
	why     string
}

func newNativeControlUI(hotkey string) *nativeControlUI {
	u := &nativeControlUI{keys: defaultStopKeys, newBar: newIndicator}
	if mods, key, e := normalizeKeys([]string{hotkey}); e == nil && hotkey != "" {
		u.keys = chordKeys(mods, key)
	}
	return u
}

func (u *nativeControlUI) live() *nativeBar {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.bar
}

// Available says whether a session could have its whole bar now: on top of
// other windows, and with a stop shortcut that works in every program.
func (u *nativeControlUI) Available() (indicator, hotkey bool, reason string) {
	var bar Indicator
	if b := u.live(); b != nil {
		bar = b.Indicator
	} else {
		bar = u.newBar()
	}
	indicator, hotkey = bar.Level() == "topmost", u.stopKey(bar) != ""
	switch missing, none := bar.(noIndicator); {
	case none:
		reason = missing.reason
	case !indicator:
		reason = "The control bar cannot be kept on top of other windows here."
	case !hotkey && runtime.GOOS == "darwin":
		reason = "The stop key needs the Accessibility permission (System Settings, Privacy & Security)."
	case !hotkey:
		reason = "No stop shortcut could be registered. Choose another one as control.stop_hotkey in the agent settings."
	}
	return indicator, hotkey, reason
}

// stopKey names the shortcut that works now or would work once the bar shows.
func (u *nativeControlUI) stopKey(bar Indicator) string {
	if p, ok := bar.(interface{ ProbeHotkey([]string) string }); ok {
		return p.ProbeHotkey(u.keys)
	}
	return bar.HotkeyLabel()
}

// Ask reports a refusal as false without an error, and no answer in time as
// context.DeadlineExceeded. Any other error means nobody could be asked.
func (u *nativeControlUI) Ask(ctx context.Context, p ControlPrompt) (bool, error) {
	r := promptConsent(ctx, consentRequest{Requester: p.Client, Device: p.Device, Minutes: p.Minutes, Purpose: p.Purpose,
		Hotkey: u.stopKey(u.newBar()), Timeout: p.Timeout})
	switch r.Reason {
	case "approved":
		return r.Approved, nil
	case "denied":
		return false, nil
	case "timeout":
		return false, context.DeadlineExceeded
	}
	return false, errors.New(cmp.Or(r.Detail, r.Reason))
}

// Show puts the bar on the screen. While it is there, Show only changes the
// text of the last action: nothing lengthens a session.
func (u *nativeControlUI) Show(b ControlBanner) error {
	u.showing.Lock()
	defer u.showing.Unlock()
	if bar := u.live(); bar != nil {
		if u.StopReason() != "" {
			return errBarStopped
		}
		bar.Update(b.Detail)
		return nil
	}
	ind := u.newBar()
	if ind.Level() != "topmost" {
		_, _, why := u.Available()
		return errors.New(why)
	}
	if e := ind.Show(indicatorOptions{Client: cleanLabel(b.Client, 60), Hotkey: u.keys, Expires: b.Expires}); e != nil {
		return e
	}
	if ind.HotkeyLabel() == "" {
		ind.Close()
		return errors.New("no stop shortcut could be registered")
	}
	if b.Detail != "" {
		ind.Update(b.Detail)
	}
	ctx, end := context.WithCancel(context.Background())
	bar, stopped := &nativeBar{ind, ctx}, make(chan struct{})
	u.mu.Lock()
	u.bar, u.end, u.stopped, u.why = bar, end, stopped, ""
	u.mu.Unlock()
	nativeControlBar.Store(bar)
	go func() {
		why := watchIndicator(ctx, ind.Stopped(), func() bool { return indicatorSeen(ind) }, indicatorGrace)
		if why == "" {
			return // Hide
		}
		if why != "button" && why != "hotkey" {
			why = "indicator_lost"
		}
		nativeControlBar.CompareAndSwap(bar, nil) // no more input, however long the session takes to end
		end()
		u.mu.Lock()
		u.why = why
		u.mu.Unlock()
		close(stopped)
	}()
	return nil
}

var errBarStopped = errors.New("the control bar has been stopped")

// Hide takes the bar away after a session has ended.
func (u *nativeControlUI) Hide() {
	u.showing.Lock()
	defer u.showing.Unlock()
	u.mu.Lock()
	bar, end := u.bar, u.end
	u.bar, u.end = nil, nil
	u.mu.Unlock()
	if bar == nil {
		return
	}
	nativeControlBar.CompareAndSwap(bar, nil)
	end()
	bar.Close()
}

// Stopped belongs to the bar that Show put up last; nil before the first one.
func (u *nativeControlUI) Stopped() <-chan struct{} {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.stopped
}

// StopReason is button, hotkey or indicator_lost once Stopped is closed.
func (u *nativeControlUI) StopReason() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.why
}

// HotkeyLabel is the stop shortcut the bar really has; empty without a bar.
func (u *nativeControlUI) HotkeyLabel() string {
	if bar := u.live(); bar != nil {
		return bar.HotkeyLabel()
	}
	return ""
}

func (u *nativeControlUI) ExcludedFromCapture() bool {
	bar := u.live()
	if bar == nil {
		return false
	}
	x, ok := bar.Indicator.(interface{ ExcludedFromCapture() bool })
	return ok && x.ExcludedFromCapture()
}
