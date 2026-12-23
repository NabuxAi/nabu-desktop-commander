package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

type indicatorOptions struct {
	Lang    string    // "en" | "fa"; empty = NABU_HUD_LANG, the variable the Mac HUD reads
	Expires time.Time // zero = no countdown
	Client  string    // who is in control, shown on the bar; clean it with cleanLabel(s, 60)
	Hotkey  []string  // stop shortcut as normalizeKeys output; empty = none
}

// defaultStopKeys is the stop shortcut where the owner has not chosen one.
var defaultStopKeys = []string{"ctrl", "alt", "shift", "esc"}

// Indicator is the bar that tells the person at the computer that an AI is in
// control. There is deliberately no option, flag or environment variable that
// turns it off: without a visible indicator there is no control session.
type Indicator interface {
	Show(o indicatorOptions) error    // error = nothing is visible
	Update(line string)               // short last-action text, e.g. "click", "type 12 characters"
	Level() string                    // "topmost" | "window" | "notification" | "none"; works before Show
	Visible() bool                    // true only if the user can see it now
	Rect() screenRect                 // zero rect when unknown
	Dodge(x, y int)                   // move away from a point the AI is about to click
	HideForCapture() (restore func()) // no-op where the window is excluded from capture
	HotkeyLabel() string              // "Ctrl+Alt+Shift+Esc", or "" when none is registered
	Stopped() <-chan string           // one value: "button" | "hotkey" | "closed" | "failed"
	Close()
}

// noIndicator is what newIndicator returns where nothing can be shown.
type noIndicator struct{ reason string }

func (n noIndicator) Show(indicatorOptions) error    { return errors.New(n.reason) }
func (noIndicator) Update(string)                    {}
func (noIndicator) Level() string                    { return "none" }
func (noIndicator) Visible() bool                    { return false }
func (noIndicator) Rect() screenRect                 { return screenRect{} }
func (noIndicator) Dodge(x, y int)                   {}
func (noIndicator) HideForCapture() (restore func()) { return func() {} }
func (noIndicator) HotkeyLabel() string              { return "" }
func (noIndicator) Stopped() <-chan string           { return nil }
func (noIndicator) Close()                           {}

// indicatorGrace is how long the bar may be out of sight before control ends.
const indicatorGrace = 3 * time.Second

// indicatorSeen reports whether the person can see the bar. A lock screen or
// an administrator prompt in front of it is fine: nothing can be controlled
// there.
func indicatorSeen(ind Indicator) bool {
	n := nativeDefault()
	return ind.Visible() || n != nil && n.Status().Session == "protected"
}

// watchIndicator waits until control has to end and says why: what stopped
// reports, or "indicator_lost" when seen stays false for grace. It returns ""
// when ctx ends first.
func watchIndicator(ctx context.Context, stopped <-chan string, seen func() bool, grace time.Duration) string {
	const looks = 6 // counted, not timed: a busy or sleeping computer alone does not end it
	tick := time.NewTicker(grace / looks)
	defer tick.Stop()
	for missed := 0; missed < looks; {
		select {
		case <-ctx.Done():
			return ""
		case why := <-stopped:
			return why
		case <-tick.C:
			if missed++; seen() {
				missed = 0
			}
		}
	}
	return "indicator_lost"
}

// indicatorLang resolves the language of the bar and the consent prompt.
func indicatorLang(lang string) string {
	if lang == "" {
		lang = os.Getenv("NABU_HUD_LANG")
	}
	if strings.HasPrefix(strings.ToLower(lang), "fa") {
		return "fa"
	}
	return "en"
}

// indicatorText returns the text of the bar and of its Stop button. left is
// rounded up, so the bar never says 0:00 while the session is still running.
func indicatorText(lang string, left time.Duration, hotkey string) (title, stop string) {
	title, stop = "AI is controlling this computer", "Stop"
	fa := indicatorLang(lang) == "fa"
	if fa {
		title, stop = "هوش مصنوعی در حال کنترل این رایانه است", "توقف"
	}
	if left > 0 {
		s := int((left + time.Second - 1) / time.Second)
		clock := fmt.Sprintf("%d:%02d", s/60, s%60)
		if fa {
			title += " - " + persianDigits(clock) + " مانده"
		} else {
			title += " - " + clock + " left"
		}
	}
	if hotkey != "" {
		stop += " (" + hotkey + ")"
	}
	return title, stop
}

func persianDigits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r - '0' + '۰'
		}
		return r
	}, s)
}

// dodgeAnchor places a bar of w by h in a work area: top centre, or bottom
// centre when the point about to be clicked is near the top.
func dodgeAnchor(work screenRect, w, h, x, y int) (nx, ny int) {
	const gap = 8
	nx, ny = work.X+(work.W-w)/2, work.Y+gap
	if y < ny+2*h {
		ny = work.Y + work.H - h - gap
	}
	return nx, ny
}
