package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type recIndicator struct {
	noIndicator
	log []string
}

func (r *recIndicator) Update(line string) { r.log = append(r.log, line) }
func (r *recIndicator) Visible() bool      { return true }
func (r *recIndicator) HideForCapture() func() {
	r.log = append(r.log, "hide")
	return func() { r.log = append(r.log, "restore") }
}

// A program named by the environment may be the pilot's overlay, but never the
// required indicator of a control session: it could show nothing.
func TestBundledHUD(t *testing.T) {
	other := filepath.Join(t.TempDir(), "other")
	if e := os.WriteFile(other, nil, 0o700); e != nil {
		t.Fatal(e)
	}
	t.Setenv("NABU_PILOT_HUD", other)
	if got := findHUD(); got != other {
		t.Errorf("the pilot's overlay: %q", got)
	}
	if got := bundledHUD(); got == other {
		t.Error("the environment replaced the indicator")
	}
}

func TestIndicatorHUD(t *testing.T) {
	t.Setenv("NABU_HUD_LANG", "en")
	ind := &recIndicator{}
	h := &indicatorHUD{ind: ind}
	h.Notify(hudMsg{State: "hide"})
	h.Notify(hudMsg{State: "think", Step: 2, Max: 25, Detail: "do it"})
	h.Notify(hudMsg{State: "act", Kind: "click", Step: 2, Max: 25, Detail: "double click"})
	t.Setenv("NABU_HUD_LANG", "fa")
	h.Notify(hudMsg{State: "act", Kind: "scroll", Step: 3, Max: 25})
	h.Notify(hudMsg{State: "stopped"})
	h.Notify(hudMsg{State: "something new"})
	want := []string{"hide", "restore", "2/25 · Thinking: do it", "2/25 · Clicking: double click", "۳/۲۵ · اسکرول", "متوقف شد", "something new"}
	if !reflect.DeepEqual(ind.log, want) || !h.Shown() {
		t.Errorf("got  %q\nwant %q", ind.log, want)
	}
}
