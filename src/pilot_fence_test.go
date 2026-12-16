package main

import (
	"context"
	"fmt"
	"reflect"
	"testing"
)

// fencedDesktop lets a model that has not earned trust act on a real desktop
// only inside one rectangle (0-1000 coordinates), and only while the test
// window is still there. Everything else is refused before it reaches the
// machine: clicks outside, typing while the keyboard would go elsewhere,
// shortcuts with ctrl, alt or cmd, and opening apps or links.
type fencedDesktop struct {
	Desktop
	x0, y0, x1, y1 int
	alive          func() bool // the test window still exists
	keyboardOK     func() bool // keystrokes would land in the test window
	clicked        bool
	refused        []string
}

func (f *fencedDesktop) Do(ctx context.Context, a Action) error {
	in := func(x, y *int) bool {
		return x != nil && y != nil && *x >= f.x0 && *x <= f.x1 && *y >= f.y0 && *y <= f.y1
	}
	why := ""
	switch {
	case !f.alive():
		why = "the test window is gone"
	case a.Kind == "click" || a.Kind == "move" || a.Kind == "scroll":
		if !in(a.X, a.Y) {
			why = "outside the test window"
		}
	case a.Kind == "drag":
		if !in(a.X, a.Y) || !in(a.X2, a.Y2) {
			why = "outside the test window"
		}
	case a.Kind == "type" || a.Kind == "key":
		if a.Kind == "key" {
			mods, _, _ := normalizeKeys(a.Keys)
			for _, m := range mods {
				if m != "shift" {
					why = "shortcut with " + m
				}
			}
		}
		if why == "" && (!f.clicked || !f.keyboardOK()) {
			why = "the keyboard is not in the test window"
		}
	default:
		why = "not allowed in a fenced run"
	}
	if why != "" {
		f.refused = append(f.refused, a.Kind+": "+why)
		return fmt.Errorf("refused by the test fence: %s", why)
	}
	if a.Kind == "click" {
		f.clicked = true
	}
	return f.Desktop.Do(ctx, a)
}

func TestFencedDesktop(t *testing.T) {
	inner := &fakeDesktop{}
	alive, keyboard := true, false
	f := &fencedDesktop{Desktop: inner, x0: 100, y0: 100, x1: 400, y1: 300, alive: func() bool { return alive }, keyboardOK: func() bool { return keyboard }}
	do := func(s string) error {
		a, e := parseAction(s)
		if e != nil {
			t.Fatal(s, e)
		}
		return f.Do(context.Background(), a)
	}
	refused := []string{
		`{"action":"type","text":"x"}`,                        // nothing clicked yet
		`{"action":"click","x":401,"y":200}`,                  // outside
		`{"action":"drag","x":150,"y":150,"x2":900,"y2":150}`, // ends outside
		`{"action":"open_app","name":"Terminal"}`,             // never
		`{"action":"open_url","url":"https://example.com"}`,   // never
	}
	for _, s := range refused {
		if do(s) == nil {
			t.Errorf("allowed %s", s)
		}
	}
	if e := do(`{"action":"click","x":250,"y":200}`); e != nil {
		t.Fatal(e)
	}
	if do(`{"action":"type","text":"x"}`) == nil {
		t.Error("typed while the keyboard was elsewhere")
	}
	keyboard = true
	for _, s := range []string{`{"action":"type","text":"x"}`, `{"action":"key","keys":["enter"]}`, `{"action":"key","keys":["shift","left"]}`, `{"action":"scroll","x":250,"y":200,"dy":2}`} {
		if e := do(s); e != nil {
			t.Errorf("refused %s: %v", s, e)
		}
	}
	for _, s := range []string{`{"action":"key","keys":["cmd","q"]}`, `{"action":"key","keys":["ctrl","alt","delete"]}`} {
		if do(s) == nil {
			t.Errorf("allowed %s", s)
		}
	}
	alive = false
	if do(`{"action":"click","x":250,"y":200}`) == nil {
		t.Error("clicked after the test window closed")
	}
	if want := []string{"click", "type", "key", "key", "scroll"}; !reflect.DeepEqual(inner.done, want) || len(f.refused) != 9 {
		t.Fatalf("reached the desktop: %v, refused %d: %v", inner.done, len(f.refused), f.refused)
	}
}
