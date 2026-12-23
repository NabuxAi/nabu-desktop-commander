package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const pilotMaxWidth = 1600
const pilotHistory = 8

type pilotOptions struct {
	Task     string
	Tier     Tier
	Local    pilotEndpoint
	Gate     pilotEndpoint
	Online   bool
	MaxSteps int
	DryRun   bool
	LogDir   string
	Settle   time.Duration
	Out      io.Writer
	HUD      pilotHUD
}

// runPilotLoop is the loop: look at the screen, ask the model for one action,
// validate it, carry it out, log it. It starts on the local tier and moves to
// the online model, for the rest of the task, after pilotEscalateAfter
// consecutive failures or when the local model repeats itself.
func runPilotLoop(ctx context.Context, d Desktop, cfg Config, o pilotOptions) (string, error) {
	var history []string // Nabu dialect: one line per step, errors included
	var steps []owlStep  // GUI-Owl dialect: its own answers and recent screenshots
	failures, repeats := 0, 0
	var last *Action
	ptr := [2]int{500, 500} // where the pointer was left, 0-1000
	hud := o.HUD
	if hud == nil {
		hud = noHUD{}
	}
	for step := 1; step <= o.MaxSteps; step++ {
		if e := ctx.Err(); e != nil {
			return "", e
		}
		hud.Notify(hudMsg{State: "hide"}) // keep the overlay out of the screenshot
		shot, e := d.Screenshot(ctx)
		if e != nil {
			return "", fmt.Errorf("screenshot: %w", e)
		}
		shot, w, h, e := shrinkPNG(shot, pilotMaxWidth)
		if e != nil {
			return "", e
		}
		t, e := routeTier(o.Tier, failures, o.Online)
		if e != nil {
			return "", e
		}
		ep := o.Local
		if !t.Local {
			ep = o.Gate
		}
		if ep.Model == "" {
			ep.Model = t.Model
		}
		hud.Notify(hudMsg{State: "think", Tier: t.Name, Step: step, Max: o.MaxSteps, Detail: clip(o.Task, 60)})
		s := PilotLogStep{Task: o.Task, OS: runtime.GOOS, Step: step, Width: w, Height: h, Tier: t.Name, Dialect: ep.Dialect, Model: ep.Model, Time: time.Now().UTC()}
		record := func() error {
			if o.LogDir == "" {
				return nil
			}
			return recordStep(o.LogDir, s, shot)
		}
		fail := func(e error) {
			failures++
			s.Error = e.Error()
			history = append(history, "error: "+e.Error())
			fmt.Fprintf(o.Out, "step %d [%s] error: %v\n", step, t.Name, e)
			hud.Notify(hudMsg{State: "error", Tier: t.Name, Step: step, Max: o.MaxSteps, Detail: clip(e.Error(), 60)})
		}
		if len(history) > pilotHistory {
			history = history[len(history)-pilotHistory:]
		}
		task := o.Task
		if ep.Dialect == "" {
			task = "OS: " + runtime.GOOS + "\n" + task
		}
		out, e := askPilot(ctx, ep, task, history, steps, shot)
		if e != nil {
			fail(e)
			if le := record(); le != nil {
				return "", le
			}
			if !t.Local {
				return "", fmt.Errorf("online model: %w", e)
			}
			continue
		}
		s.Output = out
		a, remember, e := parsePilotOutput(ep.Dialect, out, ptr)
		if e != nil {
			fail(e)
			if le := record(); le != nil {
				return "", le
			}
			continue
		}
		s.Action = &a
		b, _ := json.Marshal(a)
		line := string(b)
		if seen := owlObservation(out); seen != "" {
			fmt.Fprintf(o.Out, "step %d [%s] seen: %s\n", step, t.Name, seen)
		}
		fmt.Fprintf(o.Out, "step %d [%s] %s\n", step, t.Name, line)
		if last != nil && similarAction(*last, a) {
			repeats++
		} else {
			repeats = 0
		}
		last = &a
		switch {
		case a.Kind == "done" || a.Kind == "ask":
			hud.Notify(hudMsg{State: a.Kind, Tier: t.Name, Step: step, Max: o.MaxSteps, Detail: clip(a.Text, 60)})
			if hud.Shown() {
				sleep(ctx, 1500*time.Millisecond)
			}
			return a.Kind + ": " + a.Text, record()
		case o.DryRun:
			return "dry run, nothing executed: " + line, record()
		case repeats >= 2:
			s.Error = "same action three times without progress"
			if le := record(); le != nil {
				return "", le
			}
			if !t.Local || !o.Online {
				return "", errors.New("stopped: " + s.Error)
			}
			failures, last, repeats = pilotEscalateAfter, nil, 0
			history = append(history, "error: "+s.Error)
			continue
		}
		hud.Notify(hudAction(a, t.Name, step, o.MaxSteps))
		if hud.Shown() {
			sleep(ctx, 350*time.Millisecond) // let the user see what is about to happen
		}
		note := ""
		switch a.Kind {
		case "wait":
			sleep(ctx, time.Duration(a.MS)*time.Millisecond)
		case "shell":
			// Same local policy as a queued exec job: allow_exec, allowlist, cwd.
			r := execute(ctx, &Job{Argv: a.Argv, Timeout: 60}, cfg)
			if r.Error != "" {
				e = errors.New(r.Error)
			}
			if out := strings.TrimSpace(r.Stdout); out != "" {
				if len(out) > 500 {
					out = out[:500]
				}
				note = " -> " + out
			}
		default:
			e = d.Do(ctx, a)
		}
		history = append(history, remember+note)
		steps = append(steps, owlStep{Thought: remember, Output: out, PNG: shot})
		if n := len(steps) - pilotImageTurns - 1; n >= 0 {
			steps[n].PNG = nil // older steps are only summarized
		}
		if e != nil {
			fail(e)
		} else {
			if t.Local {
				failures = 0
			}
			if a.X2 != nil && a.Y2 != nil {
				ptr = [2]int{*a.X2, *a.Y2}
			} else if a.X != nil && a.Y != nil {
				ptr = [2]int{*a.X, *a.Y}
			}
		}
		if le := record(); le != nil {
			return "", le
		}
		sleep(ctx, o.Settle)
	}
	return "", errors.New("step limit reached before the task was done")
}

// similarAction reports whether b repeats a: the same thing at nearly the
// same place. Scrolling, key presses and waiting are legitimately repeated and
// never count.
func similarAction(a, b Action) bool {
	if a.Kind != b.Kind || a.Kind == "scroll" || a.Kind == "key" || a.Kind == "wait" {
		return false
	}
	near := func(p, q *int) bool {
		if p == nil || q == nil {
			return p == q
		}
		d := *p - *q
		return d >= -15 && d <= 15
	}
	return near(a.X, b.X) && near(a.Y, b.Y) && near(a.X2, b.X2) && near(a.Y2, b.Y2) && a.Button == b.Button && a.Count == b.Count &&
		a.Text == b.Text && a.Name == b.Name && a.URL == b.URL && strings.Join(a.Argv, "\x00") == strings.Join(b.Argv, "\x00")
}

func tierByName(name string) (Tier, error) {
	if name == pilotOnline.Name {
		return pilotOnline, nil
	}
	for _, t := range pilotTiers {
		if t.Name == name {
			return t, nil
		}
	}
	return Tier{}, fmt.Errorf("unknown tier %q", name)
}

func pilotRun(args []string) error {
	f := flag.NewFlagSet("pilot run", flag.ContinueOnError)
	path := f.String("config", "agent.json", "agent configuration file")
	task := f.String("task", "", "what to do, in plain words")
	local := f.String("local", "http://127.0.0.1:8080", "local OpenAI-compatible model server")
	localModel := f.String("local-model", "", "model name on the local server (default: the tier's name)")
	localDialect := f.String("local-dialect", "guiowl", "how the local model talks: guiowl (GUI-Owl / Qwen-VL tool calls), guiowl-observe (the same, each answer starting with what the model sees; the fine-tuned Nabu Pilot) or nabu (the Nabu JSON format)")
	gate := f.String("gate", "https://gate.nabuxai.com", "NabuGate base URL; its key is read from NABUGATE_API_KEY")
	online := f.Bool("online", true, "allow the NabuGate online model; screenshots are then sent to it")
	tier := f.String("tier", "", "force a tier instead of probing: nano, small, base, large or online")
	max := f.Int("max-steps", 25, "stop after this many steps (1-100)")
	dry := f.Bool("dry-run", false, "ask the model for the first action and print it without executing")
	logDir := f.String("log", "", "trajectory directory (default: a new one under the user config directory)")
	hudFlag := f.String("hud", "auto", "on-screen overlay: auto, off, or the path of the overlay helper (on Windows the control bar always shows)")
	if e := f.Parse(args); e != nil {
		return e
	}
	if strings.TrimSpace(*task) == "" || *max < 1 || *max > 100 {
		return errors.New("--task is required and --max-steps must be 1-100")
	}
	dialect := *localDialect
	switch dialect {
	case "guiowl", "guiowl-observe":
	case "nabu":
		dialect = ""
	default:
		return errors.New("--local-dialect must be guiowl, guiowl-observe or nabu")
	}
	var cfg Config
	if b, e := os.ReadFile(*path); e == nil {
		if e = json.Unmarshal(b, &cfg); e != nil {
			return e
		}
	} else if !*dry {
		return e
	}
	if !cfg.AllowDesktop && !*dry {
		return errors.New("desktop control is disabled: set allow_desktop_control to true in the local agent configuration")
	}
	t := pickTier(probeHardware())
	if *tier != "" {
		var e error
		if t, e = tierByName(*tier); e != nil {
			return e
		}
	}
	key := os.Getenv("NABUGATE_API_KEY")
	if *online && key == "" {
		if !t.Local {
			return errors.New("this machine needs the online model: set NABUGATE_API_KEY")
		}
		fmt.Fprintln(os.Stderr, "NABUGATE_API_KEY is not set: staying on the local model")
		*online = false
	}
	if *logDir == "" {
		base, e := os.UserConfigDir()
		if e != nil {
			return e
		}
		*logDir = filepath.Join(base, "NabuCommander", "pilot", time.Now().UTC().Format("20060102-150405"))
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	fmt.Fprintf(os.Stderr, "tier %s, online %v, log %s\n", t.Name, *online, *logDir)
	var hud pilotHUD
	hudPath := *hudFlag
	if hudPath == "auto" {
		hudPath = findHUD()
	}
	if runtime.GOOS == "windows" && !*dry {
		// No setting turns this bar off, and without it there is no control.
		ind := newIndicator()
		if e := ind.Show(indicatorOptions{Client: "Nabu Pilot", Hotkey: defaultStopKeys}); e != nil {
			return e
		}
		defer ind.Close()
		hud = &indicatorHUD{ind: ind}
		go func() {
			if why := watchIndicator(ctx, ind.Stopped(), func() bool { return indicatorSeen(ind) }, indicatorGrace); why != "" {
				fmt.Fprintf(os.Stderr, "stopped (%s)\n", why)
				cancel()
			}
		}()
	} else if hudPath != "" && hudPath != "off" && !*dry {
		if h := startHUD(hudPath); h != nil {
			hud = h
			defer h.Close()
			go func() {
				select {
				case <-h.Stopped():
					cancel()
				case <-ctx.Done():
				}
			}()
		}
	}
	result, e := runPilotLoop(ctx, sysDesktop{}, cfg, pilotOptions{
		HUD:  hud,
		Task: *task, Tier: t, Online: *online, MaxSteps: *max, DryRun: *dry, LogDir: *logDir,
		Local: pilotEndpoint{URL: *local, Model: *localModel, Dialect: dialect}, Gate: pilotEndpoint{URL: *gate, Key: key},
		Settle: 800 * time.Millisecond, Out: os.Stderr,
	})
	if e != nil {
		if hud != nil {
			state := "error"
			if errors.Is(e, context.Canceled) {
				state = "stopped"
			}
			hud.Notify(hudMsg{State: state, Detail: clip(e.Error(), 60)})
			time.Sleep(1200 * time.Millisecond)
		}
		return e
	}
	fmt.Println(result)
	return nil
}
