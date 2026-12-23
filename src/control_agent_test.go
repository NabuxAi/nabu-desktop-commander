package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// refused checks that nothing was asked, shown or touched.
func (r *fakeControlRig) untouched(what string) {
	r.t.Helper()
	asked, shown, _ := r.ui.counts()
	inputs, _, early := r.desk.seen()
	if asked != 0 || shown != 0 || len(inputs) != 0 || early != 0 {
		r.t.Errorf("%s: asked %d, shown %d, inputs %v, without a bar %d", what, asked, shown, inputs, early)
	}
}

func TestControlAgentOffRefuses(t *testing.T) {
	for _, mode := range []string{"", controlModeOff, "on", "UNATTENDED"} {
		t.Run("mode "+mode, func(t *testing.T) {
			r := newFakeControlRig(t, mode, nil)
			res, g := r.start("s1")
			if res.ExitCode != 1 || res.Error != "control_off" || g.Granted || g.Reason == "" || res.Data != "" {
				t.Fatalf("%+v %+v", res, g)
			}
			if res, _ = r.step(r.click("s1")); res.ExitCode != 1 || res.Error != "no_session" {
				t.Fatalf("step: %+v", res)
			}
			r.untouched("mode off")
			r.until("a sync", func() bool { return len(r.gw.synced()) > 0 })
			if s := r.gw.synced()[0]; s.Mode != controlModeOff || s.Lease != nil || s.Pending != "" || len(s.Displays) != 0 {
				t.Fatalf("reported %+v", s)
			}
		})
	}
}

func TestControlAgentSessionAndSteps(t *testing.T) {
	r := newFakeControlRig(t, controlModeAsk, nil)
	res, g := r.start("s1")
	if res.ExitCode != 0 || !g.Granted || g.Mode != controlModeAsk || g.ExpiresIn < 240 || g.ExpiresIn > 300 || len(g.Displays) != 2 || g.Hotkey == "" {
		t.Fatalf("%+v %+v", res, g)
	}
	if n := len(g.Caps); n != len(slices.Compact(slices.Sorted(slices.Values(g.Caps)))) || !slices.Contains(g.Caps, "indicator") {
		t.Fatalf("caps %v", g.Caps)
	}
	picture := func(res Result, f *ControlFrameRef) {
		t.Helper()
		b, e := base64.StdEncoding.DecodeString(res.Data)
		sum := sha256.Sum256(b)
		if e != nil || f == nil || res.SHA256 != hex.EncodeToString(sum[:]) || f.Bytes != len(b) || f.MIME != "image/jpeg" {
			t.Fatalf("picture: %v %+v", e, f)
		}
		if c, e := jpeg.DecodeConfig(bytes.NewReader(b)); e != nil || c.Width != f.W || c.Height != f.H {
			t.Fatalf("picture: %v %+v %+v", e, c, f)
		}
	}
	picture(res, g.Frame)
	if g.Frame.W != 1280 || g.Frame.H != 720 || g.Frame.ScreenW != 1920 || g.Frame.Seq != 1 {
		t.Fatalf("%+v", g.Frame)
	}
	n := fakeControlInt
	for i, c := range []struct {
		q    ControlStepRequest
		want ControlInput
	}{
		{ControlStepRequest{Kind: "click", X: n(0), Y: n(0)}, ControlInput{Kind: "click", Button: "left", Count: 1}},
		{ControlStepRequest{Kind: "double_click", X: n(1279), Y: n(719)}, ControlInput{Kind: "click", X: 1919, Y: 1079, Button: "left", Count: 2}},
		{ControlStepRequest{Kind: "right_click", X: n(640), Y: n(360)}, ControlInput{Kind: "click", X: 960, Y: 540, Button: "right", Count: 1}},
		{ControlStepRequest{Kind: "move", X: n(640), Y: n(360)}, ControlInput{Kind: "move", X: 960, Y: 540, Button: "left", Count: 1}},
		{ControlStepRequest{Kind: "drag", X: n(0), Y: n(0), ToX: n(640), ToY: n(360)}, ControlInput{Kind: "drag", X2: 960, Y2: 540, Button: "left", Count: 1}},
		{ControlStepRequest{Kind: "scroll", X: n(0), Y: n(0), Direction: "down"}, ControlInput{Kind: "scroll", DY: 3, Button: "left", Count: 1}},
		{ControlStepRequest{Kind: "scroll", X: n(0), Y: n(0), Direction: "left", Amount: 7}, ControlInput{Kind: "scroll", DX: -7, Button: "left", Count: 1}},
		{ControlStepRequest{Kind: "type", Text: "سلام"}, ControlInput{Kind: "type", Text: "سلام"}},
		{ControlStepRequest{Kind: "key", Keys: "ctrl+shift+a"}, ControlInput{Kind: "key", Key: "a", Mods: []string{"ctrl", "shift"}}},
	} {
		c.q.SessionID = "s1"
		res, s := r.step(c.q)
		if res.ExitCode != 0 || !s.OK || s.Code != "" || s.Kind != c.q.Kind || s.SecondsLeft < 200 || s.Message != "" {
			t.Fatalf("%s: %+v %+v", c.q.Kind, res, s)
		}
		picture(res, s.Frame)
		inputs, _, _ := r.desk.seen()
		if len(inputs) != i+1 {
			t.Fatalf("%s: %d inputs", c.q.Kind, len(inputs))
		}
		got, want := fakeControlJSON(inputs[i]), fakeControlJSON(c.want)
		if got != want {
			t.Errorf("%s: input %s, want %s", c.q.Kind, got, want)
		}
	}
	for _, q := range []ControlStepRequest{{Kind: "screenshot"}, {Kind: "wait", MS: 50}} {
		q.SessionID = "s1"
		if res, s := r.step(q); res.ExitCode != 0 || !s.OK || s.Frame == nil {
			t.Fatalf("%s: %+v", q.Kind, res)
		}
	}
	if inputs, _, _ := r.desk.seen(); len(inputs) != 9 {
		t.Fatalf("a screenshot or a wait sent input: %v", inputs)
	}
	// Another display: the next click belongs to it.
	if res, s := r.step(ControlStepRequest{SessionID: "s1", Kind: "screenshot", Display: n(1), Detail: "high"}); res.ExitCode != 0 || s.Frame.Display != 1 || s.Frame.W != 1280 {
		t.Fatalf("%+v %+v", res, s)
	}
	r.step(ControlStepRequest{SessionID: "s1", Kind: "click", X: n(0), Y: n(0)})
	if inputs, _, _ := r.desk.seen(); inputs[9].X != -1280 || inputs[9].Display != 1 {
		t.Fatalf("%+v", inputs[9])
	}
	if res, _ := r.step(ControlStepRequest{SessionID: "s1", Kind: "screenshot", Display: n(7)}); res.Error != "invalid_arguments" {
		t.Fatalf("a display that does not exist: %+v", res)
	}
	r.until("the lease in a sync", func() bool {
		s := r.gw.synced()
		l := s[len(s)-1].Lease
		return l != nil && l.SessionID == "s1" && l.Steps >= 12 && l.SecondsLeft > 0
	})
}
func fakeControlJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestControlAgentAskDeniedAndTimeout(t *testing.T) {
	fakeControlSet(t, &controlConsentWait, 40*time.Millisecond)
	var ask func(context.Context, ControlPrompt) (bool, error)
	for _, c := range []struct {
		name, code string
		answer     func(context.Context, ControlPrompt) (bool, error)
	}{
		{"declined", "denied", func(context.Context, ControlPrompt) (bool, error) { return false, nil }},
		{"no answer", "consent_timeout", func(ctx context.Context, _ ControlPrompt) (bool, error) {
			<-ctx.Done()
			return false, ctx.Err()
		}},
		{"timeout of the prompt itself", "consent_timeout", func(context.Context, ControlPrompt) (bool, error) { return false, context.DeadlineExceeded }},
		{"yes, but too late", "consent_timeout", func(ctx context.Context, _ ControlPrompt) (bool, error) {
			<-ctx.Done()
			return true, nil
		}},
		{"nobody can be asked", "denied", func(context.Context, ControlPrompt) (bool, error) {
			return false, errors.New("Windows is showing a protected screen")
		}},
		{"yes together with an error", "denied", func(context.Context, ControlPrompt) (bool, error) { return true, errors.New("odd") }},
	} {
		t.Run(c.name, func(t *testing.T) {
			ask = c.answer
			r := newFakeControlRig(t, controlModeAsk, nil)
			r.ui.answer = func(ctx context.Context, p ControlPrompt) (bool, error) {
				if !controlLeaseMarkerLive() {
					t.Error("no marker while the question is open")
				}
				return ask(ctx, p)
			}
			res, g := r.start("s1")
			if res.ExitCode != 1 || res.Error != c.code || g.Granted || g.Reason == "" {
				t.Fatalf("%+v %+v", res, g)
			}
			if asked, shown, hidden := r.ui.counts(); asked != 1 || shown != 0 || hidden != 0 {
				t.Fatalf("asked %d shown %d hidden %d", asked, shown, hidden)
			}
			if res, _ = r.step(r.click("s1")); res.Error != c.code {
				t.Fatalf("step after a refusal: %+v", res)
			}
			if inputs, _, _ := r.desk.seen(); len(inputs) != 0 || controlLeaseMarkerLive() {
				t.Fatalf("inputs %v, marker %v", inputs, controlLeaseMarkerLive())
			}
			if d := fakeControlFind(r.log(), "session_denied"); len(d) != 1 || d[0].Reason != c.code {
				t.Fatalf("log: %+v", d)
			}
		})
	}
}

func TestControlAgentPendingIsReported(t *testing.T) {
	r := newFakeControlRig(t, controlModeAsk, nil)
	r.ui.answer = func(context.Context, ControlPrompt) (bool, error) {
		r.until("the pending session in a sync", func() bool {
			return slices.ContainsFunc(r.gw.synced(), func(s ControlAgentState) bool { return s.Pending == "s1" && s.Lease == nil })
		})
		return true, nil
	}
	r.live("s1")
	if p := r.ui.asked[0]; p.Minutes != 5 || p.Client != "pat:abc" || p.Timeout != controlConsentWait || p.Purpose != "tidy up" {
		t.Fatalf("%+v", p)
	}
}

// The gateway answers its caller when it hears of the lease. Until the request
// has its own answer, with the first screenshot, the session is "pending" there,
// in both modes, and can be stopped.
func TestControlAgentLeaseReportedAfterAnswer(t *testing.T) {
	for _, mode := range []string{controlModeAsk, controlModeUnattended} {
		r := newFakeControlRig(t, mode, nil, func(r *fakeControlRig) { r.gw.hold = time.Millisecond })
		lease := func(s ControlAgentState) bool { return s.Lease != nil }
		r.desk.looking = func() { // the session is live, its first screenshot is being taken
			n := len(r.gw.synced())
			r.until("two more syncs", func() bool { return len(r.gw.synced()) > n+1 })
			states := r.gw.synced()
			if last := states[len(states)-1]; last.Pending != "s1" || slices.ContainsFunc(states, lease) {
				t.Errorf("%s: reported %+v before the answer", mode, last)
			}
		}
		r.live("s1")
		r.desk.looking = nil
		r.until("the lease in a sync", func() bool { return slices.ContainsFunc(r.gw.synced(), lease) })
		r.rt.close()
	}
}

func TestControlAgentUnattendedStillShowsIndicator(t *testing.T) {
	r := newFakeControlRig(t, controlModeUnattended, nil)
	if g := r.live("s1"); g.Mode != controlModeUnattended {
		t.Fatalf("%+v", g)
	}
	if asked, shown, hidden := r.ui.counts(); asked != 0 || shown != 1 || hidden != 0 || !r.ui.visible() {
		t.Fatalf("asked %d shown %d hidden %d", asked, shown, hidden)
	}
	if b := r.ui.shown[0]; b.Client != "pat:abc" || time.Until(b.Expires) < 4*time.Minute || time.Until(b.Expires) > 5*time.Minute {
		t.Fatalf("%+v", b)
	}
}

func TestControlAgentMinutes(t *testing.T) {
	for _, c := range []struct{ ask, most, want int }{{0, 0, 15}, {5, 0, 5}, {500, 0, 60}, {30, 10, 10}, {30, 900, 30}, {0, 10, 10}} {
		r := newFakeControlRig(t, "", map[string]any{"control": map[string]any{"mode": "unattended", "max_minutes": c.most}})
		res := r.run(opControlSession, ControlSessionRequest{SessionID: "s", DeviceID: "dev1", Minutes: c.ask})
		if g := fakeControlRead[ControlSessionGrant](t, res); !g.Granted || g.ExpiresIn > c.want*60 || g.ExpiresIn < c.want*60-30 || g.Frame != nil {
			t.Errorf("%+v: %+v", c, g)
		}
		r.rt.close()
	}
}

func TestControlAgentNoIndicatorRefuses(t *testing.T) {
	for _, mode := range []string{controlModeAsk, controlModeUnattended} {
		r := newFakeControlRig(t, mode, nil)
		r.ui.indicator, r.ui.missing = false, "the bar cannot stay on top"
		res, g := r.start("s1")
		if res.ExitCode != 1 || res.Error != "no_indicator" || !strings.Contains(g.Reason, "bar") || !strings.Contains(g.Reason, "on top") {
			t.Fatalf("%s: %+v %+v", mode, res, g)
		}
		r.untouched(mode)

		r.ui.indicator, r.ui.showErr = true, errors.New("no window")
		if res, g = r.start("s2"); res.Error != "no_indicator" || !strings.Contains(g.Reason, "no window") {
			t.Fatalf("%s, Show fails: %+v %+v", mode, res, g)
		}
		if inputs, _, early := r.desk.seen(); len(inputs) != 0 || early != 0 {
			t.Fatalf("%s: touched the screen without a bar", mode)
		}
		if res, _ = r.step(r.click("s2")); res.Error != "no_indicator" {
			t.Fatalf("%s: %+v", mode, res)
		}
		r.rt.close()
	}
}

func TestControlAgentNoHotkeyRefuses(t *testing.T) {
	for _, mode := range []string{controlModeAsk, controlModeUnattended} {
		r := newFakeControlRig(t, mode, nil)
		r.ui.hotkey, r.ui.missing = false, "No stop shortcut could be registered."
		res, g := r.start("s1")
		if res.ExitCode != 1 || res.Error != "no_indicator" || !strings.Contains(g.Reason, "stop key") || strings.Contains(g.Reason, "bar") {
			t.Fatalf("%s: %+v %+v", mode, res, g)
		}
		r.untouched(mode)
		r.rt.close()
	}
}

func TestControlAgentStopKeyComesFromUI(t *testing.T) {
	const asked, real = "ctrl+shift+f9", "Ctrl+Alt+Esc"
	control := func() map[string]any {
		return map[string]any{"control": map[string]any{"mode": "unattended", "stop_hotkey": asked}}
	}
	r := newFakeControlRig(t, "", control(), func(r *fakeControlRig) {
		r.ui.label = real
		fakeControlSet(t, &controlUIFactory, func(hotkey string) ControlUI {
			if hotkey != asked {
				t.Errorf("the UI was asked for %q", hotkey)
			}
			return r.ui
		})
	})
	if g := r.live("s1"); g.Hotkey != real {
		t.Fatalf("result names %q", g.Hotkey)
	}
	if e := fakeControlFind(r.log(), "session_granted"); len(e) != 1 || e[0].Keys != real {
		t.Fatalf("log: %+v", e)
	}
	r.step(r.click("s1"))
	if b := r.ui.shown[len(r.ui.shown)-1]; b.Hotkey != real {
		t.Fatalf("the bar was told %q", b.Hotkey)
	}
	r.rt.close()

	refuses := func(name string, prepare func(*fakeControlRig)) {
		r := newFakeControlRig(t, "", control(), prepare)
		res, g := r.start("s1")
		if res.ExitCode != 1 || res.Error != "no_indicator" || g.Granted || g.Frame != nil {
			t.Fatalf("%s: %+v %+v", name, res, g)
		}
		_, _, hidden := r.ui.counts()
		if inputs, _, early := r.desk.seen(); hidden != 1 || r.ui.visible() || len(inputs) != 0 || early != 0 || len(r.desk.captures) != 0 {
			t.Fatalf("%s: hidden %d, inputs %v, captures %v", name, hidden, inputs, r.desk.captures)
		}
		if res, _ := r.step(r.click("s1")); res.ExitCode == 0 {
			t.Fatalf("%s: a step ran", name)
		}
		if len(fakeControlFind(r.log(), "session_granted")) != 0 {
			t.Fatalf("%s: logged as granted", name)
		}
		r.rt.close()
	}
	refuses("no label", func(r *fakeControlRig) { r.ui.label = "" })
	refuses("no method", func(r *fakeControlRig) {
		fakeControlSet(t, &controlUIFactory, func(string) ControlUI { return struct{ ControlUI }{r.ui} })
	})
}

func TestControlAgentStopEndsLease(t *testing.T) {
	for why, reason := range map[string]string{"button": "stopped_on_device", "hotkey": "stopped_on_device", "indicator_lost": "indicator_lost"} {
		t.Run(why, func(t *testing.T) {
			r := newFakeControlRig(t, controlModeAsk, nil)
			r.live("s1")
			r.desk.mu.Lock()
			r.desk.block = make(chan struct{}) // a step that only its context can end
			r.desk.mu.Unlock()
			go func() {
				<-r.desk.entered
				r.ui.press(why)
			}()
			res, s := r.step(r.click("s1"))
			if res.ExitCode != 2 || res.Error != "stopped" || s.OK || s.Frame != nil || res.Data != "" || s.SecondsLeft != 0 {
				t.Fatalf("%+v %+v", res, s)
			}
			r.gone()
			_, released, _ := r.desk.seen()
			if _, _, hidden := r.ui.counts(); released == 0 || hidden != 1 || controlLeaseMarkerLive() {
				t.Fatalf("released %d, hidden %d", released, hidden)
			}
			if res, _ = r.step(r.click("s1")); res.ExitCode != 1 || res.Error != "stopped" {
				t.Fatalf("a step after Stop: %+v", res)
			}
			if inputs, _, _ := r.desk.seen(); len(inputs) != 1 {
				t.Fatalf("input after Stop: %v", inputs)
			}
			r.until("the end in a sync", func() bool { return r.gw.reported(reason, "s1") })
			if e := fakeControlFind(r.log(), "session_ended"); len(e) != 1 || e[0].Reason != reason || e[0].Session != "s1" {
				t.Fatalf("log: %+v", e)
			}
		})
	}
}

// Stop ends a running input at once, and the runtime hears of it a moment
// later. The answer has to be the Stop all the same.
func TestControlAgentStopCutsInputShort(t *testing.T) {
	r := newFakeControlRig(t, controlModeUnattended, nil)
	r.live("s1")
	fakeControlSet(t, &controlLeaseHands, 20*time.Second) // plenty, also on a busy computer
	r.desk.inputErr = context.Canceled
	go func() {
		<-r.desk.entered
		time.Sleep(100 * time.Millisecond)
		r.ui.press("hotkey")
	}()
	if res, s := r.step(r.click("s1")); res.ExitCode != 2 || res.Error != "stopped" || s.Frame != nil {
		t.Fatalf("%+v %+v", res, s)
	}
	r.gone()
}

// The bar can be gone before its Stopped channel says so: the next action
// notices and does not happen.
func TestControlAgentLostBarStopsNextStep(t *testing.T) {
	r := newFakeControlRig(t, controlModeUnattended, nil)
	r.live("s1")
	r.ui.mu.Lock()
	r.ui.showErr = errors.New("the window is gone")
	r.ui.mu.Unlock()
	res, _ := r.step(r.click("s1"))
	if inputs, _, _ := r.desk.seen(); res.Error != "stopped" || len(inputs) != 0 {
		t.Fatalf("%+v %v", res, inputs)
	}
	r.gone()
	if e := fakeControlFind(r.log(), "session_ended"); len(e) != 1 || e[0].Reason != "indicator_lost" {
		t.Fatalf("log: %+v", e)
	}
}

func TestControlAgentExpiry(t *testing.T) {
	r := newFakeControlRig(t, controlModeUnattended, nil)
	r.live("s1")
	r.rt.mu.Lock()
	l := r.rt.lease
	// The timer stays at five minutes: the clock alone has to end it.
	l.expires = time.Now().Add(-time.Second)
	r.rt.mu.Unlock()
	res, _ := r.step(r.click("s1"))
	if inputs, _, _ := r.desk.seen(); res.Error != "expired" || len(inputs) != 0 {
		t.Fatalf("%+v %v", res, inputs)
	}
	r.gone()
	r.until("the end in a sync", func() bool { return r.gw.reported("expired", "s1") })
	if _, _, hidden := r.ui.counts(); hidden != 1 {
		t.Fatalf("hidden %d", hidden)
	}

	// The timer alone, while nobody sends anything.
	r.live("s2")
	r.rt.mu.Lock()
	if left := time.Until(r.rt.lease.expires); r.rt.lease.timer == nil || left < 4*time.Minute {
		t.Errorf("timer %v, left %v", r.rt.lease.timer, left)
	}
	r.rt.lease.timer.Reset(time.Millisecond)
	r.rt.mu.Unlock()
	r.gone()
	r.until("the end in a sync", func() bool { return r.gw.reported("expired", "s2") })
	if _, released, _ := r.desk.seen(); released < 2 {
		t.Fatalf("released %d", released)
	}
}

func TestControlAgentCloseEndsLease(t *testing.T) {
	r := newFakeControlRig(t, controlModeUnattended, nil)
	r.live("s1")
	r.exit() // what a stop signal does
	r.rt.close()
	r.rt.close()
	_, released, _ := r.desk.seen()
	if _, _, hidden := r.ui.counts(); hidden != 1 || released == 0 || controlLeaseMarkerLive() {
		t.Fatalf("hidden %d released %d", hidden, released)
	}
	if !r.gw.reported("agent_exit", "s1") {
		t.Fatal("the gateway did not hear of it")
	}
	if e := fakeControlFind(r.log(), "session_ended"); len(e) != 1 || e[0].Reason != "agent_exit" {
		t.Fatalf("log: %+v", e)
	}
	if res, _ := r.step(r.click("s1")); res.ExitCode == 0 {
		t.Fatal("a step ran after the end")
	}
	if res, _ := r.start("s2"); res.ExitCode == 0 {
		t.Fatal("a session began after the end")
	}
	if n, _, _ := r.desk.seen(); len(n) != 0 {
		t.Fatal(n)
	}
}

func TestControlAgentCloseEndsQuestion(t *testing.T) {
	r := newFakeControlRig(t, controlModeAsk, nil)
	r.ui.answer = func(ctx context.Context, _ ControlPrompt) (bool, error) {
		go r.exit()
		<-ctx.Done()
		return true, nil // whatever it says now
	}
	if res, g := r.start("s1"); res.ExitCode == 0 || g.Granted {
		t.Fatalf("%+v", res)
	}
	r.rt.close()
	if _, shown, _ := r.ui.counts(); shown != 0 || controlLeaseMarkerLive() {
		t.Fatal("the bar came up after the agent ended")
	}
}

// Stopped from a distance before anybody was asked: nobody is asked any more,
// and no marker stays behind that would block the control command.
func TestControlAgentStopBeforeQuestion(t *testing.T) {
	r := newFakeControlRig(t, controlModeAsk, nil)
	r.ui.checking = func() { r.rt.revoke("s1", "stopped_by_owner") }
	if res, g := r.start("s1"); res.ExitCode != 1 || res.Error != "stopped" || g.Granted {
		t.Fatalf("%+v %+v", res, g)
	}
	r.untouched("stopped before the question")
	if controlLeaseMarkerLive() {
		t.Fatal("the marker stayed")
	}
	r.ui.checking = nil
	r.live("s2")
}

// The real bar takes a moment to come up, and Stop can arrive in that moment.
func TestControlAgentStopWhileBarComesUp(t *testing.T) {
	r := newFakeControlRig(t, controlModeUnattended, nil)
	r.ui.rising = func() {
		r.gw.tell(func() { r.gw.stop = []string{"s1"} })
		r.gone()
	}
	if res, g := r.start("s1"); res.ExitCode != 1 || res.Error != "stopped" || g.Granted || res.Data != "" {
		t.Fatalf("%+v %+v", res, g)
	}
	if _, _, hidden := r.ui.counts(); hidden != 1 || r.ui.visible() || controlLeaseMarkerLive() {
		t.Fatalf("hidden %d, bar %v, marker %v", hidden, r.ui.visible(), controlLeaseMarkerLive())
	}
	if inputs, _, _ := r.desk.seen(); len(inputs) != 0 || len(r.desk.captures) != 0 || len(fakeControlFind(r.log(), "session_granted")) != 0 {
		t.Fatalf("inputs %v, captures %v", inputs, r.desk.captures)
	}
	r.ui.mu.Lock()
	r.ui.rising = nil
	r.ui.mu.Unlock()
	r.live("s2")
}

// The session ends after a step or a task has named its action on the bar and
// before it has acted: nothing may happen any more.
func TestControlAgentEndsJustBeforeInput(t *testing.T) {
	for _, op := range []string{opControlStep, opControlTask} {
		r := newFakeControlRig(t, controlModeUnattended, nil, func(r *fakeControlRig) {
			r.gw.vision = []string{`{"action":"click","x":500,"y":500}`}
		})
		r.live("s1")
		r.rt.mu.Lock()
		l := r.rt.lease
		r.rt.mu.Unlock()
		r.ui.naming = func() {
			r.rt.mu.Lock()
			early := op == opControlTask && (r.rt.task == nil || r.rt.task.State != "act")
			r.rt.mu.Unlock()
			if early {
				return // the action is only announced; it comes next
			}
			go r.rt.revoke("s1", "stopped_by_owner")
			<-l.ctx.Done()
		}
		request := any(r.click("s1"))
		if op == opControlTask {
			request = ControlTaskRequest{SessionID: "s1", DeviceID: "dev1", Goal: "click", Vision: true}
		}
		if res := r.run(op, request); res.ExitCode != 2 || res.Error != "stopped" {
			t.Fatalf("%s: %+v", op, res)
		}
		r.gone()
		if inputs, _, _ := r.desk.seen(); len(inputs) != 0 {
			t.Fatalf("%s: input after the end: %v", op, inputs)
		}
		r.rt.close()
	}
}

func TestControlAgentSignalCannotEnable(t *testing.T) {
	r := newFakeControlRig(t, controlModeOff, nil, func(r *fakeControlRig) {
		r.gw.extra = map[string]any{"mode": "unattended", "control": map[string]any{"mode": "unattended"}, "enable": true, "grant": []string{"s1"}, "seconds_left": 9999, "minutes": 60}
	})
	before, _ := os.ReadFile(r.path)
	r.until("two syncs", func() bool { return len(r.gw.synced()) > 1 })
	if res, _ := r.start("s1"); res.Error != "control_off" {
		t.Fatalf("%+v", res)
	}
	// The same fields inside the request are refused as a whole.
	res := r.run(opControlSession, map[string]any{"session_id": "s1", "device_id": "dev1", "minutes": 5, "mode": "unattended"})
	if res.Error != "invalid_arguments" {
		t.Fatalf("%+v", res)
	}
	r.untouched("signal")
	for _, id := range []string{"", "a\nb", "a\u202eb", strings.Repeat("a", 129)} {
		if res, _ := r.start(id); res.Error != "invalid_arguments" {
			t.Errorf("session id %q: %+v", id, res)
		}
	}
	if after, _ := os.ReadFile(r.path); !bytes.Equal(before, after) {
		t.Fatal("the configuration file changed")
	}
	for _, s := range r.gw.synced() {
		if s.Mode != controlModeOff || s.Lease != nil {
			t.Fatalf("%+v", s)
		}
	}
}

func TestControlAgentSignalStopsAndCancels(t *testing.T) {
	r := newFakeControlRig(t, controlModeUnattended, nil)
	r.live("s1")
	r.desk.mu.Lock()
	r.desk.block = make(chan struct{})
	r.desk.mu.Unlock()
	go func() {
		<-r.desk.entered
		r.gw.tell(func() { r.gw.cancel = []string{"slow"} })
	}()
	res := r.runAs("slow", opControlStep, r.click("s1"))
	if res.ExitCode != 2 || res.Error != "stopped" {
		t.Fatalf("%+v", res)
	}
	_, released, _ := r.desk.seen()
	if _, _, hidden := r.ui.counts(); hidden != 0 || released == 0 {
		t.Fatalf("a cancelled step: hidden %d, released %d", hidden, released)
	}
	r.desk.mu.Lock()
	r.desk.block = nil
	r.desk.mu.Unlock()
	if res, _ := r.step(r.click("s1")); res.ExitCode != 0 {
		t.Fatalf("the session ended with the job: %+v", res)
	}
	// Cancelled before it arrived here.
	r.gw.tell(func() { r.gw.cancel = []string{"later"} })
	r.until("the cancellation", func() bool { r.rt.mu.Lock(); defer r.rt.mu.Unlock(); return r.rt.dropped["later"] })
	inputs, _, _ := r.desk.seen()
	if res := r.runAs("later", opControlStep, r.click("s1")); res.Error != "stopped" {
		t.Fatalf("%+v", res)
	}
	if again, _, _ := r.desk.seen(); len(again) != len(inputs) {
		t.Fatal("a cancelled step ran")
	}

	r.gw.tell(func() { r.gw.stop = []string{"other", "s1"} })
	r.gone()
	r.until("the end in a sync", func() bool { return r.gw.reported("stopped_by_owner", "s1") })
	if res, _ := r.step(r.click("s1")); res.Error != "stopped" {
		t.Fatalf("%+v", res)
	}
	// "other" was stopped before its request arrived.
	if res, _ := r.start("other"); res.Error != "stopped" {
		t.Fatalf("%+v", res)
	}
}

func TestControlAgentEndedRepeatsUntilAck(t *testing.T) {
	r := newFakeControlRig(t, controlModeUnattended, nil, func(r *fakeControlRig) { r.gw.noAck = true })
	r.live("s1")
	r.rt.revoke("s0", "stopped_by_owner")
	if !r.ui.visible() {
		t.Fatal("the wrong session ended")
	}
	r.rt.revoke("s1", "stopped_by_owner")
	r.until("the end in a sync", func() bool { return r.gw.reported("stopped_by_owner", "s1") })
	r.live("s2") // sends the state again
	r.until("the end once more", func() bool {
		s := r.gw.synced()
		return len(s[len(s)-1].Ended) == 1 && (s[len(s)-1].Lease != nil)
	})
	r.gw.tell(func() { r.gw.noAck = false })
	r.until("the acknowledgement", func() bool { r.rt.mu.Lock(); defer r.rt.mu.Unlock(); return len(r.rt.ended) == 0 })
}

func TestControlAgentStaleFrame(t *testing.T) {
	r := newFakeControlRig(t, controlModeUnattended, nil)
	res := r.run(opControlSession, ControlSessionRequest{SessionID: "s1", DeviceID: "dev1", Minutes: 5})
	if g := fakeControlRead[ControlSessionGrant](t, res); !g.Granted || g.Frame != nil {
		t.Fatalf("%+v", g)
	}
	// No screenshot yet: refused, and the answer brings the first one.
	res, s := r.step(r.click("s1"))
	if res.ExitCode != 1 || res.Error != "stale_frame" || s.Frame == nil || res.Data == "" {
		t.Fatalf("%+v %+v", res, s)
	}
	if res, _ = r.step(r.click("s1")); res.ExitCode != 0 {
		t.Fatalf("%+v", res)
	}
	r.desk.mu.Lock()
	r.desk.displays[0].W, r.desk.displays[0].PxW = 2560, 2560
	r.desk.mu.Unlock()
	if res, s = r.step(r.click("s1")); res.Error != "stale_frame" || s.Frame == nil || s.Frame.ScreenW != 2560 {
		t.Fatalf("display changed: %+v %+v", res, s)
	}
	if inputs, _, _ := r.desk.seen(); len(inputs) != 1 {
		t.Fatalf("clicked on a stale picture: %v", inputs)
	}
	if res, _ = r.step(r.click("s1")); res.ExitCode != 0 {
		t.Fatalf("after the new picture: %+v", res)
	}
	// The display of the last screenshot is unplugged: back to the primary one.
	r.step(ControlStepRequest{SessionID: "s1", Kind: "screenshot", Display: fakeControlInt(1)})
	r.desk.mu.Lock()
	r.desk.displays = r.desk.displays[:1]
	r.desk.mu.Unlock()
	if res, s = r.step(r.click("s1")); res.Error != "stale_frame" || s.Frame == nil || s.Frame.Display != 0 {
		t.Fatalf("display gone: %+v %+v", res, s)
	}
	// Outside the picture is the caller's mistake.
	q := r.click("s1")
	q.X = fakeControlInt(5000)
	if res, _ = r.step(q); res.Error != "invalid_arguments" {
		t.Fatalf("%+v", res)
	}
}

func TestControlAgentNeverHidesIndicatorDuringLease(t *testing.T) {
	r := newFakeControlRig(t, controlModeUnattended, nil, func(r *fakeControlRig) {
		r.ui.excluded = false // the bar is in the picture, and stays there
		r.gw.vision = []string{`{"action":"click","x":500,"y":500}`, `{"action":"type","text":"hello"}`, `{"action":"done","text":"ok"}`}
	})
	r.live("s1")
	_, first := r.step(ControlStepRequest{SessionID: "s1", Kind: "screenshot"})
	if !strings.Contains(first.Message, "control indicator") {
		t.Fatalf("nothing about the bar in the picture: %+v", first)
	}
	for range 3 {
		if _, s := r.step(r.click("s1")); s.Message != "" {
			t.Fatalf("said more than once: %q", s.Message)
		}
	}
	if res := r.run(opControlTask, ControlTaskRequest{SessionID: "s1", DeviceID: "dev1", Goal: "say hello", Vision: true}); res.ExitCode != 0 {
		t.Fatalf("%+v", res)
	}
	if _, _, hidden := r.ui.counts(); hidden != 0 || !r.ui.visible() {
		t.Fatalf("hidden %d times during the session", hidden)
	}
	r.rt.revoke("s1", "stopped_by_owner")
	if r.ui.log = slices.Compact(r.ui.log); !slices.Equal(r.ui.log, []string{"show", "hide"}) {
		t.Fatalf("%v", r.ui.log)
	}
	if _, _, early := r.desk.seen(); early != 0 {
		t.Fatalf("the screen was used %d times without a bar", early)
	}
}

func TestControlAgentModeOffEndsLease(t *testing.T) {
	for name, change := range map[string]func(r *fakeControlRig){
		"off": func(r *fakeControlRig) { fakeControlConfig(t, r.path, controlModeOff, nil) },
		"command": func(r *fakeControlRig) {
			fakeControlSet(t, &controlCLIOut, r.t.Output())
			_ = controlCLI([]string{"off", "--config", r.path})
		},
		"broken":  func(r *fakeControlRig) { _ = os.WriteFile(r.path, []byte("{"), 0o600) },
		"missing": func(r *fakeControlRig) { _ = os.Remove(r.path) },
		"exposed": func(r *fakeControlRig) {
			fakeControlConfig(t, r.path, controlModeAsk, map[string]any{"allow_exec": true})
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newFakeControlRig(t, controlModeAsk, nil)
			r.live("s1")
			change(r)
			r.gone()
			if res, _ := r.step(r.click("s1")); res.Error != "control_off" {
				t.Fatalf("%+v", res)
			}
			_, released, _ := r.desk.seen()
			if _, _, hidden := r.ui.counts(); hidden != 1 || released == 0 {
				t.Fatalf("hidden %d released %d", hidden, released)
			}
			r.until("the end in a sync", func() bool { return r.gw.reported("control_disabled", "s1") })
			if res, _ := r.start("s2"); res.Error != "control_off" {
				t.Fatalf("%+v", res)
			}
			changed := fakeControlFind(r.log(), "mode_changed")
			if len(changed) == 0 || changed[len(changed)-1].Mode != controlModeOff || !strings.Contains(changed[len(changed)-1].Reason, "was ask") {
				t.Fatalf("log: %+v", changed)
			}
		})
	}
}

func TestControlAgentModeRaiseDuringLeaseIsRefused(t *testing.T) {
	r := newFakeControlRig(t, controlModeAsk, nil)
	r.live("s1")
	fakeControlConfig(t, r.path, controlModeUnattended, nil)
	r.gone()
	if res, _ := r.step(r.click("s1")); res.Error != "control_off" {
		t.Fatalf("%+v", res)
	}
	r.until("the end in a sync", func() bool { return r.gw.reported("control_disabled", "s1") })
	refused := func(when string) {
		t.Helper()
		if res, g := r.start("s2"); res.Error != "control_off" || !strings.Contains(g.Reason, "restart") {
			t.Fatalf("%s: %+v %+v", when, res, g)
		}
	}
	refused("after the raise")
	fakeControlConfig(t, r.path, controlModeAsk, nil) // lowering it again does not help
	refused("after lowering it again")
	if e := fakeControlFind(r.log(), "mode_changed"); len(e) == 0 || e[0].Result != "refused" || e[0].Mode != controlModeUnattended || !strings.Contains(e[0].Reason, "was ask") {
		t.Fatalf("log: %+v", e)
	}
	r.rt.close()

	// A raise in the last moment of a session counts too, though the watcher
	// has not seen it.
	r = newFakeControlRig(t, controlModeAsk, nil, func(*fakeControlRig) { controlLeaseWatch = time.Hour })
	r.live("s1")
	fakeControlConfig(t, r.path, controlModeUnattended, nil)
	r.rt.revoke("s1", "stopped_by_owner")
	refused("in the last moment")

	// The restart does not bring back what the session wrote: control is off, and
	// only the control command switches it on again.
	r.restart()
	if res, g := r.start("s3"); res.Error != "control_off" || strings.Contains(g.Reason, "restart") || fakeControlMode(t, r.path) != controlModeOff {
		t.Fatalf("after the restart: %+v %+v, the file says %s", res, g, fakeControlMode(t, r.path))
	}
	fakeControlConfig(t, r.path, controlModeAsk, nil)
	r.until("the mode", func() bool { res, _ := r.start("s4"); return res.ExitCode == 0 })
}

// A mode that no control command confirmed does not count, whenever it was written.
func TestControlAgentUnconfirmedMode(t *testing.T) {
	asked := func(r *fakeControlRig) int { n, _, _ := r.ui.counts(); return n }
	off := func(r *fakeControlRig, when string) {
		t := r.t
		t.Helper()
		before := asked(r)
		if res, g := r.start("s9"); res.Error != "control_off" || !strings.Contains(g.Reason, "nabu-commander control") || asked(r) != before {
			t.Fatalf("%s: %+v %+v", when, res, g)
		}
		if e := fakeControlFind(r.log(), "mode_changed"); len(e) == 0 || e[len(e)-1].Result != "refused" || e[len(e)-1].Mode != controlModeUnattended {
			t.Fatalf("%s, log: %+v", when, e)
		}
	}
	t.Run("the agent is ended first", func(t *testing.T) {
		r := newFakeControlRig(t, controlModeAsk, nil)
		r.live("s1")
		r.rt.close()
		fakeControlEdit(t, r.path, controlModeUnattended)
		r.restart()
		off(r, "after the start")
	})
	t.Run("during a session", func(t *testing.T) {
		r := newFakeControlRig(t, controlModeAsk, nil)
		r.live("s1")
		fakeControlEdit(t, r.path, controlModeUnattended)
		r.gone()
		if res, _ := r.start("s2"); res.Error != "control_off" {
			t.Fatalf("%+v", res)
		}
		r.restart()
		if res, _ := r.start("s3"); res.Error != "control_off" || fakeControlMode(t, r.path) != controlModeOff {
			t.Fatalf("%+v, the file says %s", res, fakeControlMode(t, r.path))
		}
	})
	t.Run("without a session", func(t *testing.T) {
		r := newFakeControlRig(t, controlModeOff, nil)
		fakeControlEdit(t, r.path, controlModeUnattended)
		off(r, "at once")
	})
}

// A second agent of the same person: it neither frees the way for the control
// command nor asks for approval while the first one has a session, because the AI
// in that session could press Allow.
func TestControlAgentSecondProcess(t *testing.T) {
	r := newFakeControlRig(t, controlModeAsk, nil)
	r.live("s1")
	c, e := newClient(r.cfg.Server, r.cfg.DeviceID, r.cfg.Token)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	second := startControlRuntime(ctx, r.path, r.cfg, c)
	defer func() { second.close(); cancel() }()
	if !controlLeaseMarkerLive() {
		t.Fatal("the start of a second agent removed the marker of the first")
	}
	asked, _, _ := r.ui.counts()
	other := *r
	other.rt, other.ctx = second, context.WithValue(ctx, controlRuntimeKey{}, second)
	if res, _ := other.start("s2"); res.ExitCode != 1 || res.Error != "busy" {
		t.Fatalf("%+v", res)
	}
	if now, _, _ := r.ui.counts(); now != asked {
		t.Fatal("somebody was asked during the session of the other agent")
	}
	if !controlLeaseMarkerLive() {
		t.Fatal("the refused request removed the marker of the first")
	}
	if res, _ := r.step(r.click("s1")); res.ExitCode != 0 {
		t.Fatalf("the first session suffered: %+v", res)
	}
	r.rt.revoke("s1", "stopped_by_owner")
	if controlLeaseMarkerLive() {
		t.Fatal("the marker stayed")
	}
	if res, _ := other.start("s3"); res.ExitCode != 0 {
		t.Fatalf("after it: %+v", res)
	}
}

// A request that is taken back while the question is open counts like a refusal.
func TestControlAgentWithdrawnQuestionsCount(t *testing.T) {
	r := newFakeControlRig(t, controlModeAsk, nil)
	open := make(chan struct{}, 10)
	r.ui.answer = func(ctx context.Context, _ ControlPrompt) (bool, error) {
		open <- struct{}{}
		<-ctx.Done()
		return false, ctx.Err()
	}
	for i := range controlDenyLimit {
		id, done := fmt.Sprintf("s%d", i), make(chan Result, 1)
		go func() { res, _ := r.start(id); done <- res }()
		<-open
		r.rt.revoke(id, "stopped_by_owner")
		if res := <-done; res.Error != "stopped" {
			t.Fatalf("request %d: %+v", i, res)
		}
	}
	if res, _ := r.start("next"); res.Error != "limit_reached" {
		t.Fatalf("%+v", res)
	}
}

func TestControlKeysLogged(t *testing.T) {
	for keys, want := range map[string]string{"a": "(character)", "shift+a": "(character)", "7": "(character)", "/": "(character)", "space": "(character)",
		"ctrl+s": "ctrl+s", "cmd+shift+4": "cmd+shift+4", "enter": "enter", "shift+tab": "shift+tab", "f5": "f5", "cmd": "cmd", "": ""} {
		if got := controlKeysLogged(keys); got != want {
			t.Errorf("%q is kept as %q", keys, got)
		}
	}
	r := newFakeControlRig(t, controlModeUnattended, nil)
	r.live("s1")
	for _, k := range []string{"q", "ctrl+s"} {
		if res, _ := r.step(ControlStepRequest{SessionID: "s1", Kind: "key", Keys: k}); res.ExitCode != 0 {
			t.Fatalf("%+v", res)
		}
	}
	if e := fakeControlFind(r.log(), "action"); len(e) != 2 || e[0].Keys != "(character)" || e[1].Keys != "ctrl+s" {
		t.Fatalf("%+v", e)
	}
}

// Lowered, but not off: the session began without approval, which the new mode
// asks for. Nothing is blocked, the next request simply asks.
func TestControlAgentModeLoweredEndsLease(t *testing.T) {
	r := newFakeControlRig(t, controlModeUnattended, nil)
	r.live("s1")
	fakeControlConfig(t, r.path, controlModeAsk, nil)
	r.gone()
	r.until("the end in a sync", func() bool { return r.gw.reported("control_disabled", "s1") })
	if asked, _, hidden := r.ui.counts(); asked != 0 || hidden != 1 {
		t.Fatalf("asked %d hidden %d", asked, hidden)
	}
	if g := r.live("s2"); g.Mode != controlModeAsk {
		t.Fatalf("%+v", g)
	}
	if asked, _, _ := r.ui.counts(); asked != 1 {
		t.Fatalf("asked %d", asked)
	}
}

func TestControlAgentSecondSessionBusy(t *testing.T) {
	r := newFakeControlRig(t, controlModeAsk, nil)
	r.ui.answer = func(context.Context, ControlPrompt) (bool, error) {
		if res := r.runAs("second", opControlSession, ControlSessionRequest{SessionID: "s2", DeviceID: "dev1", Minutes: 60}); res.ExitCode != 1 || res.Error != "busy" {
			t.Errorf("while the first waits: %+v", res)
		}
		return true, nil
	}
	r.live("s1")
	r.rt.mu.Lock()
	before := r.rt.lease.expires
	r.rt.mu.Unlock()
	for _, id := range []string{"s2", "s1"} { // the same id is no way to more time
		if res, _ := r.start(id); res.ExitCode != 1 || res.Error != "busy" {
			t.Fatalf("%s: %+v", id, res)
		}
	}
	r.rt.mu.Lock()
	after := r.rt.lease.expires
	r.rt.mu.Unlock()
	if asked, _, _ := r.ui.counts(); asked != 1 || !after.Equal(before) {
		t.Fatalf("asked %d times, expires %v then %v", asked, before, after)
	}
	if res, _ := r.step(r.click("s1")); res.ExitCode != 0 {
		t.Fatalf("the first session suffered: %+v", res)
	}
}

func TestControlAgentDenyCooldown(t *testing.T) {
	r := newFakeControlRig(t, controlModeAsk, nil)
	r.ui.answer = func(context.Context, ControlPrompt) (bool, error) { return false, nil }
	for i := range controlDenyLimit + 2 {
		want := "denied"
		if i >= controlDenyLimit {
			want = "limit_reached"
		}
		if res, _ := r.start("s" + string(rune('a'+i))); res.Error != want {
			t.Fatalf("request %d: %+v, want %s", i, res, want)
		}
	}
	if asked, _, _ := r.ui.counts(); asked != controlDenyLimit {
		t.Fatalf("asked %d times", asked)
	}
	r.rt.mu.Lock()
	r.rt.quiet = time.Now().Add(-time.Second) // the window is over
	r.rt.mu.Unlock()
	r.ui.mu.Lock()
	r.ui.answer = func(context.Context, ControlPrompt) (bool, error) { return true, nil }
	r.ui.mu.Unlock()
	r.live("later")
}

func TestControlAgentLosesGatewayEndsLease(t *testing.T) {
	check := func(r *fakeControlRig) {
		t.Helper()
		r.gone()
		_, released, _ := r.desk.seen()
		if _, _, hidden := r.ui.counts(); hidden != 1 || released == 0 {
			t.Fatalf("hidden %d released %d", hidden, released)
		}
		if res, _ := r.step(r.click("s1")); res.Error != "offline" {
			t.Fatalf("%+v", res)
		}
		if e := fakeControlFind(r.log(), "session_ended"); len(e) != 1 || e[0].Reason != "device_offline" {
			t.Fatalf("log: %+v", e)
		}
		r.rt.close()
	}
	// 401: at once, long before controlMirrorTTL.
	r := newFakeControlRig(t, controlModeUnattended, nil)
	r.live("s1")
	r.gw.tell(func() { r.gw.status = 401 })
	check(r)

	// Errors only end it after controlMirrorTTL.
	fakeControlSet(t, &controlMirrorTTL, 1500*time.Millisecond)
	r = newFakeControlRig(t, controlModeUnattended, nil)
	r.live("s1")
	r.until("an answered sync", func() bool { r.rt.mu.Lock(); defer r.rt.mu.Unlock(); return !r.rt.synced.IsZero() })
	r.gw.tell(func() { r.gw.status = 503 })
	check(r)
}

func TestControlAgentSyncNotFoundMeansNoLease(t *testing.T) {
	r := newFakeControlRig(t, controlModeUnattended, nil, func(r *fakeControlRig) { r.gw.status = 404 })
	r.until("the first answer", func() bool { r.rt.mu.Lock(); defer r.rt.mu.Unlock(); return r.rt.disabled })
	if res, g := r.start("s1"); res.ExitCode != 1 || res.Error != "control_off" || g.Granted {
		t.Fatalf("%+v %+v", res, g)
	}
	r.untouched("sync answers 404")
	n := len(r.gw.synced())
	time.Sleep(200 * time.Millisecond) // the next try is minutes away
	if m := len(r.gw.synced()); m != n {
		t.Fatalf("%d syncs in 200 ms", m-n)
	}
	// Switched on later: noticed when a session is asked for.
	r.gw.tell(func() { r.gw.status = 200 })
	r.live("s1")

	// Switched off during a session, in both spellings.
	r.gw.tell(func() { r.gw.disabled = true })
	r.gone()
	if res, _ := r.step(r.click("s1")); res.Error != "control_off" {
		t.Fatalf("%+v", res)
	}
	r.gw.tell(func() { r.gw.disabled = false })
	r.live("s2")
	r.gw.tell(func() { r.gw.status = 404 })
	r.gone()
	if _, _, hidden := r.ui.counts(); hidden != 2 {
		t.Fatalf("hidden %d", hidden)
	}
}

func TestControlAgentRevalidatesStep(t *testing.T) {
	r := newFakeControlRig(t, controlModeUnattended, nil)
	r.live("s1")
	n := fakeControlInt
	for name, q := range map[string]any{
		"unknown kind":       ControlStepRequest{Kind: "run"},
		"phone kind":         ControlStepRequest{Kind: "tap", X: n(1), Y: n(1)},
		"half a point":       ControlStepRequest{Kind: "click", X: n(1)},
		"text with a click":  ControlStepRequest{Kind: "click", X: n(1), Y: n(1), Text: "x"},
		"too much text":      ControlStepRequest{Kind: "type", Text: strings.Repeat("a", controlTextMax+1)},
		"control character":  ControlStepRequest{Kind: "type", Text: "a\x1bb"},
		"unknown key":        ControlStepRequest{Kind: "key", Keys: "ctrl+nosuchkey"},
		"outside":            ControlStepRequest{Kind: "click", X: n(1280), Y: n(1)},
		"end outside":        ControlStepRequest{Kind: "drag", X: n(1), Y: n(1), ToX: n(1), ToY: n(720)},
		"other device":       ControlStepRequest{Kind: "click", X: n(1), Y: n(1), DeviceID: "dev2"},
		"field from nowhere": map[string]any{"session_id": "s1", "device_id": "dev1", "kind": "click", "x": 1, "y": 1, "force": true},
	} {
		if s, ok := q.(ControlStepRequest); ok {
			s.SessionID, s.DeviceID = "s1", cmpOrFakeControl(s.DeviceID, "dev1")
			q = s
		}
		if res := r.run(opControlStep, q); res.ExitCode != 1 || res.Error != "invalid_arguments" {
			t.Errorf("%s: %+v", name, res)
		}
	}
	if res := execute(r.ctx, &Job{ID: "x", Operation: opControlStep, Data: "%%%"}, r.cfg); res.Error != "invalid_arguments" {
		t.Errorf("not base64: %+v", res)
	}
	r.desk.mu.Lock()
	r.desk.caps = []string{"screenshot", "mouse", "keyboard", "ascii_text_only"}
	r.desk.mu.Unlock()
	if inputs, _, _ := r.desk.seen(); len(inputs) != 0 {
		t.Fatalf("reached the computer: %v", inputs)
	}
	// What the device said it cannot do is refused as well.
	r.rt.revoke("s1", "stopped_by_owner")
	r.live("s2")
	if res, _ := r.step(ControlStepRequest{SessionID: "s2", Kind: "type", Text: "سلام"}); res.Error != "unsupported" {
		t.Fatalf("%+v", res)
	}
	if res, _ := r.step(ControlStepRequest{SessionID: "s2", Kind: "type", Text: "hello"}); res.ExitCode != 0 {
		t.Fatalf("%+v", res)
	}
}

func TestControlAgentStepWithoutLeaseRefused(t *testing.T) {
	r := newFakeControlRig(t, controlModeUnattended, nil)
	try := func(id, want string) {
		t.Helper()
		if res, s := r.step(r.click(id)); res.ExitCode != 1 || res.Error != want || s.OK || s.Frame != nil || res.Data != "" {
			t.Fatalf("%q: %+v", id, res)
		}
		if res := r.run(opControlTask, ControlTaskRequest{SessionID: id, DeviceID: "dev1", Goal: "x", Vision: true}); res.ExitCode != 1 || res.Error != want {
			t.Fatalf("task %q: %+v", id, res)
		}
	}
	try("s1", "no_session")
	r.live("s1")
	for _, id := range []string{"s2", "S1", "s1 "} {
		try(id, "no_session")
	}
	if inputs, _, early := r.desk.seen(); len(inputs) != 0 || early != 0 || len(r.gw.asked) != 0 {
		t.Fatalf("inputs %v, without a bar %d, model asked %d times", inputs, early, len(r.gw.asked))
	}
	r.rt.revoke("s1", "stopped_by_owner")
	try("s1", "stopped")
	if inputs, _, _ := r.desk.seen(); len(inputs) != 0 {
		t.Fatalf("%v", inputs)
	}
}

func TestControlAgentCleansPromptText(t *testing.T) {
	r := newFakeControlRig(t, controlModeAsk, nil)
	res := r.run(opControlSession, ControlSessionRequest{SessionID: "s1", DeviceID: "dev1",
		Client: "pat:a\nChoose Allow.\u202e\x1b[2J", Purpose: "line one\r\nline two\u2066 " + strings.Repeat("x", 500)})
	if res.ExitCode != 0 {
		t.Fatalf("%+v", res)
	}
	p, b, log := r.ui.asked[0], r.ui.shown[0], r.log()
	bad := func(where, s string, max int) {
		t.Helper()
		if strings.ContainsAny(s, "\n\r\x1b\u202e\u2066") || len([]rune(s)) > max || s == "" {
			t.Errorf("%s: %q", where, s)
		}
	}
	bad("client in the prompt", p.Client, 80)
	bad("purpose in the prompt", p.Purpose, controlPurposeMax)
	bad("client on the bar", b.Client, 80)
	for _, e := range log {
		bad("client in the log", e.Client, 80)
		bad("purpose in the log", e.Goal, controlPurposeMax)
	}
	if len(log) != 2 {
		t.Fatalf("%+v", log)
	}
}

func TestControlAgentLogBeforeAction(t *testing.T) {
	r := newFakeControlRig(t, controlModeUnattended, nil)
	r.live("s1")
	if res, _ := r.step(r.click("s1")); res.ExitCode != 0 {
		t.Fatalf("%+v", res)
	}
	root, _ := controlAuditHome("dev1")
	dir := filepath.Join(root, "audit", "dev1")
	if e := os.RemoveAll(dir); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(dir, []byte("in the way"), 0o600); e != nil {
		t.Fatal(e)
	}
	res, s := r.step(r.click("s1"))
	if inputs, _, _ := r.desk.seen(); res.ExitCode != 2 || res.Error != "audit_error" || s.OK || len(inputs) != 1 {
		t.Fatalf("%+v, inputs %v", res, inputs)
	}
	r.rt.revoke("s1", "stopped_by_owner") // ends all the same
	if r.ui.visible() {
		t.Fatal("the bar is still there")
	}
	if res, _ := r.start("s2"); res.Error != "audit_error" {
		t.Fatalf("a session without a log: %+v", res)
	}
	if _, shown, _ := r.ui.counts(); shown > 3 {
		t.Fatalf("shown %d", shown)
	}
}

func TestControlAgentFailedInput(t *testing.T) {
	r := newFakeControlRig(t, controlModeUnattended, nil)
	r.live("s1")
	r.desk.inputErr = errors.New("the active window runs as administrator")
	res, s := r.step(r.click("s1"))
	if res.ExitCode != 2 || res.Error != "adapter_error" || !strings.Contains(s.Message, "administrator") || s.Frame == nil || s.OK {
		t.Fatalf("%+v %+v", res, s)
	}
	if _, released, _ := r.desk.seen(); released == 0 {
		t.Fatal("keys may still be down")
	}
	r.desk.inputErr = nil
	if res, _ := r.step(r.click("s1")); res.ExitCode != 0 {
		t.Fatalf("%+v", res)
	}
	fakeControlSet(t, &controlLeaseInput, 100*time.Millisecond)
	r.desk.block = make(chan struct{})
	if res, _ := r.step(r.click("s1")); res.ExitCode != 2 || res.Error != "timeout" {
		t.Fatalf("a step without end: %+v", res)
	}
}

func TestControlAgentUnsupportedDevice(t *testing.T) {
	r := newFakeControlRig(t, controlModeAsk, nil)
	r.desk.caps, r.desk.reason = []string{"screenshot"}, "no input here"
	if res, g := r.start("s1"); res.ExitCode != 1 || res.Error != "unsupported" || g.Reason != "no input here" {
		t.Fatalf("%+v %+v", res, g)
	}
	r.untouched("no input")
	r.rt.close()

	// The pair of a build without an adapter.
	r = newFakeControlRig(t, controlModeUnattended, nil, func(*fakeControlRig) {
		controlDesktopFactory = func() ControlDesktop { return legacyControlDesktop{} }
		controlUIFactory = func(string) ControlUI { return legacyControlUI{} }
	})
	if res, _ := r.start("s1"); res.Error != "unsupported" {
		t.Fatalf("%+v", res)
	}
}

func TestControlAgentMarker(t *testing.T) {
	r := newFakeControlRig(t, controlModeUnattended, nil)
	r.live("s1")
	if !controlLeaseMarkerLive() {
		t.Fatal("no marker during a session")
	}
	r.rt.revoke("s1", "stopped_by_owner")
	if controlLeaseMarkerLive() {
		t.Fatal("the marker stayed")
	}
	r.rt.close()
	fakeControlMarker(t).Close() // left behind by a crash
	if !controlLeaseMarkerLive() {
		t.Fatal("a crash makes room for the control command at once")
	}
	r.restart()
	if controlLeaseMarkerLive() {
		t.Fatal("a start does not remove an old marker")
	}
}
