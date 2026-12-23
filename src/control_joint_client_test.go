package main

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

// TestJointDashboard opens the workspace page of the real gateway in a headless
// browser, with a real agent behind it: a session that waits, is approved and
// stopped, a goal, and a new token that an AI can use. Only the screen, the
// approval box, the bar and the model are stand-ins. scripts/verify.sh sets
// NABU_JOINT_BROWSER=1; NABU_JOINT_BROWSER=<folder> keeps pictures there.
func TestJointDashboard(t *testing.T) {
	shots := os.Getenv("NABU_JOINT_BROWSER")
	if shots == "" {
		t.Skip("set NABU_JOINT_BROWSER=1")
	}
	node, e := exec.LookPath("node")
	if e != nil {
		t.Skip("node is missing")
	}
	r := jointStartOn(t, controlModeAsk, true, func(d *fakeControlDesktop) ControlDesktop { return jointScene{d} })
	r.ui.mu.Lock()
	r.ui.answer = func(ctx context.Context, p ControlPrompt) (bool, error) {
		if p.Client != "workspace" {
			t.Errorf("the question names %q", p.Client)
		}
		sleep(ctx, 1500*time.Millisecond) // a person reads first
		return ctx.Err() == nil, ctx.Err()
	}
	r.ui.mu.Unlock()
	asked := 0
	fakeGate(t, func(w http.ResponseWriter, _ string, _ []byte) {
		time.Sleep(700 * time.Millisecond)
		answers := []string{`{"action":"click","x":755,"y":648}`, `{"action":"type","text":"سلام"}`, `{"action":"done","text":"The green button is pressed"}`}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": answers[min(asked, 2)]}}}})
		asked++
	})
	args := []string{"../tests/dashboard-surface-browser.mjs", "--gateway", r.srv.URL}
	if shots != "1" {
		args = append(args, "--shots", shots)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	out, e := exec.CommandContext(ctx, node, args...).CombinedOutput()
	t.Logf("%s", out)
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(string(out), "skipped:") {
		t.Skip("no browser")
	}
	if name, typed := (jointScene{r.desk}).clicked(); name != "green circle" || typed != 4 {
		t.Fatalf("clicked %q, typed %d characters", name, typed)
	}
	if _, _, early := r.desk.seen(); early != 0 {
		t.Fatalf("%d inputs without a bar", early)
	}
}
