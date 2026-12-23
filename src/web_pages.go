package main

import (
	"net/http"
	"strings"
)

// Created in wave 0, owned by W1-pages-theme afterwards.
const cspDashboard = "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'"
const cspLanding = "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src data:; base-uri 'none'; frame-ancestors 'none'; form-action 'none'"
const cspTrust = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; frame-ancestors 'none'; form-action 'none'"
const permDashboard = "microphone=(self), camera=(), geolocation=(), display-capture=(), payment=(), usb=(), clipboard-read=()"
const permStatic = "microphone=(), camera=(), geolocation=(), display-capture=(), payment=(), usb=(), clipboard-read=()"

// pageHeaders sets the headers every HTML page of the gateway carries.
func pageHeaders(w http.ResponseWriter, csp, permissions string) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", csp)
	h.Set("Permissions-Policy", permissions)
	h.Set("X-Content-Type-Options", "nosniff")
}
func pageControlEnabled() bool { return controlEnabled() }

// controlCopy keeps the text between <!--control-on--> and <!--/control-on--> only while control is
// enabled on this server, and the text between the control-off markers only while it is not.
// No marker reaches the client.
func controlCopy(page string) string {
	drop, keep := "control-on", "control-off"
	if pageControlEnabled() {
		drop, keep = keep, drop
	}
	open, shut := "<!--"+drop+"-->", "<!--/"+drop+"-->"
	for {
		i := strings.Index(page, open)
		if i < 0 {
			break
		}
		j := strings.Index(page[i:], shut)
		if j < 0 {
			break
		}
		page = page[:i] + page[i+j+len(shut):]
	}
	return strings.NewReplacer("<!--"+keep+"-->", "", "<!--/"+keep+"-->", "").Replace(page)
}
