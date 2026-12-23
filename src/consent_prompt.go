package main

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"
)

type consentRequest struct {
	Requester string // who asks; cleaned, at most 80 runes
	Device    string
	Minutes   int           // session length asked for
	Purpose   string        // optional, at most 200 runes, shown in quotes
	Hotkey    string        // label of the stop shortcut, e.g. "Ctrl+Alt+Shift+Esc"; empty = none
	Timeout   time.Duration // default 30 s, maximum 120 s
	Lang      string
}

type consentResult struct {
	Approved bool   `json:"approved"`
	Reason   string `json:"reason"` // approved | denied | timeout | no_prompt_available | protected_screen | error
	Detail   string `json:"detail,omitempty"`
}

// confirmSpec is what osConfirm shows. osConfirm answers "yes", "no",
// "timeout", "unavailable" (no way to ask here), "protected" (lock screen or
// administrator prompt, nothing was shown) or "error". It must return soon
// after its context ends, and only a click on Yes may answer "yes".
type confirmSpec struct {
	Title, Body string
	Yes, No     string // button labels: "Allow", "Deny"
	Timeout     time.Duration
	RTL         bool
}

const (
	consentTimeout    = 30 * time.Second
	consentTimeoutMax = 120 * time.Second
)

var osConfirmHook = osConfirm // tests replace this

// cleanLabel makes a string from outside safe to show on one line: control
// characters become spaces, and invisible characters that can reorder or hide
// text are dropped. The two joiners stay because Persian needs them.
func cleanLabel(s string, n int) string {
	return clip(strings.Map(func(r rune) rune {
		switch {
		case r == '\u200c' || r == '\u200d':
			return r
		case unicode.IsControl(r):
			return ' '
		case unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, s), n)
}

// quoteLabel is cleanLabel for text shown between quotes: it cannot contain a
// quote itself, so it cannot pretend to be our own words.
func quoteLabel(s string, n int) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(`"“”„«»`, r) {
			return '\''
		}
		return r
	}, cleanLabel(s, n))
}

func consentText(r consentRequest) (title, body string) {
	who, device := quoteLabel(r.Requester, 80), quoteLabel(r.Device, 80)
	purpose, hotkey := quoteLabel(r.Purpose, 200), cleanLabel(r.Hotkey, 60)
	bar, _ := indicatorText(indicatorLang(r.Lang), 0, "")
	var parts []string
	if indicatorLang(r.Lang) == "fa" {
		if who == "" {
			who = "یک برنامه ناشناس"
		}
		if device != "" {
			device = " («" + device + "»)"
		}
		parts = append(parts, fmt.Sprintf("«%s» می‌خواهد صفحه این رایانه%s را ببیند و ماوس و صفحه‌کلید آن را تا %s دقیقه کنترل کند.", who, device, persianDigits(fmt.Sprint(r.Minutes))))
		if purpose != "" {
			parts = append(parts, "دلیل اعلام‌شده: «"+purpose+"»")
		}
		stop := "برای پایان فوری، «توقف» را روی آن بزنید"
		if hotkey != "" {
			stop += " یا " + hotkey + " را فشار دهید"
		}
		parts = append(parts, "تا وقتی کنترل فعال است، نواری با متن «"+bar+"» روی صفحه می‌ماند. "+stop+".",
			"اگر منتظر این درخواست نبودید، «رد کردن» را انتخاب کنید.")
		return "Nabu Commander: اجازه کنترل این رایانه", strings.Join(parts, "\n\n")
	}
	if who == "" {
		who = "An unnamed program"
	} else {
		who = `"` + who + `"` // a name could be a sentence that sounds like ours
	}
	if device != "" {
		device = " (" + device + ")"
	}
	unit := "minutes"
	if r.Minutes == 1 {
		unit = "minute"
	}
	parts = append(parts, fmt.Sprintf("%s is asking to see the screen and control the mouse and keyboard of this computer%s for up to %d %s.", who, device, r.Minutes, unit))
	if purpose != "" {
		parts = append(parts, `Reason given: "`+purpose+`"`)
	}
	stop := "Press Stop on it"
	if hotkey != "" {
		stop += ", or " + hotkey + ","
	}
	parts = append(parts, `While it is active, a bar reading "`+bar+`" stays on screen. `+stop+" to end it at once.",
		"If you did not expect this, choose Deny.")
	return "Nabu Commander: allow control of this computer?", strings.Join(parts, "\n\n")
}

// confirmPaused shows a prompt while injected input is paused. A helper program
// that is typing finishes first, so its keys do not land in the prompt.
func confirmPaused(ctx context.Context, c confirmSpec) string {
	defer pauseInput()()
	settled, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	if inputSettled(settled) != nil {
		return "timeout"
	}
	return osConfirmHook(ctx, c)
}

// promptConsent asks the person at the computer. Only an explicit "yes" while
// the request is still wanted approves; everything else denies.
func promptConsent(ctx context.Context, r consentRequest) consentResult {
	c := confirmSpec{Yes: "Allow", No: "Deny", Timeout: min(r.Timeout, consentTimeoutMax)}
	if r.Timeout <= 0 {
		c.Timeout = consentTimeout
	}
	if indicatorLang(r.Lang) == "fa" {
		c.Yes, c.No, c.RTL = "اجازه دادن", "رد کردن", true
	}
	c.Title, c.Body = consentText(r)
	switch confirmPaused(ctx, c) {
	case "yes":
		if ctx.Err() != nil {
			return consentResult{Reason: "timeout", Detail: "the request had already ended when it was answered"}
		}
		return consentResult{Approved: true, Reason: "approved"}
	case "no":
		return consentResult{Reason: "denied"}
	case "timeout":
		return consentResult{Reason: "timeout"}
	case "unavailable":
		_, problem := osConsent()
		return consentResult{Reason: "no_prompt_available", Detail: problem}
	case "protected":
		return consentResult{Reason: "protected_screen", Detail: errProtected.Error()}
	}
	return consentResult{Reason: "error", Detail: "the approval prompt failed"}
}
