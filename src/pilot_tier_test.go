package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPickTier(t *testing.T) {
	cases := []struct {
		name string
		h    Hardware
		want string
	}{
		{"8 GB laptop, no GPU", Hardware{RAMGB: 8}, "online"},
		{"16 GB, CPU only", Hardware{RAMGB: 16}, "nano"},
		{"64 GB, CPU only stays nano", Hardware{RAMGB: 64}, "nano"},
		{"4 GB card", Hardware{RAMGB: 16, VRAMGB: 4}, "nano"},
		{"6 GB card", Hardware{RAMGB: 16, VRAMGB: 6}, "small"},
		{"12 GB card", Hardware{RAMGB: 32, VRAMGB: 12}, "base"},
		{"24 GB card", Hardware{RAMGB: 64, VRAMGB: 24}, "large"},
		{"MacBook Air 8 GB", Hardware{RAMGB: 8, Unified: true}, "nano"},
		{"Mac 16 GB", Hardware{RAMGB: 16, Unified: true}, "base"},
		{"Mac 48 GB", Hardware{RAMGB: 48, Unified: true}, "large"},
		{"unreadable hardware", Hardware{}, "online"},
	}
	for _, c := range cases {
		if got := pickTier(c.h).Name; got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

func TestRouteTier(t *testing.T) {
	nano := pickTier(Hardware{RAMGB: 16})
	if r, e := routeTier(nano, 0, true); e != nil || r.Name != "nano" {
		t.Fatalf("local first: %v %v", r, e)
	}
	if r, _ := routeTier(nano, pilotEscalateAfter, true); r.Name != "online" {
		t.Fatalf("expected escalation, got %s", r.Name)
	}
	if r, _ := routeTier(nano, 99, false); r.Name != "nano" {
		t.Fatalf("offline must stay local, got %s", r.Name)
	}
	if _, e := routeTier(pilotOnline, 0, false); e == nil {
		t.Fatal("expected an error when nothing can run")
	}
}

func TestProbeParsers(t *testing.T) {
	if g := parseMemKB("MemTotal:       16777216 kB\nMemFree: 1 kB\n"); g != 16 {
		t.Fatalf("meminfo: %v", g)
	}
	if g := parseMaxMiB("8192\n24576\n"); g != 24 {
		t.Fatalf("nvidia-smi: %v", g)
	}
	if g := parseMaxMiB(""); g != 0 {
		t.Fatalf("empty nvidia-smi: %v", g)
	}
}

func TestParseAction(t *testing.T) {
	good := []string{
		`{"action":"click","x":512,"y":300}`,
		"Sure.\n```json\n{\"action\":\"type\",\"text\":\"brace } and \\\"quote\\\"\"}\n```",
		`{"action":"key","keys":["ctrl","l"]}`,
		`{"action":"scroll","x":500,"y":500,"dy":-3}`,
		`{"action":"drag","x":0,"y":0,"x2":1000,"y2":1000}`,
		`{"action":"open_app","name":"Firefox"}`,
		`{"action":"open_url","url":"https://example.com/a?b=1"}`,
		`{"action":"shell","argv":["git","status"]}`,
		`{"action":"wait","ms":500}`,
		`{"action":"done","text":"opened the browser"}`,
	}
	for _, s := range good {
		if _, e := parseAction(s); e != nil {
			t.Errorf("rejected %s: %v", s, e)
		}
	}
	bad := []string{
		``, `no json here`, `{"action":"click","x":512}`, `{"action":"click","x":1001,"y":0}`,
		`{"action":"click","x":1,"y":1,"button":"side"}`, `{"action":"scroll","x":1,"y":1}`,
		`{"action":"open_url","url":"file:///etc/passwd"}`, `{"action":"open_url","url":"javascript:alert(1)"}`,
		`{"action":"open_app","name":"/bin/sh"}`, `{"action":"shell","argv":[]}`,
		`{"action":"wait","ms":999999}`, `{"action":"format_disk"}`,
		`{"action":"click","x":1,"y":1,"sudo":true}`, `{"action":"type","text":"x"`,
	}
	for _, s := range bad {
		if _, e := parseAction(s); e == nil {
			t.Errorf("accepted %s", s)
		}
	}
	a, _ := parseAction(`{"action":"click","x":1000,"y":0}`)
	if a.Button != "left" || a.Count != 1 || toPixel(*a.X, 1920) != 1919 || toPixel(*a.Y, 1080) != 0 {
		t.Fatalf("defaults or pixel mapping wrong: %+v", a)
	}
}

func TestRecordStep(t *testing.T) {
	dir := t.TempDir()
	png := []byte("not really a png")
	a, _ := parseAction(`{"action":"done","text":"ok"}`)
	for i := 1; i <= 2; i++ {
		if e := recordStep(dir, PilotLogStep{Task: "t", Step: i, Action: &a}, png); e != nil {
			t.Fatal(e)
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, "steps.jsonl"))
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	shots, _ := os.ReadDir(filepath.Join(dir, "screens"))
	if len(lines) != 2 || len(shots) != 1 {
		t.Fatalf("lines %d, screenshots %d", len(lines), len(shots))
	}
	var s PilotLogStep
	if e := json.Unmarshal([]byte(lines[1]), &s); e != nil || s.Step != 2 || s.Screen+".png" != shots[0].Name() {
		t.Fatalf("bad step %+v: %v", s, e)
	}
}

func TestAskPilot(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer k" || !strings.Contains(string(b), "data:image/png;base64,") || !strings.Contains(string(b), `"model":"nabu-vision"`) {
			w.WriteHeader(400)
			return
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"{\"action\":\"open_url\",\"url\":\"https://example.com\"}"}}]}`))
	}))
	defer s.Close()
	out, e := askPilot(context.Background(), pilotEndpoint{URL: s.URL + "/", Key: "k", Model: "nabu-vision"}, "open example.com", []string{"click 1,1"}, nil, []byte{1, 2, 3})
	if e != nil {
		t.Fatal(e)
	}
	if a, e := parseAction(out); e != nil || a.Kind != "open_url" {
		t.Fatalf("%+v %v", a, e)
	}
	if _, e := askPilot(context.Background(), pilotEndpoint{URL: s.URL, Model: "other"}, "x", nil, nil, nil); e == nil {
		t.Fatal("expected an error on a non-200 answer")
	}
}
