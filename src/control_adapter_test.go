package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand/v2"
	"testing"
)

func TestControlPointCorners(t *testing.T) {
	for _, d := range []ControlDisplay{
		{W: 1920, H: 1080}, {X: -2560, Y: -300, W: 2560, H: 1440}, {X: 1920, W: 1080, H: 1920}, {W: 1440, H: 900, PxW: 2880, PxH: 1800}, {W: 640, H: 360},
	} {
		w, h := 1280, 720
		x0, y0, e0 := controlPoint(0, 0, w, h, d)
		x1, y1, e1 := controlPoint(w-1, h-1, w, h, d)
		if e0 != nil || e1 != nil {
			t.Fatal(e0, e1)
		}
		if x0 < d.X || y0 < d.Y || x0 > d.X+d.W/w || y0 > d.Y+d.H/h || x1 >= d.X+d.W || y1 >= d.Y+d.H || x1 < d.X+d.W-1-d.W/w || y1 < d.Y+d.H-1-d.H/h {
			t.Errorf("%+v: corners %d,%d and %d,%d", d, x0, y0, x1, y1)
		}
	}
}

func TestControlPointOutside(t *testing.T) {
	d := ControlDisplay{W: 1920, H: 1080}
	for _, p := range [][4]int{{-1, 0, 100, 100}, {0, -1, 100, 100}, {100, 0, 100, 100}, {0, 100, 100, 100}, {0, 0, 0, 100}, {0, 0, 100, 0}} {
		if x, y, e := controlPoint(p[0], p[1], p[2], p[3], d); e == nil {
			t.Errorf("%v became %d,%d", p, x, y)
		}
	}
}

func TestControlScaleKeepsShape(t *testing.T) {
	for _, c := range [][4]int{{1920, 1080, 1280, 720}, {1080, 1920, 720, 1280}, {800, 600, 800, 600}, {5120, 1440, 1280, 360}, {4000, 1, 1280, 1}} {
		src := image.NewRGBA(image.Rect(0, 0, c[0], c[1]))
		for i := range src.Pix {
			src.Pix[i] = 200
		}
		out := controlScale(src, 1280)
		if out.Rect.Dx() != c[2] || out.Rect.Dy() != c[3] {
			t.Errorf("%v: %v", c, out.Rect)
		}
		if p := out.RGBAAt(out.Rect.Dx()-1, out.Rect.Dy()-1); p.R != 200 || p.G != 200 || p.B != 200 {
			t.Errorf("%v: colour %v", c, p)
		}
	}
	// A picture that does not begin at 0,0, as from a second display.
	src := image.NewRGBA(image.Rect(-10, -10, 10, 10))
	src.Set(-10, -10, color.White)
	if out := controlScale(src, 20); out.RGBAAt(out.Rect.Min.X, out.Rect.Min.Y).R != 255 {
		t.Error("the origin moved")
	}
}

func TestEncodeControlFrameFitsBudget(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2560, 1440))
	rnd := rand.NewChaCha8([32]byte{1})
	_, _ = rnd.Read(src.Pix) // noise: the worst case for JPEG
	for i := 3; i < len(src.Pix); i += 4 {
		src.Pix[i] = 255
	}
	for detail, budget := range map[string]int{"": controlBytesNormal, "high": controlBytesHigh} {
		b, w, h, e := encodeControlFrame(src, detail)
		if e != nil || len(b) > budget {
			t.Fatalf("%q: %d bytes, %v", detail, len(b), e)
		}
		if c, e := jpeg.DecodeConfig(bytes.NewReader(b)); e != nil || c.Width != w || c.Height != h {
			t.Fatalf("%q: says %dx%d, is %+v, %v", detail, w, h, c, e)
		}
	}
}
