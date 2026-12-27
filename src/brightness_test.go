package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestBrightnessTargets(t *testing.T) {
	for path, want := range map[string]brightnessRequest{
		"status": {0, -1}, "both 0": {0, 0}, "1 25": {1, 25}, "2 100": {2, 100},
	} {
		got, err := parseBrightness(path)
		if err != nil || got != want {
			t.Errorf("%q => %+v %v", path, got, err)
		}
	}
	for _, path := range []string{"", "both", "3 0", "both -1", "2 101", "1 +5", "2 5.2", "status 0", "both  0", "both 0\n", "1 0;calc", "both 0 extra"} {
		if validateDesktopTarget(brightnessOp, path) == nil {
			t.Errorf("accepted %q", path)
		}
	}
}

type mockDisplay struct {
	level         lightRange
	reads, writes int
	fail, ignore  bool
}

func (d *mockDisplay) display() physicalDisplay {
	return physicalDisplay{
		read: func() (lightRange, bool) { d.reads++; return d.level, true },
		set: func(n uint32) bool {
			d.writes++
			if !d.ignore && !d.fail {
				d.level.current = n
			}
			return !d.fail
		},
	}
}

func TestBrightnessPairAndSingle(t *testing.T) {
	a, b := &mockDisplay{level: lightRange{0, 48, 100}}, &mockDisplay{level: lightRange{10, 60, 210}}
	screens := []physicalDisplay{a.display(), b.display()}
	apply := func(path string) []brightnessReading {
		t.Helper()
		cmd, e := parseBrightness(path)
		if e != nil {
			t.Fatal(e)
		}
		result := measureDisplays(context.Background(), cmd, screens)
		var rows []brightnessReading
		if result.ExitCode != 0 || json.Unmarshal([]byte(result.Stdout), &rows) != nil {
			t.Fatal(result)
		}
		for _, row := range rows {
			if !row.Verified {
				t.Fatal(row)
			}
		}
		return rows
	}
	status := apply("status")
	if len(status) != 2 || *status[1].Percent != 25 || a.writes+b.writes != 0 {
		t.Fatal("read changed a display")
	}
	rows := apply("both 0")
	if *rows[0].Percent != 0 || *rows[1].Percent != 0 || *rows[1].Raw != 10 || a.reads != 3 || b.reads != 3 {
		t.Fatal("zero or readback failed")
	}
	apply("both 0")
	if a.writes != 1 || b.writes != 1 {
		t.Fatal("repeated hardware write")
	}
	one := apply("2 75")
	if len(one) != 1 || one[0].Monitor != 2 || a.level.current != 0 || b.level.current != 160 || a.reads != 4 {
		t.Fatal("wrong monitor")
	}
}

func TestBrightnessUnverified(t *testing.T) {
	good := &mockDisplay{level: lightRange{0, 70, 100}}
	bad := &mockDisplay{level: lightRange{0, 30, 100}, ignore: true}
	result := measureDisplays(context.Background(), brightnessRequest{0, 0}, []physicalDisplay{good.display(), bad.display()})
	var rows []brightnessReading
	if result.ExitCode == 0 || json.Unmarshal([]byte(result.Stdout), &rows) != nil || len(rows) != 2 || !rows[0].Verified || rows[1].Verified || *rows[1].Percent != 30 || bad.writes != 1 {
		t.Fatal(result)
	}
	bad.fail = true
	if adjustDisplay(context.Background(), 1, bad.display(), 0).Verified {
		t.Fatal("write error accepted")
	}
	bad.level = lightRange{20, 5, 50}
	bad.writes = 0
	if adjustDisplay(context.Background(), 1, bad.display(), 0).Verified || bad.writes != 0 {
		t.Fatal("wrote with invalid range")
	}
}

func TestBrightnessTopologyAndCancellation(t *testing.T) {
	a := &mockDisplay{level: lightRange{0, 48, 100}}
	for _, n := range []int{0, 1, 3} {
		result := measureDisplays(context.Background(), brightnessRequest{0, 0}, []physicalDisplay{a.display(), a.display(), a.display()}[:n])
		if result.ExitCode == 0 || a.writes != 0 {
			t.Fatal("ambiguous topology changed")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if adjustDisplay(ctx, 1, a.display(), 0).Verified || a.writes != 0 {
		t.Fatal("cancelled request changed monitor")
	}
	if adjustDisplay(context.Background(), 1, physicalDisplay{}, 0).Verified {
		t.Fatal("unreadable monitor reported success")
	}
}

func TestBrightnessPanelOptIn(t *testing.T) {
	base := Config{Server: nabuOrigin, DeviceID: "pc", AllowRemoteBrightness: true, AllowExec: true}
	for _, on := range []bool{false, true} {
		c, e := panelConfig(base, []byte(fmt.Sprintf(`{"device":"pc","brightness":%t}`, on)))
		if e != nil || c.AllowRemoteBrightness != (on && runtime.GOOS == "windows") || c.AllowExec || c.AllowDesktopNavigation {
			t.Fatal("bad session grant", e)
		}
	}
	j := &Job{Operation: brightnessOp, Owner: "a", DeviceID: "pc", Status: "running", Path: "both 0", Created: time.Now()}
	if execute(context.Background(), j, Config{DeviceID: "pc", AllowExec: true, AllowDesktopNavigation: true}).ExitCode == 0 {
		t.Fatal("unrelated grant changed brightness")
	}
}

func TestBrightnessPublicLifecycle(t *testing.T) {
	now := time.Now().UTC()
	key := token()
	d := &Device{ID: "pc", OS: "windows", Owner: "owner", LastSeen: now, TokenHash: hash(key)}
	g := &Gateway{state: State{Devices: map[string]*Device{d.ID: d}, Jobs: map[string]*Job{}}, path: filepath.Join(t.TempDir(), "state.json"), notify: make(chan struct{})}
	schema, _ := json.Marshal(publicCloudTools())
	if !strings.Contains(string(schema), `"brightness"`) {
		t.Fatal("missing discovery")
	}
	call := func(who, name, args string, wantError bool) string {
		t.Helper()
		params := json.RawMessage(`{"name":"` + name + `","arguments":` + args + `}`)
		r := g.publicCloudCall(httptest.NewRequest("POST", "/mcp", nil), who, params).(map[string]any)
		text := r["content"].([]map[string]string)[0]["text"]
		if r["isError"] != wantError {
			t.Fatal(text)
		}
		return text
	}
	const args = `{"device_id":"pc","operation":"brightness","path":"both 0"}`
	call("owner", "desktop_action", args, true)
	d.DesktopActions = []string{brightnessOp}
	call("stranger", "desktop_action", args, true)
	call("owner", "desktop_action", strings.Replace(args, "both 0", "both 101", 1), true)
	d.OS = "darwin"
	call("owner", "desktop_action", args, true)
	d.OS = "windows"
	data := call("owner", "desktop_action", args, false)
	var j Job
	if json.Unmarshal([]byte(data), &j) != nil || !brightnessDispatchAllowed(d, &j) {
		t.Fatal(data)
	}
	j.Created = now.Add(-2 * time.Minute)
	if brightnessDispatchAllowed(d, &j) {
		t.Fatal("expired command dispatched")
	}
	j.Created = now
	d.DesktopActions = nil
	if brightnessDispatchAllowed(d, &j) {
		t.Fatal("revoked capability")
	}
	d.DesktopActions = []string{brightnessOp}
	agent := func(path, body string) string {
		t.Helper()
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+key)
		r.Header.Set("X-Device-ID", "pc")
		w := httptest.NewRecorder()
		g.routes().ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	if json.Unmarshal([]byte(agent("/v1/agent/poll", "")), &j) != nil || j.Status != "running" || j.Operation != brightnessOp {
		t.Fatal(j)
	}
	a, b := &mockDisplay{level: lightRange{0, 60, 100}}, &mockDisplay{level: lightRange{0, 40, 100}}
	cmd, _ := parseBrightness(j.Path)
	result := measureDisplays(context.Background(), cmd, []physicalDisplay{a.display(), b.display()})
	raw, _ := json.Marshal(result)
	agent("/v1/agent/result/"+j.ID, string(raw))
	id := `{"id":"` + j.ID + `"}`
	call("stranger", "request_result", id, true)
	data = call("owner", "request_result", id, false)
	if json.Unmarshal([]byte(data), &j) != nil || j.Status != "completed" || j.Result == nil || j.Result.Stdout != result.Stdout {
		t.Fatal(data)
	}
}
