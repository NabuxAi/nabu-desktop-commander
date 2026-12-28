package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"
)

// A separate, stateless web frontend can share the gateway's HTTPS origin.
// It never constructs a Gateway, reads state, or handles OAuth or API traffic.
func publicWebHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", gatewayIndex)
	mux.HandleFunc("GET /connect", dashboard)
	mux.HandleFunc("GET /landing", landing)
	mux.HandleFunc("GET /pilot", mobileBoard)
	mux.HandleFunc("GET /web/{asset}", webAsset)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		write(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Nabu-Web", "standalone")
		mux.ServeHTTP(w, r)
	})
}

func publicWeb(args []string) error {
	f := flag.NewFlagSet("public-web", flag.ContinueOnError)
	addr := f.String("listen", "127.0.0.1:8080", "frontend address behind the HTTPS reverse proxy")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return fmt.Errorf("usage: public-web [--listen ADDRESS]")
	}
	if err := os.Setenv("NABU_CLOUD_MCP_MODE", "public"); err != nil {
		return err
	}
	server := &http.Server{
		Addr: *addr, Handler: publicWebHandler(), ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second, WriteTimeout: 20 * time.Second,
		IdleTimeout: 60 * time.Second, MaxHeaderBytes: 65536,
	}
	log.Printf("Nabu public web listening on %s", *addr)
	return server.ListenAndServe()
}
