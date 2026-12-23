package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

var testConsent = confirmSpec{Title: "Nabu test prompt", Body: "body", Yes: "Allow", No: "Deny", Timeout: time.Minute}

func TestWinConfirmAnswers(t *testing.T) {
	for id, want := range map[int]string{idYes: "yes", idNo: "no", idTimeout: "timeout", 0: "error", 1: "error", 2: "error", -1: "error"} {
		got := winConfirm(context.Background(), testConsent, func(title, body *uint16, flags uint32, limit time.Duration) int {
			if flags&(mbYesNo|mbSecondDefault|mbTopmost) != mbYesNo|mbSecondDefault|mbTopmost || limit != time.Minute {
				t.Errorf("flags %#x, limit %v", flags, limit)
			}
			if !errors.Is(inputGate(), errInputPaused) {
				t.Error("input is possible while the prompt is open")
			}
			time.Sleep(promptYesDelay)
			return id
		})
		if got != want {
			t.Errorf("button %d: %q, want %q", id, got, want)
		}
	}
	if e := inputGate(); e != nil {
		t.Error(e)
	}

	if got := winConfirm(context.Background(), testConsent, func(*uint16, *uint16, uint32, time.Duration) int { return idYes }); got != "no" {
		t.Errorf("a Yes before anybody can have read the text: %q", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if got := winConfirm(ctx, testConsent, func(*uint16, *uint16, uint32, time.Duration) int { cancel(); return idYes }); got != "timeout" {
		t.Errorf("a Yes to a request that had ended: %q", got)
	}
	c := testConsent
	c.Timeout = 50 * time.Millisecond
	release := make(chan struct{})
	defer close(release)
	if got := winConfirm(context.Background(), c, func(*uint16, *uint16, uint32, time.Duration) int { <-release; return idYes }); got != "timeout" {
		t.Errorf("a box that hangs: %q", got)
	}
	c.Body = "ok?\x00 and the part that would be hidden"
	if got := winConfirm(context.Background(), c, func(*uint16, *uint16, uint32, time.Duration) int { return idYes }); got != "error" {
		t.Errorf("a text that would be cut: %q", got)
	}
}

// TestWinConfirmBox uses the real message boxes, on a desktop nobody sees.
func TestWinConfirmBox(t *testing.T) {
	hiddenDesktop(t)
	const wmKeyDown, wmKeyUp, bmClick, wmGetText = 0x0100, 0x0101, 0x00F5, 0x000D
	for name, real := range map[string]winBox{"timed": winTimedBox, "plain": winPlainBox} {
		if name == "timed" && procMessageBoxTimeoutW().Find() != nil {
			continue
		}
		t.Log(name)
		// open starts a prompt and returns its buttons once the labels are set.
		open := func(ctx context.Context, c confirmSpec) (yes, no uintptr, answer chan string) {
			ctx, cancel := context.WithCancel(ctx)
			t.Cleanup(cancel)
			thread := make(chan uintptr, 1)
			answer = make(chan string, 1)
			go func() {
				answer <- winConfirm(ctx, c, func(title, body *uint16, flags uint32, limit time.Duration) int {
					id, _, _ := procGetCurrentThreadId().Call()
					thread <- id
					return real(title, body, flags&^mbWarning, limit) // no icon, no sound
				})
			}()
			id := <-thread
			eventually(t, "the prompt appears", func() bool {
				d := winThreadDialog(id, c.Title)
				yes, _, _ = procGetDlgItem().Call(d, idYes)
				no, _, _ = procGetDlgItem().Call(d, idNo)
				return d != 0 && winWindowText(yes) == c.Yes && winWindowText(no) == c.No
			})
			return yes, no, answer
		}
		want := func(what string, answer chan string, want string) {
			t.Helper()
			select {
			case got := <-answer:
				if got != want {
					t.Errorf("%s, %s: %q, want %q", name, what, got, want)
				}
			case <-time.After(15 * time.Second):
				t.Fatalf("%s, %s: no answer", name, what)
			}
		}
		press := func(button, key uintptr) {
			procPostMessageW().Call(button, wmKeyDown, key, 1)
			procPostMessageW().Call(button, wmKeyUp, key, 0xC0000001)
		}
		enabled := func(button uintptr) bool {
			r, _, _ := procIsWindowEnabled().Call(button)
			return r != 0
		}

		yes, no, answer := open(context.Background(), testConsent)
		press(no, 'Y')
		testProcSendMessageW().Call(yes, bmClick, 0, 0)
		eventually(t, "Allow is unlocked", func() bool { return enabled(yes) })
		press(no, 'Y')
		press(no, 'A')
		time.Sleep(200 * time.Millisecond)
		select {
		case got := <-answer:
			t.Fatalf("%s: a letter or an early click answered %q", name, got)
		default:
		}
		procPostMessageW().Call(yes, bmClick, 0, 0)
		want("a click on Allow", answer, "yes")

		_, no, answer = open(context.Background(), testConsent)
		press(no, vkReturn)
		want("Enter", answer, "no")

		c := testConsent
		c.Timeout = 6 * time.Second
		c.RTL, c.Yes, c.No = true, "اجازه دادن", "رد کردن"
		_, _, answer = open(context.Background(), c)
		want("nobody answers", answer, "timeout")

		ctx, cancel := context.WithCancel(context.Background())
		yes, _, answer = open(ctx, testConsent)
		cancel()
		want("the request ends", answer, "timeout")
		eventually(t, "the prompt is gone", func() bool { r, _, _ := testProcIsWindow().Call(yes); return r == 0 })
	}
}

func TestWinConsentKind(t *testing.T) {
	needScreen(t)
	if kind, problem := osConsent(); kind != "dialog" || problem != "" {
		t.Errorf("%q %q", kind, problem)
	}
}

// TestWinConsentDemo shows the real prompt for 6 seconds, for a person to look
// at. It comes to the front, so whoever is typing is interrupted. It sends no
// input and grants nothing.
func TestWinConsentDemo(t *testing.T) {
	desktopLevel(t, "consent")
	got := promptConsent(context.Background(), consentRequest{Requester: "Demo", Device: "this computer", Minutes: 15,
		Purpose: "test of the approval prompt", Hotkey: chordLabel(defaultStopKeys), Timeout: 6 * time.Second})
	t.Logf("%+v", got)
	if got.Reason != "timeout" && got.Reason != "approved" && got.Reason != "denied" {
		t.Errorf("%+v", got)
	}
}
