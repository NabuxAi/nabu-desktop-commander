package main

import (
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func uiGet(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	(&Gateway{}).routes().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	if w.Code != 200 {
		t.Fatal(path, w.Code)
	}
	return w
}

func TestPageSecurityHeaders(t *testing.T) {
	for path, want := range map[string][2]string{
		"/":        {cspDashboard, permDashboard},
		"/connect": {cspDashboard, permDashboard},
		"/landing": {cspLanding, permStatic},
		"/privacy": {cspTrust, permStatic},
		"/terms":   {cspTrust, permStatic},
		"/support": {cspTrust, permStatic},
	} {
		h := uiGet(t, path).Header()
		for name, value := range map[string]string{
			"Content-Type":            "text/html; charset=utf-8",
			"Content-Security-Policy": want[0],
			"Permissions-Policy":      want[1],
			"X-Content-Type-Options":  "nosniff",
			"Referrer-Policy":         "no-referrer",
			"Cache-Control":           "no-store",
			"X-Frame-Options":         "DENY",
		} {
			if got := h.Values(name); len(got) != 1 || got[0] != value {
				t.Errorf("%s: %s is %q, want %q", path, name, got, value)
			}
		}
	}
	if strings.Contains(cspTrust, "script-src") {
		t.Error("the trust pages must not allow scripts")
	}
	for _, csp := range []string{cspDashboard, cspLanding, cspTrust} {
		for _, part := range []string{"default-src 'none'", "base-uri 'none'", "frame-ancestors 'none'", "form-action 'none'"} {
			if !strings.Contains(csp, part) {
				t.Errorf("%q lacks %s", csp, part)
			}
		}
		if strings.Contains(csp, "http") || strings.Contains(csp, "*") {
			t.Errorf("%q allows another host", csp)
		}
	}
	if !strings.Contains(permDashboard, "microphone=(self)") || !strings.Contains(permStatic, "microphone=()") {
		t.Error("only the dashboard may use the microphone")
	}
}

// uiControlTalk finds text that describes control as something this server offers.
var uiControlTalk = regexp.MustCompile(`(?i)control session|approved? (?:a|the|each) session|Stop button|Ctrl\+Alt|unattended|control ask|switch control|screenshot|dictate|جلسه کنترل|دکمه توقف|بدون پرسش|تصویر صفحه|تشخیص گفتار`)

func TestControlCopySwitch(t *testing.T) {
	const (
		offServerEN = "This server does not offer screen, keyboard or mouse control."
		offServerFA = "این سرور کنترل صفحه، صفحه‌کلید و ماوس ندارد."
		reachEN     = "the reach of a person at that keyboard"
		reachFA     = "یک نفر پشت همان صفحه‌کلید می‌رسد"
		gatewayEN   = "typed text pass through the Nabu gateway"
		gatewayFA   = "متن تایپ‌شده از سرور واسط Nabu می‌گذرد"
		stop        = "Ctrl+Alt+Shift+Esc"
	)
	pages := map[string]struct{ off, on []string }{
		"/landing": {
			[]string{offServerEN, offServerFA, "Connect your AI to your own computers."},
			[]string{reachEN, reachFA, gatewayEN, gatewayFA, stop, "AI is controlling this computer", "It cannot be switched on from the website or by an AI.", "never more than 60"},
		},
		"/privacy": {
			[]string{"On this server, connected AI clients cannot capture the screen or control keyboard and mouse, and cannot run shell commands or read files.", "روی این سرور، هوش مصنوعی‌های وصل‌شده نمی‌توانند"},
			[]string{reachEN, reachFA, gatewayEN, gatewayFA, "has to be trusted with them", "In unattended mode nobody is asked", "the audio goes to the maker of the browser, not to Nabu"},
		},
		"/terms": {
			[]string{offServerEN, offServerFA},
			[]string{reachEN, reachFA, "Remote control and consent", "کنترل از راه دور و رضایت"},
		},
		"/support": {
			[]string{"Ask, then check the result", "بخواهید و نتیجه را ببینید"},
			[]string{reachEN, reachFA, gatewayEN, gatewayFA, "has to be trusted with them", stop, "Unattended mode asks nobody", "On Linux they are not offered yet", "Control cannot be switched on from the website or by an AI.", "the audio goes to the maker of the browser, not to Nabu"},
		},
	}
	for _, state := range []string{"", "1"} {
		t.Setenv(envCloudControl, state)
		for path, text := range pages {
			body := uiGet(t, path).Body.String()
			want, avoid := text.off, text.on
			if state == "1" {
				want, avoid = text.on, text.off
			} else if m := uiControlTalk.FindString(body); m != "" {
				t.Errorf("%s speaks of control (%q) while control is off", path, m)
			}
			if strings.Contains(body, "control-on") || strings.Contains(body, "control-off") {
				t.Errorf("%s with control %q: a marker reached the client", path, state)
			}
			for _, s := range want {
				if !strings.Contains(body, s) {
					t.Errorf("%s with control %q lacks %q", path, state, s)
				}
			}
			for _, s := range avoid {
				if strings.Contains(body, s) {
					t.Errorf("%s with control %q must not say %q", path, state, s)
				}
			}
		}
	}
}

// Blocks that are open twice or never closed would leave text in the wrong state.
func TestControlMarkersPaired(t *testing.T) {
	marker := regexp.MustCompile(`<!--(/?)control-(on|off)-->`)
	for f := range uiRequiredPages {
		open, seen := "", 0
		for _, m := range marker.FindAllStringSubmatch(uiRead(t, f), -1) {
			seen++
			switch {
			case m[1] == "" && open == "":
				open = m[2]
			case m[1] == "/" && open == m[2]:
				open = ""
			default:
				t.Fatalf("%s: marker %s inside or after the wrong block", f, m[0])
			}
		}
		if open != "" || seen == 0 {
			t.Errorf("%s: %d markers, still open: %q", f, seen, open)
		}
	}
}

// A platform is not listed as working before it was run on the real device.
func TestPlatformsInPreparation(t *testing.T) {
	for _, state := range []string{"", "1"} {
		t.Setenv(envCloudControl, state)
		page := uiGet(t, "/landing").Body.String()
		for _, os := range []string{"macOS", "Linux", "Android", "iPhone"} {
			if !strings.Contains(page, `<li><b>`+os+`</b><span class="nc-pill" data-i18n="now.prep">In preparation</span></li>`) {
				t.Errorf("control %q: %s must be listed as in preparation", state, os)
			}
		}
		if n := strings.Count(page, `data-i18n="now.works"`); n != 1 {
			t.Errorf("control %q: %d platforms are listed as working, want Windows alone", state, n)
		}
	}
}
