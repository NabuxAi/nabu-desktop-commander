package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const accessListen = "127.0.0.1:49686"

// Supplied at build time for one owner-private Nabu site. Never accept a host from a link.
var accessOrigin string
var accessDefault = "connect"

type accessGrant struct {
	Origin  string `json:"origin"`
	Account string `json:"account"`
	Version int    `json:"version"`
}
type accessEnvelope struct {
	Account string        `json:"account"`
	ID      string        `json:"id,omitempty"`
	Request accessRequest `json:"request,omitempty"`
}
type accessBridge struct {
	origin, key, grantFile, host string
	local                        localAccess
	approve                      func(string) bool
	cancel                       context.CancelFunc
	mu                           sync.Mutex
	owner                        string
	stopped                      bool
	used                         map[string]time.Time
}

func (b *accessBridge) authorize(account string) bool {
	if len(account) != 64 || strings.Trim(account, "0123456789abcdef") != "" {
		return false
	}
	expected := accessGrant{b.origin, account, 1}
	raw, err := os.ReadFile(b.grantFile)
	if err == nil {
		var old accessGrant
		if pilotDecode(raw, &old) != nil || old != expected {
			return false
		}
	} else if os.IsNotExist(err) {
		if !b.approve(account) {
			return false
		}
		data, err := json.Marshal(expected)
		if err != nil {
			return false
		}
		f, err := os.OpenFile(b.grantFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return false
		}
		_, e := f.Write(data)
		if f.Close() != nil || e != nil {
			os.Remove(b.grantFile)
			return false
		}
	} else {
		return false
	}
	b.owner = account
	return true
}
func (b *accessBridge) active(account string) bool {
	if b.stopped || b.owner == "" || account != b.owner {
		return false
	}
	raw, e := os.ReadFile(b.grantFile)
	var g accessGrant
	return e == nil && pilotDecode(raw, &g) == nil && g == (accessGrant{b.origin, b.owner, 1})
}
func (b *accessBridge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if b.origin == "" || r.Host != accessListen || r.Header.Get("Origin") != b.origin || r.URL.RawQuery != "" {
		http.Error(w, "denied", 403)
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", b.origin)
	w.Header().Set("Vary", "Origin")
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Methods", "POST")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Nabu-Session")
		w.Header().Set("Access-Control-Allow-Private-Network", "true")
		w.Header().Set("Access-Control-Max-Age", "300")
		w.WriteHeader(204)
		return
	}
	if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || len(b.key) != 64 || !equal(r.Header.Get("X-Nabu-Session"), b.key) {
		http.Error(w, "denied", 403)
		return
	}
	body, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 450000))
	var env accessEnvelope
	if e != nil || pilotDecode(body, &env) != nil {
		http.Error(w, "invalid request", 400)
		return
	}
	if !b.mu.TryLock() {
		http.Error(w, "busy", 409)
		return
	}
	defer b.mu.Unlock()
	if b.stopped {
		http.Error(w, "stopped", 403)
		return
	}
	if r.URL.Path == "/connect" {
		if !b.authorize(env.Account) {
			http.Error(w, "approval required", 403)
			return
		}
		write(w, 200, b.local.perform(r.Context(), accessRequest{Op: "status"}))
		return
	}
	if !b.active(env.Account) {
		http.Error(w, "revoked", 403)
		return
	}
	switch r.URL.Path {
	case "/stop", "/revoke":
		if r.URL.Path == "/revoke" {
			if e := os.Remove(b.grantFile); e != nil && !os.IsNotExist(e) {
				http.Error(w, "cannot revoke", 500)
				return
			}
		}
		b.stopped = true
		write(w, 200, accessOutput{"stopped": true})
		b.cancel()
	case "/run":
		if len(env.ID) < 16 || len(env.ID) > 72 || strings.Trim(env.ID, "0123456789abcdef-") != "" {
			http.Error(w, "invalid id", 400)
			return
		}
		now := time.Now()
		for id, at := range b.used {
			if now.Sub(at) > 3*time.Minute {
				delete(b.used, id)
			}
		}
		if _, exists := b.used[env.ID]; exists {
			http.Error(w, "request already executed", 409)
			return
		}
		b.used[env.ID] = now
		ctx, stop := accessDeadline(r.Context())
		defer stop()
		fmt.Printf("%s   %s\n", now.Format("15:04:05"), accessLabel(env.Request.Op))
		output := b.local.perform(ctx, env.Request)
		if !b.active(env.Account) {
			http.Error(w, "revoked", 403)
			return
		}
		write(w, 200, output)
	default:
		http.Error(w, "unknown request", 404)
	}
}
func accessLabel(op string) string {
	switch op {
	case "status", "downloads", "list", "search", "read", "create", "edit", "move", "folder", "mkdir", "screen", "input", "url", "app", "mute", "sound", "volume", "diagnostic":
		return op
	}
	return "unrecognized"
}

func installAccessFile(from, dest string) error {
	a, e := os.Stat(from)
	if e != nil {
		return e
	}
	if s, e := os.Stat(dest); e == nil && os.SameFile(a, s) {
		return nil
	}
	in, e := os.Open(from)
	if e != nil {
		return e
	}
	defer in.Close()
	tmp, e := os.CreateTemp(filepath.Dir(dest), "access-install-*.tmp")
	if e != nil {
		return e
	}
	name := tmp.Name()
	defer os.Remove(name)
	n, e := io.Copy(tmp, io.LimitReader(in, 40<<20))
	if e == nil {
		e = tmp.Sync()
	}
	ce := tmp.Close()
	if ce != nil || e != nil || a.Size() != n || n == 0 {
		return errors.New("copy failed")
	}
	if err := os.Chmod(name, 0700); err != nil {
		return err
	}
	return os.Rename(name, dest)
}

func serveAccess(ctx context.Context, b *accessBridge, open func(string) error) error {
	srv := &http.Server{Handler: b, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 100 * time.Second, IdleTimeout: 12 * time.Second, MaxHeaderBytes: 8192}
	ln, err := net.Listen("tcp4", accessListen)
	if err != nil {
		return errors.New("Nabu Access already running or loopback port unavailable")
	}
	defer ln.Close()
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	defer srv.Close()
	if e := open(b.origin + "/#nabu=" + b.key); e != nil {
		return errors.New("could not open the private Nabu page")
	}
	select {
	case <-ctx.Done():
		stop, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		return srv.Shutdown(stop)
	case err := <-done:
		return err
	}
}
