package main

import (
	_ "embed"
	"io"
	"net/http"
	"os"
)

//go:embed pilot_mobile.html
var pilotMobileHTML string

func gatewayIndex(w http.ResponseWriter, r *http.Request) {
	if os.Getenv("NABU_CLOUD_MCP_MODE") == "public" {
		switch {
		case r.URL.RawQuery == "view=mac":
			macSetup(w, r)
		case r.URL.RawQuery == "download=mac-assist":
			macBundle(w, r)
		case r.URL.RawQuery == "view=pilot":
			mobileBoard(w, r)
		case r.URL.Query().Has("asset"):
			hostedAsset(w, r)
		default:
			landing(w, r)
		}
		return
	}
	dashboard(w, r)
}

func mobileBoard(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Permissions-Policy", "microphone=(self), camera=(), geolocation=()")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src blob: data:; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	io.WriteString(w, pilotMobileHTML)
}
