package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func controlTestPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if e := png.Encode(&b, image.NewGray(image.Rect(0, 0, 8, 8))); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}

func controlTestChat(content any, more ...any) map[string]any {
	m := map[string]any{"model": "gpt-big", "temperature": 1.5, "max_tokens": 9000, "messages": []any{map[string]any{"role": "user", "content": content}}}
	for i := 0; i+1 < len(more); i += 2 {
		m[more[i].(string)] = more[i+1]
	}
	return m
}

func controlTestImagePart(url string) []any {
	return []any{map[string]any{"type": "text", "text": "look"}, map[string]any{"type": "image_url", "image_url": map[string]any{"url": url}}}
}

const controlTestAnswer = `{"id":"x","choices":[{"message":{"role":"assistant","content":"click 1 2"},"finish_reason":"stop"}],"usage":{"total_tokens":9},"debug":"internal"}`

// controlTestVisionTask is a device in the middle of a task, and the path it asks for the model.
func controlTestVisionTask(t *testing.T, g *Gateway) (a *fakeAgent, j *Job, path string) {
	t.Helper()
	a = startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	a.session("alice")
	_, j, out := controlTestTask(a, "alice", map[string]any{"wait_seconds": 0})
	<-out
	return a, j, pathAgentVision + "pc/v1/chat/completions"
}

func TestVisionForcesModel(t *testing.T) {
	g := controlTestGateway(t)
	calls := fakeGate(t, func(w http.ResponseWriter, _ string, _ []byte) {
		g.mu.Lock() // never returns if the gateway holds its lock during the call
		g.mu.Unlock()
		io.WriteString(w, controlTestAnswer)
	})
	a, _, path := controlTestVisionTask(t, g)
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(controlTestPNG(t))
	code, b, _ := a.call(path, controlTestChat(controlTestImagePart(uri)))
	if code != 200 || !strings.Contains(string(b), `"click 1 2"`) || strings.Contains(string(b), "internal") {
		t.Fatalf("%d %s", code, b)
	}
	a.call(path, controlTestChat("only text", "max_tokens", 50))
	seen := calls()
	if len(seen) != 2 || seen[0].path != "/v1/chat/completions" || seen[0].header.Get("Authorization") != "Bearer "+controlTestKey || seen[0].header.Get("X-Device-ID") != "" {
		t.Fatalf("%+v", seen)
	}
	var up struct {
		Model       string
		Temperature float64
		MaxTokens   int `json:"max_tokens"`
		Messages    []struct {
			Role    string
			Content json.RawMessage
		}
	}
	if json.Unmarshal(seen[0].body, &up) != nil || up.Model != "nabu-vision" || up.Temperature != 0 || up.MaxTokens != 400 || len(up.Messages) != 1 || !strings.Contains(string(up.Messages[0].Content), uri) {
		t.Fatalf("%.300s", seen[0].body)
	}
	if !strings.Contains(string(seen[1].body), `"max_tokens":50`) {
		t.Fatalf("%s", seen[1].body)
	}
	if u := g.state.ControlUsage["alice"]; u.Vision != 2 {
		t.Fatalf("%+v", u)
	}
}

func TestVisionRefusesImageLinks(t *testing.T) {
	g := controlTestGateway(t)
	calls := fakeGate(t, func(w http.ResponseWriter, _ string, _ []byte) { io.WriteString(w, controlTestAnswer) })
	a, _, path := controlTestVisionTask(t, g)
	good := base64.StdEncoding.EncodeToString(controlTestPNG(t))
	part := controlTestImagePart("data:image/png;base64," + good)
	many := []any{}
	for i := 0; i < 13; i++ {
		many = append(many, map[string]any{"role": "user", "content": "x"})
	}
	for name, body := range map[string]any{
		"link":            controlTestChat(controlTestImagePart("https://example.com/a.png")),
		"internal link":   controlTestChat(controlTestImagePart("http://169.254.169.254/latest")),
		"file":            controlTestChat(controlTestImagePart("file:///etc/passwd")),
		"svg":             controlTestChat(controlTestImagePart("data:image/svg+xml;base64," + good)),
		"wrong magic":     controlTestChat(controlTestImagePart("data:image/jpeg;base64," + good)),
		"no base64":       controlTestChat(controlTestImagePart("data:image/png;base64,%%%")),
		"empty image":     controlTestChat(controlTestImagePart("data:image/png;base64,")),
		"link in part":    controlTestChat([]any{map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64," + good, "detail": "high"}}}),
		"four images":     controlTestChat([]any{part[1], part[1], part[1], part[1]}),
		"audio":           controlTestChat([]any{map[string]any{"type": "input_audio", "text": "x"}}),
		"stream":          controlTestChat("x", "stream", true),
		"tools":           controlTestChat("x", "tools", []any{}),
		"many messages":   controlTestChat("x", "messages", many),
		"no messages":     controlTestChat("x", "messages", []any{}),
		"role tool":       controlTestChat("x", "messages", []any{map[string]any{"role": "tool", "content": "x"}}),
		"content missing": controlTestChat("x", "messages", []any{map[string]any{"role": "user"}}),
		"no JSON":         []byte("{"),
	} {
		if code, b, _ := a.call(path, body); code != 400 {
			t.Errorf("%s: %d %s", name, code, b)
		}
	}
	if code, _, _ := a.call(path, bytes.Repeat([]byte(" "), visionMaxBody+1)); code != 413 {
		t.Error("too large", code)
	}
	if n := len(calls()); n != 0 {
		t.Fatalf("%d refused requests went upstream", n)
	}
}

func TestVisionRefusesOtherDevice(t *testing.T) {
	g := controlTestGateway(t)
	calls := fakeGate(t, func(w http.ResponseWriter, _ string, _ []byte) { io.WriteString(w, controlTestAnswer) })
	a, j, path := controlTestVisionTask(t, g)
	b := startFakeAgent(t, g, "other", "alice", "windows", controlModeAsk)
	for _, x := range []struct {
		name string
		a    *fakeAgent
		path string
		head []string
		want int
	}{
		{"token of another device", b, path, nil, 401},
		{"token of another device, no id", b, path, []string{"X-Device-ID", ""}, 401},
		{"device without a task", b, pathAgentVision + "other/v1/chat/completions", nil, 403},
		{"unknown device", a, pathAgentVision + "none/v1/chat/completions", []string{"X-Device-ID", ""}, 401},
		{"another id in the header", a, path, []string{"X-Device-ID", "other"}, 401},
		{"no token", a, path, []string{"Authorization", ""}, 401},
		{"browser", a, path, []string{"Origin", nabuOrigin}, 403},
		{"only the bearer, like the pilot loop", a, path, []string{"X-Device-ID", ""}, 200},
	} {
		if code, body, _ := x.a.call(x.path, controlTestChat("x"), x.head...); code != x.want {
			t.Errorf("%s: %d %s", x.name, code, body)
		}
	}
	controlTestTool(g, "alice", toolComputerTask, map[string]any{"device_id": "pc", "action": "cancel", "task_id": j.ID})
	if code, _, _ := a.call(path, controlTestChat("x")); code != 403 {
		t.Error("the task is over", code)
	}
	if len(calls()) != 1 {
		t.Fatal(len(calls()))
	}
}

func TestVisionLimits(t *testing.T) {
	g := controlTestGateway(t)
	enter, leave := make(chan struct{}, 100), make(chan struct{})
	fakeGate(t, func(w http.ResponseWriter, _ string, _ []byte) {
		enter <- struct{}{}
		<-leave
		io.WriteString(w, controlTestAnswer)
	})
	a, j, path := controlTestVisionTask(t, g)
	first := make(chan int, 1)
	go func() { code, _, _ := a.call(path, controlTestChat("x")); first <- code }()
	<-enter
	if code, _, h := a.call(path, controlTestChat("x")); code != 429 || h.Get("Retry-After") == "" {
		t.Error("a second call at the same time", code)
	}
	close(leave)
	if code := <-first; code != 200 {
		t.Fatal(code)
	}
	controlTestUntil(t, g, "the end of the first call", func() bool { return !g.hub().vision["pc"] })
	refused := func(name string) {
		t.Helper()
		if code, _, h := a.call(path, controlTestChat("x")); code != 429 || h.Get("Retry-After") == "" {
			t.Errorf("%s: %d", name, code)
		}
	}
	g.hub().tasks[j.ID].visionCalls = 30 // 25 steps and 5 more
	refused("per task")
	g.hub().tasks[j.ID].visionCalls = 1
	g.state.ControlUsage["alice"].Vision = controlPlans["free"].VisionPerDay
	refused("per day")
	g.state.ControlUsage["alice"].Vision = 1
	g.hub().rates["vision/pc"] = &controlRateWindow{start: time.Now(), n: visionPerMinute}
	refused("per minute")
	delete(g.hub().rates, "vision/pc")
	if code, _, _ := a.call(path, controlTestChat("x")); code != 200 {
		t.Error("after the limits", code)
	}
}

func TestVisionHiddenWithoutKey(t *testing.T) {
	g := controlTestGateway(t)
	a := startFakeAgent(t, g, "pc", "alice", "windows", controlModeAsk)
	for _, key := range []string{"", "short"} {
		t.Setenv(envNabuGateKey, key)
		if code, _, _ := a.call(pathAgentVision+"pc/v1/chat/completions", controlTestChat("x")); code != 404 {
			t.Errorf("%q: %d", key, code)
		}
		if w := controlTestWeb(g, "alice", "POST", "/v1/workspace/transcribe", []byte("x"), "Content-Type", "audio/webm"); w.Code != 404 {
			t.Errorf("%q: %d", key, w.Code)
		}
	}
}

// The key goes to the configured host and nowhere else, and no answer repeats it.
func TestVisionKeyStaysWithTheUpstream(t *testing.T) {
	var lines bytes.Buffer
	log.SetOutput(&lines)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	g := controlTestGateway(t)
	strangers := 0
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		strangers++
		io.WriteString(w, controlTestAnswer)
	}))
	defer other.Close()
	t.Setenv("HTTP_PROXY", other.URL)
	answers := []func(w http.ResponseWriter){
		func(w http.ResponseWriter) { w.Header().Set("Location", other.URL+"/x"); w.WriteHeader(307) },
		func(w http.ResponseWriter) { w.WriteHeader(401); fmt.Fprint(w, "bad key ", controlTestKey) },
		func(w http.ResponseWriter) { fmt.Fprint(w, `{"choices":[]}`, controlTestKey) },
		func(w http.ResponseWriter) { fmt.Fprint(w, `{"error":"`+controlTestKey+`"}`) },
	}
	n := 0
	fakeGate(t, func(w http.ResponseWriter, _ string, _ []byte) { n++; answers[(n-1)%len(answers)](w) })
	a, _, path := controlTestVisionTask(t, g)
	for i := range answers {
		code, b, h := a.call(path, controlTestChat("x"))
		if code != 502 || strings.Contains(string(b), controlTestKey) || strings.Contains(fmt.Sprint(h), controlTestKey) {
			t.Errorf("vision %d: %d %s", i, code, b)
		}
		w := controlTestWeb(g, "alice", "POST", "/v1/workspace/transcribe", controlTestWebM, "Content-Type", "audio/webm")
		if w.Code != 502 || strings.Contains(w.Body.String(), controlTestKey) {
			t.Errorf("transcription %d: %d %s", i, w.Code, w.Body.String())
		}
	}
	if strangers != 0 {
		t.Fatalf("%d requests went to another host", strangers)
	}
	if strings.Contains(lines.String(), controlTestKey) || strings.Contains(controlTestFile(t, g), controlTestKey) {
		t.Fatal("the key is in the log or in the state")
	}
}

func TestVisionUpstreamAddress(t *testing.T) {
	for raw, want := range map[string]string{
		"": nabuGateDefaultURL, "https://gate.example.com/": "https://gate.example.com", "http://127.0.0.1:9/a/": "http://127.0.0.1:9/a", "http://localhost:9": "http://localhost:9", "http://[::1]:9": "http://[::1]:9",
		"http://gate.example.com": "", "http://10.0.0.1": "", "http://localhost.example.com": "", "ftp://127.0.0.1": "", "https://user:pass@gate.example.com": "", "https://gate.example.com?x=1": "", "https://": "", "gate.example.com": "", "https://a#b": "",
	} {
		t.Setenv(envNabuGateURL, raw)
		if got, e := controlUpstream(); got != want || (e != nil) != (want == "") {
			t.Errorf("%q: %q %v", raw, got, e)
		} else if e != nil && raw != "" && strings.Contains(e.Error(), "pass") {
			t.Errorf("the error repeats the address: %v", e)
		}
	}
}

// The loop on the device is the existing pilot: it must get along with this endpoint as it is.
func TestVisionServesThePilotLoop(t *testing.T) {
	g := controlTestGateway(t)
	calls := fakeGate(t, func(w http.ResponseWriter, _ string, _ []byte) { io.WriteString(w, controlTestAnswer) })
	a, _, _ := controlTestVisionTask(t, g)
	out, e := askPilot(a.ctx, pilotEndpoint{URL: a.url + pathAgentVision + "pc", Key: a.auth, Model: "whatever"}, "Open the editor", []string{"click"}, nil, controlTestPNG(t))
	if e != nil || out != "click 1 2" || len(calls()) != 1 {
		t.Fatalf("%q %v", out, e)
	}
}

var controlTestWebM = append([]byte("\x1a\x45\xdf\xa3"), bytes.Repeat([]byte{7}, 20000)...) // counts as 5 s

func TestTranscribe(t *testing.T) {
	var lines bytes.Buffer
	log.SetOutput(&lines)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	g := controlTestGateway(t)
	calls := fakeGate(t, func(w http.ResponseWriter, _ string, _ []byte) {
		g.mu.Lock() // never returns if the gateway holds its lock during the call
		g.mu.Unlock()
		io.WriteString(w, `{"text":" سلام دنیا ","language":"fa","duration":2.4,"debug":"internal"}`)
	})
	w := controlTestWeb(g, "alice", "POST", "/v1/workspace/transcribe?lang=fa", controlTestWebM, "Content-Type", "audio/webm;codecs=opus")
	m := controlTestJSON(t, w, 200)
	if m["text"] != "سلام دنیا" || m["language"] != "fa" || len(m) != 2 {
		t.Fatal(m)
	}
	c := calls()[0]
	kind, param, _ := mime.ParseMediaType(c.header.Get("Content-Type"))
	form, e := multipart.NewReader(bytes.NewReader(c.body), param["boundary"]).ReadForm(1 << 20)
	if e != nil || kind != "multipart/form-data" || c.path != "/v1/audio/transcriptions" || c.header.Get("Authorization") != "Bearer "+controlTestKey || c.header.Get("Cookie") != "" {
		t.Fatal(e, c.path, c.header)
	}
	if form.Value["model"][0] != "nabu-transcribe" || form.Value["language"][0] != "fa" || form.Value["response_format"][0] != "json" || form.File["file"][0].Filename != "audio.webm" || form.File["file"][0].Size != int64(len(controlTestWebM)) {
		t.Fatalf("%+v", form)
	}
	if u := g.state.ControlUsage["alice"]; u.STTSeconds != 3 {
		t.Fatalf("%+v", u) // the length the upstream measured, rounded up
	}
	controlTestWeb(g, "alice", "POST", "/v1/workspace/transcribe", controlTestWebM, "Content-Type", "audio/webm")
	if strings.Contains(string(calls()[1].body), `name="language"`) {
		t.Fatal("no language was asked for")
	}
	g.mu.Lock()
	_ = g.controlSave()
	g.mu.Unlock()
	if strings.Contains(lines.String(), "سلام") || strings.Contains(controlTestFile(t, g), "سلام") {
		t.Fatal("the text was kept")
	}
}

func TestTranscribeRefusals(t *testing.T) {
	g := controlTestGateway(t)
	calls := fakeGate(t, func(w http.ResponseWriter, _ string, _ []byte) { w.WriteHeader(500) })
	big := append(append([]byte{}, controlTestWebM...), make([]byte, sttMaxBytes)...)
	for _, x := range []struct {
		name, who, query, kind string
		body                   []byte
		origin                 string
		want                   int
	}{
		{"not signed in", "", "", "audio/webm", controlTestWebM, nabuOrigin, 401},
		{"no origin", "alice", "", "audio/webm", controlTestWebM, "", 403},
		{"other origin", "alice", "", "audio/webm", controlTestWebM, "https://example.com", 403},
		{"language", "alice", "?lang=de", "audio/webm", controlTestWebM, nabuOrigin, 400},
		{"type", "alice", "", "text/plain", controlTestWebM, nabuOrigin, 415},
		{"no type", "alice", "", "", controlTestWebM, nabuOrigin, 415},
		{"content of another type", "alice", "", "audio/wav", controlTestWebM, nabuOrigin, 415},
		{"empty", "alice", "", "audio/webm", nil, nabuOrigin, 400},
		{"too large", "alice", "", "audio/webm", big, nabuOrigin, 413},
	} {
		if w := controlTestWeb(g, x.who, "POST", "/v1/workspace/transcribe"+x.query, x.body, "Content-Type", x.kind, "Origin", x.origin); w.Code != x.want {
			t.Errorf("%s: %d %s", x.name, w.Code, w.Body.String())
		}
	}
	if len(calls()) != 0 {
		t.Fatal("a refused recording went upstream")
	}
	if w := controlTestWeb(g, "alice", "POST", "/v1/workspace/transcribe", controlTestWebM, "Content-Type", "audio/webm"); w.Code != 502 || g.state.ControlUsage["alice"].STTSeconds != 0 {
		t.Fatalf("a failed transcription costs nothing: %d %+v", w.Code, g.state.ControlUsage["alice"])
	}
}

func TestTranscribeLimits(t *testing.T) {
	g := controlTestGateway(t)
	fakeGate(t, func(w http.ResponseWriter, _ string, _ []byte) { io.WriteString(w, `{"text":"x"}`) })
	ask := func() *httptest.ResponseRecorder {
		return controlTestWeb(g, "alice", "POST", "/v1/workspace/transcribe", controlTestWebM, "Content-Type", "audio/webm")
	}
	if w := ask(); w.Code != 200 || g.state.ControlUsage["alice"].STTSeconds != 5 {
		t.Fatal(w.Code, g.state.ControlUsage["alice"])
	}
	g.state.ControlUsage["alice"].STTSeconds = controlPlans["free"].STTSecondsPerDay
	if w := ask(); w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatal(w.Code)
	}
	g.state.ControlUsage["alice"].STTSeconds = 0
	g.hub().rates["stt/alice"] = &controlRateWindow{start: time.Now(), n: sttPerMinute}
	if w := ask(); w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatal(w.Code)
	}
}
