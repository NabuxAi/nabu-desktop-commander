package main

import (
	"encoding/json"
	"image"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// The production state file has exactly the keys devices, jobs and monthly_usage. It must load, and a
// gateway that holds no token and no session must write it back without any new key (section 2).
func TestW0StateFileShape(t *testing.T) {
	old := `{"devices":{"d":{"id":"d","name":"n","token_hash":"h","exec_enabled":true,"file_enabled":false,"owner":"u"}},` +
		`"jobs":{"j":{"id":"j","device_id":"d","operation":"open_url","status":"done"}},` +
		`"monthly_usage":{"u":{"month":"2026-12","used":3}}}`
	var s State
	if e := json.Unmarshal([]byte(old), &s); e != nil {
		t.Fatal(e)
	}
	if s.AccessTokens != nil || s.ControlSessions != nil || s.ControlUsage != nil || s.Devices["d"].Control != nil {
		t.Fatal("an old file must leave the new fields nil")
	}
	if !s.Devices["d"].ExecEnabled || s.Jobs["j"].Status != "done" || s.MonthlyUsage["u"].Used != 3 {
		t.Fatal("an old file lost a value while loading")
	}
	b, e := json.Marshal(s)
	if e != nil {
		t.Fatal(e)
	}
	var keys map[string]json.RawMessage
	if e = json.Unmarshal(b, &keys); e != nil {
		t.Fatal(e)
	}
	if len(keys) != 3 || keys["devices"] == nil || keys["jobs"] == nil || keys["monthly_usage"] == nil {
		t.Fatalf("top-level keys of an old state changed: %s", b)
	}
	for _, word := range []string{`"control"`, "access_tokens", "control_sessions", "control_usage"} {
		if strings.Contains(string(b), word) {
			t.Errorf("%s written for a state that has no token and no session", word)
		}
	}
}

// Wave-0 acceptance: the contract compiles, stays inert, and the hooks tolerate a bare Gateway.
func TestW0ContractInert(t *testing.T) {
	t.Setenv(envCloudControl, "")
	g := &Gateway{}
	if controlTools() != nil || controlEnabled() || nabuGateEnabled() {
		t.Fatal("control must be off by default")
	}
	if _, handled := g.controlCall(httptest.NewRequest("POST", "/mcp", nil), "u", nil); handled {
		t.Fatal("stub handled a call")
	}
	d := &Device{ID: "d"}
	if !g.controlDispatchAllowed(d, &Job{Operation: "open_url"}) || g.controlDispatchAllowed(d, &Job{Operation: opControlStep}) {
		t.Fatal("dispatch term wrong")
	}
	if f, e := g.prepareControlResult(&Job{Operation: "exec"}, &Result{}); f != nil || e != nil {
		t.Fatal("non-control result touched")
	}
	g.finishControlJob(&Job{}, nil)
	g.mcpStateLoaded()
	g.controlStateLoaded()
	if g.hub() == nil || g.routes() == nil {
		t.Fatal("nil hub or routes")
	}
	if r := executeControl(t.Context(), &Job{Operation: opControlStep}, Config{}); r.ExitCode != 2 || r.Error != "unsupported" {
		t.Fatalf("stub result %+v", r)
	}
	// The legacy pair is tested directly, not through the factory variables: W1-native replaces the
	// factories in init(), and this test must keep passing on a computer that has a real adapter.
	if p := (legacyControlDesktop{}).Probe(t.Context()); len(p.Caps) != 0 || p.Reason == "" {
		t.Fatal("legacy adapter must be fail-closed")
	}
	if ind, _, _ := (legacyControlUI{}).Available(); ind || (legacyControlUI{}).Show(ControlBanner{}) == nil {
		t.Fatal("legacy UI must report no indicator and refuse to show one")
	}
}
func TestW0ValidateControlStep(t *testing.T) {
	n := func(v int) *int { return &v }
	type step = ControlStepRequest
	check := func(deviceOS string, q step, want bool) {
		t.Helper()
		q.SessionID, q.DeviceID = "s", "d"
		if e := validateControlStep(deviceOS, &q); (e == nil) != want {
			t.Errorf("%s %+v: accepted=%v, want %v (%v)", deviceOS, q, e == nil, want, e)
		}
	}
	for _, q := range []step{{Kind: "screenshot"}, {Kind: "screenshot", Display: n(1), Detail: "high"}, {Kind: "click", X: n(0), Y: n(10)},
		{Kind: "drag", X: n(1), Y: n(2), ToX: n(3), ToY: n(4), MS: 500}, {Kind: "scroll", X: n(1), Y: n(2), Direction: "down", Amount: 3},
		{Kind: "type", Text: "سلام دنیا ۱۲۳\n"}, {Kind: "key", Keys: "ctrl+c"}, {Kind: "key", Keys: "cmd"}, {Kind: "wait", MS: 50}} {
		check("windows", q, true)
	}
	for _, q := range []step{{Kind: "tap", X: n(1), Y: n(1)}, {Kind: "click", X: n(1)}, {Kind: "click", X: n(1), Y: n(1), Text: "x"},
		{Kind: "click", X: n(1), Y: n(1), Display: n(1)}, {Kind: "type", Text: "a", X: n(1)}, {Kind: "type", Text: "a\x00b"},
		{Kind: "type", Text: strings.Repeat("a", controlTextMax+1)}, {Kind: "type"}, {Kind: "key", Keys: "ctrl+nosuchkey"},
		{Kind: "key", Keys: "a", Text: "b"}, {Kind: "wait", MS: 10}, {Kind: "wait"}, {Kind: "scroll", X: n(1), Y: n(1), Direction: "sideways"},
		{Kind: "screenshot", X: n(1)}, {Kind: "screenshot", Detail: "ultra"}, {Kind: "drag", X: n(1), Y: n(2), ToX: n(3), ToY: n(4), MS: 5000},
		{Kind: "click", X: n(-1), Y: n(1)}, {Kind: "run"}, {}} {
		check("windows", q, false)
	}
	check("android", step{Kind: "tap", X: n(5), Y: n(6)}, true)
	check("ios", step{Kind: "open_app", App: "settings"}, true)
	check("android", step{Kind: "swipe", X: n(1), Y: n(2), ToX: n(3), ToY: n(4)}, true)
	check("android", step{Kind: "click", X: n(5), Y: n(6)}, false)
	check("ios", step{Kind: "type", Text: strings.Repeat("a", controlPhoneTextMax+1)}, false)
	if e := validateControlStep("windows", &step{Kind: "screenshot"}); e == nil {
		t.Error("a step without session and device was accepted")
	}
	if got := controlCleanText("  a\nb\u202ec\x00  ", 3); got != "a b" {
		t.Errorf("controlCleanText: %q", got)
	}
	if got := controlCleanText("Tidy the \u202edesktop\r\n", 200); got != "Tidy the desktop" {
		t.Errorf("controlCleanText: %q", got)
	}
}
func TestW0PointFrameCopy(t *testing.T) {
	d := ControlDisplay{X: -1920, Y: 0, W: 1920, H: 1080} // a monitor left of the primary one
	if x, y, e := controlPoint(0, 0, 1280, 720, d); e != nil || x != -1920 || y != 0 {
		t.Fatal(x, y, e)
	}
	if x, y, e := controlPoint(1279, 719, 1280, 720, d); e != nil || x != -1 || y != 1079 {
		t.Fatal(x, y, e)
	}
	if _, _, e := controlPoint(1280, 0, 1280, 720, d); e == nil {
		t.Fatal("a point outside the screenshot was accepted")
	}
	src := image.NewRGBA(image.Rect(0, 0, 3840, 2160))
	for i := 0; i < len(src.Pix); i += 4 {
		src.Pix[i], src.Pix[i+1], src.Pix[i+2], src.Pix[i+3] = uint8(i), uint8(i>>8), uint8(i>>16), 255
	}
	if b, w, h, e := encodeControlFrame(src, ""); e != nil || w != 1280 || h != 720 || len(b) > controlBytesNormal || len(b) < 100 {
		t.Fatal(w, h, len(b), e)
	}
	if s := controlScale(image.NewGray(image.Rect(10, 10, 110, 60)), 50); s.Rect.Dx() != 50 || s.Rect.Dy() != 25 {
		t.Fatal(s.Rect)
	}
	page := "a<!--control-on-->ON<!--/control-on-->b<!--control-off-->OFF<!--/control-off-->c"
	if got := controlCopy(page); got != "abOFFc" {
		t.Fatal(got)
	}
	t.Setenv(envCloudControl, "1")
	if got := controlCopy(page); got != "aONbc" {
		t.Fatal(got)
	}
}

// The hook lines of CONTRACTS.md section 3 must survive every later rewrite of these files.
func TestW0HooksPresent(t *testing.T) {
	for file, hooks := range map[string][]string{
		"main.go":             {"g.mcpAuthRoutes(m)", "g.controlRoutes(m)", "g.controlDispatchAllowed(d,j)", "g.prepareControlResult(j, &in)", "g.finishControlJob(j, controlFrame)", "g.mcpStateLoaded()", "g.controlStateLoaded()", "executeControl(ctx, j, cfg)", "startControlRuntime(ctx, *path, cfg, c)", "controlRuntimeKey{}", "controlCLI(os.Args[2:])"},
		"public_cloud_mcp.go": {"controlTools()...", "g.controlCall(r, owner, params)", "publicDesktopOperation(a.Operation)", "publicDesktopOperation(j.Operation)"},
		"cloud_mcp.go":        {"g.withMobileSnapshot(j,"},
		"features.go":         {"pageHeaders(w, cspDashboard, permDashboard)"},
		"billing.go":          {"pageHeaders(w, cspLanding, permStatic)", "controlCopy(landingHTML)"},
		"trust.go":            {"pageHeaders(w, cspTrust, permStatic)", "controlCopy(string(b))"},
	} {
		b, e := os.ReadFile(file)
		if e != nil {
			t.Fatal(e)
		}
		for _, h := range hooks {
			if !strings.Contains(string(b), h) {
				t.Errorf("%s: hook %q is missing", file, h)
			}
		}
	}
}
