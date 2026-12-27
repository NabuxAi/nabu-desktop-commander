package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"time"
	"unicode"
)

// This local, single-request bridge is never registered as a gateway tool.
// It deliberately has neither shell/URL launching nor file or network access
// from model output. The app sends tasks via stdin, never process arguments.
type inkAssistInput struct {
	Op           string   `json:"op"`
	Task         string   `json:"task"`
	History      []string `json:"history"`
	Output       string   `json:"output"`
	Pointer      [2]int   `json:"pointer"`
	Observe      bool     `json:"observe"`
	Action       Action   `json:"action"`
	SessionUntil int64    `json:"session_until_ms"`
	Confirmed    bool     `json:"confirmed"`
}

func inkInputAllowed(a *Action) error {
	if err := validateAction(a); err != nil {
		return err
	}
	switch a.Kind {
	case "move", "click", "drag", "scroll":
		return nil
	case "type":
		if len(a.Text) <= 1024 && strings.IndexFunc(a.Text, unicode.IsControl) < 0 {
			return nil
		}
	case "key":
		k := strings.ToLower(strings.Join(a.Keys, "+"))
		switch k {
		case "enter", "tab", "esc", "escape", "space", "up", "down", "left", "right", "pageup", "pagedown", "home", "end", "backspace", "shift+tab", "ctrl+c", "cmd+c", "ctrl+a", "cmd+a", "ctrl+f", "cmd+f", "ctrl+z", "cmd+z", "ctrl+l", "cmd+l", "alt+tab", "cmd+tab":
			return nil
		}
	}
	return errors.New("action outside Ink desktop controls")
}

func inkAssistStep(ctx context.Context, in inkAssistInput, cfg Config, d Desktop) (any, error) {
	switch in.Op {
	case "prompt":
		if strings.TrimSpace(in.Task) == "" || len(in.Task) > 4000 || len(in.History) > 12 {
			return nil, errors.New("invalid task or step count")
		}
		steps := make([]owlStep, len(in.History))
		for i, s := range in.History {
			steps[i].Thought = clip(s, 180)
		}
		system := guiOwlSystem
		if in.Observe {
			system = guiOwlObserveSystem
		}
		return map[string]string{"system": system, "prompt": guiOwlInstruction(in.Task, steps)}, nil
	case "parse":
		if len(in.Output) > 32768 || !inRange(&in.Pointer[0], &in.Pointer[1]) {
			return nil, errors.New("invalid model response")
		}
		a, label, e := parseGUIOwl(in.Output, in.Pointer)
		if e != nil {
			return nil, e
		}
		if a.Kind != "wait" && a.Kind != "ask" && a.Kind != "done" {
			if e = inkInputAllowed(&a); e != nil {
				return nil, e
			}
		}
		return map[string]any{"action": a, "label": clip(label, 320), "observation": clip(owlObservation(in.Output), 320)}, nil
	case "apply", "navigate", "session":
		remaining := time.Until(time.UnixMilli(in.SessionUntil))
		full := in.Op == "session" && remaining > 0 && remaining <= 5*time.Second
		if full && in.Action.Kind == "key" {
			switch strings.ToLower(strings.Join(in.Action.Keys, "+")) {
			case "tab", "shift+tab", "esc", "escape", "up", "down", "left", "right", "pageup", "pagedown", "home", "end", "ctrl+f", "cmd+f", "ctrl+l", "cmd+l":
			default:
				return nil, errors.New("review this key before applying")
			}
		}
		if full {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, remaining)
			defer cancel()
		}
		navigation := in.Op == "navigate" && (in.Action.Kind == "move" || in.Action.Kind == "scroll")
		if !cfg.AllowDesktop || !(full || navigation || (in.Op == "apply" && in.Confirmed)) {
			return nil, errors.New("local consent and approval required")
		}
		if e := inkInputAllowed(&in.Action); e != nil {
			return nil, e
		}
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		if e := d.Do(ctx, in.Action); e != nil {
			return nil, e
		}
		return map[string]bool{"applied": true}, nil
	}
	return nil, errors.New("invalid Ink operation")
}

func inkAssist(args []string) error {
	var in inkAssistInput
	dec := json.NewDecoder(io.LimitReader(os.Stdin, 65536))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return err
	}
	var cfg Config
	if in.Op == "apply" || in.Op == "navigate" || in.Op == "session" {
		if len(args) != 2 || args[0] != "--config" {
			return errors.New("local control configuration required")
		}
		raw, err := os.ReadFile(args[1])
		if err != nil {
			return err
		}
		if err = json.Unmarshal(raw, &cfg); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	result, err := inkAssistStep(ctx, in, cfg, sysDesktop{})
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}
