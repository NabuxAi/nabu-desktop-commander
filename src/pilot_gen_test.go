package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// tkGenForm is the evaluation form with a randomizable layout. Besides its
// values it reports where every control is on the screen, so a scripted
// "oracle" can act on it correctly without looking at pixels.
const tkGenForm = `import sys, os, json, tkinter as tk
out = sys.argv[1]
cfg = json.loads(sys.argv[2])
r = tk.Tk()
r.title("Nabu form")
r.geometry("%dx%d+%d+%d" % (cfg["w"], cfg["h"], cfg["x"], cfg["y"]))
F = ("DejaVu Sans", cfg["font"])
state = {"button": ""}
name = tk.StringVar()
sub = tk.BooleanVar()
country = tk.StringVar(value="Select")
def box(w):
    return [w.winfo_rootx(), w.winfo_rooty(), w.winfo_width(), w.winfo_height()]
def dump(*_):
    sel = [lb.get(i) for i in lb.curselection()]
    rows = {}
    for i in range(lb.size()):
        b = lb.bbox(i)
        if b and b[1] >= 0 and b[1] + b[3] <= lb.winfo_height():
            rows[lb.get(i)] = [lb.winfo_rootx() + b[0], lb.winfo_rooty() + b[1], max(b[2], 60), b[3]]
    menu = {}
    m = om["menu"]
    if m.winfo_ismapped():
        last = m.index("end")
        for i in range(last + 1):
            y0 = m.yposition(i)
            y1 = m.yposition(i + 1) if i < last else m.winfo_height() - 2
            menu[m.entrycget(i, "label")] = [m.winfo_rootx(), m.winfo_rooty() + y0, m.winfo_width(), y1 - y0]
    data = {"name": name.get(), "subscribe": bool(sub.get()), "country": country.get(), "selected": sel[0] if sel else "", "button": state["button"],
            "geom": {"name": box(entry), "subscribe": box(chk), "country": box(om), "list": box(lb), "save": box(bsave), "cancel": box(bcancel), "rows": rows, "menu": menu}}
    json.dump(data, open(out + ".tmp", "w"))
    os.replace(out + ".tmp", out)
row = tk.Frame(r)
row.pack(pady=(14, 6))
tk.Label(row, text="Name", font=F).pack(side="left", padx=8)
entry = tk.Entry(row, font=F, width=26, textvariable=name)
entry.pack(side="left")
chk = tk.Checkbutton(r, text="Subscribe to newsletter", font=F, variable=sub)
chk.pack(pady=4)
row2 = tk.Frame(r)
row2.pack(pady=4)
tk.Label(row2, text="Country", font=F).pack(side="left", padx=8)
om = tk.OptionMenu(row2, country, *cfg["countries"])
om.config(font=F, width=10)
om["menu"].config(font=F)
om.pack(side="left")
lf = tk.Frame(r)
lf.pack(pady=6)
sb = tk.Scrollbar(lf)
lb = tk.Listbox(lf, font=F, height=6, width=24, yscrollcommand=sb.set, exportselection=False)
for i in range(1, cfg["rows"] + 1):
    lb.insert("end", "Row %d" % i)
sb.config(command=lb.yview)
lb.yview(cfg.get("top", 0))
lb.pack(side="left")
sb.pack(side="left", fill="y")
status = tk.Label(r, text="", font=F, fg="#0a7755")
status.pack()
def press(which):
    state["button"] = which
    status.config(text="Saved" if which == "save" else "Cancelled")
bf = tk.Frame(r)
bf.pack(pady=8)
bcancel = tk.Button(bf, text="Cancel", font=F, width=8, command=lambda: press("cancel"))
bsave = tk.Button(bf, text="Save", font=F, width=8, command=lambda: press("save"))
for b in ((bsave, bcancel) if cfg["swap"] else (bcancel, bsave)):
    b.pack(side="left", padx=12)
def tick():
    dump()
    r.after(120, tick)
r.after(200, tick)
r.after(600000, r.destroy)
r.mainloop()
`

type genBox [4]float64

type genState struct {
	formState
	Geom struct {
		Name, Subscribe, Country, List, Save, Cancel genBox
		Rows, Menu                                   map[string]genBox
	} `json:"geom"`
}

// oracleStep answers one model request from the true state of the form. It
// returns the model-style line, the tool call, and whether this step is over.
type oracleStep func(s genState) (thought, call string, next bool)

type oracle struct {
	observe bool // answer in the guiowl-observe dialect
	mu      sync.Mutex
	state   string
	w, h    int
	steps   []oracleStep
	at      int
	budget  int
}

func (o *oracle) point(b genBox) string {
	x := int((b[0]+b[2]/2)*1000/float64(o.w-1) + 0.5)
	y := int((b[1]+b[3]/2)*1000/float64(o.h-1) + 0.5)
	return fmt.Sprintf("[%d, %d]", x, y)
}

func owlText(v string) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.Encode(v)
	return strings.TrimSpace(b.String())
}

func (o *oracle) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	io.Copy(io.Discard, r.Body)
	o.mu.Lock()
	defer o.mu.Unlock()
	var s genState
	b, _ := os.ReadFile(o.state)
	json.Unmarshal(b, &s)
	o.budget--
	if o.at >= len(o.steps) || o.budget < 0 {
		w.WriteHeader(500)
		return
	}
	thought, call, next := o.steps[o.at](s)
	if next {
		o.at++
	}
	content := "Action: " + thought + "\n<tool_call>"
	if o.observe {
		content = "Observation: " + genObservation(s) + "\n" + content
	}
	content += "\n{\"name\": \"computer_use\", \"arguments\": " + call + "}\n</tool_call>"
	json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": content}}}})
}

func (o *oracle) click(what string, box func(genState) genBox) oracleStep {
	return func(s genState) (string, string, bool) {
		return what, `{"action": "left_click", "coordinate": ` + o.point(box(s)) + `}`, true
	}
}

// genObservation says what the form shows, from its true state. Only what is
// on the screen goes in: a selected row scrolled out of view is not mentioned,
// and the list is left out while the Country menu covers it.
func genObservation(s genState) string {
	var parts []string
	if s.Name == "" {
		parts = append(parts, "the Name field is empty")
	} else {
		parts = append(parts, `the Name field contains "`+s.Name+`"`)
	}
	if s.Subscribe {
		parts = append(parts, "the newsletter box is ticked")
	} else {
		parts = append(parts, "the newsletter box is not ticked")
	}
	if len(s.Geom.Menu) > 0 {
		var opts []string
		for name := range s.Geom.Menu {
			opts = append(opts, name)
		}
		sort.Slice(opts, func(i, j int) bool { return s.Geom.Menu[opts[i]][1] < s.Geom.Menu[opts[j]][1] })
		parts = append(parts, "the Country menu is open with "+strings.Join(opts, ", "))
	} else {
		parts = append(parts, `Country shows "`+s.Country+`"`)
		first, last := 1<<30, 0
		for name := range s.Geom.Rows {
			v, _ := strconv.Atoi(strings.TrimPrefix(name, "Row "))
			first, last = min(first, v), max(last, v)
		}
		if last > 0 {
			list := fmt.Sprintf("the list shows Row %d to Row %d", first, last)
			if _, visible := s.Geom.Rows[s.Selected]; visible && s.Selected != "" {
				list += " with " + s.Selected + " selected"
			}
			parts = append(parts, list)
		}
	}
	switch s.Button {
	case "save":
		parts = append(parts, `the status line says "Saved"`)
	case "cancel":
		parts = append(parts, `the status line says "Cancelled"`)
	default:
		parts = append(parts, "the status line is empty")
	}
	return "The form is open: " + strings.Join(parts, "; ") + "."
}

func oracleDone(genState) (string, string, bool) {
	return "The form shows the requested result, so the task is complete.", `{"action": "terminate", "status": "success"}`, true
}

// listSteps scroll the list until row n is visible, select it, and then hand
// over to after.
func (o *oracle) listSteps(row string, n int, after oracleStep) []oracleStep {
	return []oracleStep{
		func(s genState) (string, string, bool) {
			if _, visible := s.Geom.Rows[row]; visible {
				return `Click on "` + row + `" in the list.`, `{"action": "left_click", "coordinate": ` + o.point(s.Geom.Rows[row]) + `}`, true
			}
			return "Move the mouse over the list of rows.", `{"action": "mouse_move", "coordinate": ` + o.point(s.Geom.List) + `}`, true
		},
		func(s genState) (string, string, bool) {
			if s.Selected == row {
				return after(s)
			}
			if b, visible := s.Geom.Rows[row]; visible {
				return `Click on "` + row + `" in the list.`, `{"action": "left_click", "coordinate": ` + o.point(b) + `}`, false
			}
			first, last := 1<<30, 0
			for name := range s.Geom.Rows {
				v, _ := strconv.Atoi(strings.TrimPrefix(name, "Row "))
				if v < first {
					first = v
				}
				if v > last {
					last = v
				}
			}
			// One wheel step moves the list by five rows and six are
			// visible, so single steps never skip a row; take two
			// steps at a time only while the row is still far away.
			if n < first {
				amount := 1
				if first-n > 10 {
					amount = 2
				}
				return `Scroll up in the list to bring "` + row + `" into view.`, fmt.Sprintf(`{"action": "scroll", "pixels": %d}`, amount), false
			}
			amount := 1
			if n-last > 10 {
				amount = 2
			}
			return `Scroll down in the list to bring "` + row + `" into view.`, fmt.Sprintf(`{"action": "scroll", "pixels": %d}`, -amount), false
		},
	}
}

// TestLinuxFormDataGen writes correct, checked trajectories of form tasks for
// fine-tuning: a scripted oracle that knows where every control is answers in
// the model's own format, the real loop executes its actions on a virtual X
// desktop, and only runs whose final form state matches the task are marked
// solved. Layout, font size, button order, wording and language vary.
//
//	NABU_GEN_DIR=/data/gen NABU_GEN_COUNT=200 NABU_GEN_SEED=1 go test -run TestLinuxFormDataGen -v -timeout 120m
//	nabu-commander pilot export --in /data/gen --out /data/gen/train.jsonl
//
// The parameters used by TestLinuxModelEval (Row 25, Oman, "hello nabu",
// "سلام دنیا") are never generated, so that evaluation stays unseen.
func TestLinuxFormDataGen(t *testing.T) {
	dir := os.Getenv("NABU_GEN_DIR")
	if dir == "" {
		t.Skip("set NABU_GEN_DIR to generate data")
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
	count, _ := strconv.Atoi(os.Getenv("NABU_GEN_COUNT"))
	if count < 1 {
		count = 20
	}
	seed, _ := strconv.ParseInt(os.Getenv("NABU_GEN_SEED"), 10, 64)
	// Several generators can run side by side with different seeds, X
	// display numbers and run names.
	dialect := os.Getenv("NABU_GEN_DIALECT")
	if dialect == "" {
		dialect = "guiowl-observe"
	}
	if !owlDialect(dialect) {
		t.Fatalf("NABU_GEN_DIALECT must be guiowl or guiowl-observe, not %q", dialect)
	}
	displayBase, e := strconv.Atoi(os.Getenv("NABU_GEN_DISPLAY"))
	if e != nil {
		displayBase = 90
	}
	prefix := os.Getenv("NABU_GEN_PREFIX")
	if prefix == "" {
		prefix = "traj"
	}
	rng := rand.New(rand.NewSource(seed + 1))
	script := filepath.Join(t.TempDir(), "form.py")
	os.WriteFile(script, []byte(tkGenForm), 0o600)
	nano, _ := tierByName("nano")
	pick := func(list []string) string { return list[rng.Intn(len(list))] }

	names := []string{"Sara", "Ali Rezaei", "Muscat office", "test 42", "Nabu Pilot", "علی", "مریم احمدی", "نابو", "دفتر مسقط", "Salalah 2026", "Hussein", "team alpha"}
	countries := []string{"Iran", "Qatar", "Turkey", "Kuwait", "Bahrain", "Iraq"}
	screens := [][2]int{{800, 520}, {1024, 640}}
	solved, failed := 0, 0
	for n := 0; n < count; n++ {
		scr := screens[n*len(screens)/count]
		if n == 0 || scr != screens[(n-1)*len(screens)/count] {
			// One X server per screen size.
			display := fmt.Sprintf(":%d", displayBase+n*len(screens)/count)
			x := exec.Command("Xvfb", display, "-screen", "0", fmt.Sprintf("%dx%dx24", scr[0], scr[1]), "-nolisten", "tcp")
			if e := x.Start(); e != nil {
				t.Fatal(e)
			}
			defer func() { x.Process.Kill(); x.Wait() }()
			t.Setenv("DISPLAY", display)
			time.Sleep(time.Second)
		}
		font := 11 + rng.Intn(5)
		for 430+(font-11)*24 > scr[1]-12 {
			font-- // the form must fit the screen
		}
		w, h := 560+(font-11)*22, 430+(font-11)*24
		cfg := map[string]any{"w": w, "h": h, "x": rng.Intn(scr[0] - w - 4), "y": rng.Intn(scr[1] - h - 4), "font": font, "swap": rng.Intn(2) == 0,
			"rows": 24 + rng.Intn(12), "countries": append([]string{}, countries[rng.Intn(3):3+rng.Intn(4)]...)}
		// Half of the forms open with the list already scrolled, so that the
		// wanted row can be above the visible ones as well as below them.
		if rng.Intn(2) == 0 {
			cfg["top"] = rng.Intn(cfg["rows"].(int) - 6)
		}
		cfgJSON, _ := json.Marshal(cfg)
		rows := cfg["rows"].(int)
		opts := cfg["countries"].([]string)
		fa := rng.Intn(2) == 0
		lang := map[bool]string{true: "fa", false: "en"}[fa]
		o := &oracle{w: scr[0], h: scr[1], budget: 16, observe: dialect == "guiowl-observe"}
		say := func(en, fa []string, args ...any) string {
			list := en
			if lang == "fa" {
				list = fa
			}
			return fmt.Sprintf(pick(list), args...)
		}
		save := o.click(`Click the "Save" button.`, func(s genState) genBox { return s.Geom.Save })
		var task, kind string
		var ok func(s genState) bool
		tick := o.click(`Tick the "Subscribe to newsletter" checkbox.`, func(s genState) genBox { return s.Geom.Subscribe })
		countrySteps := func(c string) []oracleStep {
			return []oracleStep{
				o.click(`Click the "Select" button next to the Country field.`, func(s genState) genBox { return s.Geom.Country }),
				o.click(`Click on the "`+c+`" option in the Country dropdown menu.`, func(s genState) genBox { return s.Geom.Menu[c] })}
		}
		pickRow := func() (string, int) {
			n := 2 + rng.Intn(rows-1)
			if n == 25 {
				n = 23 // Row 25 is kept for the evaluation
			}
			return fmt.Sprintf("Row %d", n), n
		}
		switch kind = pick([]string{"button", "name", "check", "country", "list", "list", "name+check", "name+country", "list+check"}); kind {
		case "button":
			which := pick([]string{"Save", "Cancel"})
			task = say([]string{"Click the %s button.", "Press %s.", "Please click on %s."}, []string{"روی دکمهٔ %s کلیک کن.", "دکمهٔ %s را بزن.", "لطفاً %s را بزن."}, which)
			o.steps = []oracleStep{o.click(`Click the "`+which+`" button.`, func(s genState) genBox {
				if which == "Save" {
					return s.Geom.Save
				}
				return s.Geom.Cancel
			}), oracleDone}
			ok = func(s genState) bool { return s.Button == strings.ToLower(which) }
		case "name", "name+check":
			text := pick(names)
			o.steps = []oracleStep{
				o.click("Click on the Name text field to activate it for text input.", func(s genState) genBox { return s.Geom.Name }),
				func(genState) (string, string, bool) {
					return `Type "` + text + `" into the active Name text field.`, `{"action": "type", "text": ` + owlText(text) + `}`, true
				}}
			if kind == "name" {
				task = say([]string{"Type %s into the Name field, then click Save.", "Enter the name %s and save the form.", "Fill in the Name field with %s and press Save."},
					[]string{"در کادر Name بنویس «%s» و بعد دکمهٔ Save را بزن.", "اسم «%s» را در فیلد Name وارد کن و فرم را ذخیره کن.", "فیلد Name را با «%s» پر کن و Save را بزن."}, text)
				ok = func(s genState) bool { return s.Name == text && s.Button == "save" && !s.Subscribe }
			} else {
				task = say([]string{"Type %s into the Name field, tick the newsletter checkbox, then click Save.", "Enter %s as the name, subscribe to the newsletter and save."},
					[]string{"در فیلد Name بنویس «%s»، تیک خبرنامه را بزن و Save را بزن.", "اسم «%s» را وارد کن، عضویت خبرنامه را فعال کن و ذخیره کن."}, text)
				o.steps = append(o.steps, o.click(`Tick the "Subscribe to newsletter" checkbox.`, func(s genState) genBox { return s.Geom.Subscribe }))
				ok = func(s genState) bool { return s.Name == text && s.Button == "save" && s.Subscribe }
			}
			o.steps = append(o.steps, save, oracleDone)
		case "check":
			task = say([]string{"Tick the Subscribe to newsletter checkbox, then click Save.", "Enable the newsletter subscription and save the form."},
				[]string{"تیک Subscribe to newsletter را بزن و بعد Save را بزن.", "عضویت در خبرنامه را فعال کن و فرم را ذخیره کن."})
			o.steps = []oracleStep{o.click(`Tick the "Subscribe to newsletter" checkbox.`, func(s genState) genBox { return s.Geom.Subscribe }), save, oracleDone}
			ok = func(s genState) bool { return s.Subscribe && s.Button == "save" }
		case "country":
			c := pick(opts)
			task = say([]string{"Choose %s in the Country dropdown, then click Save.", "Set the country to %s and save the form."},
				[]string{"از منوی Country گزینهٔ %s را انتخاب کن و Save را بزن.", "کشور را روی %s بگذار و فرم را ذخیره کن."}, c)
			o.steps = append(countrySteps(c), save, oracleDone)
			ok = func(s genState) bool { return s.Country == c && s.Button == "save" }
		case "list":
			row, n := pickRow()
			task = say([]string{"In the list, select %s, then click Save.", "Find %s in the list, select it and save."},
				[]string{"در لیست، %s را انتخاب کن و بعد Save را بزن.", "%s را در لیست پیدا و انتخاب کن و فرم را ذخیره کن."}, row)
			o.steps = append(o.listSteps(row, n, save), oracleDone)
			ok = func(s genState) bool { return s.Selected == row && s.Button == "save" }
		case "list+check":
			row, n := pickRow()
			task = say([]string{"Select %s in the list, tick the newsletter checkbox and click Save.", "Pick %s from the list, subscribe to the newsletter, then save."},
				[]string{"%s را در لیست انتخاب کن، تیک خبرنامه را بزن و Save را بزن.", "از لیست %s را انتخاب کن، عضو خبرنامه شو و فرم را ذخیره کن."}, row)
			o.steps = append(o.listSteps(row, n, tick), save, oracleDone)
			ok = func(s genState) bool { return s.Selected == row && s.Subscribe && s.Button == "save" }
		case "name+country":
			text, c := pick(names), pick(opts)
			task = say([]string{"Type %s into the Name field, choose %s as the country and save.", "Enter the name %s, set Country to %s, then click Save."},
				[]string{"در فیلد Name بنویس «%s»، کشور را %s انتخاب کن و ذخیره کن.", "اسم «%s» را وارد کن، از منوی Country گزینهٔ %s را بزن و Save را بزن."}, text, c)
			o.steps = []oracleStep{
				o.click("Click on the Name text field to activate it for text input.", func(s genState) genBox { return s.Geom.Name }),
				func(genState) (string, string, bool) {
					return `Type "` + text + `" into the active Name text field.`, `{"action": "type", "text": ` + owlText(text) + `}`, true
				}}
			o.steps = append(append(o.steps, countrySteps(c)...), save, oracleDone)
			ok = func(s genState) bool { return s.Name == text && s.Country == c && s.Button == "save" }
		}

		run := filepath.Join(dir, fmt.Sprintf("%s%04d", prefix, n))
		os.RemoveAll(run)
		o.state = filepath.Join(t.TempDir(), "state.json")
		win := exec.Command(py, script, o.state, string(cfgJSON))
		if e := win.Start(); e != nil {
			t.Fatal(e)
		}
		for i := 0; i < 60; i++ {
			if _, e := os.Stat(o.state); e == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		time.Sleep(400 * time.Millisecond)
		srv := httptest.NewServer(o)
		res, e := runPilotLoop(context.Background(), sysDesktop{}, Config{}, pilotOptions{Task: task, Tier: nano, MaxSteps: 16, Out: io.Discard, LogDir: run,
			Settle: 380 * time.Millisecond, Local: pilotEndpoint{URL: srv.URL, Dialect: dialect}})
		srv.Close()
		time.Sleep(300 * time.Millisecond)
		var s genState
		b, _ := os.ReadFile(o.state)
		json.Unmarshal(b, &s)
		win.Process.Kill()
		win.Wait()
		good := e == nil && strings.HasPrefix(res, "done:") && ok(s)
		meta, _ := json.Marshal(map[string]any{"solved": good, "kind": kind, "lang": lang, "task": task, "screen": scr, "form": cfg})
		os.WriteFile(filepath.Join(run, "meta.json"), meta, 0o600)
		if good {
			solved++
		} else {
			failed++
			t.Logf("%s%04d NOT solved (%s, %s): %q %v state=%s", prefix, n, kind, lang, res, e, b)
		}
	}
	t.Logf("generated %d checked trajectories in %s, %d discarded", solved, dir, failed)
	if solved == 0 {
		t.Fatal("no trajectory was solved: the generator is broken")
	}
}
