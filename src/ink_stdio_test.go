package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestInkStdio(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	var out bytes.Buffer
	err := inkStdio(context.Background(), strings.NewReader(`
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"draw","arguments":{"shape":"star"}}}
`), &out)
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if err != nil || len(lines) != 3 || !strings.Contains(lines[0], "2025-06-18") || !strings.Contains(lines[1], `"name":"draw"`) || !strings.Contains(lines[2], `"isError":true`) {
		t.Fatal(err, out.String())
	}
}

func TestInkArgs(t *testing.T) {
	check := func(raw string) string {
		cmd, err := parseInkTool(json.RawMessage(`{"name":"draw","arguments":` + raw + "}"))
		if err != nil {
			return ""
		}
		return cmd
	}
	if check(`{"shape":"circle"}`) != "circle red 500 500 medium" || check(`{"shape":"clear"}`) != "clear" {
		t.Fatal("valid commands rejected")
	}
	if check(`{"shape":"star","color":"orange","fill":"teal"}`) != "star orange 500 500 medium teal" {
		t.Fatal("filled star rejected")
	}
	for _, arg := range []string{`{"shape":"line","fill":"green"}`, `{"shape":"arrow","fill":"pink"}`, `{"shape":"star","fill":""}`, `{"shape":"star","fill":null}`, `{"shape":"box","size":"small blue"}`, `{"shape":"clear","fill":"black"}`, `{"shape":"circle","fill":"other"}`, "{}", `{"shape":"shell"}`, `{"shape":"star","x":1001}`, `{"shape":"box","color":null}`, `{"shape":"clear","text":"a"}`, `{"shape":"tree","x":0.5}`} {
		if check(arg) != "" {
			t.Fatal(arg)
		}
	}
}

func TestInkNavigation(t *testing.T) {
	d := &inkFake{}
	x, y := 200, 500
	in := inkAssistInput{Op: "navigate", Action: Action{Kind: "move", X: &x, Y: &y}}
	ctx := context.Background()
	if _, err := inkAssistStep(ctx, in, Config{}, d); err == nil {
		t.Fatal("requires local policy")
	}
	if _, err := inkAssistStep(ctx, in, Config{AllowDesktop: true}, d); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"type", "key", "drag", "click", "shell", "open_app", "draw"} {
		in.Action = Action{Kind: kind, X: &x, Y: &y}
		if _, err := inkAssistStep(ctx, in, Config{AllowDesktop: true}, d); err == nil {
			t.Fatal(kind)
		}
	}
	if d.calls != 1 {
		t.Fatal(d.calls)
	}
}

func TestVisibleFullSession(t *testing.T) {
	d := &inkFake{}
	ctx := context.Background()
	cfg := Config{AllowDesktop: true}
	in := inkAssistInput{Op: "session", Action: Action{Kind: "type", Text: "متن آزمایشی"}}
	for _, till := range []int64{0, time.Now().UnixMilli() - 1, time.Now().UnixMilli() + 60000} {
		in.SessionUntil = till
		if _, err := inkAssistStep(ctx, in, cfg, d); err == nil {
			t.Fatal("invalid validity period")
		}
	}
	in.SessionUntil = time.Now().UnixMilli() + 4000
	if _, err := inkAssistStep(ctx, in, Config{}, d); err == nil {
		t.Fatal("no policy")
	}
	if _, err := inkAssistStep(ctx, in, cfg, d); err != nil {
		t.Fatal(err)
	}
	for _, a := range []Action{{Kind: "shell", Argv: []string{"example"}}, {Kind: "open_url", URL: "https://example.com"}, {Kind: "key", Keys: []string{"enter"}}} {
		in.Action = a
		if _, err := inkAssistStep(ctx, in, cfg, d); err == nil {
			t.Fatal(a.Kind)
		}
	}
	if d.calls != 1 {
		t.Fatal("unexpected simulated input")
	}
}
