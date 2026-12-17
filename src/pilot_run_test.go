package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func testPNG(w, h int) []byte {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h; i++ {
		m.Set(i%w, i/w, color.RGBA{uint8(i), 80, 160, 255})
	}
	var b bytes.Buffer
	png.Encode(&b, m)
	return b.Bytes()
}

func TestKeys(t *testing.T) {
	mods, key, e := normalizeKeys([]string{"Control+Shift", "T"})
	if e != nil || !reflect.DeepEqual(mods, []string{"ctrl", "shift"}) || key != "t" {
		t.Fatalf("%v %q %v", mods, key, e)
	}
	for _, bad := range [][]string{{}, {"ctrl"}, {"a", "b"}, {"a", "ctrl"}, {"ctrl", "ctrl", "a"}, {"hyper", "a"}, {"nosuchkey"}} {
		if _, _, e := normalizeKeys(bad); e == nil {
			t.Errorf("accepted %v", bad)
		}
	}
	if s, _ := xdoKey([]string{"ctrl", "cmd"}, "pagedown"); s != "ctrl+super+Next" {
		t.Errorf("xdo: %s", s)
	}
	if s, _ := xdoKey(nil, "/"); s != "slash" {
		t.Errorf("xdo punctuation: %s", s)
	}
	if s, _ := sendKeysCombo([]string{"ctrl", "shift"}, "esc"); s != "^+{ESC}" {
		t.Errorf("sendkeys: %s", s)
	}
	if s, _ := sendKeysCombo([]string{"cmd"}, ""); s != "^{ESC}" {
		t.Errorf("start menu: %s", s)
	}
	if _, e := sendKeysCombo([]string{"cmd"}, "r"); e == nil {
		t.Error("Windows-key combination must be refused, not sent as something else")
	}
	if s := sendKeysText("a+b (50%)\n{x}"); s != "a{+}b {(}50{%}{)}{ENTER}{{}x{}}" {
		t.Errorf("sendkeys text: %s", s)
	}
	script, args, e := macKeyScript([]string{"cmd", "shift"}, "\"")
	if e != nil || strings.Contains(script, `"""`) || !reflect.DeepEqual(args, []string{"\""}) || !strings.Contains(script, "using {command down, shift down}") {
		t.Errorf("mac char: %q %v %v", script, args, e)
	}
	if script, _, _ = macKeyScript(nil, "enter"); script != `tell application "System Events" to key code 36` {
		t.Errorf("mac named: %s", script)
	}
	if script, args, _ = macKeyScript([]string{"cmd"}, "l"); script != `tell application "System Events" to key code 37 using {command down}` || len(args) != 0 {
		t.Errorf("mac letter must use a layout-independent key code: %s %v", script, args)
	}
	if len(macKeyChars) != len(macKeyCodes) {
		t.Errorf("mac key table: %d characters, %d codes", len(macKeyChars), len(macKeyCodes))
	}
	if script, _, _ = macKeyScript(nil, "v"); !strings.HasSuffix(script, "key code 9") {
		t.Errorf("mac v: %s", script)
	}
}

func TestCommandBuilders(t *testing.T) {
	act := func(s string) Action {
		a, e := parseAction(s)
		if e != nil {
			t.Fatal(s, e)
		}
		return a
	}
	got, _ := xdoArgs(act(`{"action":"click","x":1000,"y":500,"button":"right","count":2}`), 1920, 1080)
	if strings.Join(got, " ") != "mousemove 1919 539 sleep 0.05 click --repeat 2 --delay 80 3" {
		t.Errorf("click: %v", got)
	}
	got, _ = xdoArgs(act(`{"action":"scroll","x":0,"y":0,"dy":-4}`), 100, 100)
	if strings.Join(got, " ") != "mousemove 0 0 sleep 0.05 click --repeat 4 --delay 30 4" {
		t.Errorf("scroll up: %v", got)
	}
	got, _ = xdoArgs(act(`{"action":"type","text":"--help; rm -rf /"}`), 100, 100)
	if !reflect.DeepEqual(got, []string{"type", "--clearmodifiers", "--delay", "12", "--", "--help; rm -rf /"}) {
		t.Errorf("type must pass text as one argument after --: %v", got)
	}
	name, args, e := macCommand(act(`{"action":"type","text":"\" & do shell script \"id"}`))
	if e != nil || name != "osascript" || args[len(args)-1] != `" & do shell script "id` || strings.Contains(args[3], "do shell script") {
		t.Errorf("mac type must keep text out of the script: %v %v", args, e)
	}
	if _, args, e = macCommand(act(`{"action":"scroll","x":1,"y":1,"dy":-2}`)); e != nil || !strings.Contains(args[len(args)-1], `"dy":-2`) {
		t.Errorf("mac scroll: %v %v", args, e)
	}
	req, _ := winRequest(act(`{"action":"type","text":"100%"}`))
	var m map[string]any
	if json.Unmarshal(req, &m); m["action"] != "type" || m["send"] != "100{%}" {
		t.Errorf("windows request: %s", req)
	}
	if psEncoded("ab") != "YQBiAA==" {
		t.Errorf("encoded command: %s", psEncoded("ab"))
	}
}

func TestShrinkPNG(t *testing.T) {
	b, w, h, e := shrinkPNG(testPNG(3840, 20), 1600)
	if e != nil || w != 1280 || h != 6 {
		t.Fatalf("%d x %d %v", w, h, e)
	}
	if c, _ := png.DecodeConfig(bytes.NewReader(b)); c.Width != 1280 || c.Height != 6 {
		t.Fatalf("encoded %d x %d", c.Width, c.Height)
	}
	small := testPNG(800, 10)
	if b, w, _, _ = shrinkPNG(small, 1600); w != 800 || !bytes.Equal(b, small) {
		t.Fatal("a small screenshot must pass through unchanged")
	}
	if _, _, _, e = shrinkPNG([]byte("x"), 1600); e == nil {
		t.Fatal("expected an error for a non-PNG")
	}
}

type fakeDesktop struct {
	mu   sync.Mutex
	done []string
}

func (f *fakeDesktop) Screenshot(context.Context) ([]byte, error) { return testPNG(64, 48), nil }
func (f *fakeDesktop) Do(_ context.Context, a Action) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.done = append(f.done, a.Kind)
	return nil
}

// scripted serves the given answers in order and records which model was asked.
func scripted(t *testing.T, answers ...string) (*httptest.Server, *[]string) {
	var mu sync.Mutex
	var models []string
	i := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Model string `json:"model"`
		}
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &in)
		mu.Lock()
		defer mu.Unlock()
		models = append(models, in.Model)
		if i >= len(answers) {
			w.WriteHeader(500)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": answers[i]}}}})
		i++
	}))
	t.Cleanup(s.Close)
	return s, &models
}

func TestRunPilot(t *testing.T) {
	nano, _ := tierByName("nano")
	base := func(local, gate *httptest.Server) pilotOptions {
		o := pilotOptions{Task: "t", Tier: nano, Online: true, MaxSteps: 10, Out: io.Discard, LogDir: t.TempDir(), Local: pilotEndpoint{URL: local.URL}}
		if gate != nil {
			o.Gate = pilotEndpoint{URL: gate.URL, Key: "k"}
		}
		return o
	}

	// Local model works: nothing goes online.
	local, lm := scripted(t, `{"action":"open_url","url":"https://example.com"}`, `{"action":"click","x":5,"y":5}`, `{"action":"done","text":"ok"}`)
	gate, gm := scripted(t)
	d := &fakeDesktop{}
	o := base(local, gate)
	res, e := runPilotLoop(context.Background(), d, Config{}, o)
	if e != nil || res != "done: ok" || !reflect.DeepEqual(d.done, []string{"open_url", "click"}) || len(*gm) != 0 || (*lm)[0] != "nabu-pilot-2b" {
		t.Fatalf("local run: %q %v %v gate=%v local=%v", res, e, d.done, *gm, *lm)
	}
	b, _ := os.ReadFile(filepath.Join(o.LogDir, "steps.jsonl"))
	if n := strings.Count(string(b), "\n"); n != 3 {
		t.Fatalf("expected 3 logged steps, got %d", n)
	}

	// Three bad answers in a row: the online model takes over and stays.
	local, lm = scripted(t, `nonsense`, `{"action":"fly"}`, `{"action":"click"}`)
	gate, gm = scripted(t, `{"action":"key","keys":["ctrl","l"]}`, `{"action":"done","text":"fixed"}`)
	d = &fakeDesktop{}
	res, e = runPilotLoop(context.Background(), d, Config{}, base(local, gate))
	if e != nil || res != "done: fixed" || len(*lm) != 3 || !reflect.DeepEqual(*gm, []string{"nabu-vision", "nabu-vision"}) || !reflect.DeepEqual(d.done, []string{"key"}) {
		t.Fatalf("escalation: %q %v local=%v gate=%v done=%v", res, e, *lm, *gm, d.done)
	}

	// The same action three times: executed twice, then escalated.
	same := `{"action":"click","x":1,"y":1}`
	local, _ = scripted(t, same, same, same)
	gate, gm = scripted(t, `{"action":"done","text":"unstuck"}`)
	d = &fakeDesktop{}
	if res, e = runPilotLoop(context.Background(), d, Config{}, base(local, gate)); e != nil || res != "done: unstuck" || len(d.done) != 2 || len(*gm) != 1 {
		t.Fatalf("repeat: %q %v done=%v gate=%v", res, e, d.done, *gm)
	}

	// Offline and stuck: stop instead of looping.
	local, _ = scripted(t, same, same, same)
	o = base(local, nil)
	o.Online = false
	if _, e = runPilotLoop(context.Background(), &fakeDesktop{}, Config{}, o); e == nil || !strings.Contains(e.Error(), "without progress") {
		t.Fatalf("offline repeat: %v", e)
	}

	// Dry run executes nothing.
	local, _ = scripted(t, same)
	d = &fakeDesktop{}
	o = base(local, nil)
	o.DryRun = true
	if res, e = runPilotLoop(context.Background(), d, Config{}, o); e != nil || !strings.HasPrefix(res, "dry run") || len(d.done) != 0 {
		t.Fatalf("dry run: %q %v %v", res, e, d.done)
	}

	// A shell action obeys the local exec policy and never reaches the desktop.
	local, _ = scripted(t, `{"action":"shell","argv":["id"]}`, `{"action":"done","text":"x"}`)
	d = &fakeDesktop{}
	o = base(local, nil)
	o.Online = false
	if _, e = runPilotLoop(context.Background(), d, Config{AllowExec: false}, o); e != nil || len(d.done) != 0 {
		t.Fatalf("shell: %v %v", e, d.done)
	}
	b, _ = os.ReadFile(filepath.Join(o.LogDir, "steps.jsonl"))
	if !strings.Contains(string(b), "execution disabled in local agent configuration") {
		t.Fatalf("shell must be refused by policy: %s", b)
	}

	// Step limit.
	local, _ = scripted(t, `{"action":"wait","ms":1}`, `{"action":"wait","ms":2}`)
	o = base(local, nil)
	o.MaxSteps = 2
	if _, e = runPilotLoop(context.Background(), &fakeDesktop{}, Config{}, o); e == nil || !strings.Contains(e.Error(), "step limit") {
		t.Fatalf("limit: %v", e)
	}
}

// TestLinuxDesktop drives a real X server: it focuses an xterm, types a line,
// ends the input and checks what the program received. Skipped where the
// tools are missing.
func TestLinuxDesktop(t *testing.T) {
	for _, tool := range []string{"Xvfb", "xdotool", "xterm", "import"} {
		if _, e := exec.LookPath(tool); e != nil {
			t.Skip("needs " + tool)
		}
	}
	const display = ":97"
	x := exec.Command("Xvfb", display, "-screen", "0", "1280x800x24", "-nolisten", "tcp")
	if e := x.Start(); e != nil {
		t.Skip(e)
	}
	defer func() { x.Process.Kill(); x.Wait() }()
	t.Setenv("DISPLAY", display)
	out := filepath.Join(t.TempDir(), "typed.txt")
	term := exec.Command("xterm", "-geometry", "80x24+0+0", "-e", "sh", "-c", "cat > '"+out+"'")
	for i := 0; ; i++ {
		time.Sleep(300 * time.Millisecond)
		if term.Start() == nil {
			time.Sleep(700 * time.Millisecond)
			if exec.Command("xdotool", "search", "--class", "xterm").Run() == nil {
				break
			}
			term.Process.Kill()
			term.Wait()
			term = exec.Command(term.Path, term.Args[1:]...)
		}
		if i > 15 {
			t.Fatal("xterm did not come up")
		}
	}
	defer func() { term.Process.Kill(); term.Wait() }()

	local, _ := scripted(t,
		`{"action":"click","x":80,"y":120}`,
		`{"action":"type","text":"hello nabu 123"}`,
		`{"action":"key","keys":["enter"]}`,
		`{"action":"key","keys":["ctrl","d"]}`,
		`{"action":"done","text":"typed"}`)
	nano, _ := tierByName("nano")
	o := pilotOptions{Task: "type a line", Tier: nano, MaxSteps: 8, Out: io.Discard, LogDir: t.TempDir(), Local: pilotEndpoint{URL: local.URL}, Settle: 300 * time.Millisecond}
	res, e := runPilotLoop(context.Background(), sysDesktop{}, Config{}, o)
	if e != nil || res != "done: typed" {
		t.Fatalf("%q %v", res, e)
	}
	time.Sleep(300 * time.Millisecond)
	if b, _ := os.ReadFile(out); string(b) != "hello nabu 123\n" {
		t.Fatalf("the terminal received %q", b)
	}
	b, _ := os.ReadFile(filepath.Join(o.LogDir, "steps.jsonl"))
	var first PilotLogStep
	json.Unmarshal([]byte(strings.SplitN(string(b), "\n", 2)[0]), &first)
	if first.Width != 1280 || first.Height != 800 || first.Error != "" {
		t.Fatalf("screenshot step: %+v", first)
	}
}
