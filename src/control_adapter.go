package main

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"runtime"
	"time"
)

// FROZEN after wave 0. Implementations live in other files (control_native.go, test fakes).
// ControlProbe says what this device can do now. No caps = control impossible; Reason is shown to the owner.
type ControlProbe struct {
	Caps   []string
	Reason string
}

// ControlInput is one input in input units (the X/Y/W/H space of ControlDisplay), after controlPoint.
type ControlInput struct {
	Kind         string // move | click | drag | scroll | type | key
	X, Y, X2, Y2 int
	Button       string // left | right | middle
	Count        int    // 1 or 2
	DX, DY       int    // scroll notches
	Text, Key    string
	Mods         []string
	Display      int
}
type ControlDesktop interface {
	Desktop // Screenshot and Do keep their pilot meaning (PNG, 0-1000 coordinates)
	Probe(ctx context.Context) ControlProbe
	Displays(ctx context.Context) ([]ControlDisplay, error)
	Capture(ctx context.Context, display int) (image.Image, ControlDisplay, error)
	Input(ctx context.Context, in ControlInput) error
	ReleaseAll(ctx context.Context) error // lift every key and button the adapter may hold down
}
type ControlPrompt struct {
	Client, Purpose, Device string
	Minutes                 int
	Timeout                 time.Duration
}
type ControlBanner struct {
	Client, Detail, Hotkey string
	Expires                time.Time
}

// ControlUI is the local consent prompt plus the always-on-top indicator.
type ControlUI interface {
	Available() (indicator, hotkey bool, reason string)
	Ask(ctx context.Context, p ControlPrompt) (bool, error) // blocks; injected input is paused while it shows
	Show(b ControlBanner) error                             // error = no visible indicator = refuse the session
	Hide()                                                  // called only after the lease has ended, never around a capture
	Stopped() <-chan struct{}                               // closed when the owner pressed Stop or the hotkey, or the indicator died
	// ExcludedFromCapture is information for the caller's result text only. Where it is false the
	// indicator is simply part of the screenshot: nothing hides it while a lease is live (decision 19).
	ExcludedFromCapture() bool
}

// Optional extensions, found by type assertion. The runtime works without them.
type controlStopReasoner interface{ StopReason() string } // button | hotkey | indicator_lost
type controlExtras interface {
	ForegroundWindow() (title, app string)
	CursorPos() (x, y int, err error)
}

var errControlUnsupported = errors.New("unsupported")

// Registration hooks. W1-native assigns both in init() of control_native.go; tests assign fakes
// and restore the old value with t.Cleanup.
var controlDesktopFactory = func() ControlDesktop { return legacyControlDesktop{} }
var controlUIFactory = func(hotkey string) ControlUI { return legacyControlUI{} }

// The legacy pair is the fail-closed default: no capability and no indicator, so no session can start.
type legacyControlDesktop struct{ sysDesktop }

func (legacyControlDesktop) Probe(context.Context) ControlProbe {
	return ControlProbe{Reason: "no control adapter for " + runtime.GOOS + " in this build"}
}
func (legacyControlDesktop) Displays(context.Context) ([]ControlDisplay, error) {
	return nil, errControlUnsupported
}
func (legacyControlDesktop) Capture(context.Context, int) (image.Image, ControlDisplay, error) {
	return nil, ControlDisplay{}, errControlUnsupported
}
func (legacyControlDesktop) Input(context.Context, ControlInput) error { return errControlUnsupported }
func (legacyControlDesktop) ReleaseAll(context.Context) error          { return nil }

type legacyControlUI struct{}

func (legacyControlUI) Available() (bool, bool, string) {
	return false, false, "no on-screen indicator in this build"
}
func (legacyControlUI) Ask(context.Context, ControlPrompt) (bool, error) {
	return false, errControlUnsupported
}
func (legacyControlUI) Show(ControlBanner) error  { return errControlUnsupported }
func (legacyControlUI) Hide()                     {}
func (legacyControlUI) Stopped() <-chan struct{}  { return nil }
func (legacyControlUI) ExcludedFromCapture() bool { return false }

// controlPoint maps a pixel of the last screenshot (imgW x imgH) to input units of display d.
// It is the only image-to-input mapping in the program.
func controlPoint(x, y, imgW, imgH int, d ControlDisplay) (int, int, error) {
	if imgW < 1 || imgH < 1 || x < 0 || y < 0 || x >= imgW || y >= imgH {
		return 0, 0, errors.New("coordinate outside the last screenshot")
	}
	ix := d.X + (2*x+1)*d.W/(2*imgW)
	iy := d.Y + (2*y+1)*d.H/(2*imgH)
	return min(ix, d.X+d.W-1), min(iy, d.Y+d.H-1), nil
}

// controlScale returns src with its longer edge at most maxEdge (box filter, never enlarges).
// It is the only scaler: native_image.go defines scaleRGBA as a call to it.
func controlScale(src image.Image, maxEdge int) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	in, ok := src.(*image.RGBA)
	if !ok {
		in = image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(in, in.Rect, src, b.Min, draw.Src)
	}
	if w < 1 || h < 1 || maxEdge < 1 || max(w, h) <= maxEdge {
		return in
	}
	dw, dh := maxEdge, max(1, h*maxEdge/w)
	if h > w {
		dw, dh = max(1, w*maxEdge/h), maxEdge
	}
	out := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		y0, y1 := y*h/dh, max((y+1)*h/dh, y*h/dh+1)
		for x := 0; x < dw; x++ {
			x0, x1 := x*w/dw, max((x+1)*w/dw, x*w/dw+1)
			var r, g, bl, n uint32
			for sy := y0; sy < y1; sy++ {
				p := in.Pix[in.PixOffset(in.Rect.Min.X+x0, in.Rect.Min.Y+sy):]
				for i := 0; i < (x1-x0)*4; i += 4 {
					r, g, bl, n = r+uint32(p[i]), g+uint32(p[i+1]), bl+uint32(p[i+2]), n+1
				}
			}
			o := out.Pix[out.PixOffset(x, y):]
			o[0], o[1], o[2], o[3] = uint8(r/n), uint8(g/n), uint8(bl/n), 255
		}
	}
	return out
}

// encodeControlFrame scales and JPEG-encodes a capture inside the budget of its detail level
// ("high": 1568 px, 600 KiB; otherwise 1280 px, 400 KiB). It is the only control-frame encoder.
func encodeControlFrame(src image.Image, detail string) (jpegBytes []byte, w, h int, err error) {
	edge, budget := controlEdgeNormal, controlBytesNormal
	if detail == "high" {
		edge, budget = controlEdgeHigh, controlBytesHigh
	}
	for {
		img := controlScale(src, edge)
		for _, q := range []int{80, 65, 50, 35} {
			var buf bytes.Buffer
			if err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}); err != nil {
				return nil, 0, 0, err
			}
			if buf.Len() <= budget {
				return buf.Bytes(), img.Rect.Dx(), img.Rect.Dy(), nil
			}
		}
		if edge <= 320 {
			return nil, 0, 0, errors.New("screenshot does not fit the size budget")
		}
		edge = edge * 3 / 4
	}
}
