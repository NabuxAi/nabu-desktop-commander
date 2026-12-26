package main

import (
	"context"
	"testing"
)

type inkFake struct{ calls int }

func (f *inkFake) Screenshot(context.Context) ([]byte, error) { panic("unexpected capture") }
func (f *inkFake) Do(context.Context, Action) error           { f.calls++; return nil }

func TestInkAssist(t *testing.T) {
	ctx := context.Background()
	d := &inkFake{}
	cfg := Config{AllowDesktop: true}
	req := inkAssistInput{Op: "apply", Confirmed: true}
	for _, action := range []Action{{Kind: "shell", Argv: []string{"anything"}}, {Kind: "open_app", Name: "App"}, {Kind: "type", Text: "a\nb"}, {Kind: "key", Keys: []string{"cmd", "r"}}, {Kind: "click"}} {
		req.Action = action
		if _, e := inkAssistStep(ctx, req, cfg, d); e == nil {
			t.Fatalf("unexpected action %v", action)
		}
	}
	req.Action = Action{Kind: "type", Text: "سلام"}
	if _, e := inkAssistStep(ctx, req, Config{}, d); e == nil {
		t.Fatal("local opt in")
	}
	req.Confirmed = false
	if _, e := inkAssistStep(ctx, req, cfg, d); e == nil {
		t.Fatal("consent")
	}
	req.Confirmed = true
	if _, e := inkAssistStep(ctx, req, cfg, d); e != nil || d.calls != 1 {
		t.Fatalf("apply %v %d", e, d.calls)
	}
	req.Op = "parse"
	req.Output = "Action: Click Save\n<tool_call>{\"name\":\"computer_use\",\"arguments\":{\"action\":\"left_click\",\"coordinate\":[811,801]}}</tool_call>"
	result, e := inkAssistStep(ctx, req, cfg, d)
	if e != nil || d.calls != 1 || result.(map[string]any)["action"].(Action).Kind != "click" {
		t.Fatal(e)
	}
}
