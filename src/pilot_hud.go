package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// hudMsg is one line sent to the on-screen overlay ("HUD"): what the pilot is
// doing right now. State is one of hide, think, act, done, ask, error,
// stopped. Kind is the action name while acting. Coordinates are 0-1000.
type hudMsg struct {
	State  string `json:"state"`
	Kind   string `json:"kind,omitempty"`
	Detail string `json:"detail,omitempty"`
	Tier   string `json:"tier,omitempty"`
	Step   int    `json:"step,omitempty"`
	Max    int    `json:"max,omitempty"`
	X      *int   `json:"x,omitempty"`
	Y      *int   `json:"y,omitempty"`
	X2     *int   `json:"x2,omitempty"`
	Y2     *int   `json:"y2,omitempty"`
	Left   int    `json:"seconds_left,omitempty"` // of a control session
}

// pilotHUD is how the run loop tells the user what it is doing. The loop works
// the same without one.
type pilotHUD interface {
	Notify(hudMsg)
	// Shown reports whether something is really on screen, so the loop only
	// pauses for the user to read when there is something to read.
	Shown() bool
}

// indicatorHUD shows the pilot's steps on the control bar.
type indicatorHUD struct {
	ind     Indicator
	restore func() // set while the bar is hidden for a screenshot
}

func (h *indicatorHUD) Notify(m hudMsg) {
	if h.restore != nil {
		h.restore()
		h.restore = nil
	}
	if m.State == "hide" {
		h.restore = h.ind.HideForCapture()
		return
	}
	h.ind.Update(hudLine(m, indicatorLang("")))
	if m.State != "act" {
		return
	}
	n := nativeDefault()
	if n == nil {
		return
	}
	if d, e := n.primary(); e == nil {
		for _, p := range [][2]*int{{m.X, m.Y}, {m.X2, m.Y2}} {
			if p[0] != nil && p[1] != nil {
				h.ind.Dodge(relToScreen(d.Rect, *p[0], *p[1]))
			}
		}
	}
}

func (h *indicatorHUD) Shown() bool { return h.ind.Visible() }

// hudWords are the words the Mac overlay uses: English, Persian.
var hudWords = map[string][2]string{
	"think": {"Thinking", "در حال فکر کردن"}, "move": {"Moving the pointer", "حرکت نشانگر"}, "click": {"Clicking", "کلیک"},
	"drag": {"Dragging", "کشیدن"}, "scroll": {"Scrolling", "اسکرول"}, "type": {"Typing", "تایپ"}, "key": {"Pressing keys", "فشردن کلید"},
	"open_app": {"Opening app", "باز کردن برنامه"}, "open_url": {"Opening link", "باز کردن لینک"}, "shell": {"Running command", "اجرای دستور"},
	"wait": {"Waiting", "صبر"}, "done": {"Done", "تمام شد"}, "ask": {"Needs you", "به تو نیاز دارم"},
	"error": {"That did not work", "نشد"}, "stopped": {"Stopped", "متوقف شد"},
}

// hudLine is one overlay message as a line of text.
func hudLine(m hudMsg, lang string) string {
	key := m.State
	if key == "act" {
		key = m.Kind
	}
	line := key
	if w, ok := hudWords[key]; ok {
		line = w[0]
		if lang == "fa" {
			line = w[1]
		}
	}
	if m.Detail != "" {
		line += ": " + m.Detail
	}
	if m.Step > 0 && m.Max > 0 {
		steps := fmt.Sprintf("%d/%d", m.Step, m.Max)
		if lang == "fa" {
			steps = persianDigits(steps)
		}
		line = steps + " · " + line
	}
	return line
}

type noHUD struct{}

func (noHUD) Notify(hudMsg) {}
func (noHUD) Shown() bool   { return false }

// procHUD drives the overlay helper process: JSON lines on its stdin, and on
// its stdout "ok" after each line it has applied and "stop" when the user
// pressed Stop (or Escape twice).
type procHUD struct {
	mu   sync.Mutex
	cmd  *exec.Cmd
	in   io.WriteCloser
	acks chan struct{}
	stop chan struct{}
	dead bool
}

// findHUD returns the overlay helper for this machine, or "" when there is
// none. Only macOS has one so far.
func findHUD() string {
	if p := os.Getenv("NABU_PILOT_HUD"); p != "" {
		return p
	}
	return bundledHUD()
}

// bundledHUD is the overlay that was installed with the agent. A control
// session takes only this one: a program from the environment could show
// nothing.
func bundledHUD() string {
	exe, e := os.Executable()
	if e != nil {
		return ""
	}
	name := "nabu-pilot-hud"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	for _, dir := range []string{filepath.Dir(exe), "/Applications/Nabu Desktop Commander.app/Contents/MacOS"} {
		if p := filepath.Join(dir, name); fileExists(p) {
			return p
		}
	}
	return ""
}

func fileExists(p string) bool {
	s, e := os.Stat(p)
	return e == nil && !s.IsDir()
}

// startHUD launches the helper. It returns nil when the helper cannot start;
// the caller then runs without an overlay.
func startHUD(path string) *procHUD {
	cmd := exec.Command(path)
	in, e := cmd.StdinPipe()
	if e != nil {
		return nil
	}
	out, e := cmd.StdoutPipe()
	if e != nil {
		return nil
	}
	if e = cmd.Start(); e != nil {
		return nil
	}
	h := &procHUD{cmd: cmd, in: in, acks: make(chan struct{}, 16), stop: make(chan struct{})}
	go func() {
		stopped := false
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			switch strings.TrimSpace(sc.Text()) {
			case "ok":
				select {
				case h.acks <- struct{}{}:
				default:
				}
			case "stop":
				if !stopped {
					stopped = true
					close(h.stop)
				}
			}
		}
		h.mu.Lock()
		h.dead = true
		h.mu.Unlock()
	}()
	return h
}

// Notify sends one update and waits briefly for the helper to apply it. The
// wait matters for "hide": the overlay must be off the screen before the
// screenshot is taken, or the model would see it.
func (h *procHUD) Notify(m hudMsg) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.dead {
		return
	}
	for len(h.acks) > 0 {
		<-h.acks
	}
	b, _ := json.Marshal(m)
	if _, e := h.in.Write(append(b, '\n')); e != nil {
		h.dead = true
		return
	}
	select {
	case <-h.acks:
	case <-time.After(700 * time.Millisecond):
	}
}

func (h *procHUD) Shown() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return !h.dead
}

// Stopped is closed when the user asks the overlay to stop the run.
func (h *procHUD) Stopped() <-chan struct{} { return h.stop }

// Close lets the helper exit: it quits when its stdin closes.
func (h *procHUD) Close() {
	h.in.Close()
	done := make(chan struct{})
	go func() { h.cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		h.cmd.Process.Kill()
	}
}

func clip(s string, n int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return string(r)
}

// hudAction describes an action in a few words for the overlay.
func hudAction(a Action, tier string, step, max int) hudMsg {
	m := hudMsg{State: "act", Kind: a.Kind, Tier: tier, Step: step, Max: max, X: a.X, Y: a.Y, X2: a.X2, Y2: a.Y2}
	switch a.Kind {
	case "click":
		if a.Count == 2 {
			m.Detail = "double click"
		} else if a.Count == 3 {
			m.Detail = "triple click"
		} else if a.Button != "left" {
			m.Detail = a.Button + " click"
		}
	case "scroll":
		if a.DY > 0 {
			m.Detail = fmt.Sprintf("down %d", a.DY)
		} else {
			m.Detail = fmt.Sprintf("up %d", -a.DY)
		}
	case "type":
		m.Detail = clip(a.Text, 48)
	case "key":
		m.Detail = strings.Join(a.Keys, " + ")
	case "open_app":
		m.Detail = clip(a.Name, 48)
	case "open_url":
		m.Detail = clip(a.URL, 48)
	case "shell":
		m.Detail = clip(strings.Join(a.Argv, " "), 48)
	case "wait":
		m.Detail = fmt.Sprintf("%.1f s", float64(a.MS)/1000)
	}
	return m
}
