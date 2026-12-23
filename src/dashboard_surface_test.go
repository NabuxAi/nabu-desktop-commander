package main

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The page is one file; these are its markup and its scripts.
func dashParts(t *testing.T) (page, markup, scripts string) {
	t.Helper()
	page = uiRead(t, "dashboard.html")
	script := regexp.MustCompile(`(?s)<script[^>]*>(.*?)</script>`)
	for _, m := range script.FindAllStringSubmatch(page, -1) {
		scripts += m[1] + "\n"
	}
	return page, script.ReplaceAllString(page[strings.Index(page, "<body>"):], ""), scripts
}

func dashIDs(markup string) map[string]int {
	ids := map[string]int{}
	for _, m := range regexp.MustCompile(`\sid="([^"]+)"`).FindAllStringSubmatch(markup, -1) {
		ids[m[1]]++
	}
	return ids
}

func TestDashboardIDsExist(t *testing.T) {
	_, markup, scripts := dashParts(t)
	ids := dashIDs(markup)
	if len(ids) < 150 {
		t.Fatalf("only %d ids found", len(ids))
	}
	for id, n := range ids {
		if n != 1 {
			t.Errorf("the id %s occurs %d times", id, n)
		}
	}
	for _, m := range regexp.MustCompile(`(?:\$|\bshow)\((?:'([\w-]+)'|"([\w-]+)")[,)]`).FindAllStringSubmatch(scripts, -1) {
		if id := m[1] + m[2]; ids[id] == 0 {
			t.Errorf("a script asks for #%s, which the page does not have", id)
		}
	}
	refer := regexp.MustCompile(`\s(?:for|aria-labelledby|aria-describedby|form)="([^"]+)"|\shref="#([^"]+)"`)
	for _, m := range refer.FindAllStringSubmatch(markup, -1) {
		for _, id := range strings.Fields(m[1] + m[2]) {
			if ids[id] == 0 {
				t.Errorf("the markup points to #%s, which the page does not have", id)
			}
		}
	}
	// Every field has a name for a screen reader.
	for _, m := range regexp.MustCompile(`<(?:input|select|textarea)\b[^>]*>`).FindAllString(markup, -1) {
		id := regexp.MustCompile(`\sid="([^"]+)"`).FindStringSubmatch(m)
		if strings.Contains(m, "aria-label=") || id != nil && strings.Contains(markup, `for="`+id[1]+`"`) {
			continue
		}
		if at := strings.Index(markup, m); strings.LastIndex(markup[:at], "<label") > strings.LastIndex(markup[:at], "</label>") {
			continue
		}
		t.Errorf("this field has no name: %s", m)
	}
}

// A new token is shown once. It lives in one variable and in the value of one field, and nowhere else.
func TestNoSecretStorage(t *testing.T) {
	_, _, scripts := dashParts(t)
	for _, bad := range []string{"console.", "document.cookie", "indexedDB", "caches.", "history.pushState", "history.replaceState", "postMessage", "sendBeacon", "window.name"} {
		if strings.Contains(scripts, bad) {
			if bad == "history.replaceState" && !strings.Contains(scripts, "shownToken+") {
				continue // takes the pairing code out of the address
			}
			t.Errorf("a script uses %s", bad)
		}
	}
	keys := []string{`'nabu.theme'`, `'nabu.lang'`, `'nabu.bg'`, `verificationKey`, `k`}
	for _, m := range regexp.MustCompile(`(?:local|session)Storage\.setItem\(([^,]+),`).FindAllStringSubmatch(scripts, -1) {
		if !slices.Contains(keys, m[1]) {
			t.Errorf("a script stores %s", m[1])
		}
	}
	if n := strings.Count(scripts, "store('"); n == 0 || n != strings.Count(scripts, "store('nabu.lang'") {
		t.Error("the shared script stores something other than the language")
	}
	lines := 0
	for _, line := range strings.Split(scripts, "\n") {
		if !strings.Contains(line, "shownToken") {
			continue
		}
		lines++
		for _, bad := range []string{"Storage", "notice(", "Error(", "dataset", "setAttribute", "location", "textContent", "fetch(", "api(", "title", "href"} {
			if strings.Contains(line, bad) {
				t.Errorf("the new token meets %s: %s", bad, strings.TrimSpace(line))
			}
		}
	}
	if lines == 0 {
		t.Error("shownToken is gone; this test looks at nothing")
	}
}

// Everything that comes from outside goes in as text.
func TestNoDynamicHTMLSinks(t *testing.T) {
	page, markup, scripts := dashParts(t)
	for _, bad := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "DOMParser", "createContextualFragment", "srcdoc", "setHTML", "eval(", "new Function", "setTimeout('", `setTimeout("`, "importScripts"} {
		if strings.Contains(scripts, bad) {
			t.Errorf("a script uses %s", bad)
		}
	}
	if m := regexp.MustCompile(`(?i)<[^>]*\son[a-z]+\s*=`).FindString(markup); m != "" {
		t.Errorf("an event handler stands in the markup: %s", m)
	}
	if m := regexp.MustCompile(`(?i)javascript:|@import|@font-face|url\(\s*["']?(?:https?:)?//|<(?:iframe|object|embed|base|link rel="stylesheet")|<script[^>]*\ssrc=|<img[^>]*\ssrc=`).FindString(page); m != "" {
		t.Errorf("the page would load or run something from elsewhere: %s", m)
	}
	// Addresses the page names are links or text for a person; it asks only its own server.
	for _, m := range regexp.MustCompile(`fetch\(([^,)]+)`).FindAllStringSubmatch(scripts, -1) {
		if !slices.Contains([]string{"endpoint", "path"}, m[1]) && !strings.HasPrefix(m[1], "'/") {
			t.Errorf("unexpected request: fetch(%s", m[1])
		}
	}
}

func TestDashboardI18nKeysCovered(t *testing.T) {
	page, _, scripts := dashParts(t)
	used, fa := uiI18n(t, "dashboard.html", page)
	delete(used, "page.title") // the same in both languages
	code := strings.Replace(scripts, uiBetween(t, "dashboard.html", scripts, "/*<nabu-i18n-fa>*/", "/*</nabu-i18n-fa>*/"), "", 1)
	english := map[string]string{}
	for _, m := range regexp.MustCompile(`\bT\((?:'([^']+)','((?:[^'\\]|\\.)*)'|"([^"]+)","([^"]*)")|\['([a-z]+\.\w+)','((?:[^'\\]|\\.)*)'`).FindAllStringSubmatch(code, -1) {
		key, text := m[1]+m[3]+m[5], m[2]+m[4]+m[6]
		if was, ok := english[key]; ok && was != text {
			t.Errorf("%s has two English texts: %q and %q", key, was, text)
		}
		english[key], used[key] = text, true
	}
	if len(used) < 400 || len(english) < 250 {
		t.Fatalf("only %d keys found, %d of them in scripts", len(used), len(english))
	}
	persian, hole := regexp.MustCompile(`[\x{0600}-\x{06FF}]`), regexp.MustCompile(`\{\w+\}`)
	holes := func(s string) string {
		h := hole.FindAllString(s, -1)
		slices.Sort(h)
		return strings.Join(slices.Compact(h), "")
	}
	for key := range used {
		if !persian.MatchString(fa[key]) {
			t.Errorf("%s has no Persian text", key)
		}
		if text, ok := english[key]; ok && holes(text) != holes(fa[key]) {
			t.Errorf("%s: the places to fill differ between %q and %q", key, text, fa[key])
		}
	}
	for key := range fa {
		if !used[key] {
			t.Errorf("%s is translated but not used", key)
		}
	}
}

// The language switch rewrites every element with data-i18n. Such an element must hold only text,
// and no script may write into it.
func TestI18nNotOnDynamicNodes(t *testing.T) {
	_, markup, scripts := dashParts(t)
	for _, m := range regexp.MustCompile(`<([a-z0-9]+)\b[^>]*\sdata-i18n="([^"]+)"[^>]*>([^<]*)<(/?)`).FindAllStringSubmatch(markup, -1) {
		if m[4] != "/" || strings.TrimSpace(m[3]) == "" {
			t.Errorf("the <%s> with %s holds more than text", m[1], m[2])
		}
	}
	for _, m := range regexp.MustCompile(`<[a-z0-9]+\b[^>]*\sdata-i18n="[^"]+"[^>]*>`).FindAllString(markup, -1) {
		id := regexp.MustCompile(`\sid="([^"]+)"`).FindStringSubmatch(m)
		if id == nil {
			continue
		}
		for _, write := range []string{"$('" + id[1] + "').textContent=", "say($('" + id[1] + "')", "$('" + id[1] + "').replaceChildren", "$('" + id[1] + "').append"} {
			if strings.Contains(scripts, write) {
				t.Errorf("#%s has data-i18n and is written by a script", id[1])
			}
		}
	}
}

func TestDashboardKeepsRequiredLiterals(t *testing.T) {
	page, markup, scripts := dashParts(t)
	for _, once := range []string{`<html lang="en">`, "<script>", `<script data-nabu="early">`, `<script data-nabu="ui">`, `<script data-nabu="i18n">`, `<script data-nabu="page">`,
		`html[data-interface=cloud] .private-only,html:not([data-interface=cloud]) .cloud-only{display:none}`,
		`class="account-add" href="/auth/nabu/login?add=1"`} {
		if n := strings.Count(page, once); n != 1 {
			t.Errorf("%s occurs %d times, want once", once, n)
		}
	}
	for _, want := range []string{`id="ssoBox"[^>]*href="/auth/nabu/login"`, `id="alternateSignIn"[^>]*href="/auth/nabu/login\?add=1"`} {
		if !regexp.MustCompile(want).MatchString(markup) {
			t.Errorf("missing: %s", want)
		}
	}
	if regexp.MustCompile(`(?i)not implemented`).MatchString(page) {
		t.Error("the page says that something is not implemented")
	}
	// What the support page sends people to.
	for _, want := range []string{`control-panel`, `mcp-panel`, `tokens`, `sessionStop`, `goalText`, `voiceBtn`, `voicePrivacy`, `billing-panel`, `history-panel`} {
		if !strings.Contains(markup, `id="`+want+`"`) {
			t.Errorf("missing: #%s", want)
		}
	}
	for _, os := range []string{"macOS", "Linux", "Android", "iPhone"} {
		if !strings.Contains(scripts, "'"+os+"'") {
			t.Errorf("%s is not named", os)
		}
	}
}

// Only a person at the computer changes the mode. The page may read it and name the command.
func TestDashboardNeverChangesTheMode(t *testing.T) {
	_, markup, scripts := dashParts(t)
	allowed := []string{"/v1/control", "/v1/control/sessions", "/v1/control/sessions/", "/v1/control/tasks", "/v1/control/tasks/", "/v1/workspace/control/tasks/"}
	for _, m := range regexp.MustCompile(`'(/v1/(?:workspace/)?control[^'?]*)`).FindAllStringSubmatch(scripts, -1) {
		if !slices.Contains(allowed, m[1]) {
			t.Errorf("unexpected route %s", m[1])
		}
	}
	if m := regexp.MustCompile(`'(?:PUT|PATCH)'`).FindString(scripts); m != "" {
		t.Errorf("the page sends %s", m)
	}
	if regexp.MustCompile(`JSON\.stringify\([^)]*unattended|api\([^)]*(?:mode|unattended)`).MatchString(scripts) {
		t.Error("the page sends a mode to the server")
	}
	if regexp.MustCompile(`<(?:option|input)[^>]*unattended`).MatchString(markup) {
		t.Error("the page offers unattended as a choice")
	}
	// Hands-free sending, reading aloud and the control right of a token are never chosen beforehand.
	for _, id := range []string{"voiceAuto", "voiceSpeak", "tokenControl"} {
		if m := regexp.MustCompile(`<input[^>]*id="` + id + `"[^>]*>`).FindString(markup); m == "" || strings.Contains(m, "checked") {
			t.Errorf("#%s must exist and be off: %s", id, m)
		}
	}
}
