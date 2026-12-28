package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Simulate the cloud protocol with no real requests or desktop launcher.
type linkTransport func(*http.Request) (*http.Response, error)

func (f linkTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestHeadlessVerification(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux configuration directory")
	}
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	orig := http.DefaultTransport
	defer func() { http.DefaultTransport = orig }()
	code := token()
	var registered, approved bool
	var id, key string
	http.DefaultTransport = linkTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "POST" || r.URL.Scheme+"://"+r.URL.Host != nabuOrigin {
			t.Fatalf("unexpected request %s", r.URL)
		}
		reply := `{"linked":true}`
		switch r.URL.Path {
		case "/v1/agent/register":
			id, key = r.Header.Get("X-Device-ID"), bearer(r)
			if len(key) != 64 || len(id) != 24 || registered {
				t.Fatal("missing or duplicate registration")
			}
			registered = true
			reply = `{"verify":"` + code + `"}`
		case "/v1/agent/link-status":
			if !registered || id != r.Header.Get("X-Device-ID") || key != bearer(r) {
				t.Fatal("wrong profile")
			}
			approved = true
		case "/v1/agent/link":
			if !approved || id != r.Header.Get("X-Device-ID") || key != bearer(r) {
				t.Fatal("failed to reuse device")
			}
		default:
			t.Fatalf("unexpected endpoint %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})
	for i := 0; i < 2; i++ {
		if err := connectDesktopProfile(true, []string{"--no-browser"}); err != nil {
			t.Fatal(err)
		}
	}
	if !approved {
		t.Fatal("pairing skipped confirmation")
	}
	dir := filepath.Join(root, "NabuCommander")
	if _, err := os.Stat(filepath.Join(dir, "agent-central.json")); !os.IsNotExist(err) {
		t.Fatal("changed desktop profile")
	}
	file := filepath.Join(dir, "headless", "agent-central.json")
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatal("server profile must be private")
	}
	data, err := os.ReadFile(file)
	var cfg Config
	if err != nil || json.Unmarshal(data, &cfg) != nil || cfg.DeviceID != id || cfg.Token != key || !diagnosticsEnabled(cfg) || cfg.AllowDesktopNavigation || cfg.AllowDesktop || cfg.FileRoot != "" || strings.Contains(string(data), code) {
		t.Fatal("wrong headless profile")
	}
}

func TestHeadlessFlagConflicts(t *testing.T) {
	for _, arg := range []string{"--folder-stdin", "--chrome", "--ssh-host=dev", "--ssh-deploy"} {
		if err := connectDesktopProfile(false, []string{"--no-browser", arg}); err == nil || !strings.Contains(err.Error(), "--no-browser") {
			t.Error(arg)
		}
	}
}
