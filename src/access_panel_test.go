package main

import (
	"context"
	"strings"
	"testing"
)

func TestPanelAccessScopeIsolation(t *testing.T) {
	cases := []struct {
		p   panelAccess
		ops string
	}{
		{panelAccess{DisplayOff: true}, "display_off"},
		{panelAccess{Files: true}, "downloads list search read create edit move folder mkdir"},
		{panelAccess{Screen: true}, "screen"},
		{panelAccess{Input: true}, "input"},
		{panelAccess{Apps: true}, "diagnostic app url mute sound volume"},
	}
	for i, c := range cases {
		if !c.p.allowed("status") || c.p.allowed("exec") || c.p.allowed("") {
			t.Fatal("bad default policy")
		}
		for j, d := range cases {
			for _, op := range strings.Fields(d.ops) {
				if c.p.allowed(op) != (i == j) || (panelAccess{}).allowed(op) {
					t.Fatalf("scope %d, operation %s", i, op)
				}
			}
		}
	}
	b := newTestAccess(t, func(string) bool { return true })
	b.grants = panelAccess{Screen: true}
	out := b.status(context.Background())
	if len(out["roots"].([]string)) != 0 || len(out["apps"].([]string)) != 0 || out["permissions"] != b.grants {
		t.Fatalf("status: %v", out)
	}
}

func TestPanelAccessNoImplicitSession(t *testing.T) {
	for _, raw := range []string{"", "{}", "{\"files\":false}", "{\"screen\":true,\"exec\":true}", "null", "[]"} {
		if panelAccessSession(strings.NewReader(raw+"\n"), "", localAccess{}, func(string) error { t.Fatal("unexpected browser launch"); return nil }) == nil {
			t.Fatal(raw)
		}
	}
}

func TestWindowsPointerCommands(t *testing.T) {
	if strings.Contains(winScript, "function Move(") || strings.Count(winScript, "Move-NabuPointer $a.") != 5 {
		t.Fatal("use the Pilot function instead of the Move-Item alias")
	}
}
