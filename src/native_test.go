package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"reflect"
	"strings"
	"testing"
)

// fakeBackend is a nativeBackend that records what it is asked to do.
type fakeBackend struct {
	status   nativeStatus
	displays []displayInfo
	calls    []string
}

func (f *fakeBackend) call(format string, args ...any) error {
	if e := inputGate(); e != nil {
		return e
	}
	f.calls = append(f.calls, fmt.Sprintf(format, args...))
	return nil
}

func (f *fakeBackend) Status() nativeStatus             { return f.status }
func (f *fakeBackend) Displays() ([]displayInfo, error) { return f.displays, nil }
func (f *fakeBackend) Capture(_ context.Context, a screenRect) (*captureFrame, error) {
	return &captureFrame{Image: image.NewRGBA(image.Rect(0, 0, a.W, a.H)), Area: a}, nil
}
func (f *fakeBackend) CursorPos() (x, y int, err error) { return 7, 9, nil }
func (f *fakeBackend) MoveTo(_ context.Context, x, y int) error {
	return f.call("move %d,%d", x, y)
}
func (f *fakeBackend) Click(_ context.Context, x, y int, button string, count int) error {
	return f.call("click %d,%d %s x%d", x, y, button, count)
}
func (f *fakeBackend) Drag(_ context.Context, x1, y1, x2, y2 int, button string) error {
	return f.call("drag %d,%d %d,%d %s", x1, y1, x2, y2, button)
}
func (f *fakeBackend) Scroll(_ context.Context, x, y, dx, dy int) error {
	return f.call("scroll %d,%d by %d,%d", x, y, dx, dy)
}
func (f *fakeBackend) TypeText(_ context.Context, text string) error { return f.call("type %s", text) }
func (f *fakeBackend) KeyChord(_ context.Context, keys []string) error {
	return f.call("keys %s", strings.Join(keys, " "))
}
func (f *fakeBackend) ReleaseAll(context.Context) error      { return f.call("release") }
func (f *fakeBackend) ForegroundWindow() (title, app string) { return "a window", "an app" }

// twoDisplays is a primary display with a smaller one to its left.
var twoDisplays = []displayInfo{
	{Index: 0, Rect: screenRect{-1280, 0, 1280, 720}},
	{Index: 1, Primary: true, Rect: screenRect{0, 0, 1920, 1080}},
}

func TestRelToScreen(t *testing.T) {
	for _, r := range []screenRect{{0, 0, 1920, 1080}, {-1920, 200, 1920, 1080}, {-3, -5, 1, 1}} {
		for _, n := range []int{0, 1, 499, 500, 999, 1000} {
			x, y := relToScreen(r, n, 1000-n)
			if x != r.X+toPixel(n, r.W) || y != r.Y+toPixel(1000-n, r.H) || !r.contains(x, y) {
				t.Errorf("%v at %d: %d,%d", r, n, x, y)
			}
		}
	}
}

func TestWinNormRoundTrip(t *testing.T) {
	for _, w := range []int{1024, 1280, 1920, 2560, 3840, 5760, 7680} {
		for _, origin := range []int{0, -1920} {
			for p := 0; p < w; p++ {
				n := int(winNorm(p+origin, origin, w))
				if n < 0 || n > 65535 || n*w/65536 != p {
					t.Fatalf("width %d, origin %d: pixel %d became %d", w, origin, p, n)
				}
			}
		}
	}
	if winNorm(-1, 0, 100) != 0 || winNorm(100, 0, 100) != 65535 || winNorm(5, 0, 0) != 65535 {
		t.Error("points outside must be clamped")
	}
}

func TestDragPath(t *testing.T) {
	want := [][2]int{{5, 0}, {29, 0}, {53, 0}, {77, 0}}
	if got := dragPath(0, 0, 100, 0, 5, 24); !reflect.DeepEqual(got, want) {
		t.Errorf("right: %v", got)
	}
	last := [2]int{300, 200}
	for _, p := range dragPath(300, 200, -40, 90, 5, 24) {
		if dx, dy := last[0]-p[0], last[1]-p[1]; dx < 0 || dy < 0 || dx > 24 || dy > 24 {
			t.Errorf("step from %v to %v", last, p)
		}
		last = p
	}
	if got := dragPath(3, 3, 3, 3, 5, 24); got != nil {
		t.Errorf("no distance: %v", got)
	}
}

func TestInputGate(t *testing.T) {
	first, second := pauseInput(), pauseInput()
	// An unknown action: even with a broken gate nothing would be pressed.
	if e := (sysDesktop{}).Do(context.Background(), Action{Kind: "nothing"}); !errors.Is(e, errInputPaused) {
		t.Errorf("sysDesktop while paused: %v", e)
	}
	first()
	first() // resuming twice must not cancel the other pause
	if !errors.Is(inputGate(), errInputPaused) {
		t.Error("the gate opened while a prompt is still open")
	}
	second()
	if e := inputGate(); e != nil {
		t.Error(e)
	}
}

func TestRunInput(t *testing.T) {
	resume := pauseInput()
	if e := runInput(func() error { t.Error("a helper ran while a prompt is open"); return nil }); !errors.Is(e, errInputPaused) {
		t.Error(e)
	}
	resume()
	failed := errors.New("failed")
	if e := runInput(func() error { return failed }); e != failed {
		t.Error(e)
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	if e := runInput(func() error { return inputSettled(ended) }); !errors.Is(e, context.Canceled) {
		t.Errorf("a running helper counts as finished: %v", e)
	}
	if e := inputSettled(ended); e != nil {
		t.Error(e)
	}
}

func TestStopChordRegistry(t *testing.T) {
	stop := []string{"ctrl", "alt", "shift", "esc"}
	unregister := registerStopChord(stop)
	other := registerStopChord([]string{"ctrl", "f9"})
	unregister()
	unregister()
	if got := stopChords(); !reflect.DeepEqual(got, [][]string{{"ctrl", "f9"}}) {
		t.Errorf("after one closed: %v", got)
	}
	other()
	if got := stopChords(); len(got) != 0 {
		t.Errorf("after both closed: %v", got)
	}
}

func TestNativeDesktop(t *testing.T) {
	b := &fakeBackend{displays: twoDisplays}
	n := &nativeDesktop{backend: b}
	for _, s := range []string{
		`{"action":"click","x":1000,"y":500}`,
		`{"action":"click","x":0,"y":0,"button":"right","count":2}`,
		`{"action":"move","x":500,"y":1000}`,
		`{"action":"drag","x":0,"y":0,"x2":1000,"y2":1000}`,
		`{"action":"scroll","x":0,"y":0,"dy":-3}`,
		`{"action":"type","text":"سلام"}`,
		`{"action":"key","keys":["Control+Shift","T"]}`,
		`{"action":"key","keys":["win"]}`,
	} {
		a, e := parseAction(s)
		if e != nil {
			t.Fatal(s, e)
		}
		if e = n.Do(context.Background(), a); e != nil {
			t.Error(s, e)
		}
	}
	want := []string{"click 1919,539 left x1", "click 0,0 right x2", "move 959,1079", "drag 0,0 1919,1079 left", "scroll 0,0 by 0,-3", "type سلام", "keys ctrl shift t", "keys cmd"}
	if !reflect.DeepEqual(b.calls, want) {
		t.Errorf("got  %q\nwant %q", b.calls, want)
	}
	if e := n.Do(context.Background(), Action{Kind: "click"}); e == nil {
		t.Error("a click without coordinates must be an error")
	}
	raw, e := n.Screenshot(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	if c, e := png.DecodeConfig(bytes.NewReader(raw)); e != nil || c.Width != 1920 || c.Height != 1080 {
		t.Errorf("screenshot of the primary display: %+v %v", c, e)
	}
	b.displays = nil
	if _, e = n.Screenshot(context.Background()); e == nil {
		t.Error("no display must be an error")
	}
}
