//go:build linux || darwin

package main

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestLocalBusyPort(t *testing.T) {
	// Use a kernel-assigned port so this test never interferes with a running gateway.
	busy, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	port := busy.Addr().(*net.TCPAddr).Port

	if l, err := listenLocalDashboard(port, false); !errors.Is(err, syscall.EADDRINUSE) {
		if l != nil {
			l.Close()
		}
		t.Fatal("explicit port did not report the collision", err)
	}
	l, err := listenLocalDashboard(port, true)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	addr := l.Addr().(*net.TCPAddr)
	if addr.Port == port || addr.Port == 0 || addr.IP.String() != "127.0.0.1" {
		t.Fatal("wrong fallback address", addr)
	}
	if l, err := listenLocalDashboard(65536, true); err == nil {
		l.Close()
		t.Fatal("automatic fallback masked an unrelated bind error")
	}
}

func TestLocalPrivateData(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "فرمان محلی")
	key := filepath.Join(dir, "admin.token")
	if err := localGateway([]string{"--data-dir", dir, "--show-token"}); !os.IsNotExist(err) {
		t.Fatal("show-token created or accepted an uninitialized directory", err)
	}
	lock, err := lockLocalDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if second, err := lockLocalDir(dir); err == nil {
		second.Close()
		t.Fatal("another gateway can overwrite the same state")
	}
	admin, err := loadLocalToken(key)
	if err != nil || len(admin) != 64 {
		t.Fatal("expected a generated private token", err)
	}
	if same, err := loadLocalToken(key); err != nil || same != admin {
		t.Fatal("did not preserve administrator token", err)
	}
	if err := os.Chmod(key, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadLocalToken(key); err == nil {
		t.Fatal("accepted a shared token")
	}
	if err := os.Chmod(key, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadLocalToken(key); err == nil {
		t.Fatal("accepted or replaced a damaged token")
	}
	link := filepath.Join(dir, "state.json")
	if err := os.Symlink(key, link); err != nil {
		t.Fatal(err)
	}
	if err := checkLocalPath(link, false); err == nil {
		t.Fatal("accepted linked state")
	}
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := checkLocalPath(dir, true); err == nil {
		t.Fatal("accepted a shared directory")
	}
}

func TestLocalDashboard(t *testing.T) {
	t.Setenv("NABU_CLOUD_MCP_MODE", "")
	dir := t.TempDir()
	state := filepath.Join(dir, "state.json")
	admin := token()
	for _, addr := range []string{"0.0.0.0:8787", "[::]:8787", ":8787", "example.org:80"} {
		if _, err := gatewayServer(addr, state, admin); err == nil {
			t.Fatal("accepted non-loopback address", addr)
		}
	}
	if _, err := gatewayServer("127.0.0.1:8787", state, ""); err == nil {
		t.Fatal("accepted empty credential")
	}
	req := httptest.NewRequest("GET", "/v1/devices", nil)
	w := httptest.NewRecorder()
	(&Gateway{}).routes().ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatal("unset credential matches absent bearer")
	}
	if err := os.WriteFile(state, []byte(`{"devices":{"one":{"id":"one","last_seen":"`+time.Now().UTC().Format(time.RFC3339)+`"}},"jobs":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := gatewayServer("127.0.0.1:8787", state, admin)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "/health"} {
		w := httptest.NewRecorder()
		s.Handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != http.StatusOK || w.Body.Len() == 0 || strings.Contains(w.Body.String(), admin) {
			t.Fatal("unusable page or exposed key", path)
		}
	}
	for _, key := range []string{"", token(), admin} {
		w := httptest.NewRecorder()
		req.Header.Set("Authorization", "Bearer "+key)
		s.Handler.ServeHTTP(w, req)
		if key != admin {
			if w.Code != http.StatusUnauthorized {
				t.Fatal("unauthorized device list")
			}
			continue
		}
		var devices []struct{ Online bool }
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &devices) != nil || len(devices) != 1 || devices[0].Online {
			t.Fatal("expected saved device to start offline")
		}
	}
}

func TestLocalCommandFlags(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "uninitialized")
	if err := localGateway([]string{"--help"}); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{"--port=0", "--port=65536", "--listen=:8787", "extra"} {
		if err := localGateway([]string{"--data-dir", dir, input}); err == nil {
			t.Fatal("accepted", input)
		}
	}
	t.Setenv("NABU_CLOUD_MCP_MODE", "public")
	if err := localGateway([]string{"--data-dir", dir}); err == nil {
		t.Fatal("public environment silently selected")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("invalid command changed state")
	}
}

func TestHeadlessProfileLease(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "headless")
	release, err := lockServerProfile(dir)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := lockServerProfile(dir); err == nil {
		second()
		t.Fatal("duplicate pairing allowed")
	}
	release()
	release, err = lockServerProfile(dir)
	if err != nil {
		t.Fatal(err)
	}
	release()
	if err := os.Symlink("another-profile", filepath.Join(dir, "agent-central.json.pending")); err != nil {
		t.Fatal(err)
	}
	if second, err := lockServerProfile(dir); err == nil {
		second()
		t.Fatal("linked pending credentials accepted")
	}
}
