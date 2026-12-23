package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// The two ways to NabuGate: the vision model of a running task and the transcription of a voice
// recording. The key stays in this process and goes to NABUGATE_URL only. Pictures, prompts, audio
// and texts pass through; nothing of them is logged or stored.

const (
	visionModel      = "nabu-vision"
	visionMaxTokens  = 400
	visionPerMinute  = 30
	visionMessages   = 12
	visionImages     = 3
	visionTextMax    = 64 << 10 // bytes; a step of the pilot loop needs a small part of it
	visionAnswerMax  = 1 << 20
	sttModel         = "nabu-transcribe"
	sttPerMinute     = 12
	sttBytesPerSec   = 4000 // 32 kbit/s, what the recorder of the dashboard uses
	controlGateAgent = "nabu-commander-gateway"
)

// Tests shorten these two.
var (
	visionUpstreamTimeout = 100 * time.Second
	sttUpstreamTimeout    = 25 * time.Second
)

// controlUpstream is the checked NABUGATE_URL without a trailing slash: https, or http for a
// loopback host.
func controlUpstream() (string, error) {
	raw := strings.TrimSpace(os.Getenv(envNabuGateURL))
	if raw == "" {
		raw = nabuGateDefaultURL
	}
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New(envNabuGateURL + " is not a valid address")
	}
	if u.Scheme != "https" {
		ip := net.ParseIP(u.Hostname())
		if u.Scheme != "http" || (u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback())) {
			return "", errors.New(envNabuGateURL + " must use https")
		}
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// controlUpstreamCheck tells the operator at start what would otherwise fail at the first task.
func controlUpstreamCheck() {
	if nabuGateEnabled() {
		if _, e := controlUpstream(); e != nil {
			log.Printf("control: %v; tasks and transcription will fail", e)
		}
	}
}

// controlUpstreamClient follows no redirect and uses no proxy of the environment, so the key
// reaches only the host of NABUGATE_URL.
var controlUpstreamClient = func() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	return &http.Client{Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}()

// controlUpstreamPost sends one request to NabuGate and returns the body of a 200 answer. Its error
// text is safe to show: it names a status or a reason, never the key or an upstream text.
// Call without g.mu.
func controlUpstreamPost(ctx context.Context, path, contentType string, body []byte, limit time.Duration) ([]byte, error) {
	base, e := controlUpstream()
	if e != nil {
		return nil, errors.New("is not configured")
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, "POST", base+path, bytes.NewReader(body))
	if e != nil {
		return nil, errors.New("is not configured")
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(os.Getenv(envNabuGateKey)))
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", controlGateAgent)
	resp, e := controlUpstreamClient.Do(req)
	if e != nil {
		if ctx.Err() != nil {
			return nil, errors.New("did not answer in time")
		}
		return nil, errors.New("could not be reached")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("returned %d", resp.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, visionAnswerMax+1))
	if e != nil || len(b) > visionAnswerMax {
		return nil, errors.New("sent an unusable answer")
	}
	return b, nil
}

// controlVision is the model endpoint of a running task. It is no general model key: it needs the
// token of the device in the path and a control_task that runs in a live session of that device.
func (g *Gateway) controlVision(w http.ResponseWriter, r *http.Request) {
	if !nabuGateEnabled() {
		fail(w, 404, "control disabled")
		return
	}
	if r.Header.Get("Origin") != "" {
		fail(w, 403, "Unsupported origin")
		return
	}
	id := r.PathValue("device")
	// The task and every limit come first: nothing is read from a device without a task.
	status, message, retry := g.controlVisionBegin(r, id)
	if status != 0 {
		if retry > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(retry))
		}
		fail(w, status, message)
		return
	}
	defer func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		delete(g.hub().vision, id)
	}()
	limits := http.NewResponseController(w)
	_ = limits.SetReadDeadline(time.Now().Add(60 * time.Second))
	_ = limits.SetWriteDeadline(time.Now().Add(130 * time.Second))
	raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, visionMaxBody))
	if e != nil {
		if tooBig := new(http.MaxBytesError); errors.As(e, &tooBig) {
			fail(w, 413, "the request is larger than 8 MiB")
			return
		}
		fail(w, 400, "the request could not be read")
		return
	}
	body, e := visionBody(raw)
	if e != nil {
		fail(w, 400, e.Error())
		return
	}
	_ = limits.SetWriteDeadline(time.Now().Add(130 * time.Second))
	b, e := controlUpstreamPost(r.Context(), "/v1/chat/completions", "application/json", body, visionUpstreamTimeout)
	if e != nil {
		fail(w, 502, "vision upstream "+e.Error())
		return
	}
	var answer struct {
		Choices []struct {
			Message struct {
				Content *string `json:"content"`
			} `json:"message"`
			Finish string `json:"finish_reason"`
		} `json:"choices"`
	}
	if json.Unmarshal(b, &answer) != nil || len(answer.Choices) == 0 || answer.Choices[0].Message.Content == nil {
		fail(w, 502, "vision upstream sent an unusable answer")
		return
	}
	choices := []map[string]any{}
	for i, c := range answer.Choices {
		if c.Message.Content != nil {
			choices = append(choices, map[string]any{"index": i, "finish_reason": c.Finish, "message": map[string]string{"role": "assistant", "content": *c.Message.Content}})
		}
	}
	write(w, 200, map[string]any{"object": "chat.completion", "model": visionModel, "choices": choices})
}

// controlVisionDevice authenticates the device of the path by its token alone: the caller is the
// pilot loop, which sends only a bearer. A named X-Device-ID must be the same device. g.mu held.
func (g *Gateway) controlVisionDevice(r *http.Request, id string) *Device {
	d := g.state.Devices[id]
	if other := r.Header.Get("X-Device-ID"); d == nil || (other != "" && other != id) || !equal(d.TokenHash, hash(bearer(r))) {
		return nil
	}
	return d
}

// controlVisionBegin checks the task and every limit and counts the call. status 0 means go on, and
// the caller then has to clear hub.vision[id]. Takes g.mu itself.
func (g *Gateway) controlVisionBegin(r *http.Request, id string) (status int, message string, retry int) {
	now := time.Now()
	g.mu.Lock()
	defer g.mu.Unlock()
	d := g.controlVisionDevice(r, id)
	if d == nil {
		return 401, "unauthorized", 0
	}
	s := g.liveControlSession(d, now)
	var task *Job
	if s != nil {
		for _, j := range g.state.Jobs {
			if g.controlRunningTask(d, j.ID) == j && controlJobSummary(j).Session == s.ID {
				task = j
				break
			}
		}
	}
	if task == nil {
		return 403, "no task is running on this device", 0
	}
	h, v := g.hub(), g.controlTaskViewOf(task, now)
	if h.vision[id] {
		return 429, "one request at a time", 1
	}
	if v.visionCalls >= controlJobSummary(task).MaxSteps+5 {
		return 429, "this task has used up its model calls", 60
	}
	if g.controlUsageFor(d.Owner, now).Vision >= controlPlanNamed(s.Plan).VisionPerDay {
		return 429, "the model calls of today are used up", controlSecondsToMidnight(now)
	}
	if wait := g.controlRate("vision/"+id, visionPerMinute, now); wait > 0 {
		return 429, "too many requests", wait
	}
	h.vision[id] = true
	v.visionCalls++
	g.controlCount(d.Owner, now, func(u *controlUsage) { u.Vision++ })
	g.controlSaveSoon(now)
	return 0, "", 0
}

type visionMessage struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}
type visionPart struct {
	Type  string `json:"type"`
	Text  string `json:"text"`
	Image *struct {
		URL string `json:"url"`
	} `json:"image_url"`
}

// visionBody checks a chat request and builds the one that goes upstream from the checked parts
// alone. A picture has to be in the request itself: a link would make somebody fetch an address that
// the caller chose.
func visionBody(raw []byte) ([]byte, error) {
	var in struct {
		Model       string          `json:"model"`
		Temperature *float64        `json:"temperature"`
		MaxTokens   int             `json:"max_tokens"`
		Messages    []visionMessage `json:"messages"`
	}
	if e := pilotDecode(raw, &in); e != nil {
		return nil, errors.New("only model, temperature, max_tokens and messages are accepted")
	}
	if len(in.Messages) == 0 || len(in.Messages) > visionMessages {
		return nil, fmt.Errorf("1 to %d messages are accepted", visionMessages)
	}
	type message struct {
		Role    string `json:"role"`
		Content any    `json:"content"`
	}
	images, letters, messages := 0, 0, []message{}
	for _, m := range in.Messages {
		if m.Role != "system" && m.Role != "user" && m.Role != "assistant" {
			return nil, errors.New("role must be system, user or assistant")
		}
		var text string
		if json.Unmarshal(m.Content, &text) == nil && len(m.Content) > 0 && m.Content[0] == '"' {
			letters += len(text)
			messages = append(messages, message{m.Role, text})
			continue
		}
		var parts []visionPart
		if pilotDecode(m.Content, &parts) != nil || len(parts) == 0 || len(parts) > 16 {
			return nil, errors.New("content must be a text or a list of text and image_url parts")
		}
		clean := []map[string]any{}
		for _, p := range parts {
			switch {
			case p.Type == "text" && p.Image == nil:
				letters += len(p.Text)
				clean = append(clean, map[string]any{"type": "text", "text": p.Text})
			case p.Type == "image_url" && p.Image != nil && p.Text == "":
				if images++; images > visionImages {
					return nil, fmt.Errorf("at most %d images are accepted", visionImages)
				}
				if !visionImage(p.Image.URL) {
					return nil, errors.New("an image must be a PNG or JPEG in the request itself, as a base64 data URI")
				}
				clean = append(clean, map[string]any{"type": "image_url", "image_url": map[string]string{"url": p.Image.URL}})
			default:
				return nil, errors.New("a part must be a text or an image_url")
			}
		}
		messages = append(messages, message{m.Role, clean})
	}
	if letters > visionTextMax {
		return nil, fmt.Errorf("at most %d KiB of text are accepted", visionTextMax>>10)
	}
	tokens := visionMaxTokens
	if in.MaxTokens > 0 {
		tokens = min(tokens, in.MaxTokens)
	}
	return json.Marshal(map[string]any{"model": visionModel, "temperature": 0, "max_tokens": tokens, "messages": messages})
}

func visionImage(uri string) bool {
	for prefix, magic := range map[string]string{"data:image/png;base64,": "\x89PNG\r\n\x1a\n", "data:image/jpeg;base64,": "\xff\xd8\xff"} {
		if data, ok := strings.CutPrefix(uri, prefix); ok {
			b, e := base64.StdEncoding.DecodeString(data)
			return e == nil && strings.HasPrefix(string(b[:min(len(b), 8)]), magic)
		}
	}
	return false
}

// sttKinds maps an accepted content type to the file name the upstream sees.
var sttKinds = map[string]string{"audio/webm": "webm", "audio/ogg": "ogg", "audio/mp4": "mp4", "audio/mpeg": "mp3", "audio/wav": "wav", "audio/x-wav": "wav"}

// sttLooksLike compares the first bytes with the declared type.
func sttLooksLike(kind string, b []byte) bool {
	at := func(i int, s string) bool { return len(b) >= i+len(s) && string(b[i:i+len(s)]) == s }
	switch kind {
	case "webm":
		return at(0, "\x1a\x45\xdf\xa3")
	case "ogg":
		return at(0, "OggS")
	case "mp4":
		return at(4, "ftyp")
	case "mp3":
		return at(0, "ID3") || (len(b) > 2 && b[0] == 0xff && b[1]&0xe0 == 0xe0)
	case "wav":
		return at(0, "RIFF") && at(8, "WAVE")
	}
	return false
}

// workspaceTranscribe turns one voice recording of the signed-in owner into text.
func (g *Gateway) workspaceTranscribe(w http.ResponseWriter, r *http.Request) {
	if !nabuGateEnabled() {
		fail(w, 404, "control disabled")
		return
	}
	owner, now := workspaceSubject(r), time.Now()
	lang := r.URL.Query().Get("lang")
	if lang != "" && lang != "fa" && lang != "en" {
		controlFail(w, 400, "invalid_arguments", "lang must be fa or en")
		return
	}
	declared, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	kind := sttKinds[declared]
	if e != nil || kind == "" {
		controlFail(w, 415, "invalid_arguments", "this audio format is not accepted")
		return
	}
	plan := g.controlPlanFor(r, owner)
	g.mu.Lock()
	wait := g.controlRate("stt/"+owner, sttPerMinute, now)
	spent := g.controlUsageFor(owner, now).STTSeconds >= plan.STTSecondsPerDay
	g.mu.Unlock()
	if spent {
		wait = controlSecondsToMidnight(now)
	}
	if wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(wait))
		controlFail(w, 429, "limit_reached", "too many recordings, try again later")
		return
	}
	limits := http.NewResponseController(w)
	_ = limits.SetReadDeadline(now.Add(30 * time.Second))
	_ = limits.SetWriteDeadline(now.Add(40 * time.Second))
	audio, e := io.ReadAll(http.MaxBytesReader(w, r.Body, sttMaxBytes))
	switch tooBig := new(http.MaxBytesError); {
	case errors.As(e, &tooBig):
		controlFail(w, 413, "limit_reached", "the recording is larger than 2 MiB")
		return
	case e != nil || len(audio) == 0:
		controlFail(w, 400, "invalid_arguments", "the recording is empty or could not be read")
		return
	case !sttLooksLike(kind, audio):
		controlFail(w, 415, "invalid_arguments", "the recording is not what its type says")
		return
	}
	_ = limits.SetWriteDeadline(time.Now().Add(40 * time.Second))
	// Counted by size before the call, so that parallel uploads cannot pass the daily limit.
	seconds := max(1, min(len(audio)/sttBytesPerSec, sttMaxSeconds))
	g.controlCountSpeech(owner, seconds)
	text, heard, length, e := sttAsk(r.Context(), declared, kind, lang, audio)
	if e != nil {
		g.controlCountSpeech(owner, -seconds)
		controlFail(w, 502, "adapter_error", "transcription "+e.Error())
		return
	}
	if length > 0 {
		g.controlCountSpeech(owner, max(1, min(int(length+0.999), sttMaxSeconds))-seconds)
	}
	if lang == "" {
		lang = controlCleanText(heard, 16)
	}
	write(w, 200, map[string]string{"text": text, "language": lang})
}

func (g *Gateway) controlCountSpeech(owner string, seconds int) {
	now := time.Now()
	g.mu.Lock()
	defer g.mu.Unlock()
	g.controlCount(owner, now, func(u *controlUsage) { u.STTSeconds = max(0, u.STTSeconds+seconds) })
	g.controlSaveSoon(now)
}

// sttAsk sends one recording upstream. Call without g.mu.
func sttAsk(ctx context.Context, contentType, ext, lang string, audio []byte) (text, language string, seconds float64, err error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("model", sttModel)
	_ = form.WriteField("response_format", "json")
	if lang != "" {
		_ = form.WriteField("language", lang)
	}
	part, _ := form.CreatePart(textproto.MIMEHeader{"Content-Disposition": {`form-data; name="file"; filename="audio.` + ext + `"`}, "Content-Type": {contentType}})
	_, _ = part.Write(audio)
	_ = form.Close()
	b, e := controlUpstreamPost(ctx, "/v1/audio/transcriptions", form.FormDataContentType(), body.Bytes(), sttUpstreamTimeout)
	if e != nil {
		return "", "", 0, e
	}
	var out struct {
		Text     *string `json:"text"`
		Language string  `json:"language"`
		Duration float64 `json:"duration"`
	}
	if json.Unmarshal(b, &out) != nil || out.Text == nil {
		return "", "", 0, errors.New("sent an unusable answer")
	}
	return strings.TrimSpace(*out.Text), out.Language, out.Duration, nil
}
