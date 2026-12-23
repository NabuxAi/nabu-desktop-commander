package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
)

// bgraToRGBA turns GDI pixels into image.RGBA pixels in place. GDI leaves the
// fourth byte undefined, so alpha is always set to opaque.
func bgraToRGBA(pix []byte) {
	for i := 0; i+3 < len(pix); i += 4 {
		pix[i], pix[i+2], pix[i+3] = pix[i+2], pix[i], 0xFF
	}
}

// scaleRGBA shrinks an image so its long edge is at most maxEdge. Every output
// pixel is the mean of its source box, which keeps small text readable. It
// never enlarges: an image that already fits is returned as it is, not copied.
func scaleRGBA(src *image.RGBA, maxEdge int) *image.RGBA {
	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	if maxEdge < 1 || max(sw, sh) <= maxEdge || min(sw, sh) < 1 {
		return src
	}
	dw, dh := maxEdge, max(1, sh*maxEdge/sw)
	if sh > sw {
		dw, dh = max(1, sw*maxEdge/sh), maxEdge
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	cols := make([]int, dw+1)
	for x := range cols {
		cols[x] = x * sw / dw
	}
	sums := make([]uint32, dw*4)
	for y := 0; y < dh; y++ {
		clear(sums)
		y0, y1 := y*sh/dh, (y+1)*sh/dh
		for sy := y0; sy < y1; sy++ {
			row := src.Pix[sy*src.Stride:][:sw*4]
			for x := 0; x < dw; x++ {
				s := sums[x*4:][:4]
				for p := row[cols[x]*4 : cols[x+1]*4]; len(p) >= 4; p = p[4:] {
					s[0] += uint32(p[0])
					s[1] += uint32(p[1])
					s[2] += uint32(p[2])
					s[3] += uint32(p[3])
				}
			}
		}
		out := dst.Pix[y*dst.Stride:][:dw*4]
		for x := 0; x < dw; x++ {
			n := uint32((cols[x+1] - cols[x]) * (y1 - y0))
			for c := x * 4; c < x*4+4; c++ {
				out[c] = uint8(sums[c] / n)
			}
		}
	}
	return dst
}

// encodeFrame encodes a frame as "png" or "jpeg". quality is for JPEG only.
func encodeFrame(img *image.RGBA, format string, quality int) (data []byte, mime string, err error) {
	if img == nil || img.Rect.Empty() {
		return nil, "", errors.New("empty screenshot")
	}
	var b bytes.Buffer
	switch format {
	case "png":
		err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, img)
	case "jpeg":
		err = jpeg.Encode(&b, img, &jpeg.Options{Quality: quality})
	default:
		err = fmt.Errorf("unknown image format %q", format)
	}
	if err != nil {
		return nil, "", err
	}
	return b.Bytes(), "image/" + format, nil
}

// cursorShape is a 12x19 arrow with its tip at the top left: X black, . white.
var cursorShape = [...]string{
	"X           ",
	"XX          ",
	"X.X         ",
	"X..X        ",
	"X...X       ",
	"X....X      ",
	"X.....X     ",
	"X......X    ",
	"X.......X   ",
	"X........X  ",
	"X.........X ",
	"X......XXXXX",
	"X...X..X    ",
	"X..XX..X    ",
	"X.X  X..X   ",
	"XX   X..X   ",
	"X     X..X  ",
	"      X..X  ",
	"       XX   ",
}

// drawCursorMarker paints a pointer with its tip at x,y, because screen
// captures do not contain one. Parts outside the image are left out.
func drawCursorMarker(img *image.RGBA, x, y int) {
	for dy, row := range cursorShape {
		for dx, c := range row {
			switch c {
			case 'X':
				img.SetRGBA(x+dx, y+dy, color.RGBA{A: 0xFF})
			case '.':
				img.SetRGBA(x+dx, y+dy, color.RGBA{0xFF, 0xFF, 0xFF, 0xFF})
			}
		}
	}
}
