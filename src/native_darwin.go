package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"strings"
	"sync"
	"time"
)

// macBackend sends input and takes screenshots with the scripts the pilot loop
// already uses on macOS. It covers the main display, in points.
type macBackend struct {
	input sync.Mutex // one helper sends input at a time
	dirty bool       // a button or key may still be down

	mu        sync.Mutex
	display   displayInfo
	displayAt time.Time
	control   string // answers of macPermission
	screen    string
	checkedAt time.Time
}

var macShared = &macBackend{}

func newNativeBackend() nativeBackend { return macShared }

const osascript = "/usr/bin/osascript"

func macAsk(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return runTool(ctx, nil, osascript, args...)
}

// permissions says what macOS allows. It only looks: asking for a permission
// is up to the person, in the app.
func (b *macBackend) permissions() (control, screen string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if time.Since(b.checkedAt) > 30*time.Second {
		b.control = macPermission(macAsk(macCheckArgs("ApplicationServices", "AXIsProcessTrusted")...))
		b.screen = macPermission(macAsk(macCheckArgs("CoreGraphics", "CGPreflightScreenCaptureAccess")...))
		b.checkedAt = time.Now()
	}
	return b.control, b.screen
}

func (b *macBackend) Status() nativeStatus {
	control, screen := b.permissions()
	able := control == "yes"
	s := nativeStatus{Backend: "macos", Capture: screen != "no", Pointer: able, Keyboard: able, Unicode: able, Session: "unknown"}
	switch control {
	case "no":
		s.Problems = append(s.Problems, macNoInput)
	case "":
		s.Problems = append(s.Problems, macNoAnswer)
	}
	if screen == "no" {
		s.Problems = append(s.Problems, macNoScreen)
	}
	ind := newIndicator()
	s.Indicator, s.Hotkey = ind.Level(), ind.HotkeyLabel()
	if none, ok := ind.(noIndicator); ok {
		s.Problems = append(s.Problems, none.reason)
	}
	var problem string
	if s.Consent, problem = osConsent(); problem != "" {
		s.Problems = append(s.Problems, problem)
	}
	return s
}

func (b *macBackend) main() (displayInfo, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.display.Rect.W == 0 || time.Since(b.displayAt) > 30*time.Second {
		out, e := macAsk("-l", "JavaScript", "-e", macDisplayJXA)
		if e != nil {
			return displayInfo{}, e
		}
		if b.display, e = parseMacDisplay(string(out)); e != nil {
			return displayInfo{}, e
		}
		b.displayAt = time.Now()
	}
	return b.display, nil
}

func (b *macBackend) Displays() ([]displayInfo, error) {
	d, e := b.main()
	if e != nil {
		return nil, e
	}
	return []displayInfo{d}, nil
}

func (b *macBackend) Capture(ctx context.Context, area screenRect) (*captureFrame, error) {
	d, e := b.main()
	if e != nil {
		return nil, e
	}
	shot, e := (sysDesktop{}).Screenshot(ctx)
	if e != nil {
		return nil, e
	}
	img, e := png.Decode(bytes.NewReader(shot))
	if e != nil {
		return nil, fmt.Errorf("screencapture: %v", e)
	}
	return cropFrame(img, d.Rect, area)
}

func (b *macBackend) CursorPos() (x, y int, err error) {
	out, e := macAsk("-l", "JavaScript", "-e", macCursorJXA)
	if e != nil {
		return 0, 0, e
	}
	if _, e = fmt.Sscan(string(out), &x, &y); e != nil {
		return 0, 0, fmt.Errorf("pointer position: %v", e)
	}
	return x, y, nil
}

// ForegroundWindow leaves the title out: reading it would make macOS ask for
// another permission.
func (b *macBackend) ForegroundWindow() (title, app string) {
	out, _ := macAsk("-l", "JavaScript", "-e", macFrontAppJXA)
	return "", strings.TrimSpace(string(out))
}

// ---- Input ----

// act runs osascript once for each entry of runs. A run is not cut short when
// the action is cancelled, because that could leave a button or key down.
func (b *macBackend) act(ctx context.Context, runs ...[]string) error {
	b.input.Lock()
	defer b.input.Unlock()
	for _, args := range runs {
		if e := ctx.Err(); e != nil {
			return e
		}
		if e := runInput(func() error {
			b.dirty = true
			_, e := runTool(context.WithoutCancel(ctx), nil, osascript, args...)
			return e
		}); e != nil {
			b.release()
			return e
		}
		b.dirty = false
	}
	return nil
}

func (b *macBackend) release() error {
	if !b.dirty {
		return nil
	}
	_, e := macAsk("-l", "JavaScript", "-e", macReleaseJXA)
	b.dirty = e != nil
	return e
}

// ReleaseAll works after its context has ended and while input is paused: it
// only lifts what an action of ours may have left down.
func (b *macBackend) ReleaseAll(context.Context) error {
	b.input.Lock()
	defer b.input.Unlock()
	return b.release()
}

func (b *macBackend) point(ctx context.Context, script string, action macPointer, points ...int) error {
	if e := inputGate(); e != nil {
		return e
	}
	d, e := b.main()
	if e != nil {
		return e
	}
	return b.act(ctx, macPointerArgs(script, d.Rect, action, points...))
}

func (b *macBackend) MoveTo(ctx context.Context, x, y int) error {
	return b.point(ctx, macMouseJXA, macPointer{Action: "move"}, x, y)
}

func (b *macBackend) Click(ctx context.Context, x, y int, button string, count int) error {
	if button != "left" && button != "right" && button != "middle" || count < 1 || count > 3 {
		return fmt.Errorf("cannot click %q %d times", button, count)
	}
	return b.point(ctx, macMouseJXA, macPointer{Action: "click", Button: button, Count: count}, x, y)
}

func (b *macBackend) Drag(ctx context.Context, x1, y1, x2, y2 int, button string) error {
	if button != "left" {
		return errors.New("only the left button can drag on macOS")
	}
	return b.point(ctx, macMouseJXA, macPointer{Action: "drag"}, x1, y1, x2, y2)
}

func (b *macBackend) Scroll(ctx context.Context, x, y, dx, dy int) error {
	if dx != 0 {
		return errors.New("sideways scrolling is not supported on macOS yet")
	}
	return b.point(ctx, macScrollJXA, macPointer{Action: "scroll", DY: dy}, x, y)
}

func (b *macBackend) TypeText(ctx context.Context, text string) error {
	if e := inputGate(); e != nil {
		return e
	}
	runs, e := macType(text)
	if e != nil {
		return e
	}
	return b.act(ctx, runs...)
}

func (b *macBackend) KeyChord(ctx context.Context, keys []string) error {
	if e := inputGate(); e != nil {
		return e
	}
	_, args, e := macCommand(Action{Kind: "key", Keys: keys})
	if e != nil {
		return e
	}
	return b.act(ctx, args)
}
