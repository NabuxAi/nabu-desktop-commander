package main

import (
	"context"
	"testing"
	"time"
)

func TestIndicatorText(t *testing.T) {
	t.Setenv("NABU_HUD_LANG", "")
	for _, c := range []struct {
		lang        string
		left        time.Duration
		hotkey      string
		title, stop string
	}{
		{"en", 0, "", "AI is controlling this computer", "Stop"},
		{"", 0, "", "AI is controlling this computer", "Stop"},
		{"en", 14*time.Minute + 32*time.Second, "Ctrl+Alt+Shift+Esc", "AI is controlling this computer - 14:32 left", "Stop (Ctrl+Alt+Shift+Esc)"},
		{"en", 100 * time.Millisecond, "", "AI is controlling this computer - 0:01 left", "Stop"},
		{"fa", 0, "", "هوش مصنوعی در حال کنترل این رایانه است", "توقف"},
		{"fa-IR", 60 * time.Minute, "", "هوش مصنوعی در حال کنترل این رایانه است - ۶۰:۰۰ مانده", "توقف"},
	} {
		if title, stop := indicatorText(c.lang, c.left, c.hotkey); title != c.title || stop != c.stop {
			t.Errorf("%+v: %q %q", c, title, stop)
		}
	}
	t.Setenv("NABU_HUD_LANG", "fa")
	if _, stop := indicatorText("", 0, ""); stop != "توقف" {
		t.Errorf("language from the environment: %q", stop)
	}
	if _, stop := indicatorText("en", 0, ""); stop != "Stop" {
		t.Errorf("an explicit language must win: %q", stop)
	}
}

func TestDodgeAnchor(t *testing.T) {
	work := screenRect{-1920, 40, 1920, 1000}
	const w, h = 420, 56
	for _, p := range [][2]int{{-960, 60}, {-1900, 41}, {-960, 48 + 2*h - 1}, {-960, 500}, {-960, 1030}, {-10, 1000}} {
		x, y := dodgeAnchor(work, w, h, p[0], p[1])
		bar := screenRect{x, y, w, h}
		if bar.contains(p[0], p[1]) {
			t.Errorf("the bar at %v still covers %v", bar, p)
		}
		if !work.contains(x, y) || !work.contains(x+w-1, y+h-1) || x-work.X != work.X+work.W-x-w {
			t.Errorf("the bar at %v is not centred inside %v", bar, work)
		}
		if top := y == work.Y+8; top != (p[1] >= 48+2*h) {
			t.Errorf("point %v: bar at %v", p, bar)
		}
	}
}

func TestWatchIndicator(t *testing.T) {
	looks := 0
	// Out of sight for five looks, back for one, then gone.
	why := watchIndicator(t.Context(), nil, func() bool { looks++; return looks == 6 }, 12*time.Millisecond)
	if why != "indicator_lost" || looks != 12 {
		t.Errorf("%q after %d looks", why, looks)
	}
	stopped := make(chan string, 1)
	stopped <- "button"
	if why = watchIndicator(t.Context(), stopped, nil, time.Hour); why != "button" {
		t.Error(why)
	}
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	if why = watchIndicator(ended, nil, nil, time.Hour); why != "" {
		t.Error(why)
	}
	if !indicatorSeen(&recIndicator{}) {
		t.Error("a bar on the screen counts as out of sight")
	}
}

func TestNoIndicator(t *testing.T) {
	var i Indicator = noIndicator{"why"}
	if e := i.Show(indicatorOptions{}); e == nil || e.Error() != "why" || i.Level() != "none" || i.Visible() {
		t.Errorf("a missing indicator must say so: %v", e)
	}
	i.HideForCapture()()
	i.Close()
}
