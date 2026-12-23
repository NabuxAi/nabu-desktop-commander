package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func localTestServer(tools ...localTool) (io.WriteCloser, *bufio.Scanner, chan error) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan error, 1)
	s := &localServer{tools: tools}
	go func() { done <- s.serve(context.Background(), inR, outW); outW.Close() }()
	scan := bufio.NewScanner(outR)
	scan.Buffer(make([]byte, 65536), 32<<20)
	return inW, scan, done
}

func localNext(t *testing.T, scan *bufio.Scanner) map[string]any {
	t.Helper()
	if !scan.Scan() {
		t.Fatal("the server closed the stream")
	}
	var m map[string]any
	if e := json.Unmarshal(scan.Bytes(), &m); e != nil {
		t.Fatal(e)
	}
	return m
}

func TestLocalServerProtocol(t *testing.T) {
	started := make(chan struct{})
	slow := localTool{Name: "slow", Schema: localObject(nil, map[string]any{}), Run: func(ctx context.Context, _ json.RawMessage) ([]localPart, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	in, out, done := localTestServer(slow)
	send := func(s string) { fmt.Fprintln(in, s) }
	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`)
	if r := localNext(t, out)["result"].(map[string]any); r["protocolVersion"] != "2025-06-18" || r["instructions"] == "" {
		t.Fatal(r)
	}
	send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	send(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if r := localNext(t, out)["result"].(map[string]any); len(r["tools"].([]any)) != 1 {
		t.Fatal(r)
	}
	// A running tool must not block a ping, and a cancel must reach it.
	send(`{"jsonrpc":"2.0","id":"a","method":"tools/call","params":{"name":"slow"}}`)
	<-started
	send(`{"jsonrpc":"2.0","id":3,"method":"ping"}`)
	if r := localNext(t, out); r["id"] != float64(3) {
		t.Fatal(r)
	}
	send(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"a"}}`)
	if r := localNext(t, out); r["id"] != "a" || r["result"].(map[string]any)["isError"] != true {
		t.Fatal(r)
	}
	send(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"missing"}}`)
	if r := localNext(t, out); r["result"].(map[string]any)["isError"] != true {
		t.Fatal(r)
	}
	send(`{"jsonrpc":"2.0","id":5,"method":"nope"}`)
	if r := localNext(t, out); r["error"] == nil {
		t.Fatal(r)
	}
	in.Close()
	select {
	case e := <-done:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the server did not stop when its input closed")
	}
}

func TestLocalToolSchemas(t *testing.T) {
	seen := map[string]bool{}
	for _, tool := range append((&localWeb{}).tools(), (&localAndroid{}).tools()...) {
		if seen[tool.Name] || tool.Description == "" || tool.Run == nil {
			t.Fatal("bad tool ", tool.Name)
		}
		seen[tool.Name] = true
		props := tool.Schema["properties"].(map[string]any)
		for _, r := range tool.Schema["required"].([]string) {
			if props[r] == nil {
				t.Fatal(tool.Name, " requires unknown ", r)
			}
		}
	}
}

func TestLocalWebInput(t *testing.T) {
	for _, bad := range []string{"", "file:///c:/x", "javascript:alert(1)", "chrome://settings", "localhost:3000", "http://"} {
		if _, e := localURL(bad); e == nil {
			t.Error("accepted ", bad)
		}
	}
	if u, e := localURL(" http://localhost:3000/a?b=1 "); e != nil || u != "http://localhost:3000/a?b=1" {
		t.Fatal(u, e)
	}
	for in, want := range map[string]string{"": "1280x720x1", "mobile": "390x844x2,mobile,touch", "1440x900": "1440x900x1"} {
		if got, e := localViewport(in); e != nil || got != want {
			t.Error(in, got, e)
		}
	}
	for _, bad := range []string{"phone", "1x1", "99999x9", "390x844x2,mobile"} {
		if _, e := localViewport(bad); e == nil {
			t.Error("accepted ", bad)
		}
	}
	w := &localWeb{}
	if _, e := w.do(context.Background(), json.RawMessage(`{"action":"reload"}`)); e == nil || !strings.Contains(e.Error(), "web_open") {
		t.Fatal(e)
	}
}

func TestLocalPageProblems(t *testing.T) {
	if p := localProblems("mobile", localPageFacts{URL: "http://x/", Status: 200, TextLength: 5}); len(p) != 0 {
		t.Fatal(p)
	}
	p := localProblems("mobile", localPageFacts{URL: "http://x/", Status: 500, OverflowPX: 12, OverflowFrom: []string{"div.wide"}, BrokenImages: []string{"http://x/a.png"}, Missing: []string{"سلام"}})
	if len(p) != 5 {
		t.Fatal(p)
	}
}

func TestAndroidDevicePick(t *testing.T) {
	out := "List of devices attached\nemulator-5554\tdevice\nR58M123ABC\tdevice\nemulator-5556\toffline\n\n"
	list := parseAndroidDevices(out, false)
	if len(list) != 3 || !list[0].Usable || list[1].Usable || list[2].Usable {
		t.Fatal(list)
	}
	if s, e := pickAndroid(list, ""); e != nil || s != "emulator-5554" {
		t.Fatal(s, e)
	}
	if _, e := pickAndroid(list, "R58M123ABC"); e == nil || !strings.Contains(e.Error(), "--allow-phones") {
		t.Fatal("a real phone was usable without the owner's flag: ", e)
	}
	list = parseAndroidDevices(out, true)
	if _, e := pickAndroid(list, ""); e == nil {
		t.Fatal("picked one of two devices")
	}
	if s, e := pickAndroid(list, "R58M123ABC"); e != nil || s != "R58M123ABC" {
		t.Fatal(s, e)
	}
}

func TestAndroidQuote(t *testing.T) {
	if got := androidQuote(`a'; reboot; '$(id)`); got != `'a'\''; reboot; '\''$(id)'` {
		t.Fatal(got)
	}
}

func TestAndroidElements(t *testing.T) {
	raw := `<?xml version='1.0' encoding='UTF-8' standalone='yes' ?><hierarchy rotation="0"><node text="" resource-id="" class="android.widget.FrameLayout" content-desc="" clickable="false" enabled="true" bounds="[0,0][1080,2400]"><node text="ورود" resource-id="com.example.app:id/login" class="android.widget.Button" content-desc="" clickable="true" enabled="true" bounds="[100,200][300,400]" /><node text="" resource-id="" class="android.widget.ImageButton" content-desc="Menu" clickable="true" enabled="false" bounds="[0,0][100,100]" /><node text="gone" resource-id="" class="android.view.View" content-desc="" enabled="true" bounds="[5,5][5,5]" /></node></hierarchy>UI hierchary dumped to: /dev/tty`
	list, e := parseAndroidElements([]byte(raw), 2)
	if e != nil || len(list) != 2 {
		t.Fatal(list, e)
	}
	if got := list[0].String(); got != `(100,150) Button "ورود" id=login [clickable]` {
		t.Fatal(got)
	}
	if !slices.Contains(list[1].Flags, "disabled") {
		t.Fatal(list[1])
	}
	if el, e := findAndroid(list, "login"); e != nil || el.Text != "ورود" {
		t.Fatal(el, e)
	}
	if _, e := findAndroid(append(list, list[0]), "ورود"); e == nil || !strings.Contains(e.Error(), "2 elements") {
		t.Fatal(e)
	}
	if _, e := parseAndroidElements([]byte("ERROR: could not get idle state."), 1); e == nil {
		t.Fatal("accepted an unreadable screen")
	}
}

func TestAndroidPicture(t *testing.T) {
	if androidShrink(1080, 2400) != 2 || androidShrink(720, 1280) != 1 || androidShrink(1440, 3120) != 3 {
		t.Fatal("wrong picture scale")
	}
	src := image.NewRGBA(image.Rect(0, 0, 4, 2))
	for x := 0; x < 4; x++ {
		for y := 0; y < 2; y++ {
			src.Set(x, y, color.RGBA{uint8(x / 2 * 200), 0, 0, 255})
		}
	}
	got := shrinkImage(src, 2)
	if got.Bounds().Dx() != 2 || got.Bounds().Dy() != 1 {
		t.Fatal(got.Bounds())
	}
	if r, _, _, _ := got.At(1, 0).RGBA(); r>>8 != 200 {
		t.Fatal(r >> 8)
	}
}

// Real browser: set NABU_BROWSER_ENTRY to the driver script to run it.
func TestLocalWebLive(t *testing.T) {
	if os.Getenv("NABU_BROWSER_ENTRY") == "" {
		t.Skip("NABU_BROWSER_ENTRY is not set")
	}
	mux := http.NewServeMux()
	page := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<!doctype html><html lang="fa" dir="rtl"><head><meta name="viewport" content="width=device-width"><link rel="icon" href="data:,"><title>t</title></head><body>`+body+`</body></html>`)
		}
	}
	mux.HandleFunc("/good", page(`<h1>سلام دنیا</h1><label>نام <input id="n"></label><label>x <input></label><button onclick="document.getElementById('o').textContent='سلام '+document.getElementById('n').value">ثبت</button><p id="o"></p>`))
	mux.HandleFunc("/bad", page(`<h1>x</h1><div class="wide" style="width:900px">wide</div><img src="/none.png"><script>console.error('boom');fetch('/api')</script>`))
	mux.HandleFunc("/api", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", 500) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	w := &localWeb{}
	defer w.close()
	verdict := func(path, extra string) (map[string]any, []localPart) {
		parts, e := w.check(ctx, json.RawMessage(`{"url":"`+srv.URL+path+`"`+extra+`}`))
		if e != nil {
			t.Fatal(e)
		}
		var m map[string]any
		if e = json.Unmarshal([]byte(parts[0].Text), &m); e != nil {
			t.Fatal(e)
		}
		return m, parts
	}
	// The unnamed input makes Chrome give advice, which must not fail the page.
	good, parts := verdict("/good", `,"expect":["سلام دنیا"]`)
	if good["ok"] != true || good["notes"] == nil || len(parts) != 5 || parts[2].Type != "image" {
		t.Fatal(good, len(parts))
	}
	bad, _ := verdict("/bad", `,"expect":["never"]`)
	all := fmt.Sprint(bad["problems"])
	for _, want := range []string{"boom", "/api", "none.png", "mobile: the page scrolls sideways", "div.wide", `expected text not found: "never"`} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in %s", want, all)
		}
	}
	if strings.Contains(all, "desktop: the page scrolls sideways") {
		t.Error("wrong overflow on desktop: ", all)
	}
	down, _ := verdict("/missing", "")
	if down["ok"] != false || !strings.Contains(fmt.Sprint(down["problems"]), "HTTP 404") {
		t.Error(down)
	}
	id, e := w.open(ctx, srv.URL+"/good", "mobile")
	if e != nil {
		t.Fatal(e)
	}
	for _, step := range []string{`{"action":"fill","role":"textbox","name":"نام","text":"علی"}`, `{"action":"click","role":"button","name":"ثبت"}`, `{"action":"wait_text","text":"سلام علی"}`} {
		if _, e = w.do(ctx, json.RawMessage(step)); e != nil {
			t.Fatal(step, e)
		}
	}
	var text string
	if e = w.eval(ctx, id, "() => document.getElementById('o').textContent", &text); e != nil || text != "سلام علی" {
		t.Fatal(text, e)
	}
	dir := w.s.dir
	w.close()
	if _, e := os.Stat(dir); !os.IsNotExist(e) {
		t.Error("the temporary folder was left behind")
	}
	if bytes.Contains([]byte(all), []byte("favicon")) {
		t.Error(all)
	}
}

// Set NABU_TEST_APK and NABU_TEST_APK_PACKAGE to check a real file.
func TestAndroidAPKPackage(t *testing.T) {
	apk := os.Getenv("NABU_TEST_APK")
	if apk == "" {
		t.Skip("NABU_TEST_APK is not set")
	}
	if got, want := androidAPKPackage(context.Background(), apk), os.Getenv("NABU_TEST_APK_PACKAGE"); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
