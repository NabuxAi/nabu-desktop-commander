package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMCPConsoleStatus(t *testing.T) {
	admin := strings.Repeat("a", 40)
	read := strings.Repeat("b", 40)
	g := &Gateway{admin: admin}
	for _, tc := range []struct {
		name, credential, bearer string
		wantStatus int
		configured bool
	}{
		{"unauthorized", read, "", http.StatusUnauthorized, false},
		{"read token is not a dashboard login", read, read, http.StatusUnauthorized, false},
		{"missing credential", "", admin, http.StatusOK, false},
		{"admin credential reuse", admin, admin, http.StatusOK, false},
		{"configured", read, admin, http.StatusOK, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("NABU_MCP_READ_TOKEN", tc.credential)
			r := httptest.NewRequest(http.MethodGet, "/v1/mcp/status", nil)
			if tc.bearer != "" { r.Header.Set("Authorization", "Bearer "+tc.bearer) }
			w := httptest.NewRecorder()
			g.routes().ServeHTTP(w, r)
			if w.Code != tc.wantStatus { t.Fatalf("status %d, want %d", w.Code, tc.wantStatus) }
			if strings.Contains(w.Body.String(), admin) || strings.Contains(w.Body.String(), read) { t.Fatal("credential exposed") }
			if w.Code != http.StatusOK { return }
			var got struct {
				Configured bool `json:"configured"`
				OAuth bool `json:"oauth"`
				Tools []struct{ Name string `json:"name"` } `json:"tools"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil { t.Fatal(err) }
			if got.Configured != tc.configured || got.OAuth || len(got.Tools) != 1 || got.Tools[0].Name != "device_status" { t.Fatalf("unexpected status: %+v", got) }
		})
	}
}
