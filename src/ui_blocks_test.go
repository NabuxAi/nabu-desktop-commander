package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// uiBlock is one shared block of src/ui. Keep the list equal to sharedBlocks in scripts/sync-ui.go.
type uiBlock struct {
	source, open, close string
	max                 int // bytes
}

var uiBlocks = map[string]uiBlock{
	"theme": {"ui/nabu-theme.css", "/*<nabu-theme v1>*/", "/*</nabu-theme>*/", 16 << 10},
	"ui":    {"ui/nabu-ui.js", "/*<nabu-ui v1>*/", "/*</nabu-ui>*/", 14 << 10},
	"early": {"ui/nabu-early.js", "/*<nabu-early v1>*/", "/*</nabu-early>*/", 600},
}

// uiRequiredPages lists the public pages that must carry the shared blocks. They load nothing and ask for nothing.
var uiRequiredPages = map[string][]string{
	"landing.html":       {"theme", "ui", "early"},
	"trust/privacy.html": {"theme"},
	"trust/terms.html":   {"theme"},
	"trust/support.html": {"theme"},
}

// uiAppPages carry the shared blocks too, but they talk to the gateway, so the rules for the public pages do not fit them.
var uiAppPages = map[string][]string{
	"dashboard.html": {"theme", "ui", "early"},
}

func uiRead(t *testing.T, file string) string {
	t.Helper()
	b, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}

// uiBetween returns what stands between two markers that must each occur exactly once.
func uiBetween(t *testing.T, name, page, open, close string) string {
	t.Helper()
	if a, b := strings.Count(page, open), strings.Count(page, close); a != 1 || b != 1 {
		t.Fatalf("%s: %s occurs %d times, %s %d times; want one each", name, open, a, close, b)
	}
	i, j := strings.Index(page, open)+len(open), strings.Index(page, close)
	if j < i {
		t.Fatalf("%s: %s stands before %s", name, close, open)
	}
	return page[i:j]
}

func TestSharedUIBlocksIdentical(t *testing.T) {
	for _, pages := range []map[string][]string{uiRequiredPages, uiAppPages} {
		for file, names := range pages {
			page := uiRead(t, file)
			for _, n := range names {
				b := uiBlocks[n]
				if uiBetween(t, file, page, b.open, b.close) != uiRead(t, b.source) {
					t.Errorf("%s differs from %s: run go run scripts/sync-ui.go from the repository root", file, b.source)
				}
			}
		}
	}
}

func TestSharedBlockBudget(t *testing.T) {
	for name, b := range uiBlocks {
		if n := len(uiRead(t, b.source)); n > b.max {
			t.Errorf("%s block has %d bytes, the limit is %d", name, n, b.max)
		}
	}
}

func TestNoForeignBrandStrings(t *testing.T) {
	const provenance = "/* Visual theme adapted from NabuxAi/NabuClean (ui/src/style.css, glass.jsx, bg.js, spring.js) @ f556d5c. Technique and tokens only. */"
	files := []string{"dashboard.html", "ui/nabu-theme.css", "ui/nabu-ui.js", "ui/nabu-early.js", "ui/README.md"}
	for f := range uiRequiredPages {
		files = append(files, f)
	}
	for _, f := range files {
		text := strings.ToLower(strings.Replace(uiRead(t, f), provenance, "", 1))
		for _, brand := range []string{"cleanmymac", "clean my mac", "macpaw", "nabuclean"} {
			if strings.Contains(text, brand) {
				t.Errorf("%s contains %q", f, brand)
			}
		}
	}
	if !strings.HasPrefix(uiRead(t, "ui/nabu-theme.css"), provenance) {
		t.Error("the theme must open with the line that says where it comes from")
	}
}

func TestTrustPagesScriptFree(t *testing.T) {
	handler := regexp.MustCompile(`(?i)<[^>]*\son[a-z]+\s*=`)
	for f := range uiRequiredPages {
		page := uiRead(t, f)
		if strings.HasPrefix(f, "trust/") {
			if strings.Contains(strings.ToLower(page), "<script") || strings.Contains(strings.ToLower(page), "javascript:") {
				t.Errorf("%s contains a script", f)
			}
			if m := handler.FindString(page); m != "" {
				t.Errorf("%s contains an event handler: %s", f, m)
			}
		}
	}
}

// A page asks for nothing but itself: no font, script, style, picture or frame from anywhere.
func TestPagesSelfContained(t *testing.T) {
	loads := regexp.MustCompile(`(?i)\ssrc\s*=|srcset\s*=|@import|@font-face|url\(|<(?:img|iframe|object|embed|video|audio|base|form)\b|<link\b[^>]*href="[^d]|\bimport\(|XMLHttpRequest|\bfetch\(|sendBeacon|new WebSocket`)
	for f := range uiRequiredPages {
		for _, m := range loads.FindAllString(uiRead(t, f), -1) {
			t.Errorf("%s would load something: %q", f, m)
		}
	}
}

func TestPagesKeepRequiredLiterals(t *testing.T) {
	control := regexp.MustCompile(`(?s)<!--control-(on|off)-->.*?<!--/control-(on|off)-->`)
	for f := range uiRequiredPages {
		page := uiRead(t, f)
		if n := strings.Count(page, `<html lang="en">`); n != 1 {
			t.Errorf(`%s: <html lang="en"> occurs %d times, want once`, f, n)
		}
		always := control.ReplaceAllString(page, "")
		want := []string{"Nabu Commander", `lang="en"`}
		if f == "landing.html" {
			want = append(want, "10,000", "$20", "NabuPay", "/connect", "#verify=", "۲۰ دلار", "۱۰٬۰۰۰",
				`<body><script>if(/^#verify=[a-f0-9]{64}$/.test(location.hash))location.replace('/connect'+location.hash);</script>`)
		} else {
			want = append(want, `<article id="en" lang="en"`, `<article id="fa" lang="fa" dir="rtl"`, `href="/#pricing"`, "info@nabuxai.com")
			if strings.Contains(page, `href="/pricing"`) {
				t.Errorf("%s links to /pricing, which does not exist", f)
			}
		}
		for _, s := range want {
			if !strings.Contains(always, s) {
				t.Errorf("%s: %q is missing outside the control blocks", f, s)
			}
		}
	}
}

// uiI18n returns the keys the markup and the scripts of a page use, and its Persian strings.
func uiI18n(t *testing.T, name, page string) (used map[string]bool, fa map[string]string) {
	t.Helper()
	used, fa = map[string]bool{"page.title": true}, map[string]string{}
	for _, m := range regexp.MustCompile(`data-i18n="([^"]+)"`).FindAllStringSubmatch(page, -1) {
		used[m[1]] = true
	}
	for _, m := range regexp.MustCompile(`data-i18n-attr="([^"]+)"`).FindAllStringSubmatch(page, -1) {
		for _, pair := range strings.Split(m[1], ";") {
			if _, key, ok := strings.Cut(pair, ":"); ok {
				used[strings.TrimSpace(key)] = true
			}
		}
	}
	for _, m := range regexp.MustCompile(`\bui\.t\('([^']+)'`).FindAllStringSubmatch(page, -1) {
		used[m[1]] = true
	}
	dict := uiBetween(t, name, page, "/*<nabu-i18n-fa>*/", "/*</nabu-i18n-fa>*/")
	for _, m := range regexp.MustCompile(`(?m)^"([^"]+)":"([^"]*)",?$`).FindAllStringSubmatch(dict, -1) {
		if _, twice := fa[m[1]]; twice {
			t.Errorf("%s: the key %s stands in the dictionary twice", name, m[1])
		}
		fa[m[1]] = m[2]
	}
	return used, fa
}

func TestI18nKeysCovered(t *testing.T) {
	persian := regexp.MustCompile(`[\x{0600}-\x{06FF}]`)
	check := func(name, page string) {
		used, fa := uiI18n(t, name, page)
		if len(used) < 60 {
			t.Fatalf("%s: only %d keys found", name, len(used))
		}
		for k := range used {
			if !persian.MatchString(fa[k]) {
				t.Errorf("%s: %s has no Persian text", name, k)
			}
		}
		for k := range fa {
			if !used[k] {
				t.Errorf("%s: %s is translated but not used", name, k)
			}
		}
	}
	page := uiRead(t, "landing.html")
	check("landing.html", page)
	check("landing without control", controlCopy(page))
	t.Setenv(envCloudControl, "1")
	check("landing with control", controlCopy(page))
}
