package main

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestWorkspaceEntryPointsAndOfflineAssets(t *testing.T) {
	for _, mode := range []string{"", "public"} {
		t.Setenv("NABU_CLOUD_MCP_MODE", mode)
		h := (&Gateway{}).routes()
		fetch := func(path string) *httptest.ResponseRecorder {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
			return w
		}
		for path, mime := range map[string]string{"/web/base.css": "text/css", "/web/landing.css": "text/css", "/web/dashboard.css": "text/css", "/web/space.woff2": "font/woff2", "/web/Vazirmatn.ttf": "font/ttf", "/web/nabu.svg": "image/svg+xml", "/web/commander.webp": "image/webp"} {
			w := fetch(path)
			if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), mime) || w.Body.Len() == 0 || w.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Fatal("asset", path, w.Code)
			}
		}
		if w := fetch("/web/main.go"); w.Code != 404 {
			t.Fatal("served non-public file")
		}
		base := "/web/base.css"
		if mode == "public" {
			base = "/?asset=base.css."
		}
		for _, path := range []string{"/", "/landing", "/connect"} {
			w := fetch(path)
			if w.Code != 200 || !strings.Contains(w.Body.String(), base) {
				t.Fatal(path, mode)
			}
			policy := w.Header().Get("Content-Security-Policy")
			for _, clause := range []string{"font-src 'self'", "img-src 'self'", "frame-ancestors 'none'", "base-uri 'none'"} {
				if !strings.Contains(policy, clause) {
					t.Fatal(path, policy)
				}
			}
		}
		target := "/"
		if mode == "public" {
			target = "/connect"
		}
		if !strings.Contains(fetch("/landing").Body.String(), `class="button primary" href="`+target+`"`) {
			t.Fatal("incorrect dashboard destination", mode)
		}
	}
}

func TestPublicSiteBehindRootOnlyProxy(t *testing.T) {
	t.Setenv("NABU_CLOUD_MCP_MODE", "public")
	h := (&Gateway{}).routes()
	fetch := func(target string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, target, nil)
		if r.URL.Path != "/" && r.URL.Path != "/connect" {
			t.Fatal("unexpected proxy path", target)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	html := ""
	for _, target := range []string{"/", "/connect?billing=upgrade"} {
		w := fetch(target)
		page := w.Body.String()
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" ||
			!strings.Contains(page, `href="/"`) || !strings.Contains(page, `href="/?view=pilot"`) ||
			strings.Contains(page, "/web/") || strings.Contains(page, `href="/landing`) || strings.Contains(page, `href="/pilot"`) {
			t.Fatal("public UI requires a blocked route or lacks cache isolation", target)
		}
		html += page
	}
	if !strings.Contains(html, `href="/#terminal-start"`) || !strings.Contains(html, `data-interface="cloud"`) {
		t.Fatal("missing terminal guide or cloud sign-in")
	}
	if w := fetch("/?view=pilot"); w.Code != 200 || w.Body.String() != pilotMobileHTML ||
		!strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatal("drawing board unavailable")
	}

	refs := regexp.MustCompile(`/\?asset=([A-Za-z0-9_.-]+)\.([a-f0-9]{16})`)
	seen := map[string]string{}
	check := func(text string) string {
		t.Helper()
		var css string
		for _, m := range refs.FindAllStringSubmatch(text, -1) {
			target, name, digest := m[0], m[1], m[2]
			w := fetch(target)
			original, ok := readWebResource(name)
			if !ok || w.Code != 200 || w.Header().Get("Content-Type") != original.kind ||
				w.Header().Get("X-Content-Type-Options") != "nosniff" ||
				!strings.Contains(w.Header().Get("Cache-Control"), "immutable") ||
				hash(w.Body.String())[:16] != digest {
				t.Fatal("invalid asset", target)
			}
			seen[name] = target
			if strings.HasSuffix(name, ".css") {
				css += w.Body.String()
			}
		}
		return css
	}
	css := check(html)
	check(css)
	for _, name := range []string{"base.css", "landing.css", "dashboard.css", "space.woff2", "Vazirmatn.ttf", "nabu.svg", "commander.webp"} {
		if seen[name] == "" {
			t.Fatal("missing embedded asset", name)
		}
	}
	base := seen["base.css"]
	for _, target := range []string{"/?asset=../main.go", "/?asset=base.css", base + "x", base + "&code=private", base + "&asset=duplicate"} {
		w := fetch(target)
		if w.Code != 404 || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("unexpected cacheable or valid alias", target)
		}
	}
	t.Setenv("NABU_CLOUD_MCP_MODE", "")
	for _, target := range []string{base, "/?view=pilot"} {
		w := fetch(target)
		if w.Body.String() != dashboardHTML || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("public routing leaked into private dashboard")
		}
	}
}
