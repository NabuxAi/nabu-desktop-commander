package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPilotRoutes(t *testing.T) {
	for _, mode := range []string{"public", ""} {
		t.Setenv("NABU_CLOUD_MCP_MODE", mode)
		h := (&Gateway{}).routes()
		index := "Your devices, in one place"
		if mode == "public" {
			index = "NabuPay"
		}
		for path, want := range map[string]string{"/": index, "/landing": "#verify=", "/connect": "data-interface=\"cloud\"", "/pilot": "parseWords"} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
			if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
				t.Fatal(path, mode, w.Code)
			}
			if path == "/pilot" && (!strings.Contains(w.Header().Get("Content-Security-Policy"), "connect-src 'self'") || !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'")) {
				t.Fatal("board policy")
			}
		}
	}
	for _, text := range []string{"macOS", "Windows", "iOS", "Android", "Linux", "/pilot"} {
		if !strings.Contains(landingHTML, text) {
			t.Error(text)
		}
	}
}
func TestLinuxExecutableGrant(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.SkipNow()
	}
	file := filepath.Join(t.TempDir(), "demo")
	if err := os.WriteFile(file, []byte("sample"), 0600); err != nil {
		t.Fatal(err)
	}
	check := func(path string, want bool) {
		obj, _ := json.Marshal(panelGrant{Device: "id", Navigate: true, Apps: map[string]string{"sample": path}})
		result, err := panelConfig(Config{DeviceID: "id", Server: nabuOrigin}, obj)
		if (err == nil) != want || result.AllowExec {
			t.Fatal(path, err)
		}
	}
	check(file, false)
	if e := os.Chmod(file, 0700); e != nil {
		t.Fatal(e)
	}
	check(file, true)
	check(file+" --help", false)
	if e := os.Symlink(file, file+".link"); e != nil {
		t.Fatal(e)
	}
	check(file+".link", false)
}
