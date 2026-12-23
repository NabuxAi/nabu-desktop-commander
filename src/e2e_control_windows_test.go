package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestE2EControl is the whole product on the real desktop: the built program as
// gateway and as agent, an AI client that speaks MCP, the real bar, the real
// screen, mouse and keyboard. It types into a window of its own, checks before
// every action that the input would land there, and stops when somebody touches
// the mouse or keyboard. Leave both alone for 20 seconds before it starts.
//
//	NABU_E2E=1    nobody is asked (mode unattended)
//	NABU_E2E=ask  a person has to press Allow first
//
// NABU_E2E_OUT names a folder for the screenshots the client received. They
// show the real screen; without it nothing is kept.
func TestE2EControl(t *testing.T) {
	level, out := os.Getenv("NABU_E2E"), os.Getenv("NABU_E2E_OUT")
	if level != "1" && level != "ask" {
		t.Skip("this test uses the real mouse and keyboard; set NABU_E2E=1 or ask to run it")
	}
	mode := map[string]string{"1": controlModeUnattended, "ask": controlModeAsk}[level]
	if e := desktopWatch.check(); e != nil && level == "1" {
		t.Fatalf("nothing was started: %v", e)
	}
	dir := t.TempDir()
	program := filepath.Join(dir, "nabu-commander.exe")
	if b, e := exec.Command("go", "build", "-o", program, ".").CombinedOutput(); e != nil {
		t.Fatalf("build: %v\n%s", e, b)
	}

	// A stand-in for the vision model: it types one word and is done.
	answers := []string{`{"action":"type","text":" fertig"}`, `{"action":"done","text":"typed a word"}`}
	asked := 0
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		content := answers[min(asked, len(answers)-1)] // one request at a time
		asked++
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": content}}}})
	}))
	defer model.Close()

	// The state a linked computer and a token of its owner would leave behind.
	device := token()
	plain, rec := newAccessToken("e2e-owner", "e2e", []string{capRead, capAct, capControl}, nil, time.Now())
	state := State{Jobs: map[string]*Job{}, AccessTokens: map[string]*AccessToken{rec.ID: rec},
		Devices: map[string]*Device{jointDevice: {ID: jointDevice, Name: "This computer", Owner: "e2e-owner", OS: "windows", TokenHash: hash(device)}}}
	write := func(name string, v any) string {
		b, _ := json.Marshal(v)
		p := filepath.Join(dir, name)
		if e := os.WriteFile(p, b, 0o600); e != nil {
			t.Fatal(e)
		}
		return p
	}
	statePath := write("state.json", state)
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	address := l.Addr().String()
	l.Close()
	config := write("agent.json", map[string]any{"server": "http://" + address, "device_id": jointDevice, "token": device, "control": map[string]any{"mode": mode}})

	confirmed := filepath.Join(dir, "appdata", "NabuCommander") // what the control command leaves behind
	if e := errors.Join(os.MkdirAll(confirmed, 0o700), os.WriteFile(filepath.Join(confirmed, "control-"+jointDevice+".mode"), []byte(mode+"\n"), 0o600)); e != nil {
		t.Fatal(e)
	}
	env := []string{"APPDATA=" + filepath.Join(dir, "appdata"), "NABULINK_ADMIN_TOKEN=" + token(), "NABU_CLOUD_MCP_MODE=public", envCloudControl + "=1",
		envNabuGateURL + "=" + model.URL, envNabuGateKey + "=" + token()[:32], "NABU_HUD_LANG=en"}
	for _, v := range os.Environ() {
		if name := strings.ToUpper(v); !strings.HasPrefix(name, "NABU") && !strings.HasPrefix(name, "APPDATA=") {
			env = append(env, v)
		}
	}
	start := func(args ...string) {
		t.Helper()
		var log bytes.Buffer
		c := exec.Command(program, args...)
		c.Env, c.Dir, c.Stdout, c.Stderr = env, dir, &log, &log
		if e := c.Start(); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() {
			_ = c.Process.Kill()
			_ = c.Wait()
			if t.Failed() {
				t.Logf("%s:\n%s", args[0], log.String())
			}
		})
	}
	start("gateway", "--listen", address, "--state", statePath)
	start("agent", "--config", config)

	client := &jointRig{fakeControlRig: &fakeControlRig{t: t}, srv: &httptest.Server{URL: "http://" + address}, full: plain}
	pictures := 0
	keep := func(a jointAnswer) {
		if pictures++; out != "" && len(a.image) > 0 {
			_ = os.WriteFile(filepath.Join(out, "e2e-"+string(rune('a'+pictures))+".jpg"), a.image, 0o600)
		}
	}
	good := func(what string, a jointAnswer) jointAnswer {
		t.Helper()
		keep(a)
		if a.status != 200 || a.isError {
			t.Fatalf("%s: %d %s", what, a.status, a.raw)
		}
		return a
	}
	for end := time.Now().Add(time.Minute); ; time.Sleep(200 * time.Millisecond) {
		if c, e := net.DialTimeout("tcp", address, time.Second); e == nil {
			c.Close()
			if a := client.tool(plain, "device_status", map[string]any{}); strings.Contains(a.raw, `"mode":"`+mode+`"`) {
				break
			}
		}
		if time.Now().After(end) {
			t.Fatal("the agent never reported to the gateway")
		}
	}
	var g boxBackend
	begin := func() string {
		t.Helper()
		if mode == controlModeAsk {
			t.Log("press Allow on the screen, then leave mouse and keyboard alone")
		}
		a := good("start", client.session("start"))
		for end := time.Now().Add(80 * time.Second); a.str("status") == "pending_consent" && time.Now().Before(end); {
			a = good("status", client.session("status"))
		}
		if a.str("status") != "active" || a.str("stop_hotkey") == "" && mode == controlModeUnattended {
			t.Fatal(a.raw)
		}
		return a.str("session_id")
	}
	if mode == controlModeAsk {
		begin()
		for end := time.Now().Add(2 * time.Minute); desktopWatch.check() != nil && time.Now().Before(end); {
			time.Sleep(time.Second)
		}
	}
	g, _ = startInputTest(t)
	box := g.box
	if mode == controlModeUnattended {
		begin()
	}
	mine := func(owned bool) {
		t.Helper()
		if e := g.allow(owned); e != nil {
			t.Fatal(e)
		}
	}
	text := func(want string) {
		t.Helper()
		if got, ok := box.waitText(want); !ok {
			t.Fatalf("the window holds %q, want %q", got, want)
		}
	}
	act := func(action string, more map[string]any) jointAnswer {
		t.Helper()
		mine(box.ownsKeyboard())
		a := good(action, client.computer(action, more))
		box.watch.noteSent()
		box.sent = true
		return a
	}

	// Look, and find the middle of the test window in the picture.
	shot := good("screenshot", client.computer("screenshot", nil))
	var picture struct {
		Image struct{ Width, Height, Display int }
	}
	_ = json.Unmarshal([]byte(shot.raw), &picture)
	if !slices.Equal(shot.types, []string{"text", "image"}) || picture.Image.Width < 640 {
		t.Fatalf("%v %s", shot.types, shot.raw)
	}
	screen, e := nativeDefault().primary()
	if e != nil {
		t.Fatal(e)
	}
	x, y := box.area.X+box.area.W/2, box.area.Y+box.area.H/2
	at := map[string]any{"x": (x - screen.Rect.X) * picture.Image.Width / screen.Rect.W, "y": (y - screen.Rect.Y) * picture.Image.Height / screen.Rect.H}
	mine(box.ownsPoint(x, y))
	act("click", at)
	if px, py, e := g.CursorPos(); e != nil || max(px-x, x-px) > 3 || max(py-y, y-py) > 3 {
		t.Errorf("the pointer is at %d,%d, want %d,%d (%v)", px, py, x, y, e)
	}
	const typed = "سلام دنیا ۱۲۳ hello"
	act("type", map[string]any{"text": typed})
	text(typed)
	act("key", map[string]any{"keys": "ctrl+a"})
	act("type", map[string]any{"text": "abc"})
	text("abc")
	mine(box.ownsPoint(x, y))
	act("scroll", map[string]any{"x": at["x"], "y": at["y"], "direction": "down"})
	if a := client.computer("click", map[string]any{"x": 100000, "y": 5}); !a.isError || a.str("error") != "invalid_arguments" {
		t.Errorf("a click outside the picture: %s", a.raw)
	}

	// A whole goal.
	mine(box.ownsKeyboard())
	task := good("task", client.tool(plain, toolComputerTask, map[string]any{"device_id": jointDevice, "action": "start", "goal": "type one more word", "wait_seconds": 25}))
	box.watch.noteSent()
	if task.str("status") != "done" {
		t.Fatal(task.raw)
	}
	text("abc fertig")

	// Stop from the AI, then a new session and the stop key at the computer.
	over := func(id, reason string) {
		t.Helper()
		var a jointAnswer
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if a = client.session("status"); a.str("status") == "ended" {
				break
			}
		}
		if a.str("session_id") != id || a.str("status") != "ended" || a.str("reason") != reason {
			t.Fatalf("want the end of %s by %s: %s", id, reason, a.raw)
		}
		if a := client.computer("type", map[string]any{"text": "NO"}); !a.isError || a.image != nil {
			t.Fatalf("after the end: %s", a.raw)
		}
		time.Sleep(300 * time.Millisecond)
		text("abc fertig")
	}
	first := client.session("status").str("session_id")
	good("stop", client.session("stop"))
	over(first, "stopped_by_owner")
	if mode == controlModeUnattended {
		second := begin()
		label := client.session("status").str("stop_hotkey")
		strokes, e := vkChord(strings.Split(strings.ToLower(label), "+"), nil)
		if e != nil {
			t.Fatal(e)
		}
		var in []winKeybdInput
		for _, s := range strokes {
			in = append(in, winKeyEvent(winKey(s.VK, s.Ext), s.Down))
		}
		mine(box.ownsKeyboard())
		pressed := time.Now()
		if e := sendKeys(context.Background(), in); e != nil {
			t.Fatal(e)
		}
		over(second, "stopped_on_device")
		t.Logf("%s ended the session, seen by the client after %v", label, time.Since(pressed))
	}

	// What was typed is in the window and nowhere else.
	e = filepath.WalkDir(dir, func(p string, d os.DirEntry, e error) error {
		if e != nil || d.IsDir() || filepath.Ext(p) == ".exe" {
			return e
		}
		b, e := os.ReadFile(p)
		if bytes.Contains(b, []byte("دنیا")) {
			e = errors.Join(e, errors.New(p+" holds the typed text"))
		}
		return e
	})
	if e != nil {
		t.Error(e)
	}
}
