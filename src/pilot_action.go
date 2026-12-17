package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Action is the one action format every model tier emits, local or online,
// and the format the fine-tuning data is written in. Coordinates are 0-1000
// relative to the screenshot, so they do not depend on screen resolution.
type Action struct {
	Kind   string   `json:"action"`
	X      *int     `json:"x,omitempty"`
	Y      *int     `json:"y,omitempty"`
	X2     *int     `json:"x2,omitempty"`
	Y2     *int     `json:"y2,omitempty"`
	Button string   `json:"button,omitempty"`
	Count  int      `json:"count,omitempty"`
	DY     int      `json:"dy,omitempty"`
	Text   string   `json:"text,omitempty"`
	Keys   []string `json:"keys,omitempty"`
	Name   string   `json:"name,omitempty"`
	URL    string   `json:"url,omitempty"`
	Argv   []string `json:"argv,omitempty"`
	MS     int      `json:"ms,omitempty"`
}

const pilotSystem = `You control a desktop computer. You get a task and a screenshot. Reply with exactly one JSON object and nothing else.
Coordinates x,y are integers 0-1000 relative to the screenshot (0,0 is top-left).
Actions:
{"action":"click","x":0,"y":0,"button":"left|right|middle","count":1}
{"action":"move","x":0,"y":0}   (move the pointer without clicking, to hover)
{"action":"drag","x":0,"y":0,"x2":0,"y2":0}
{"action":"scroll","x":0,"y":0,"dy":3}   (dy > 0 scrolls down, dy < 0 up)
{"action":"type","text":"..."}
{"action":"key","keys":["ctrl","l"]}   (modifiers ctrl alt shift cmd, then one key: a character, enter, tab, space, backspace, delete, esc, up, down, left, right, home, end, pageup, pagedown, f1-f12)
{"action":"open_app","name":"..."}
{"action":"open_url","url":"https://..."}
{"action":"shell","argv":["program","arg"]}
{"action":"wait","ms":1000}
{"action":"ask","text":"question for the user"}
{"action":"done","text":"what was achieved"}`

// extractJSON returns the first complete JSON object in s. Models often wrap
// the object in prose or a code fence.
func extractJSON(s string) (string, error) {
	start := strings.IndexByte(s, '{')
	if start < 0 {
		return "", errors.New("no JSON object in model output")
	}
	depth, inString, escaped := 0, false, false
	for i := start; i < len(s); i++ {
		c := s[i]
		switch {
		case escaped:
			escaped = false
		case inString && c == '\\':
			escaped = true
		case c == '"':
			inString = !inString
		case inString:
		case c == '{':
			depth++
		case c == '}':
			depth--
			if depth == 0 {
				return s[start : i+1], nil
			}
		}
	}
	return "", errors.New("unterminated JSON object in model output")
}

func inRange(vs ...*int) bool {
	for _, v := range vs {
		if v == nil || *v < 0 || *v > 1000 {
			return false
		}
	}
	return true
}

// parseAction turns raw model output in the Nabu format into a validated
// Action. Anything that does not validate is rejected; the caller counts it as
// a failed step.
func parseAction(output string) (Action, error) {
	var a Action
	raw, e := extractJSON(output)
	if e != nil {
		return a, e
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if e = d.Decode(&a); e != nil {
		return a, e
	}
	return a, validateAction(&a)
}

// validateAction checks an action and fills in its defaults. Every action is
// validated here whichever model dialect produced it.
func validateAction(a *Action) error {
	bad := func(why string) error { return fmt.Errorf("%s: %s", a.Kind, why) }
	switch a.Kind {
	case "click":
		if !inRange(a.X, a.Y) {
			return bad("x and y must be 0-1000")
		}
		if a.Button == "" {
			a.Button = "left"
		}
		if a.Count == 0 {
			a.Count = 1
		}
		if (a.Button != "left" && a.Button != "right" && a.Button != "middle") || a.Count < 1 || a.Count > 3 {
			return bad("invalid button or count")
		}
	case "move":
		if !inRange(a.X, a.Y) {
			return bad("x and y must be 0-1000")
		}
	case "drag":
		if !inRange(a.X, a.Y, a.X2, a.Y2) {
			return bad("x, y, x2 and y2 must be 0-1000")
		}
	case "scroll":
		if !inRange(a.X, a.Y) || a.DY == 0 || a.DY < -50 || a.DY > 50 {
			return bad("x and y must be 0-1000 and dy non-zero within 50")
		}
	case "type":
		if a.Text == "" || len(a.Text) > 4000 {
			return bad("text required, at most 4000 bytes")
		}
	case "key":
		if _, _, e := normalizeKeys(a.Keys); e != nil {
			return bad(e.Error())
		}
	case "open_app":
		if a.Name == "" || len(a.Name) > 200 || strings.ContainsAny(a.Name, "/\\\x00") {
			return bad("application name required, not a path")
		}
	case "open_url":
		u, e := url.Parse(a.URL)
		if e != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return bad("http or https URL required")
		}
	case "shell":
		// Runs through the agent's existing allow_exec and allowed_executables
		// policy, never around it.
		if len(a.Argv) == 0 || len(a.Argv) > 100 || a.Argv[0] == "" {
			return bad("argv required")
		}
	case "wait":
		if a.MS < 1 || a.MS > 30000 {
			return bad("ms must be 1-30000")
		}
	case "ask", "done":
		if a.Text == "" {
			return bad("text required")
		}
	default:
		return fmt.Errorf("unknown action %q", a.Kind)
	}
	return nil
}

// toPixel maps a 0-1000 coordinate onto a screen axis of the given size.
func toPixel(n, size int) int {
	if size < 1 {
		return 0
	}
	return n * (size - 1) / 1000
}

// PilotLogStep is one line of the trajectory log. The log is the audit trail of
// what the model did on the machine and, once reviewed, the fine-tuning data.
type PilotLogStep struct {
	Task    string    `json:"task"`
	OS      string    `json:"os"`
	Step    int       `json:"step"`
	Screen  string    `json:"screen_sha256"`
	Width   int       `json:"width"`
	Height  int       `json:"height"`
	Tier    string    `json:"tier"`
	Dialect string    `json:"dialect,omitempty"`
	Model   string    `json:"model"`
	Output  string    `json:"output"`
	Action  *Action   `json:"action,omitempty"`
	Error   string    `json:"error,omitempty"`
	Time    time.Time `json:"time"`
}

// recordStep stores the screenshot once under its hash and appends the step.
// Screenshots can show private content, so everything is owner-only.
func recordStep(dir string, s PilotLogStep, png []byte) error {
	screens := filepath.Join(dir, "screens")
	if e := os.MkdirAll(screens, 0o700); e != nil {
		return e
	}
	sum := sha256.Sum256(png)
	s.Screen = hex.EncodeToString(sum[:])
	p := filepath.Join(screens, s.Screen+".png")
	if _, e := os.Stat(p); errors.Is(e, os.ErrNotExist) {
		if e = os.WriteFile(p, png, 0o600); e != nil {
			return e
		}
	}
	line, e := json.Marshal(s)
	if e != nil {
		return e
	}
	f, e := os.OpenFile(filepath.Join(dir, "steps.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if e != nil {
		return e
	}
	if _, e = f.Write(append(line, '\n')); e != nil {
		f.Close()
		return e
	}
	return f.Close()
}

// pilotEndpoint is an OpenAI-compatible chat endpoint: the local model server
// on this machine, or NabuGate.
type pilotEndpoint struct {
	URL   string
	Key   string
	Model string
	// Dialect is how this model wants to be asked and how it answers: "" for
	// the Nabu JSON format above, "guiowl" for GUI-Owl's own tool-call format.
	Dialect string
}

// pilotModelTimeout bounds one model answer. A small model on CPU can take
// minutes for a full screenshot, so tests against real models raise it.
var pilotModelTimeout = 120 * time.Second

// askPilot sends the task, the previous actions and the current screenshot,
// and returns the raw model output for parsePilotOutput.
func askPilot(ctx context.Context, ep pilotEndpoint, task string, history []string, steps []owlStep, png []byte) (string, error) {
	var messages []any
	if owlDialect(ep.Dialect) {
		messages = guiOwlMessages(owlSystemFor(ep.Dialect), task, steps, png)
	} else {
		text := "Task: " + task
		if len(history) > 0 {
			text += "\nPrevious actions:\n" + strings.Join(history, "\n")
		}
		messages = []any{
			map[string]any{"role": "system", "content": pilotSystem},
			map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "text", "text": text},
				map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)}},
			}},
		}
	}
	body, _ := json.Marshal(map[string]any{"model": ep.Model, "temperature": 0, "max_tokens": 300, "messages": messages})
	req, e := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(ep.URL, "/")+"/v1/chat/completions", bytes.NewReader(body))
	if e != nil {
		return "", e
	}
	req.Header.Set("Content-Type", "application/json")
	if ep.Key != "" {
		req.Header.Set("Authorization", "Bearer "+ep.Key)
	}
	resp, e := (&http.Client{Timeout: pilotModelTimeout}).Do(req)
	if e != nil {
		return "", e
	}
	defer resp.Body.Close()
	b, e := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if e != nil {
		return "", e
	}
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("model endpoint returned %d", resp.StatusCode)
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if e = json.Unmarshal(b, &out); e != nil {
		return "", e
	}
	if len(out.Choices) == 0 {
		return "", errors.New("model returned no choices")
	}
	return out.Choices[0].Message.Content, nil
}
