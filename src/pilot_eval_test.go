package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// tkForm is a small form whose state is written to a JSON file on every
// change, so a task can be judged without looking at the screen.
const tkForm = `import sys, json, tkinter as tk
out = sys.argv[1]
r = tk.Tk()
r.title("Nabu form")
r.geometry("620x470+90+25")
F = ("DejaVu Sans", 13)
state = {"button": ""}
name = tk.StringVar()
sub = tk.BooleanVar()
country = tk.StringVar(value="Select")
def dump(*_):
    sel = [lb.get(i) for i in lb.curselection()]
    json.dump({"name": name.get(), "subscribe": bool(sub.get()), "country": country.get(), "selected": sel[0] if sel else "", "button": state["button"]}, open(out, "w"))
row = tk.Frame(r)
row.pack(pady=(14, 6))
tk.Label(row, text="Name", font=F).pack(side="left", padx=8)
tk.Entry(row, font=F, width=26, textvariable=name).pack(side="left")
tk.Checkbutton(r, text="Subscribe to newsletter", font=F, variable=sub, command=dump).pack(pady=4)
row2 = tk.Frame(r)
row2.pack(pady=4)
tk.Label(row2, text="Country", font=F).pack(side="left", padx=8)
om = tk.OptionMenu(row2, country, "Iran", "Oman", "Qatar", "Turkey", command=dump)
om.config(font=F, width=10)
om["menu"].config(font=F)
om.pack(side="left")
lf = tk.Frame(r)
lf.pack(pady=6)
sb = tk.Scrollbar(lf)
lb = tk.Listbox(lf, font=F, height=6, width=24, yscrollcommand=sb.set, exportselection=False)
for i in range(1, 31):
    lb.insert("end", "Row %d" % i)
sb.config(command=lb.yview)
lb.pack(side="left")
sb.pack(side="left", fill="y")
lb.bind("<<ListboxSelect>>", dump)
status = tk.Label(r, text="", font=F, fg="#0a7755")
status.pack()
def press(which):
    state["button"] = which
    dump()
    status.config(text="Saved" if which == "save" else "Cancelled")
bf = tk.Frame(r)
bf.pack(pady=8)
tk.Button(bf, text="Cancel", font=F, width=8, command=lambda: press("cancel")).pack(side="left", padx=12)
tk.Button(bf, text="Save", font=F, width=8, command=lambda: press("save")).pack(side="left", padx=12)
name.trace_add("write", dump)
dump()
r.after(1500000, r.destroy)
r.mainloop()
`

type formState struct {
	Name      string `json:"name"`
	Subscribe bool   `json:"subscribe"`
	Country   string `json:"country"`
	Selected  string `json:"selected"`
	Button    string `json:"button"`
}

// TestLinuxModelEval is a baseline measurement, not a pass/fail test: a real
// model works through a handful of form tasks, some given in Persian, on a
// virtual X desktop, and the result table is logged. It fails only when the
// harness itself breaks.
//
//	NABU_MODEL_EVAL=1 NABU_MODEL_URL=http://127.0.0.1:8097 NABU_MODEL_DIALECT=guiowl go test -run TestLinuxModelEval -v -timeout 120m
//
// NABU_EVAL_DIR keeps the trajectories; NABU_EVAL_ONLY=3,5 runs a subset.
func TestLinuxModelEval(t *testing.T) {
	url := os.Getenv("NABU_MODEL_URL")
	if url == "" || os.Getenv("NABU_MODEL_EVAL") != "1" {
		t.Skip("set NABU_MODEL_EVAL=1 and NABU_MODEL_URL to run")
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
	const display = ":95"
	x := exec.Command("Xvfb", display, "-screen", "0", "800x520x24", "-nolisten", "tcp")
	if e := x.Start(); e != nil {
		t.Skip(e)
	}
	defer func() { x.Process.Kill(); x.Wait() }()
	t.Setenv("DISPLAY", display)
	time.Sleep(time.Second)
	old := pilotModelTimeout
	pilotModelTimeout = 20 * time.Minute
	defer func() { pilotModelTimeout = old }()
	script := filepath.Join(t.TempDir(), "form.py")
	os.WriteFile(script, []byte(tkForm), 0o600)
	keep := os.Getenv("NABU_EVAL_DIR")
	only := "," + os.Getenv("NABU_EVAL_ONLY") + ","
	nano, _ := tierByName("nano")

	tasks := []struct {
		lang, task string
		ok         func(s formState) bool
	}{
		{"en", "Click the Cancel button.", func(s formState) bool { return s.Button == "cancel" }},
		{"fa", "روی دکمهٔ Save کلیک کن.", func(s formState) bool { return s.Button == "save" }},
		{"en", "Type hello nabu into the Name field, then click Save.", func(s formState) bool { return s.Name == "hello nabu" && s.Button == "save" }},
		{"fa", "در کادر Name بنویس «سلام دنیا» و بعد دکمهٔ Save را بزن.", func(s formState) bool { return s.Name == "سلام دنیا" && s.Button == "save" }},
		{"en", "Tick the Subscribe to newsletter checkbox, then click Save.", func(s formState) bool { return s.Subscribe && s.Button == "save" }},
		{"en", "Choose Oman in the Country dropdown, then click Save.", func(s formState) bool { return s.Country == "Oman" && s.Button == "save" }},
		{"en", "In the list, select Row 25, then click Save.", func(s formState) bool { return s.Selected == "Row 25" && s.Button == "save" }},
	}
	var table []string
	solved, finished, total := 0, 0, 0
	for i, c := range tasks {
		if only != ",," && !strings.Contains(only, fmt.Sprintf(",%d,", i+1)) {
			continue
		}
		total++
		out := filepath.Join(t.TempDir(), "state.json")
		win := exec.Command(py, script, out)
		if e := win.Start(); e != nil {
			t.Fatal(e)
		}
		time.Sleep(2 * time.Second)
		logDir := t.TempDir()
		if keep != "" {
			logDir = filepath.Join(keep, fmt.Sprintf("task%d", i+1))
		}
		var trace strings.Builder
		o := pilotOptions{Task: c.task, Tier: nano, MaxSteps: 7, Out: &trace, LogDir: logDir, Settle: 700 * time.Millisecond,
			Local: pilotEndpoint{URL: url, Model: os.Getenv("NABU_MODEL_NAME"), Dialect: os.Getenv("NABU_MODEL_DIALECT")}}
		start := time.Now()
		res, e := runPilotLoop(context.Background(), sysDesktop{}, Config{}, o)
		time.Sleep(500 * time.Millisecond)
		var s formState
		b, _ := os.ReadFile(out)
		json.Unmarshal(b, &s)
		win.Process.Kill()
		win.Wait()
		steps := strings.Count(trace.String(), "\n") - strings.Count(trace.String(), "] seen: ")
		ok, done := c.ok(s), strings.HasPrefix(res, "done:")
		if ok {
			solved++
		}
		if ok && done {
			finished++
		}
		row := fmt.Sprintf("%d [%s] solved=%v said-done=%v steps=%d time=%s state=%s | %s", i+1, c.lang, ok, done, steps, time.Since(start).Round(time.Second), strings.TrimSpace(string(b)), c.task)
		if e != nil {
			row += " | stopped: " + e.Error()
		}
		table = append(table, row)
		t.Logf("%s\n%s", row, trace.String())
	}
	t.Logf("\nRESULT: %d of %d tasks solved, %d of them also reported as done\n%s", solved, total, finished, strings.Join(table, "\n"))
}

// TestLinuxPersianTyping guards the Linux typing path for non-Latin text with
// scripted actions: click the Name field, type Persian, click Save. It runs
// under whatever locale the test has, including plain C.
func TestLinuxPersianTyping(t *testing.T) {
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
	const display = ":94"
	x := exec.Command("Xvfb", display, "-screen", "0", "800x520x24", "-nolisten", "tcp")
	if e := x.Start(); e != nil {
		t.Skip(e)
	}
	defer func() { x.Process.Kill(); x.Wait() }()
	t.Setenv("DISPLAY", display)
	t.Setenv("LC_ALL", "C")
	time.Sleep(time.Second)
	script := filepath.Join(t.TempDir(), "form.py")
	os.WriteFile(script, []byte(tkForm), 0o600)
	out := filepath.Join(t.TempDir(), "state.json")
	win := exec.Command(py, script, out)
	if e := win.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { win.Process.Kill(); win.Wait() }()
	time.Sleep(2 * time.Second)
	local, _ := scripted(t,
		`{"action":"click","x":459,"y":104}`,
		`{"action":"type","text":"سلام دنیا"}`,
		`{"action":"click","x":588,"y":692}`,
		`{"action":"done","text":"ok"}`)
	nano, _ := tierByName("nano")
	var trace strings.Builder
	o := pilotOptions{Task: "fill the form", Tier: nano, MaxSteps: 6, Out: &trace, Local: pilotEndpoint{URL: local.URL}, Settle: 400 * time.Millisecond}
	if res, e := runPilotLoop(context.Background(), sysDesktop{}, Config{}, o); e != nil || res != "done: ok" {
		t.Fatalf("%q %v\n%s", res, e, trace.String())
	}
	time.Sleep(400 * time.Millisecond)
	var s formState
	b, _ := os.ReadFile(out)
	json.Unmarshal(b, &s)
	if s.Name != "سلام دنیا" || s.Button != "save" {
		t.Fatalf("form state %s\n%s", b, trace.String())
	}
}
