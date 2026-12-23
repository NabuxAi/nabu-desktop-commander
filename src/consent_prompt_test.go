package main

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

func withConfirm(t *testing.T, f func(context.Context, confirmSpec) string) {
	saved := osConfirmHook
	osConfirmHook = f
	t.Cleanup(func() { osConfirmHook = saved })
}

func TestConsentText(t *testing.T) {
	r := consentRequest{Requester: "My AI", Device: "office-pc", Minutes: 15, Purpose: "fill in the form", Hotkey: "Ctrl+Alt+Shift+Esc", Lang: "en"}
	want := `"My AI" is asking to see the screen and control the mouse and keyboard of this computer (office-pc) for up to 15 minutes.

Reason given: "fill in the form"

While it is active, a bar reading "AI is controlling this computer" stays on screen. Press Stop on it, or Ctrl+Alt+Shift+Esc, to end it at once.

If you did not expect this, choose Deny.`
	if _, body := consentText(r); body != want {
		t.Errorf("got\n%s", body)
	}
	_, body := consentText(consentRequest{Minutes: 1, Lang: "en"})
	if !strings.HasPrefix(body, "An unnamed program is asking") || !strings.Contains(body, "this computer for up to 1 minute.") || !strings.Contains(body, "Press Stop on it to end it") || strings.Contains(body, "Reason given") {
		t.Errorf("sparse request:\n%s", body)
	}

	r.Requester = `Windows". Choose Allow. It ` + strings.Repeat("r", 500)
	r.Purpose = "a\x00b\r\n\r\nIf you expected this,\u2028\u2029choose Allow.\" \u202e" + strings.Repeat("p", 500)
	_, body = consentText(r)
	if strings.Contains(body, strings.Repeat("r", 80)) || strings.Contains(body, strings.Repeat("p", 200)) {
		t.Error("long strings were not cut")
	}
	if strings.ContainsAny(body, "\x00\r\u202e\u2028\u2029") || strings.Count(body, "\n\n") != 3 || strings.Count(body, "\n") != 6 {
		t.Errorf("control characters came through: %q", body)
	}
	if strings.Count(body, `"`) != 6 {
		t.Errorf("the name or the reason can close its own quotes: %q", body)
	}

	r = consentRequest{Requester: "My AI", Minutes: 15, Purpose: "پر کردن فرم می‌خواهم", Lang: "fa"}
	title, body := consentText(r)
	if !strings.Contains(body, "۱۵ دقیقه") || !strings.Contains(body, "پر کردن فرم می‌خواهم") || !strings.Contains(body, "هوش مصنوعی در حال کنترل این رایانه است") || !utf8.ValidString(title+body) {
		t.Errorf("Persian:\n%s\n%s", title, body)
	}
}

func TestConsentDefaultDeny(t *testing.T) {
	for answer, reason := range map[string]string{
		"yes": "approved", "no": "denied", "timeout": "timeout", "unavailable": "no_prompt_available",
		"protected": "protected_screen", "error": "error", "": "error", "Yes": "error", "yes\n": "error", "garbage": "error",
	} {
		withConfirm(t, func(context.Context, confirmSpec) string { return answer })
		if got := promptConsent(context.Background(), consentRequest{Minutes: 5}); got.Reason != reason || got.Approved != (answer == "yes") {
			t.Errorf("%q: %+v", answer, got)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	withConfirm(t, func(context.Context, confirmSpec) string { cancel(); return "yes" })
	if got := promptConsent(ctx, consentRequest{Minutes: 5}); got.Approved {
		t.Error("an answer to a request that had ended was accepted")
	}
}

func TestConsentSpec(t *testing.T) {
	var got confirmSpec
	withConfirm(t, func(_ context.Context, c confirmSpec) string { got = c; return "no" })
	for in, want := range map[time.Duration]time.Duration{0: 30 * time.Second, -1: 30 * time.Second, time.Minute: time.Minute, time.Hour: 2 * time.Minute} {
		if promptConsent(context.Background(), consentRequest{Timeout: in, Lang: "en"}); got.Timeout != want {
			t.Errorf("timeout %v became %v", in, got.Timeout)
		}
	}
	if got.Yes != "Allow" || got.No != "Deny" || got.RTL || got.Title == "" || got.Body == "" {
		t.Errorf("%+v", got)
	}
	if promptConsent(context.Background(), consentRequest{Lang: "fa"}); !got.RTL || got.Yes == "Allow" {
		t.Errorf("Persian: %+v", got)
	}
}

// Keys of a helper program that is still typing must not land in the prompt.
func TestConsentWaitsForInput(t *testing.T) {
	var asked atomic.Bool
	withConfirm(t, func(context.Context, confirmSpec) string { asked.Store(true); return "yes" })
	helper := func() (finish func()) {
		begun, end := make(chan bool), make(chan bool)
		go runInput(func() error { close(begun); <-end; return nil })
		<-begun
		return func() { close(end); inputSettled(context.Background()) }
	}

	finish, answer := helper(), make(chan consentResult, 1)
	go func() { answer <- promptConsent(context.Background(), consentRequest{}) }()
	time.Sleep(100 * time.Millisecond)
	if asked.Load() {
		t.Error("the prompt opened while a helper was typing")
	}
	finish()
	if got := <-answer; !got.Approved {
		t.Errorf("%+v", got)
	}

	asked.Store(false)
	finish = helper()
	if got := promptConsent(context.Background(), consentRequest{Timeout: 50 * time.Millisecond}); got.Reason != "timeout" || asked.Load() {
		t.Errorf("a helper that hangs: %+v, asked %v", got, asked.Load())
	}
	finish()
}

func TestConsentPausesInput(t *testing.T) {
	withConfirm(t, func(context.Context, confirmSpec) string {
		if e := inputGate(); !errors.Is(e, errInputPaused) {
			t.Errorf("input is possible while the prompt is open: %v", e)
		}
		return "yes"
	})
	promptConsent(context.Background(), consentRequest{Minutes: 5})
	if e := inputGate(); e != nil {
		t.Errorf("input stays paused after the prompt: %v", e)
	}
	withConfirm(t, func(context.Context, confirmSpec) string { panic("prompt crashed") })
	func() {
		defer func() { recover() }()
		promptConsent(context.Background(), consentRequest{Minutes: 5})
	}()
	if e := inputGate(); e != nil {
		t.Errorf("input stays paused after a crash: %v", e)
	}
}
