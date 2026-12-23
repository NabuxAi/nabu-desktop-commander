package main

import (
	"bytes"
	"image"
	"image/color"
	"testing"
)

func TestBGRAToRGBA(t *testing.T) {
	pix := []byte{1, 2, 3, 0, 4, 5, 6, 77}
	bgraToRGBA(pix)
	if !bytes.Equal(pix, []byte{3, 2, 1, 255, 6, 5, 4, 255}) {
		t.Errorf("%v", pix)
	}
}

func TestScaleRGBA(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for i := 0; i < 16; i++ {
		src.SetRGBA(i%4, i/4, color.RGBA{uint8(i * 10), uint8(255 - i), 7, 255})
	}
	got := scaleRGBA(src, 2)
	if got.Rect != image.Rect(0, 0, 2, 2) {
		t.Fatalf("size %v", got.Rect)
	}
	// The top left box holds pixels 0, 1, 4 and 5; the last one 10, 11, 14 and 15.
	if c := got.RGBAAt(0, 0); c != (color.RGBA{25, 252, 7, 255}) {
		t.Errorf("top left %v", c)
	}
	if c := got.RGBAAt(1, 1); c != (color.RGBA{125, 242, 7, 255}) {
		t.Errorf("bottom right %v", c)
	}
	for _, c := range []struct{ w, h, edge, wantW, wantH int }{
		{3840, 1080, 1280, 1280, 360},
		{1080, 1920, 1280, 720, 1280},
		{1920, 1080, 1280, 1280, 720},
		{1366, 768, 1280, 1280, 719},
		{3000, 2, 1280, 1280, 1},
		{800, 600, 1280, 800, 600},
		{1280, 720, 1280, 1280, 720},
	} {
		in := image.NewRGBA(image.Rect(0, 0, c.w, c.h))
		for i := range in.Pix {
			in.Pix[i] = 200
		}
		out := scaleRGBA(in, c.edge)
		if out.Rect.Dx() != c.wantW || out.Rect.Dy() != c.wantH {
			t.Errorf("%dx%d at %d: %v", c.w, c.h, c.edge, out.Rect)
		}
		for i, v := range out.Pix {
			if v != 200 {
				t.Errorf("%dx%d at %d: a flat image changed at byte %d: %d", c.w, c.h, c.edge, i, v)
				break
			}
		}
	}
}

func TestScaleRGBASubImage(t *testing.T) {
	whole := image.NewRGBA(image.Rect(0, 0, 8, 4))
	for y := 0; y < 4; y++ {
		for x := 4; x < 8; x++ {
			whole.SetRGBA(x, y, color.RGBA{100, 100, 100, 255})
		}
	}
	got := scaleRGBA(whole.SubImage(image.Rect(4, 0, 8, 4)).(*image.RGBA), 2)
	if c := got.RGBAAt(0, 0); c != (color.RGBA{100, 100, 100, 255}) {
		t.Errorf("read outside the part: %v", c)
	}
}

func TestEncodeFrame(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 33, 21))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	for _, format := range []string{"png", "jpeg"} {
		b, mime, e := encodeFrame(img, format, 75)
		if e != nil || mime != "image/"+format {
			t.Fatalf("%s: %q %v", format, mime, e)
		}
		got, kind, e := image.Decode(bytes.NewReader(b))
		if e != nil || kind != format || got.Bounds() != img.Rect {
			t.Errorf("%s decoded as %s %v %v", format, kind, got.Bounds(), e)
		}
	}
	if _, _, e := encodeFrame(img, "gif", 0); e == nil {
		t.Error("unknown format accepted")
	}
	if _, _, e := encodeFrame(nil, "png", 0); e == nil {
		t.Error("missing image accepted")
	}
}

func TestCursorMarkerClipped(t *testing.T) {
	grey := color.RGBA{128, 128, 128, 255}
	img := image.NewRGBA(image.Rect(0, 0, 40, 40))
	fill := func() {
		for i := range img.Pix {
			img.Pix[i] = 128
			if i%4 == 3 {
				img.Pix[i] = 255
			}
		}
	}
	fill()
	drawCursorMarker(img, 10, 10)
	if img.RGBAAt(10, 10) != (color.RGBA{A: 255}) || img.RGBAAt(12, 15) != (color.RGBA{255, 255, 255, 255}) || img.RGBAAt(9, 10) != grey || img.RGBAAt(22, 29) != grey {
		t.Error("the arrow is not where the pointer is")
	}
	for _, row := range cursorShape {
		if len(row) != 12 {
			t.Errorf("row %q is not 12 wide", row)
		}
	}
	for _, p := range [][2]int{{-5, -5}, {39, 39}, {35, 0}, {0, 38}, {-100, 500}} {
		fill()
		drawCursorMarker(img, p[0], p[1]) // must not panic
	}
}
