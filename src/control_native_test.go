package main

import (
	"context"
	"errors"
	"image"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeIndicator is a bar that shows nothing and records what happens to it.
type fakeIndicator struct {
	level, hotkey string // hotkey is what Show registers
	probed        string // answer of ProbeHotkey
	showError     error
	stopped       chan string
	shown         bool
	closed, hides int
	opts          indicatorOptions
	lines         []string
	dodged        [][2]int
}

func newFakeIndicator() *fakeIndicator {
	return &fakeIndicator{level: "topmost", hotkey: "Ctrl+Alt+Shift+Esc", probed: "Ctrl+Alt+Shift+Esc", stopped: make(chan string, 1)}
}

func (f *fakeIndicator) Show(o indicatorOptions) error {
	f.opts, f.shown = o, f.showError == nil
	return f.showError
}
func (f *fakeIndicator) Update(line string) { f.lines = append(f.lines, line) }
func (f *fakeIndicator) Level() string      { return f.level }
func (f *fakeIndicator) Visible() bool      { return true }
func (f *fakeIndicator) Rect() screenRect   { return screenRect{} }
func (f *fakeIndicator) Dodge(x, y int)     { f.dodged = append(f.dodged, [2]int{x, y}) }
func (f *fakeIndicator) HideForCapture() (restore func()) {
	f.hides++
	return func() {}
}
func (f *fakeIndicator) HotkeyLabel() string {
	if !f.shown {
		return ""
	}
	return f.hotkey
}
func (f *fakeIndicator) ProbeHotkey([]string) string { return f.probed }
func (f *fakeIndicator) Stopped() <-chan string      { return f.stopped }
func (f *fakeIndicator) Close()                      { f.closed++ }

func nativeTestUI(t *testing.T, bars ...*fakeIndicator) *nativeControlUI {
	t.Helper()
	u := newNativeControlUI("")
	u.newBar = func() Indicator {
		if len(bars) == 0 {
			t.Fatal("another bar was made")
		}
		b := bars[0]
		if len(bars) > 1 {
			bars = bars[1:]
		}
		return b
	}
	t.Cleanup(u.Hide)
	return u
}

func ended(t *testing.T, c <-chan struct{}) {
	t.Helper()
	select {
	case <-c:
	case <-time.After(20 * time.Second):
		t.Fatal("Stopped was not closed")
	}
}

func TestControlNativeRegistersFactories(t *testing.T) {
	if _, ok := controlUIFactory("").(*nativeControlUI); !ok {
		t.Error("the bar and the prompt are not registered")
	}
	switch controlDesktopFactory().(type) {
	case nativeControlDesktop:
		if nativeDefault() == nil {
			t.Error("a desktop without a backend")
		}
	case legacyControlDesktop:
		if nativeDefault() != nil {
			t.Error("the native desktop is not registered")
		}
	}
	p := nativeControlDesktop{&nativeDesktop{backend: &fakeBackend{}}}.Probe(context.Background())
	if len(p.Caps) != 0 || p.Reason == "" {
		t.Errorf("a desktop that can do nothing: %+v", p)
	}
}

func TestControlNativeProbeCaps(t *testing.T) {
	caps := func(s nativeStatus, ds []displayInfo) []string {
		p := nativeControlDesktop{&nativeDesktop{backend: &fakeBackend{status: s, displays: ds}}}.Probe(context.Background())
		return slices.DeleteFunc(p.Caps, func(c string) bool { return c == "indicator" || c == "hotkey" }) // of this computer
	}
	for _, c := range []struct {
		status nativeStatus
		ds     []displayInfo
		want   []string
	}{
		{nativeStatus{Capture: true}, twoDisplays[:1], []string{"screenshot"}},
		{nativeStatus{Capture: true, Pointer: true, Keyboard: true, Unicode: true}, twoDisplays, []string{"screenshot", "mouse", "keyboard", "unicode_text", "multi_display"}},
		{nativeStatus{Keyboard: true}, nil, []string{"keyboard", "ascii_text_only"}},
	} {
		got := caps(c.status, c.ds)
		if !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v, want %v", c.status, got, c.want)
		}
		for _, name := range got {
			if !slices.Contains(controlCapNames, name) {
				t.Errorf("%s is not in the contract", name)
			}
		}
	}
}

func TestControlNativeNeedsBar(t *testing.T) {
	b := &fakeBackend{displays: twoDisplays}
	n := nativeControlDesktop{&nativeDesktop{backend: b}}
	ctx := context.Background()
	try := func() []error {
		_, _, e1 := n.Capture(ctx, 1)
		_, e2 := n.Screenshot(ctx)
		x := 5
		return []error{e1, e2, n.Input(ctx, ControlInput{Kind: "type", Text: "a"}), n.Input(ctx, ControlInput{Kind: "click", X: 5, Y: 5, Display: 1}),
			n.Do(ctx, Action{Kind: "click", X: &x, Y: &x, Button: "left", Count: 1})}
	}
	refused := func(when string) {
		t.Helper()
		for i, e := range try() {
			if !errors.Is(e, errNativeNoBar) {
				t.Errorf("%s, call %d: %v", when, i, e)
			}
		}
	}
	refused("without a session")
	bar := newFakeIndicator()
	u := nativeTestUI(t, bar)
	if e := u.Show(ControlBanner{Client: "My AI"}); e != nil {
		t.Fatal(e)
	}
	for i, e := range try() {
		if e != nil {
			t.Errorf("during a session, call %d: %v", i, e)
		}
	}
	bar.stopped <- "button"
	ended(t, u.Stopped())
	b.calls = nil
	refused("after Stop, before the session has been cleaned up")
	if len(b.calls) != 0 {
		t.Errorf("input after Stop: %q", b.calls)
	}
	if e := n.ReleaseAll(ctx); e != nil || !slices.Equal(b.calls, []string{"release"}) {
		t.Errorf("letting go must always work: %v %q", e, b.calls)
	}
}

func TestControlNativeInput(t *testing.T) {
	bar, b := newFakeIndicator(), &fakeBackend{displays: twoDisplays}
	n := nativeControlDesktop{&nativeDesktop{backend: b}}
	if e := nativeTestUI(t, bar).Show(ControlBanner{}); e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	for _, in := range []ControlInput{
		{Kind: "move", X: -1280, Y: 0},
		{Kind: "click", X: -1, Y: 719},
		{Kind: "click", X: 10, Y: 20, Button: "right", Count: 2, Display: 1},
		{Kind: "drag", X: 1, Y: 2, X2: 3, Y2: 4, Display: 1},
		{Kind: "scroll", X: 5, Y: 6, DX: -1, DY: 3, Display: 1},
		{Kind: "type", Text: "سلام"},
		{Kind: "key", Mods: []string{"ctrl", "shift"}, Key: "t"},
	} {
		if e := n.Input(ctx, in); e != nil {
			t.Errorf("%+v: %v", in, e)
		}
	}
	want := []string{"move -1280,0", "click -1,719 left x1", "click 10,20 right x2", "drag 1,2 3,4 left", "scroll 5,6 by -1,3", "type سلام", "keys ctrl shift t"}
	if !slices.Equal(b.calls, want) {
		t.Errorf("got  %q\nwant %q", b.calls, want)
	}
	if way := [][2]int{{-1280, 0}, {-1, 719}, {10, 20}, {1, 2}, {3, 4}, {5, 6}}; !reflect.DeepEqual(bar.dodged, way) {
		t.Errorf("the bar made way for %v", bar.dodged)
	}
	b.calls = nil
	for _, in := range []ControlInput{
		{Kind: "click", X: 0, Y: 5},                              // on the other display
		{Kind: "drag", X: 1, Y: 2, X2: 1920, Y2: 4, Display: 1},  // ends outside
		{Kind: "click", X: 1, Y: 1, Display: 7},                  // no such display
		{Kind: "open_app", Text: "calc"}, {Kind: "", Text: "hi"}, // not input
	} {
		if e := n.Input(ctx, in); e == nil {
			t.Errorf("%+v was accepted", in)
		}
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if e := n.Input(gone, ControlInput{Kind: "type", Text: "late"}); !errors.Is(e, context.Canceled) {
		t.Errorf("after the end: %v", e)
	}
	resume := pauseInput()
	e := n.Input(ctx, ControlInput{Kind: "click", X: 1, Y: 1, Display: 1})
	resume()
	if !errors.Is(e, errInputPaused) {
		t.Errorf("while a prompt is open: %v", e)
	}
	if len(b.calls) != 0 {
		t.Errorf("refused input was sent: %q", b.calls)
	}
}

// slowBackend types until its context ends.
type slowBackend struct {
	fakeBackend
	typing chan struct{}
}

func (s *slowBackend) TypeText(ctx context.Context, _ string) error {
	close(s.typing)
	<-ctx.Done()
	return ctx.Err()
}

func TestControlNativeStopEndsRunningInput(t *testing.T) {
	for _, end := range []string{"stop", "hide"} {
		bar, b := newFakeIndicator(), &slowBackend{typing: make(chan struct{})}
		n := nativeControlDesktop{&nativeDesktop{backend: b}}
		u := nativeTestUI(t, bar)
		if e := u.Show(ControlBanner{}); e != nil {
			t.Fatal(e)
		}
		done := make(chan error, 1)
		go func() { done <- n.Input(context.Background(), ControlInput{Kind: "type", Text: "a long text"}) }()
		<-b.typing
		if end == "stop" {
			bar.stopped <- "hotkey"
		} else {
			u.Hide()
		}
		select {
		case e := <-done:
			if !errors.Is(e, context.Canceled) {
				t.Errorf("%s: %v", end, e)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("%s: typing went on", end)
		}
	}
}

func TestControlNativeCapture(t *testing.T) {
	bar := newFakeIndicator()
	n := nativeControlDesktop{&nativeDesktop{backend: &fakeBackend{displays: twoDisplays}}}
	if e := nativeTestUI(t, bar).Show(ControlBanner{}); e != nil {
		t.Fatal(e)
	}
	ds, e := n.Displays(context.Background())
	if e != nil || len(ds) != 2 || ds[0] != (ControlDisplay{X: -1280, W: 1280, H: 720, PxW: 1280, PxH: 720}) || !ds[1].Primary {
		t.Errorf("%+v %v", ds, e)
	}
	img, d, e := n.Capture(context.Background(), 1)
	if e != nil {
		t.Fatal(e)
	}
	if d != ds[1] || img.Bounds() != image.Rect(0, 0, 1920, 1080) {
		t.Errorf("%+v %v", d, img.Bounds())
	}
	if _, _, _, a := img.At(7, 9).RGBA(); a == 0 { // fakeBackend.CursorPos
		t.Error("the pointer is not in the picture")
	}
	img, _, e = n.Capture(context.Background(), 0)
	if e != nil {
		t.Fatal(e)
	}
	for _, v := range img.(*image.RGBA).Pix {
		if v != 0 {
			t.Fatal("the pointer is drawn on a display it is not on")
		}
	}
	if _, _, e = n.Capture(context.Background(), 2); e == nil {
		t.Error("a display that is not there")
	}
}

func TestControlNativeNeverHidesForCapture(t *testing.T) {
	bar := newFakeIndicator()
	n := nativeControlDesktop{&nativeDesktop{backend: &fakeBackend{displays: twoDisplays}}}
	u := nativeTestUI(t, bar)
	if e := u.Show(ControlBanner{}); e != nil {
		t.Fatal(e)
	}
	if _, _, e := n.Capture(context.Background(), 1); e != nil {
		t.Error(e)
	}
	if _, e := n.Screenshot(context.Background()); e != nil {
		t.Error(e)
	}
	if bar.hides != 0 || bar.closed != 0 {
		t.Errorf("hidden %d times, closed %d times during the session", bar.hides, bar.closed)
	}
	u.Hide()
	u.Hide()
	if bar.hides != 0 || bar.closed != 1 {
		t.Errorf("after the session: hidden %d times, closed %d times", bar.hides, bar.closed)
	}
}

func TestControlNativeAvailableIsStrict(t *testing.T) {
	for _, c := range []struct {
		name           string
		change         func(*fakeIndicator)
		bar, hotkey    bool
		reasonContains string
	}{
		{"complete", func(*fakeIndicator) {}, true, true, ""},
		{"not on top", func(f *fakeIndicator) { f.level = "window" }, false, true, "on top"},
		{"no stop key", func(f *fakeIndicator) { f.probed = "" }, true, false, "top"},
	} {
		f := newFakeIndicator()
		c.change(f)
		bar, hotkey, why := nativeTestUI(t, f).Available()
		if bar != c.bar || hotkey != c.hotkey || (why == "") != (c.reasonContains == "") || !strings.Contains(why, c.reasonContains) {
			t.Errorf("%s: %v %v %q", c.name, bar, hotkey, why)
		}
	}
	u := newNativeControlUI("")
	u.newBar = func() Indicator { return noIndicator{"nothing can be shown"} }
	if bar, hotkey, why := u.Available(); bar || hotkey || why != "nothing can be shown" {
		t.Errorf("without a bar: %v %v %q", bar, hotkey, why)
	}
	if e := u.Show(ControlBanner{}); e == nil || nativeControlBar.Load() != nil {
		t.Errorf("Show without a bar: %v", e)
	}
	low := newFakeIndicator()
	low.level = "window"
	if e := nativeTestUI(t, low).Show(ControlBanner{}); e == nil || low.shown {
		t.Errorf("Show with a bar that others can cover: %v", e)
	}
}

func TestControlNativeStopKeyLabel(t *testing.T) {
	f := newFakeIndicator()
	f.hotkey = "Ctrl+Alt+Esc" // the wanted one was taken
	u := nativeTestUI(t, f)
	if s := u.HotkeyLabel(); s != "" {
		t.Errorf("before Show: %q", s)
	}
	if e := u.Show(ControlBanner{Hotkey: "a wish"}); e != nil {
		t.Fatal(e)
	}
	if s := u.HotkeyLabel(); s != "Ctrl+Alt+Esc" {
		t.Errorf("after Show: %q", s)
	}
	none := newFakeIndicator()
	none.hotkey = ""
	v := nativeTestUI(t, none)
	if e := v.Show(ControlBanner{}); e == nil || none.closed != 1 || v.HotkeyLabel() != "" {
		t.Errorf("without a stop key: %v, closed %d times", e, none.closed)
	}
	for wish, want := range map[string][]string{"": defaultStopKeys, "control+f9": {"ctrl", "f9"}, "nonsense+": defaultStopKeys} {
		if got := newNativeControlUI(wish).keys; !slices.Equal(got, want) {
			t.Errorf("%q: %v", wish, got)
		}
	}
}

func TestControlNativeStop(t *testing.T) {
	for from, want := range map[string]string{"button": "button", "hotkey": "hotkey", "closed": "indicator_lost", "failed": "indicator_lost"} {
		first, second := newFakeIndicator(), newFakeIndicator()
		u := nativeTestUI(t, first, second)
		if u.Stopped() != nil {
			t.Error("stopped before anything was shown")
		}
		until := time.Now().Add(time.Minute)
		if e := u.Show(ControlBanner{Client: "My\u202e AI", Detail: "click", Expires: until}); e != nil {
			t.Fatal(e)
		}
		if first.opts.Client != "My AI" || !first.opts.Expires.Equal(until) {
			t.Errorf("%+v", first.opts)
		}
		if e := u.Show(ControlBanner{Detail: "type 12 characters", Expires: until.Add(time.Hour)}); e != nil {
			t.Error(e)
		}
		if !first.opts.Expires.Equal(until) || !slices.Equal(first.lines, []string{"click", "type 12 characters"}) {
			t.Errorf("the second Show: %v %q", first.opts.Expires, first.lines)
		}
		first.stopped <- from
		ended(t, u.Stopped())
		if got := u.StopReason(); got != want {
			t.Errorf("%s became %q", from, got)
		}
		if e := u.Show(ControlBanner{Detail: "more"}); e == nil {
			t.Error("Show works after Stop")
		}
		u.Hide()
		if e := u.Show(ControlBanner{}); e != nil || !second.shown || u.StopReason() != "" {
			t.Errorf("the next session: %v %q", e, u.StopReason())
		}
		select {
		case <-u.Stopped():
			t.Error("the next session begins stopped")
		default:
		}
		u.Hide()
		select {
		case <-u.Stopped():
			t.Error("Hide counts as Stop")
		default:
		}
	}
}

func TestControlNativeAsk(t *testing.T) {
	old := osConfirmHook
	defer func() { osConfirmHook = old }()
	u := nativeTestUI(t, newFakeIndicator())
	for answer, want := range map[string]struct {
		ok      bool
		timeout bool
		other   bool
	}{"yes": {ok: true}, "no": {}, "timeout": {timeout: true}, "protected": {other: true}, "error": {other: true}} {
		var asked confirmSpec
		osConfirmHook = func(_ context.Context, c confirmSpec) string {
			asked = c
			if !errors.Is(inputGate(), errInputPaused) {
				t.Error("input is not paused while the prompt is open")
			}
			return answer
		}
		ok, e := u.Ask(context.Background(), ControlPrompt{Client: "My AI", Purpose: "fill in the form", Device: "office-pc", Minutes: 15, Timeout: time.Minute})
		if ok != want.ok || errors.Is(e, context.DeadlineExceeded) != want.timeout || (e != nil) != (want.timeout || want.other) {
			t.Errorf("%s: %v %v", answer, ok, e)
		}
		for _, s := range []string{"My AI", "fill in the form", "office-pc", "Ctrl+Alt+Shift+Esc"} {
			if !strings.Contains(asked.Body, s) {
				t.Errorf("the prompt does not say %q: %s", s, asked.Body)
			}
		}
		if asked.Timeout != time.Minute {
			t.Error(asked.Timeout)
		}
	}
}

func TestControlNativeIgnoresHUDFromEnvironment(t *testing.T) {
	t.Setenv("NABU_PILOT_HUD", "/no/such/overlay")
	if findHUD() != "/no/such/overlay" {
		t.Fatal("the local pilot command no longer reads the variable")
	}
	if p := bundledHUD(); strings.Contains(p, "no/such") {
		t.Errorf("a session would show %q", p)
	}
}
