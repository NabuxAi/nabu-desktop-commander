package main

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// jointScene is a screen that only exists in memory: a red square, a green
// circle and a blue triangle on grey. What was clicked last gets a white frame,
// and every typed character becomes a small black bar at the bottom.
type jointScene struct{ *fakeControlDesktop }

var jointShapes = []struct {
	name string
	x, y int
	c    color.RGBA
	in   func(dx, dy int) bool
}{
	{"red square", 400, 300, color.RGBA{220, 40, 40, 255}, func(dx, dy int) bool { return max(dx, -dx) < 90 && max(dy, -dy) < 90 }},
	{"green circle", 1450, 700, color.RGBA{30, 170, 70, 255}, func(dx, dy int) bool { return dx*dx+dy*dy < 100*100 }},
	{"blue triangle", 1000, 250, color.RGBA{40, 80, 220, 255}, func(dx, dy int) bool { return dy > -90 && dy < 90 && 2*max(dx, -dx) < dy+90 }},
}

// clicked is the shape the last click hit, or "".
func (s jointScene) clicked() (name string, typed int) {
	inputs, _, _ := s.seen()
	for _, in := range inputs {
		switch in.Kind {
		case "click":
			name = ""
			for _, x := range jointShapes {
				if x.in(in.X-x.x, in.Y-x.y) {
					name = x.name
				}
			}
		case "type":
			typed += len([]rune(in.Text))
		}
	}
	return name, typed
}

func (s jointScene) Capture(ctx context.Context, index int) (image.Image, ControlDisplay, error) {
	img, d, e := s.fakeControlDesktop.Capture(ctx, index)
	if e != nil {
		return img, d, e
	}
	p := img.(*image.RGBA)
	fill := func(r image.Rectangle, c color.Color) { draw.Draw(p, r, image.NewUniform(c), image.Point{}, draw.Src) }
	fill(p.Bounds(), color.RGBA{190, 190, 195, 255})
	name, typed := s.clicked()
	for _, x := range jointShapes {
		if x.name == name {
			fill(image.Rect(x.x-120, x.y-120, x.x+120, x.y+120), color.White)
			fill(image.Rect(x.x-110, x.y-110, x.x+110, x.y+110), color.RGBA{190, 190, 195, 255})
		}
		for dy := -110; dy <= 110; dy++ {
			for dx := -110; dx <= 110; dx++ {
				if x.in(dx, dy) {
					p.Set(x.x+dx, x.y+dy, x.c)
				}
			}
		}
	}
	for i := range typed {
		fill(image.Rect(60+i*24, 980, 72+i*24, 1020), color.Black)
	}
	return p, d, nil
}

// TestJointClient lets a real AI client work with a computer that does not
// exist. NABU_JOINT_CLIENT names a folder: the test writes client.json with the
// address and an access token into it, waits for a file named stop, and writes
// what reached the screen to inputs.json. No real screen, mouse or keyboard is
// involved, and the server listens on this computer only.
func TestJointClient(t *testing.T) {
	dir := os.Getenv("NABU_JOINT_CLIENT")
	if dir == "" {
		t.Skip("set NABU_JOINT_CLIENT to a folder")
	}
	r := jointStartOn(t, controlModeUnattended, true, func(d *fakeControlDesktop) ControlDesktop { return jointScene{d} })
	put := func(name string, v any) {
		b, _ := json.MarshalIndent(v, "", "  ")
		if e := os.WriteFile(filepath.Join(dir, name), b, 0o600); e != nil {
			t.Fatal(e)
		}
	}
	put("client.json", map[string]any{"url": r.srv.URL + "/mcp", "token": r.full})
	for end := time.Now().Add(20 * time.Minute); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if _, e := os.Stat(filepath.Join(dir, "stop")); e == nil {
			break
		}
	}
	inputs, _, early := r.desk.seen()
	name, typed := jointScene{r.desk}.clicked()
	put("inputs.json", map[string]any{"inputs": inputs, "without_bar": early, "clicked": name, "typed": typed, "log": r.log()})
}
