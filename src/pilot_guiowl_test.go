package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func owl(action, rest string) string {
	if rest != "" {
		rest = ", " + rest
	}
	return "Action: do the thing.\n<tool_call>\n{\"name\": \"computer_use\", \"arguments\": {\"action\": \"" + action + "\"" + rest + "}}\n</tool_call>"
}

func TestParseGUIOwl(t *testing.T) {
	ptr := [2]int{100, 200}
	js := func(a Action) string { b, _ := json.Marshal(a); return string(b) }
	cases := []struct{ in, want string }{
		{owl("left_click", `"coordinate": [512, 300]`), `{"action":"click","x":512,"y":300,"button":"left","count":1}`},
		{owl("double_click", `"coordinate": [1.4, 999.6]`), `{"action":"click","x":1,"y":1000,"button":"left","count":2}`},
		{owl("right_click", `"coordinate": [5, 6]`), `{"action":"click","x":5,"y":6,"button":"right","count":1}`},
		{owl("left_click", ""), `{"action":"click","x":100,"y":200,"button":"left","count":1}`},
		{owl("mouse_move", `"coordinate": [7, 8]`), `{"action":"move","x":7,"y":8}`},
		{owl("left_click_drag", `"coordinate": [700, 800]`), `{"action":"drag","x":100,"y":200,"x2":700,"y2":800}`},
		{owl("scroll", `"pixels": -5`), `{"action":"scroll","x":100,"y":200,"dy":5}`},
		{owl("scroll", `"pixels": 300`), `{"action":"scroll","x":100,"y":200,"dy":-3}`},
		{owl("type", `"text": "سلام"`), `{"action":"type","text":"سلام"}`},
		{owl("key", `"keys": ["ctrl", "c"]`), `{"action":"key","keys":["ctrl","c"]}`},
		{owl("wait", `"time": 2`), `{"action":"wait","ms":2000}`},
		{owl("terminate", `"status": "success"`), `{"action":"done","text":"do the thing."}`},
		{owl("terminate", `"status": "failure"`), `{"action":"ask","text":"The model gave up on this task."}`},
		{owl("answer", `"text": "42"`), `{"action":"done","text":"42"}`},
		{owl("interact", `"text": "log in please"`), `{"action":"ask","text":"log in please"}`},
	}
	for _, c := range cases {
		a, thought, e := parseGUIOwl(c.in, ptr)
		if e != nil || js(a) != c.want || thought != "do the thing." {
			t.Errorf("%s\n got %s %q %v\nwant %s", c.in, js(a), thought, e, c.want)
		}
	}
	for _, bad := range []string{
		"Action: nothing useful", owl("left_click", `"coordinate": [1200, 5]`), owl("left_click", `"coordinate": [5]`),
		owl("fly", ""), owl("key", `"keys": ["hyper"]`), owl("type", ""), owl("scroll", ""), `<tool_call>{"name":"computer_use","arguments":{}}</tool_call>`,
	} {
		if _, _, e := parseGUIOwl(bad, ptr); e == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if u := guiOwlInstruction("open it", []owlStep{{Thought: "Click A."}, {Thought: "Type B."}}); !strings.HasSuffix(u, "Instruction: open it\n\nPrevious actions:\nStep 1: Click A.\nStep 2: Type B.") {
		t.Errorf("instruction: %q", u)
	}
	if u := guiOwlInstruction("x", nil); !strings.HasSuffix(u, "Previous actions:\nNone") {
		t.Errorf("empty history: %q", u)
	}
	if !strings.Contains(guiOwlSystem, `"name": "computer_use"`) || !strings.Contains(guiOwlSystem, "1000x1000") || strings.Count(guiOwlSystem, "<tool_call>") != 4 {
		t.Error("system prompt was altered")
	}
}

// The loop in GUI-Owl dialect: the model's own prompt goes out, its "Action:"
// lines come back as history, and a drag starts where the pointer was left.
func TestRunPilotGUIOwl(t *testing.T) {
	answers := []string{
		strings.Replace(owl("mouse_move", `"coordinate": [100, 100]`), "do the thing.", "Move to the handle.", 1),
		strings.Replace(owl("left_click_drag", `"coordinate": [300, 400]`), "do the thing.", "Drag it down.", 1),
		strings.Replace(owl("scroll", `"pixels": -2`), "do the thing.", "Scroll.", 1),
		strings.Replace(owl("terminate", `"status": "success"`), "do the thing.", "All done.", 1),
	}
	var bodies []string
	i := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": answers[i]}}}})
		i++
	}))
	defer s.Close()
	nano, _ := tierByName("nano")
	logDir := t.TempDir()
	d := &fakeDesktop{}
	o := pilotOptions{Task: "move the slider", Tier: nano, MaxSteps: 6, Out: io.Discard, LogDir: logDir, Local: pilotEndpoint{URL: s.URL, Dialect: "guiowl"}}
	res, e := runPilotLoop(context.Background(), d, Config{}, o)
	if e != nil || res != "done: All done." || !reflect.DeepEqual(d.done, []string{"move", "drag", "scroll"}) {
		t.Fatalf("%q %v %v", res, e, d.done)
	}
	if !strings.Contains(bodies[0], "computer_use") || !strings.Contains(bodies[0], `Previous actions:\nNone`) || strings.Contains(bodies[0], "You control a desktop computer") || strings.Count(bodies[0], "image_url\":{") != 1 {
		t.Fatalf("first request is not in the GUI-Owl dialect: %.300s", bodies[0])
	}
	// Fourth request: step 1 is summarized, steps 2 and 3 come back as
	// screenshot-and-answer turns, then the current screenshot.
	var fourth struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	json.Unmarshal([]byte(bodies[3]), &fourth)
	var roles []string
	for _, m := range fourth.Messages {
		roles = append(roles, m.Role)
	}
	if !reflect.DeepEqual(roles, []string{"system", "user", "assistant", "user", "assistant", "user"}) || strings.Count(bodies[3], "image_url\":{") != 3 ||
		!strings.Contains(bodies[3], `Previous actions:\nStep 1: Move to the handle.`) || strings.Contains(bodies[3], "Step 2:") ||
		!strings.Contains(string(fourth.Messages[2].Content), "Drag it down.") || !strings.Contains(string(fourth.Messages[4].Content), "Scroll.") {
		t.Fatalf("conversation layout wrong: %v", roles)
	}
	steps, _ := os.ReadFile(filepath.Join(logDir, "steps.jsonl"))
	if !strings.Contains(string(steps), `"action":{"action":"drag","x":100,"y":100,"x2":300,"y2":400}`) || !strings.Contains(string(steps), `"action":{"action":"scroll","x":300,"y":400,"dy":2}`) {
		t.Fatalf("log must hold Nabu-format actions with the tracked pointer:\n%s", steps)
	}
}

const tkWindow = `import sys, tkinter as tk
out = sys.argv[1]
r = tk.Tk()
r.title("Nabu test")
r.geometry("560x300+232+170")
tk.Label(r, text="Name", font=("DejaVu Sans", 16)).pack(pady=(24, 6))
e = tk.Entry(r, font=("DejaVu Sans", 16), width=24)
e.pack()
def finish(text):
    open(out, "w").write(text)
    for w in r.winfo_children():
        w.destroy()
    tk.Label(r, text="Done: " + text, font=("DejaVu Sans", 20)).pack(expand=True)
f = tk.Frame(r)
f.pack(pady=24)
tk.Button(f, text="Cancel", font=("DejaVu Sans", 14), width=8, command=lambda: finish("cancelled")).pack(side="left", padx=12)
tk.Button(f, text="Save", font=("DejaVu Sans", 14), width=8, command=lambda: finish("saved:" + e.get())).pack(side="left", padx=12)
r.after(900000, r.destroy)
r.mainloop()
`

// TestLinuxRealModel lets a real model drive a virtual X desktop. It needs an
// OpenAI-compatible server with a vision model:
//
//	NABU_MODEL_URL=http://127.0.0.1:8097 NABU_MODEL_DIALECT=guiowl go test -run TestLinuxRealModel -v -timeout 60m
func TestLinuxRealModel(t *testing.T) {
	url := os.Getenv("NABU_MODEL_URL")
	if url == "" {
		t.Skip("set NABU_MODEL_URL to a model server to run")
	}
	py := ""
	for _, p := range []string{"python3", "python3.12", "python3.11"} {
		if exec.Command(p, "-c", "import tkinter").Run() == nil {
			py = p
			break
		}
	}
	for _, tool := range []string{"Xvfb", "xdotool", "import"} {
		if _, e := exec.LookPath(tool); e != nil || py == "" {
			t.Skip("needs Xvfb, xdotool, ImageMagick and a Python with tkinter")
		}
	}
	const display = ":96"
	x := exec.Command("Xvfb", display, "-screen", "0", "1024x640x24", "-nolisten", "tcp")
	if e := x.Start(); e != nil {
		t.Skip(e)
	}
	defer func() { x.Process.Kill(); x.Wait() }()
	t.Setenv("DISPLAY", display)
	time.Sleep(time.Second)
	old := pilotModelTimeout
	pilotModelTimeout = 20 * time.Minute
	defer func() { pilotModelTimeout = old }()
	script := filepath.Join(t.TempDir(), "win.py")
	os.WriteFile(script, []byte(tkWindow), 0o600)
	nano, _ := tierByName("nano")

	for _, c := range []struct{ name, task, want string }{
		{"click a button", "Click the Cancel button.", "cancelled"},
		{"type and save", "Type hello nabu into the Name text field, then click the Save button.", "saved:hello nabu"},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "result.txt")
			win := exec.Command(py, script, out)
			if e := win.Start(); e != nil {
				t.Fatal(e)
			}
			defer func() { win.Process.Kill(); win.Wait() }()
			time.Sleep(2 * time.Second)
			logDir := t.TempDir()
			var trace strings.Builder
			o := pilotOptions{Task: c.task, Tier: nano, MaxSteps: 6, Out: &trace, LogDir: logDir, Settle: 700 * time.Millisecond,
				Local: pilotEndpoint{URL: url, Model: os.Getenv("NABU_MODEL_NAME"), Dialect: os.Getenv("NABU_MODEL_DIALECT")}}
			start := time.Now()
			res, e := runPilotLoop(context.Background(), sysDesktop{}, Config{}, o)
			time.Sleep(500 * time.Millisecond)
			got, _ := os.ReadFile(out)
			steps, _ := os.ReadFile(filepath.Join(logDir, "steps.jsonl"))
			t.Logf("result %q err %v in %s\n%s", res, e, time.Since(start).Round(time.Second), trace.String())
			if !strings.HasPrefix(res, "done:") {
				t.Errorf("the model did not report the task as finished")
			}
			for _, line := range strings.Split(strings.TrimSpace(string(steps)), "\n") {
				var s PilotLogStep
				json.Unmarshal([]byte(line), &s)
				t.Logf("step %d raw: %s", s.Step, strings.ReplaceAll(s.Output, "\n", " | "))
			}
			if string(got) != c.want {
				t.Errorf("the window ended with %q, want %q", got, c.want)
			}
		})
	}
}
