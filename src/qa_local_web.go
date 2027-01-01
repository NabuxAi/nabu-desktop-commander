package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const localWebIdle = 10 * time.Minute

type localWeb struct {
	entry string
	show  bool
	mu    sync.Mutex // one browser action at a time
	s     *browserRPC
	idle  *time.Timer
	page  int // last page used
}

var localViewports = map[string]string{
	"desktop": "1280x720x1",
	"tablet":  "820x1180x1,mobile,touch",
	"mobile":  "390x844x2,mobile,touch",
}
var localViewportPattern = regexp.MustCompile(`^[1-9][0-9]{2,3}x[1-9][0-9]{2,3}$`)
var localPagePattern = regexp.MustCompile(`(?m)^(\d+): .*\[selected\]`)

// localBrowserEntry finds the browser driver: an explicit path, then the
// environment, then the folder beside the installed program.
func localBrowserEntry(explicit string) (string, error) {
	p := explicit
	if p == "" {
		p = os.Getenv("NABU_BROWSER_ENTRY")
	}
	if p == "" {
		exe, e := os.Executable()
		if e != nil {
			return "", e
		}
		dir := filepath.Join(filepath.Dir(exe), "browser", "node_modules", "chrome-devtools-mcp")
		raw, e := os.ReadFile(filepath.Join(dir, "package.json"))
		if e != nil {
			return "", errors.New("the browser part is not installed; run the installer again, or pass --browser-entry")
		}
		var m struct {
			Bin map[string]string `json:"bin"`
		}
		if json.Unmarshal(raw, &m) != nil || m.Bin["chrome-devtools-mcp"] == "" {
			return "", errors.New("the installed browser part is damaged; run the installer again")
		}
		p = filepath.Join(dir, filepath.FromSlash(m.Bin["chrome-devtools-mcp"]))
	}
	if st, e := os.Stat(p); e != nil || !st.Mode().IsRegular() {
		return "", fmt.Errorf("browser driver not found: %s", p)
	}
	return p, nil
}

func (w *localWeb) start(ctx context.Context) error {
	if w.s != nil {
		return nil
	}
	entry, e := localBrowserEntry(w.entry)
	if e != nil {
		return e
	}
	node, e := exec.LookPath("node")
	if e != nil {
		return errors.New("Node.js is needed for the browser part and was not found")
	}
	dir, e := os.MkdirTemp("", "nabu-local-")
	if e != nil {
		return e
	}
	args := []string{entry, "--isolated", "--no-usage-statistics", "--no-performance-crux", "--page-id-routing", "--experimentalVision=true", "--viewport=1280x720"}
	if !w.show {
		args = append(args, "--headless")
	}
	cmd := exec.Command(node, args...)
	cmd.Dir, cmd.Stderr = dir, io.Discard
	in, e := cmd.StdinPipe()
	if e != nil {
		return e
	}
	out, e := cmd.StdoutPipe()
	if e != nil {
		return e
	}
	if e = cmd.Start(); e != nil {
		_ = os.RemoveAll(dir)
		return e
	}
	s := &browserRPC{cmd: cmd, in: in, replies: make(chan []byte, 8), done: make(chan struct{}), dir: dir}
	go func() {
		defer close(s.replies)
		scan := bufio.NewScanner(out)
		scan.Buffer(make([]byte, 65536), 32<<20)
		for scan.Scan() {
			b := append([]byte(nil), scan.Bytes()...)
			select {
			case s.replies <- b:
			case <-s.done:
				return
			}
		}
	}()
	w.s = s
	if _, e = s.call(ctx, "initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "nabu-commander-local", "version": version}}); e == nil {
		e = json.NewEncoder(in).Encode(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	}
	if e != nil {
		w.stop()
		return fmt.Errorf("the test browser did not start: %w", e)
	}
	return nil
}

// stop asks the driver to leave first: killing it outright would leave its
// temporary browser profile behind.
func (w *localWeb) stop() {
	s := w.s
	w.s, w.page = nil, 0
	if w.idle != nil {
		w.idle.Stop()
	}
	if s == nil {
		return
	}
	_ = s.in.Close()
	exited := make(chan struct{})
	go func() { _, _ = s.cmd.Process.Wait(); close(exited) }()
	select {
	case <-exited:
	case <-time.After(8 * time.Second):
		_ = s.cmd.Process.Kill()
	}
	s.close()
}

func (w *localWeb) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stop()
}

func (w *localWeb) touch() {
	if w.idle != nil {
		w.idle.Stop()
	}
	w.idle = time.AfterFunc(localWebIdle, w.close)
}

// tool runs one driver tool and, unlike the remote path, passes the driver's
// own error text on: the caller is the developer of the page.
func (w *localWeb) tool(ctx context.Context, name string, args map[string]any) ([]browserContent, error) {
	raw, e := w.s.call(ctx, "tools/call", map[string]any{"name": name, "arguments": args})
	if e != nil {
		// The reply stream may now be out of step, so begin again next time.
		w.stop()
		if ctx.Err() != nil {
			return nil, errors.New("the page did not answer in time; the test browser was closed")
		}
		return nil, e
	}
	var r struct {
		IsError bool
		Content []browserContent
	}
	if e := json.Unmarshal(raw, &r); e != nil {
		return nil, e
	}
	if r.IsError {
		return nil, errors.New(strings.TrimSpace(localJoin(r.Content)))
	}
	return r.Content, nil
}

func localJoin(c []browserContent) string {
	var b strings.Builder
	for _, v := range c {
		if v.Type == "text" {
			b.WriteString(v.Text)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func localClip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "\n[cut: " + strconv.Itoa(len(s)-n) + " more bytes]"
}

func localURL(raw string) (string, error) {
	u, e := url.Parse(strings.TrimSpace(raw))
	if e != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("url must start with http:// or https://")
	}
	return u.String(), nil
}

func localViewport(v string) (string, error) {
	if v == "" {
		v = "desktop"
	}
	if s := localViewports[v]; s != "" {
		return s, nil
	}
	if localViewportPattern.MatchString(v) {
		return v + "x1", nil
	}
	return "", errors.New("viewport must be desktop, tablet, mobile or a size such as 1440x900")
}

func (w *localWeb) open(ctx context.Context, address, viewport string) (int, error) {
	address, e := localURL(address)
	if e != nil {
		return 0, e
	}
	size, e := localViewport(viewport)
	if e != nil {
		return 0, e
	}
	if e = w.start(ctx); e != nil {
		return 0, e
	}
	c, e := w.tool(ctx, "new_page", map[string]any{"url": "about:blank"})
	if e != nil {
		return 0, e
	}
	m := localPagePattern.FindStringSubmatch(localJoin(c))
	if m == nil {
		return 0, errors.New("the test browser did not report the new page")
	}
	id, _ := strconv.Atoi(m[1])
	w.page = id
	// Size first, so the page's first layout is already the wanted one.
	if _, e = w.tool(ctx, "emulate", map[string]any{"pageId": id, "viewport": size}); e != nil {
		return id, e
	}
	_, e = w.tool(ctx, "navigate_page", map[string]any{"pageId": id, "type": "url", "url": address, "timeout": 45000})
	return id, e
}

func (w *localWeb) shot(ctx context.Context, page int, full bool) (localPart, error) {
	args := map[string]any{"pageId": page, "format": "jpeg", "quality": 60}
	if full {
		args["fullPage"] = true
	}
	c, e := w.tool(ctx, "take_screenshot", args)
	if e != nil {
		return localPart{}, e
	}
	for _, v := range c {
		if v.Type == "image" {
			return localPart{Type: "image", Data: v.Data, MIME: v.MimeType}, nil
		}
	}
	return localPart{}, errors.New(strings.TrimSpace("no screenshot was returned: " + localJoin(c)))
}

// eval runs one function in the page and decodes what it returns.
func (w *localWeb) eval(ctx context.Context, page int, function string, v any) error {
	c, e := w.tool(ctx, "evaluate_script", map[string]any{"pageId": page, "function": function})
	if e != nil {
		return e
	}
	text := localJoin(c)
	_, rest, ok := strings.Cut(text, "```json\n")
	if !ok {
		return errors.New(strings.TrimSpace(text))
	}
	end := strings.LastIndex(rest, "\n```")
	if end < 0 {
		return errors.New("unreadable script result")
	}
	return json.Unmarshal([]byte(rest[:end]), v)
}

// ---- web_check ----

type localPageFacts struct {
	URL          string   `json:"url"`
	Title        string   `json:"title"`
	Lang         string   `json:"lang"`
	Dir          string   `json:"dir"`
	Status       int      `json:"http_status"`
	LoadMS       int      `json:"load_ms"`
	TextLength   int      `json:"text_length"`
	Visuals      int      `json:"visuals"`
	OverflowPX   int      `json:"overflow_px"`
	OverflowFrom []string `json:"overflow_from,omitempty"`
	BrokenImages []string `json:"broken_images,omitempty"`
	Missing      []string `json:"missing_text,omitempty"`
}

const localFactsJS = `() => {
 const want = %s, d = document, r = d.documentElement, nav = performance.getEntriesByType('navigation')[0] || {};
 const text = (d.body ? d.body.innerText : '').trim(), flat = text.replace(/\s+/g, ' ');
 const wide = r.scrollWidth - r.clientWidth, from = [];
 if (wide > 0) for (const e of d.body.querySelectorAll('*')) {
  const b = e.getBoundingClientRect();
  if (b.width > 0 && (b.right > r.clientWidth + 1 || b.left < -1)) {
   from.push(e.tagName.toLowerCase() + (e.id ? '#' + e.id : '') + (typeof e.className === 'string' && e.className.trim() ? '.' + e.className.trim().split(/\s+/).slice(0, 2).join('.') : ''));
   if (from.length === 5) break;
  }
 }
 return {url: location.href, title: d.title, lang: r.lang, dir: r.dir || getComputedStyle(r).direction, http_status: nav.responseStatus || 0,
  load_ms: Math.round(nav.loadEventEnd || nav.domContentLoadedEventEnd || 0), text_length: text.length,
  visuals: d.querySelectorAll('img,svg,canvas,video,iframe').length, overflow_px: Math.max(0, wide), overflow_from: from,
  broken_images: [...d.images].filter(i => i.complete && !i.naturalWidth && i.currentSrc).map(i => i.currentSrc.slice(0, 200)).slice(0, 10),
  missing_text: want.filter(t => !flat.includes(t.replace(/\s+/g, ' ')))};
}`

var localFailedRequest = regexp.MustCompile(`(?m)^.*\[(?:failed - [^\]]*|[a-z]+ - [45]\d\d|[45]\d\d|net::[^\]]*)\].*$`)
var localConsoleIssue = regexp.MustCompile(`(?m)^.*\[issue\].*$`)
var localConsoleError = regexp.MustCompile(`(?m)^.*\[(?:error|assert)\].*$`)

func localProblems(size string, p localPageFacts) []string {
	var out []string
	add := func(format string, a ...any) { out = append(out, size+": "+fmt.Sprintf(format, a...)) }
	if p.Status >= 400 {
		add("the page answered HTTP %d", p.Status)
	}
	if strings.HasPrefix(p.URL, "chrome-error:") {
		add("the page did not load")
	} else if p.TextLength == 0 && p.Visuals == 0 {
		add("the page is blank")
	}
	if p.OverflowPX > 0 {
		add("the page scrolls sideways by %d px (%s)", p.OverflowPX, strings.Join(p.OverflowFrom, ", "))
	}
	for _, v := range p.BrokenImages {
		add("broken image %s", v)
	}
	for _, v := range p.Missing {
		add("expected text not found: %q", v)
	}
	return out
}

func (w *localWeb) check(ctx context.Context, raw json.RawMessage) ([]localPart, error) {
	var a struct {
		URL    string   `json:"url"`
		Expect []string `json:"expect"`
		Sizes  []string `json:"sizes"`
		Audit  bool     `json:"audit"`
		Keep   bool     `json:"keep_open"`
	}
	if e := localArgs(raw, &a); e != nil {
		return nil, e
	}
	if len(a.Sizes) == 0 {
		a.Sizes = []string{"desktop", "mobile"}
	}
	if len(a.Sizes) > 4 || len(a.Expect) > 20 {
		return nil, errors.New("at most 4 sizes and 20 expected texts")
	}
	want := a.Expect
	if want == nil {
		want = []string{}
	}
	wanted, _ := json.Marshal(want)
	report := map[string]any{}
	problems, notes, shots := []string{}, []string{}, []localPart{}
	for _, size := range a.Sizes {
		// A fresh load per size: many pages choose their layout only once.
		page, e := w.open(ctx, a.URL, size)
		if e != nil && page == 0 {
			return nil, e
		}
		if e != nil {
			problems = append(problems, size+": "+localClip(e.Error(), 400))
			if w.s == nil {
				break
			}
		}
		var p localPageFacts
		if e = w.eval(ctx, page, fmt.Sprintf(localFactsJS, wanted), &p); e != nil {
			problems = append(problems, size+": the page could not be examined: "+localClip(e.Error(), 300))
			if w.s == nil {
				break
			}
		} else {
			report[size] = p
			problems = append(problems, localProblems(size, p)...)
		}
		for name, find := range map[string]*regexp.Regexp{"list_console_messages": localConsoleError, "list_network_requests": localFailedRequest} {
			c, e := w.tool(ctx, name, map[string]any{"pageId": page, "pageSize": 200})
			if e != nil {
				return nil, e
			}
			if name == "list_console_messages" {
				for _, line := range localConsoleIssue.FindAllString(localJoin(c), 10) {
					notes = append(notes, size+": "+localClip(strings.TrimSpace(line), 300))
				}
			}
			label := map[string]string{"list_console_messages": "console", "list_network_requests": "request"}[name]
			for i, line := range find.FindAllString(localJoin(c), -1) {
				if i == 10 {
					problems = append(problems, size+": more "+label+" problems; see web_look")
					break
				}
				problems = append(problems, size+": "+label+" "+localClip(strings.TrimSpace(line), 300))
			}
		}
		if s, e := w.shot(ctx, page, false); e == nil {
			shots = append(shots, localPart{Type: "text", Text: size + ":"}, s)
		} else {
			problems = append(problems, size+": "+localClip(e.Error(), 200))
		}
		if a.Audit && size == a.Sizes[0] && w.s != nil {
			if c, e := w.tool(ctx, "lighthouse_audit", map[string]any{"pageId": page, "mode": "snapshot"}); e == nil {
				report["audit"] = localClip(localJoin(c), 6000)
			} else {
				report["audit"] = "failed: " + localClip(e.Error(), 300)
			}
		}
		if !a.Keep && w.s != nil {
			_, _ = w.tool(ctx, "close_page", map[string]any{"pageId": page})
		}
		if w.s == nil {
			break
		}
	}
	slices.Sort(problems)
	report["ok"], report["problems"] = len(problems) == 0, slices.Compact(problems)
	if len(notes) > 0 {
		report["notes"] = notes // browser advice, not failures
	}
	return append(localJSON(report), shots...), nil
}

// ---- tools ----

func (w *localWeb) locked(run func(context.Context, json.RawMessage) ([]localPart, error)) func(context.Context, json.RawMessage) ([]localPart, error) {
	return func(ctx context.Context, raw json.RawMessage) ([]localPart, error) {
		w.mu.Lock()
		defer w.mu.Unlock()
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		parts, e := run(ctx, raw)
		w.touch()
		return parts, e
	}
}

func (w *localWeb) pageOr(id int) (int, error) {
	if w.s == nil {
		return 0, errors.New("no page is open; use web_open first")
	}
	if id == 0 {
		id = w.page
	}
	if id == 0 {
		return 0, errors.New("no page is open; use web_open first")
	}
	w.page = id
	return id, nil
}

func (w *localWeb) view(ctx context.Context, page int, view string, full bool) ([]localPart, error) {
	switch view {
	case "none":
		return localText("done"), nil
	case "screenshot":
		s, e := w.shot(ctx, page, full)
		if e != nil {
			return nil, e
		}
		return []localPart{s}, nil
	}
	name := map[string]string{"snapshot": "take_snapshot", "console": "list_console_messages", "network": "list_network_requests", "pages": "list_pages"}[view]
	if name == "" {
		return nil, errors.New("view must be snapshot, screenshot, console, network, pages or none")
	}
	args := map[string]any{"pageId": page}
	if view == "pages" {
		args = map[string]any{}
	}
	c, e := w.tool(ctx, name, args)
	if e != nil {
		return nil, e
	}
	return localText("%s", localClip(localJoin(c), 40000)), nil
}

func (w *localWeb) do(ctx context.Context, raw json.RawMessage) ([]localPart, error) {
	var a struct {
		Page   int    `json:"page"`
		Action string `json:"action"`
		UID    string `json:"uid"`
		Role   string `json:"role"`
		Name   string `json:"name"`
		Text   string `json:"text"`
		Key    string `json:"key"`
		URL    string `json:"url"`
		X      *int   `json:"x"`
		Y      *int   `json:"y"`
		Then   string `json:"then"`
	}
	if e := localArgs(raw, &a); e != nil {
		return nil, e
	}
	page, e := w.pageOr(a.Page)
	if e != nil {
		return nil, e
	}
	args := map[string]any{"pageId": page}
	target := func() error {
		if a.UID == "" && a.Name != "" {
			if a.Role == "" {
				return errors.New("give role together with name, for example role button")
			}
			c, e := w.tool(ctx, "take_snapshot", map[string]any{"pageId": page})
			if e != nil {
				return e
			}
			if a.UID, e = browserResolveLocator(c, BrowserLocator{Role: a.Role, Name: a.Name}); e != nil {
				return fmt.Errorf("no single %s named %q on the page; look at a fresh snapshot", a.Role, a.Name)
			}
		}
		if a.UID == "" {
			return errors.New("give uid from a snapshot, or role and name")
		}
		args["uid"] = a.UID
		return nil
	}
	name := a.Action
	switch a.Action {
	case "click", "double_click", "hover":
		if a.Action != "hover" && a.X != nil && a.Y != nil {
			name, args["x"], args["y"] = "click_at", *a.X, *a.Y
		} else if e = target(); e != nil {
			return nil, e
		} else if a.Action != "hover" {
			name = "click"
		}
		if a.Action == "double_click" {
			args["dblClick"] = true
		}
	case "fill":
		if e = target(); e != nil {
			return nil, e
		}
		args["value"] = a.Text
	case "type":
		name, args["text"] = "type_text", a.Text
	case "press":
		if a.Key == "" {
			return nil, errors.New("press needs key, for example Enter or Control+A")
		}
		name, args["key"] = "press_key", a.Key
	case "wait_text":
		if a.Text == "" {
			return nil, errors.New("wait_text needs text")
		}
		name, args["text"], args["timeout"] = "wait_for", []string{a.Text}, 15000
	case "go":
		u, e := localURL(a.URL)
		if e != nil {
			return nil, e
		}
		name, args["type"], args["url"], args["timeout"] = "navigate_page", "url", u, 45000
	case "reload", "back", "forward":
		name, args["type"], args["timeout"] = "navigate_page", a.Action, 45000
	case "accept_dialog":
		name, args["action"] = "handle_dialog", "accept"
		if a.Text != "" {
			args["promptText"] = a.Text
		}
	case "dismiss_dialog":
		name, args["action"] = "handle_dialog", "dismiss"
	case "resize":
		size, e := localViewport(a.Text)
		if e != nil {
			return nil, e
		}
		name, args["viewport"] = "emulate", size
	default:
		return nil, errors.New("unknown action " + strconv.Quote(a.Action))
	}
	if _, e = w.tool(ctx, name, args); e != nil {
		return nil, e
	}
	if a.Then == "" {
		a.Then = "snapshot"
	}
	return w.view(ctx, page, a.Then, false)
}

func (w *localWeb) tools() []localTool {
	str := func(d string) map[string]any { return map[string]any{"type": "string", "description": d} }
	enum := func(d string, v ...string) map[string]any {
		return map[string]any{"type": "string", "enum": v, "description": d}
	}
	page := map[string]any{"type": "integer", "minimum": 1, "description": "Page number from web_open. Default: the last page used."}
	viewport := str("desktop (1280x720), tablet, mobile (390x844), or a size such as 1440x900. Default desktop.")
	return []localTool{
		{Name: "web_check", ReadOnly: true, Run: w.locked(w.check),
			Description: "Test one web page and get a verdict: loads it fresh at each size and reports HTTP status, load time, console errors, failed requests, broken images, sideways scrolling, missing expected text and blank pages, with a screenshot per size. Works with http://localhost. Use it after every change to a site.",
			Schema: localObject([]string{"url"}, map[string]any{"url": str("http or https address"),
				"expect":    map[string]any{"type": "array", "maxItems": 20, "items": map[string]any{"type": "string"}, "description": "Texts that must be visible on the page, in any language"},
				"sizes":     map[string]any{"type": "array", "maxItems": 4, "items": map[string]any{"type": "string"}, "description": "desktop, tablet, mobile or WIDTHxHEIGHT. Default: desktop and mobile."},
				"audit":     map[string]any{"type": "boolean", "description": "Also run a Lighthouse accessibility, SEO and best-practice snapshot (slower)"},
				"keep_open": map[string]any{"type": "boolean", "description": "Leave the pages open for web_do and web_look"}})},
		{Name: "web_open", Description: "Open a page in the test browser and return its page number and an element snapshot. The browser is separate from the owner's and starts signed out.",
			Schema: localObject([]string{"url"}, map[string]any{"url": str("http or https address"), "viewport": viewport}),
			Run: w.locked(func(ctx context.Context, raw json.RawMessage) ([]localPart, error) {
				var a struct {
					URL      string `json:"url"`
					Viewport string `json:"viewport"`
				}
				if e := localArgs(raw, &a); e != nil {
					return nil, e
				}
				id, e := w.open(ctx, a.URL, a.Viewport)
				if e != nil {
					return nil, e
				}
				parts, e := w.view(ctx, id, "snapshot", false)
				return append(localText("page %d", id), parts...), e
			})},
		{Name: "web_look", ReadOnly: true, Description: "Look at an open page: snapshot (elements with uid, role and name), screenshot, console, network, or pages (list of open pages).",
			Schema: localObject([]string{"view"}, map[string]any{"page": page, "view": enum("What to read", "snapshot", "screenshot", "console", "network", "pages"),
				"full_page": map[string]any{"type": "boolean", "description": "Screenshot of the whole page, not only the visible part"}}),
			Run: w.locked(func(ctx context.Context, raw json.RawMessage) ([]localPart, error) {
				var a struct {
					Page int    `json:"page"`
					View string `json:"view"`
					Full bool   `json:"full_page"`
				}
				if e := localArgs(raw, &a); e != nil {
					return nil, e
				}
				id, e := w.pageOr(a.Page)
				if e != nil {
					return nil, e
				}
				return w.view(ctx, id, a.View, a.Full)
			})},
		{Name: "web_do", Run: w.locked(w.do),
			Description: "Do one thing on an open page, then return a fresh view. click, double_click, hover and fill take a uid from the last snapshot, or role and name (exact, for example role button, name Save); click also takes x and y. type writes at the focus. press takes key (Enter, Escape, Control+A). wait_text waits up to 15 s for text. resize takes text (mobile, desktop, 1440x900).",
			Schema: localObject([]string{"action"}, map[string]any{"page": page,
				"action": enum("What to do", "click", "double_click", "hover", "fill", "type", "press", "wait_text", "go", "reload", "back", "forward", "accept_dialog", "dismiss_dialog", "resize"),
				"uid":    str("Element id from the last snapshot"), "role": str("Element role, with name"), "name": str("Exact element name, with role"),
				"text": str("Text for fill, type, wait_text, accept_dialog or resize"), "key": str("Key or chord for press"), "url": str("Address for go"),
				"x": map[string]any{"type": "integer", "minimum": 0}, "y": map[string]any{"type": "integer", "minimum": 0},
				"then": enum("View to return afterwards. Default snapshot.", "snapshot", "screenshot", "console", "network", "none")})},
		{Name: "web_run", Description: "Run a JavaScript function in the open page and return its JSON result, for example () => document.title. Runs only inside the separate test browser.",
			Schema: localObject([]string{"function"}, map[string]any{"page": page, "function": str("A function, for example () => localStorage.length")}),
			Run: w.locked(func(ctx context.Context, raw json.RawMessage) ([]localPart, error) {
				var a struct {
					Page     int    `json:"page"`
					Function string `json:"function"`
				}
				if e := localArgs(raw, &a); e != nil {
					return nil, e
				}
				id, e := w.pageOr(a.Page)
				if e != nil {
					return nil, e
				}
				c, e := w.tool(ctx, "evaluate_script", map[string]any{"pageId": id, "function": a.Function})
				if e != nil {
					return nil, e
				}
				return localText("%s", localClip(localJoin(c), 40000)), nil
			})},
		{Name: "web_close", Description: "Close the test browser and forget everything in it.", Schema: localObject(nil, map[string]any{}),
			Run: w.locked(func(context.Context, json.RawMessage) ([]localPart, error) {
				w.stop()
				return localText("closed"), nil
			})},
	}
}
