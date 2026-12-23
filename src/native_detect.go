package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"image"
	"image/draw"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Everything about the Linux and macOS helper programs that can be decided
// without running them: which one to use, its command line, and what its
// answer means. No build tag, so it is tested on every OS.

// ---- Linux: session and tools ----

type linuxPlan struct {
	Session  string // "x11" | "wayland" | "none"
	Capture  string // tool name or ""
	Pointer  string
	Text     string
	Keys     string
	Unicode  bool
	Problems []string
}

const (
	linuxNoSession   = "No graphical session found (DISPLAY and WAYLAND_DISPLAY are both empty). Desktop control needs the agent to run inside the signed-in desktop session."
	x11NoInput       = "xdotool is not installed. Install it to allow mouse and keyboard control."
	x11NoCapture     = "No screenshot tool found. Install ImageMagick (import), maim, or scrot."
	waylandNoCapture = "This is a Wayland session and no supported screenshot tool is installed. Install grim (sway, Hyprland), or use gnome-screenshot on GNOME or spectacle on KDE. XWayland screenshots are not used because they miss native Wayland windows."
	waylandNoInput   = "This is a Wayland session and ydotool is not installed or its daemon (ydotoold) is not running. Wayland does not let programs send input without it. Install ydotool and start ydotoold, or sign in with an X11 session."
	waylandNoUnicode = "Typing non-English text on this Wayland desktop needs wtype, which works on wlroots compositors only. For Persian text on GNOME or KDE, sign in with an X11 session."

	// ydotool moves a virtual mouse, so whatever the desktop does to a real
	// mouse also bends its aim.
	waylandAim        = "On Wayland, ydotool moves the pointer like a real mouse. Clicks land in the right place only while pointer acceleration is off (flat profile)."
	waylandAimScaling = "On GNOME and KDE Wayland, clicks also need display scaling at 100%, and the top-left hot corner turned off."

	linuxNoIndicator = "The on-screen indicator needs yad, zenity or kdialog. Install one of them; without a visible indicator there is no desktop control."
	linuxNoHotkey    = "no global stop shortcut on Linux; use the Stop button"
	linuxNoConsent   = "No way to ask for approval on this computer. Install zenity or kdialog, or run the agent in a terminal."
)

func detectLinuxSession(env func(string) string) string {
	switch v := env("NABU_LINUX_BACKEND"); v { // for debugging only
	case "x11", "wayland":
		return v
	}
	switch {
	case env("WAYLAND_DISPLAY") != "" || env("XDG_SESSION_TYPE") == "wayland":
		// Also with DISPLAY set: XWayland tools reach X11 programs only.
		return "wayland"
	case env("DISPLAY") != "":
		return "x11"
	}
	return "none"
}

// waylandDesktop is "gnome", "kde", or "" for the rest, which are taken for
// wlroots compositors such as sway and Hyprland.
func waylandDesktop(env func(string) string) string {
	for d := range strings.SplitSeq(strings.ToLower(env("XDG_CURRENT_DESKTOP")), ":") {
		if d == "gnome" || d == "kde" {
			return d
		}
	}
	return ""
}

// planLinuxBackend picks the tools. look must report ydotool only while its
// daemon answers.
func planLinuxBackend(env func(string) string, look func(string) bool) linuxPlan {
	p := linuxPlan{Session: detectLinuxSession(env)}
	problem := func(s string) { p.Problems = append(p.Problems, s) }
	switch p.Session {
	case "x11":
		if look("xdotool") {
			p.Pointer, p.Text, p.Keys, p.Unicode = "xdotool", "xdotool", "xdotool", true
		} else {
			problem(x11NoInput)
		}
		if p.Capture = firstTool(look, "import", "maim", "scrot"); p.Capture == "" {
			problem(x11NoCapture)
		}
	case "wayland":
		desktop := waylandDesktop(env)
		if look("ydotool") {
			p.Pointer, p.Text, p.Keys = "ydotool", "ydotool", "ydotool"
			problem(waylandAim)
			if desktop != "" {
				problem(waylandAimScaling)
			}
		} else {
			problem(waylandNoInput)
		}
		if desktop == "" && look("wtype") {
			p.Text, p.Keys, p.Unicode = "wtype", "wtype", true
		} else if p.Text != "" {
			problem(waylandNoUnicode)
		}
		tool := map[string]string{"": "grim", "gnome": "gnome-screenshot", "kde": "spectacle"}[desktop]
		if p.Capture = firstTool(look, tool); p.Capture == "" {
			problem(waylandNoCapture)
		}
	default:
		problem(linuxNoSession)
	}
	return p
}

func firstTool(look func(string) bool, names ...string) string {
	if i := slices.IndexFunc(names, look); i >= 0 {
		return names[i]
	}
	return ""
}

func (p linuxPlan) tools() []string {
	var out []string
	for _, t := range []string{p.Capture, p.Pointer, p.Text, p.Keys} {
		if t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

func (p linuxPlan) inputProblem() error {
	return errors.New(map[string]string{"x11": x11NoInput, "wayland": waylandNoInput, "none": linuxNoSession}[p.Session])
}

func (p linuxPlan) captureProblem() error {
	return errors.New(map[string]string{"x11": x11NoCapture, "wayland": waylandNoCapture, "none": linuxNoSession}[p.Session])
}

// ydotoolSocket is where ydotool 1.x looks for its daemon.
func ydotoolSocket(env func(string) string) string {
	if s := env("YDOTOOL_SOCKET"); s != "" {
		return s
	}
	if dir := env("XDG_RUNTIME_DIR"); dir != "" {
		return dir + "/.ydotool_socket"
	}
	return "/tmp/.ydotool_socket"
}

// helperEnv is the environment for programs that show the indicator or ask for
// approval. zenity lets ZENITY_CANCEL or DIALOG_CANCEL turn a refusal into exit
// code 0, and yad adds YAD_OPTIONS to its command line, so none of those get
// through.
func helperEnv(environ []string) []string {
	return slices.DeleteFunc(slices.Clone(environ), func(kv string) bool {
		return strings.HasPrefix(kv, "ZENITY_") || strings.HasPrefix(kv, "DIALOG_") || strings.HasPrefix(kv, "YAD_")
	})
}

// ---- Linux: screenshots ----

// linuxCaptureArgs is the command line for a PNG of the whole desktop. toFile
// means it goes to file, otherwise to standard output.
func linuxCaptureArgs(tool, file string) (args []string, toFile bool) {
	switch tool {
	case "import":
		return []string{"-silent", "-window", "root", "png:-"}, false
	case "maim":
		return []string{"-u"}, false
	case "scrot": // only newer versions can write to standard output
		return []string{file}, true
	case "gnome-screenshot":
		return []string{"-f", file}, true
	case "spectacle":
		return []string{"-b", "-n", "-o", file}, true
	}
	return []string{"-"}, false // grim
}

// cropFrame cuts area out of a capture of the whole desktop. The image can have
// more pixels than the desktop has input units.
func cropFrame(img image.Image, desktop, area screenRect) (*captureFrame, error) {
	b := img.Bounds()
	if b.Empty() || desktop.W < 1 || desktop.H < 1 {
		return nil, errors.New("empty screenshot")
	}
	x := func(v int) int { return b.Min.X + (v-desktop.X)*b.Dx()/desktop.W }
	y := func(v int) int { return b.Min.Y + (v-desktop.Y)*b.Dy()/desktop.H }
	cut := image.Rect(x(area.X), y(area.Y), x(area.X+area.W), y(area.Y+area.H))
	if cut.Empty() || !cut.In(b) {
		return nil, fmt.Errorf("the area %+v is outside the desktop %+v", area, desktop)
	}
	if full, ok := img.(*image.RGBA); ok && cut == b && b.Min == (image.Point{}) {
		return &captureFrame{Image: full, Area: area}, nil
	}
	out := image.NewRGBA(image.Rect(0, 0, cut.Dx(), cut.Dy()))
	draw.Draw(out, out.Rect, img, cut.Min, draw.Src)
	return &captureFrame{Image: out, Area: area}, nil
}

// ---- Linux: input ----

// toolCall is one run of a helper program.
type toolCall struct {
	Name  string
	Args  []string
	Stdin string
	Pause time.Duration // wait after it
}

// Mouse buttons for ydotool: the last digit of their Linux key codes.
var linuxButtons = map[string]int{"left": 0, "right": 1, "middle": 2}

// xdo is one xdotool action at pixel coordinates: on a display of 1001 pixels
// the 0-1000 coordinates xdoArgs takes are pixels.
func xdo(a Action) (toolCall, error) {
	args, e := xdoArgs(a, 1001, 1001)
	return toolCall{Name: "xdotool", Args: args}, e
}

// ydoMove goes through the top-left corner, because ydotool only knows
// relative motion.
func ydoMove(x, y int) toolCall {
	return toolCall{Name: "ydotool", Args: []string{"mousemove", "--absolute", strconv.Itoa(x), strconv.Itoa(y)}, Pause: 50 * time.Millisecond}
}

func ydoButton(flags, button int, more ...string) toolCall {
	return toolCall{Name: "ydotool", Args: append(append([]string{"click"}, more...), fmt.Sprintf("0x%02X", flags|button))}
}

func linuxMove(p linuxPlan, x, y int) ([]toolCall, error) {
	switch p.Pointer {
	case "xdotool":
		c, e := xdo(Action{Kind: "move", X: &x, Y: &y})
		return []toolCall{c}, e
	case "ydotool":
		return []toolCall{ydoMove(x, y)}, nil
	}
	return nil, p.inputProblem()
}

func linuxClick(p linuxPlan, x, y int, button string, count int) ([]toolCall, error) {
	b, ok := linuxButtons[button]
	if !ok || count < 1 || count > 3 {
		return nil, fmt.Errorf("cannot click %q %d times", button, count)
	}
	switch p.Pointer {
	case "xdotool":
		c, e := xdo(Action{Kind: "click", X: &x, Y: &y, Button: button, Count: count})
		return []toolCall{c}, e
	case "ydotool":
		return []toolCall{ydoMove(x, y), ydoButton(0xC0, b, "-r", strconv.Itoa(count))}, nil
	}
	return nil, p.inputProblem()
}

func linuxDrag(p linuxPlan, x1, y1, x2, y2 int, button string) ([]toolCall, error) {
	b, ok := linuxButtons[button]
	if !ok {
		return nil, fmt.Errorf("cannot drag with %q", button)
	}
	switch p.Pointer {
	case "xdotool":
		c, e := xdo(Action{Kind: "drag", X: &x1, Y: &y1, X2: &x2, Y2: &y2})
		for i, a := range c.Args {
			if a == "mousedown" || a == "mouseup" {
				c.Args[i+1] = map[string]string{"left": "1", "middle": "2", "right": "3"}[button]
			}
		}
		return []toolCall{c}, e
	case "ydotool":
		const settle = 100 * time.Millisecond
		down, up := ydoButton(0x40, b), ydoButton(0x80, b)
		down.Pause = settle
		calls := []toolCall{ydoMove(x1, y1), down}
		// Relative steps: an absolute move would drag through the corner.
		at := [2]int{x1, y1}
		length := max(x2-x1, x1-x2, y2-y1, y1-y2)
		for _, to := range append(dragPath(x1, y1, x2, y2, 5, max(24, length/16)), [2]int{x2, y2}) {
			calls = append(calls, toolCall{Name: "ydotool", Args: []string{"mousemove", "--", strconv.Itoa(to[0] - at[0]), strconv.Itoa(to[1] - at[1])}})
			at = to
		}
		calls[len(calls)-1].Pause = settle
		return append(calls, up), nil
	}
	return nil, p.inputProblem()
}

// linuxScroll turns the wheel by notches: dy > 0 is down, dx > 0 is right.
func linuxScroll(p linuxPlan, x, y, dx, dy int) ([]toolCall, error) {
	calls, e := linuxMove(p, x, y)
	if e != nil || dx == 0 && dy == 0 {
		return calls, e
	}
	if p.Pointer == "ydotool" {
		return append(calls, toolCall{Name: "ydotool", Args: []string{"mousemove", "--wheel", "--", strconv.Itoa(dx), strconv.Itoa(-dy)}}), nil
	}
	if dy != 0 {
		if calls[0], e = xdo(Action{Kind: "scroll", X: &x, Y: &y, DY: dy}); e != nil {
			return nil, e
		}
	}
	if dx != 0 { // X11 buttons 6 and 7 are the wheel to the left and right
		button := "7"
		if dx < 0 {
			button = "6"
		}
		calls[0].Args = append(calls[0].Args, "click", "--repeat", strconv.Itoa(max(dx, -dx)), "--delay", "30", button)
	}
	return calls, nil
}

var newlines = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// linuxTypeChunk is how much text one helper run types. A run is never killed
// half-way, so this is also how fast typing stops.
const linuxTypeChunk = 50

func linuxType(p linuxPlan, text string) ([]toolCall, error) {
	if _, e := typePlan(text); e != nil {
		return nil, e
	}
	if p.Text == "" {
		return nil, p.inputProblem()
	}
	r := []rune(newlines.Replace(text))
	if p.Text == "ydotool" && slices.ContainsFunc(r, func(c rune) bool { return c > unicode.MaxASCII }) {
		return nil, errors.New(waylandNoUnicode)
	}
	var calls []toolCall
	for part := range slices.Chunk(r, linuxTypeChunk) {
		var c toolCall
		switch p.Text {
		case "xdotool":
			var e error
			if c, e = xdo(Action{Kind: "type", Text: string(part)}); e != nil {
				return nil, e
			}
		case "wtype":
			c = toolCall{Name: "wtype", Args: []string{"-d", "4", "-"}, Stdin: string(part)}
		default:
			c = toolCall{Name: "ydotool", Args: []string{"type", "-d", "8", "-f", "-"}, Stdin: string(part)}
		}
		calls = append(calls, c)
	}
	return calls, nil
}

func linuxKeys(p linuxPlan, keys []string) ([]toolCall, error) {
	if text, ok := chordText(keys); ok {
		return linuxType(p, text)
	}
	switch p.Keys {
	case "xdotool":
		c, e := xdo(Action{Kind: "key", Keys: keys})
		return []toolCall{c}, e
	case "wtype":
		args, e := wtypeKeys(keys)
		return []toolCall{{Name: "wtype", Args: args}}, e
	case "ydotool":
		codes, e := evdevKeys(keys)
		if e != nil {
			return nil, e
		}
		args := []string{"key"}
		for _, c := range codes {
			args = append(args, strconv.Itoa(c)+":1")
		}
		for _, c := range slices.Backward(codes) {
			args = append(args, strconv.Itoa(c)+":0")
		}
		return []toolCall{{Name: "ydotool", Args: args}}, nil
	}
	return nil, p.inputProblem()
}

// wtypeKeys presses the modifiers, types the key and releases them.
func wtypeKeys(keys []string) ([]string, error) {
	mods, key, e := normalizeKeys(keys)
	if e != nil {
		return nil, e
	}
	if key == "" {
		return []string{"-k", "Super_L"}, nil
	}
	name, e := xdoKey(nil, key)
	if e != nil {
		return nil, e
	}
	var press, release []string
	for _, m := range mods {
		if m == "cmd" {
			m = "logo"
		}
		press = append(press, "-M", m)
		release = append(release, "-m", m)
	}
	return append(append(press, "-k", name), release...), nil
}

// evdevCodes are key positions on a US keyboard, from the kernel's
// input-event-codes.h.
var evdevCodes = func() map[string]int {
	codes := map[string]int{
		"ctrl": 29, "shift": 42, "alt": 56, "cmd": 125,
		"esc": 1, "backspace": 14, "tab": 15, "enter": 28, "space": 57, "delete": 111,
		"home": 102, "up": 103, "pageup": 104, "left": 105, "right": 106, "end": 107, "down": 108, "pagedown": 109,
		"f11": 87, "f12": 88,
	}
	for i := 1; i <= 10; i++ {
		codes["f"+strconv.Itoa(i)] = 58 + i
	}
	for first, row := range map[int]string{2: "1234567890-=", 16: "qwertyuiop[]", 30: "asdfghjkl;'`", 43: `\zxcvbnm,./`} {
		for i, c := range row {
			codes[string(c)] = first + i
		}
	}
	return codes
}()

// evdevKeys lists the key codes a shortcut holds down, modifiers first.
func evdevKeys(keys []string) ([]int, error) {
	mods, key, e := normalizeKeys(keys)
	if e != nil {
		return nil, e
	}
	if i := strings.Index(usShifted, key); key != "" && i >= 0 {
		key = usPlain[i : i+1]
		if !slices.Contains(mods, "shift") {
			mods = append(mods, "shift")
		}
	}
	var out []int
	for _, k := range chordKeys(mods, key) {
		c, ok := evdevCodes[k]
		if !ok {
			return nil, fmt.Errorf("key %q is not supported on Linux yet", k)
		}
		out = append(out, c)
	}
	return out, nil
}

// linuxRelease lifts the modifiers and mouse buttons a failed run may have
// left down.
func linuxRelease(p linuxPlan) []toolCall {
	if p.Pointer == "xdotool" {
		return []toolCall{{Name: "xdotool", Args: strings.Fields("keyup ctrl keyup alt keyup shift keyup super mouseup 1 mouseup 2 mouseup 3")}}
	}
	if p.Pointer == "ydotool" {
		return []toolCall{{Name: "ydotool", Args: strings.Fields("key 29:0 56:0 42:0 125:0")}, {Name: "ydotool", Args: strings.Fields("click 0x80 0x81 0x82")}}
	}
	return nil // the virtual keyboard of wtype goes away with it
}

// ---- Linux: indicator ----

// linuxIndicatorTool picks the program that shows the bar. yad has a Stop
// button only and never takes the focus, but on Wayland it cannot stay on top.
func linuxIndicatorTool(session string, look func(string) bool) string {
	switch session {
	case "x11":
		return firstTool(look, "yad", "zenity", "kdialog")
	case "wayland":
		return firstTool(look, "zenity", "kdialog", "yad")
	}
	return ""
}

// linuxIndicatorLevel: raised means the window was asked to stay above the
// others and nothing refused. Wayland has no such request.
func linuxIndicatorLevel(session, tool string, raised bool) string {
	switch {
	case tool == "":
		return "none"
	case session == "x11" && raised:
		return "topmost"
	}
	return "window"
}

// linuxIndicatorText names the end time instead of counting down: a dialog
// cannot change its text, and a countdown that stands still is wrong.
func linuxIndicatorText(o indicatorOptions) string {
	text, _ := indicatorText(o.Lang, 0, "")
	fa := indicatorLang(o.Lang) == "fa"
	var more []string
	if c := cleanLabel(o.Client, 60); c != "" {
		more = append(more, c)
	}
	if !o.Expires.IsZero() {
		if clock := o.Expires.Local().Format("15:04"); fa {
			more = append(more, "تا ساعت "+persianDigits(clock))
		} else {
			more = append(more, "until "+clock)
		}
	}
	if len(more) == 0 {
		return text
	}
	if fa {
		return text + "\n" + strings.Join(more, "، ")
	}
	return text + "\n" + strings.Join(more, ", ")
}

// linuxIndicatorArgs shows a small window whose only button ends the session.
// Exit code 0 is that button; every other exit also ends the session.
func linuxIndicatorArgs(tool, title, text, stop string) []string {
	switch tool {
	case "yad":
		return []string{"--title=" + title, "--text=" + escapeBackslash(text), "--no-markup", "--button=" + stop + ":0",
			"--on-top", "--sticky", "--undecorated", "--skip-taskbar", "--no-focus", "--no-escape", "--borders=8"}
	case "kdialog":
		return []string{"--title", title, "--ok-label", stop, "--msgbox", kdialogText(text, false)}
	}
	return []string{"--info", "--no-markup", "--title=" + title, "--text=" + text, "--ok-label=" + stop}
}

func linuxNotifyArgs(text string) []string {
	return []string{"-a", "Nabu Commander", "Nabu Commander", escapeBackslash(html.EscapeString(text))}
}

// escapeBackslash is for programs that expand \n and the like in their
// arguments; text from outside must not gain line breaks that way.
func escapeBackslash(s string) string { return strings.ReplaceAll(s, `\`, `\\`) }

// kdialogText turns plain text into markup kdialog shows as it is. kdialog
// guesses whether a text is HTML, so an unescaped one could format itself, and
// it does not wrap long lines.
func kdialogText(s string, rtl bool) string {
	var lines []string
	for line := range strings.SplitSeq(s, "\n") {
		for _, part := range wrapLine(line, 80) {
			lines = append(lines, html.EscapeString(part))
		}
	}
	open := "<div>"
	if rtl {
		open = `<div dir="rtl">`
	}
	return open + escapeBackslash(strings.Join(lines, "<br>")) + "</div>"
}

// wrapLine breaks a line at spaces, and inside words longer than n runes.
func wrapLine(line string, n int) []string {
	var out []string
	var cur []rune
	for word := range strings.FieldsSeq(line) {
		w := []rune(word)
		if len(cur) > 0 && len(cur)+1+len(w) > n {
			out, cur = append(out, string(cur)), nil
		}
		if len(cur) > 0 {
			cur = append(cur, ' ')
		}
		for cur = append(cur, w...); len(cur) > n; cur = cur[n:] {
			out = append(out, string(cur[:n]))
		}
	}
	return append(out, string(cur))
}

var xrandrMonitor = regexp.MustCompile(`(?m)^\s*\d+:\s+\+?(\*?)(\S+)\s+(\d+)/\d+x(\d+)/\d+\+(-?\d+)\+(-?\d+)`)

// parseMonitors reads "xrandr --listactivemonitors": the primary first, then
// left to right.
func parseMonitors(out string) []displayInfo {
	var ds []displayInfo
	for _, m := range xrandrMonitor.FindAllStringSubmatch(out, -1) {
		num := func(i int) int { n, _ := strconv.Atoi(m[i]); return n }
		ds = append(ds, displayInfo{Primary: m[1] == "*", Name: m[2], Rect: screenRect{num(5), num(6), num(3), num(4)}})
	}
	slices.SortStableFunc(ds, func(a, b displayInfo) int {
		switch {
		case a.Primary != b.Primary && a.Primary:
			return -1
		case a.Primary != b.Primary:
			return 1
		}
		return cmp.Or(cmp.Compare(a.Rect.X, b.Rect.X), cmp.Compare(a.Rect.Y, b.Rect.Y))
	})
	for i := range ds {
		ds[i].Index = i
		ds[i].Primary = i == 0
	}
	return ds
}

// parseShellInts reads the numeric NAME=VALUE lines xdotool --shell prints.
func parseShellInts(out string) map[string]int {
	v := map[string]int{}
	for line := range strings.Lines(out) {
		if k, s, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			if n, e := strconv.Atoi(s); e == nil {
				v[k] = n
			}
		}
	}
	return v
}

// parseWindowID takes the first X11 window number xdotool printed, or "".
func parseWindowID(out string) string {
	id, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	if _, e := strconv.ParseUint(id, 10, 64); e != nil {
		return ""
	}
	return id
}

// ---- Approval prompts ----

// consentMinRead: nobody reads a prompt faster than this. An approval that
// comes sooner was a click or key meant for the window the prompt covered.
const consentMinRead = time.Second

// askReadably asks again when the approval came too soon. ask must stop
// answering "yes" once its time is up.
func askReadably(ask func() string) string {
	for {
		asked := time.Now()
		if a := ask(); a != "yes" || time.Since(asked) >= consentMinRead {
			return a
		}
	}
}

func timeoutSeconds(d time.Duration) string {
	return strconv.Itoa(max(1, int((d+time.Second-1)/time.Second)))
}

// linuxPrompters lists the dialogs that can ask, best first.
func linuxPrompters(c confirmSpec, session string, look func(string) bool) []toolCall {
	if session == "none" {
		return nil
	}
	var out []toolCall
	if look("zenity") {
		out = append(out, toolCall{Name: "zenity", Args: []string{"--question", "--no-markup", "--title=" + c.Title, "--text=" + c.Body,
			"--ok-label=" + c.Yes, "--cancel-label=" + c.No, "--default-cancel", "--timeout=" + timeoutSeconds(c.Timeout), "--width=420"}})
	}
	if look("kdialog") {
		// kdialog cannot make No the default of a yes/no box, so a stray Enter
		// would approve there. In this list Enter means Deny. The dots keep
		// letters typed by accident from selecting an entry.
		out = append(out, toolCall{Name: "kdialog", Args: []string{"--title", c.Title, "--radiolist", kdialogText(c.Body, c.RTL),
			"deny", "• " + c.No, "on", "allow", "• " + c.Yes, "off"}})
	}
	return out
}

// linuxPromptAnswer reads how a dialog ended. Only its one exact form of
// approval is "yes"; "unavailable" means nobody saw it.
func linuxPromptAnswer(tool string, code int, stdout, stderr string) string {
	low := strings.ToLower(stderr)
	noScreen := strings.Contains(low, "open display") || strings.Contains(low, "connect to display")
	switch {
	case code == 0 && tool == "zenity":
		return "yes"
	case code == 0 && tool == "kdialog":
		if strings.TrimSpace(stdout) == "allow" {
			return "yes"
		}
		return "no"
	case noScreen:
		return "unavailable"
	case code == 1:
		return "no"
	case code == 5 && tool == "zenity":
		return "timeout"
	}
	return "error"
}

func linuxTerminalText(c confirmSpec) string {
	hint := "Type allow and press Enter within " + timeoutSeconds(c.Timeout) + " seconds to agree. Anything else denies."
	if c.RTL {
		hint = "برای اجازه دادن، ظرف " + persianDigits(timeoutSeconds(c.Timeout)) + " ثانیه کلمه allow را بنویسید و Enter بزنید. هر چیز دیگری یعنی رد کردن."
	}
	return "\n" + c.Title + "\n\n" + c.Body + "\n\n" + hint + "\n> "
}

func terminalAnswer(line string) string {
	if strings.EqualFold(strings.TrimSpace(line), "allow") {
		return "yes"
	}
	return "no"
}

// visibleText shows characters that could hide or reorder text as \u codes.
// Line breaks stay, and so do the two joiners Persian needs.
func visibleText(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r != '\n' && r != '\u200c' && r != '\u200d' && (unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp)) {
			fmt.Fprintf(&b, `\u%04x`, r)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ---- macOS ----

const (
	macNoHUD    = "The on-screen indicator app (nabu-pilot-hud) is missing; reinstall Nabu Commander."
	macNoInput  = "macOS has not allowed Nabu Commander to control this Mac. Open System Settings > Privacy & Security > Accessibility and turn on Nabu Commander. Nabu Commander cannot turn this on by itself."
	macNoAnswer = "macOS did not say whether Nabu Commander may control this Mac. Check System Settings > Privacy & Security > Accessibility."
	macNoScreen = "macOS has not allowed screen recording for Nabu Commander. Open System Settings > Privacy & Security > Screen Recording and turn on Nabu Commander. Without it, screenshots show only the desktop picture."
)

// macConfirmScript gets every text as an argument; nothing is built into it.
const macConfirmScript = `on run argv
 set r to display dialog (item 2 of argv) with title (item 1 of argv) buttons {item 3 of argv, item 4 of argv} default button 1 cancel button 1 giving up after ((item 5 of argv) as integer)
 if gave up of r then return "timeout"
 if button returned of r is (item 4 of argv) then return "yes"
 return "no"
end run`

func macConfirmArgs(c confirmSpec) []string {
	return []string{"-e", macConfirmScript, c.Title, c.Body, c.No, c.Yes, timeoutSeconds(c.Timeout)}
}

func macConfirmAnswer(code int, stdout, stderr string) string {
	switch answer := strings.TrimSpace(stdout); {
	case code == 0 && (answer == "yes" || answer == "no" || answer == "timeout"):
		return answer
	case strings.Contains(stderr, "(-128)"): // the cancel button, which is Deny
		return "no"
	case strings.Contains(stderr, "(-1713)"): // no user interaction allowed
		return "unavailable"
	}
	return "error"
}

// macPermission reads a permission check: "yes", "no", or "" when it could not
// be made.
func macPermission(out []byte, e error) string {
	if e != nil {
		return ""
	}
	switch strings.TrimSpace(string(out)) {
	case "true", "1":
		return "yes"
	case "false", "0":
		return "no"
	}
	return ""
}

// macPointer is the JSON argument of macMouseJXA and macScrollJXA. The scripts
// take thousandths of the display; as fractions these hit every point.
type macPointer struct {
	Action string  `json:"action"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	X2     float64 `json:"x2"`
	Y2     float64 `json:"y2"`
	Button string  `json:"button,omitempty"`
	Count  int     `json:"count,omitempty"`
	DY     int     `json:"dy,omitempty"`
}

func macPointerArgs(script string, display screenRect, action macPointer, points ...int) []string {
	rel := func(i int) float64 {
		size := []int{display.W, display.H}[i%2]
		return float64(points[i]) * 1000 / float64(max(size-1, 1))
	}
	action.X, action.Y = rel(0), rel(1)
	if len(points) == 4 {
		action.X2, action.Y2 = rel(2), rel(3)
	}
	b, _ := json.Marshal(action)
	return []string{"-l", "JavaScript", "-e", script, string(b)}
}

// macCheckArgs calls a C function that takes nothing and answers yes or no.
// The function is bound by hand because the bridge does not know all of them.
func macCheckArgs(framework, function string) []string {
	return []string{"-l", "JavaScript", "-e", fmt.Sprintf("ObjC.import('%s'); ObjC.bindFunction('%s', ['bool', []]); $.%[2]s()", framework, function)}
}

// macDisplayJXA prints the size of the main display in points and its scale.
const macDisplayJXA = `ObjC.import('AppKit');
var s = $.NSScreen.screens.objectAtIndex(0);
[s.frame.size.width, s.frame.size.height, s.backingScaleFactor].join(' ')`

func parseMacDisplay(out string) (displayInfo, error) {
	var w, h, scale float64
	if _, e := fmt.Sscan(out, &w, &h, &scale); e != nil || w < 1 || h < 1 {
		return displayInfo{}, fmt.Errorf("display size: unexpected answer %q", clip(out, 80))
	}
	return displayInfo{Primary: true, Rect: screenRect{W: int(w), H: int(h)}, Scale: int(scale * 100)}, nil
}

const macCursorJXA = `ObjC.import('CoreGraphics');
var p = $.CGEventGetLocation($.CGEventCreate($()));
[Math.floor(p.x), Math.floor(p.y)].join(' ')`

const macFrontAppJXA = `ObjC.import('AppKit'); $.NSWorkspace.sharedWorkspace.frontmostApplication.localizedName.js`

// macReleaseJXA lifts Command, Shift, Option, Control and the mouse buttons.
const macReleaseJXA = `ObjC.import('CoreGraphics');
[55, 56, 58, 59].forEach(function (code) { $.CGEventPost($.kCGHIDEventTap, $.CGEventCreateKeyboardEvent($(), code, false)); });
var p = $.CGEventGetLocation($.CGEventCreate($()));
[[$.kCGEventLeftMouseUp, $.kCGMouseButtonLeft], [$.kCGEventRightMouseUp, $.kCGMouseButtonRight], [$.kCGEventOtherMouseUp, $.kCGMouseButtonCenter]].forEach(function (b) {
  $.CGEventPost($.kCGHIDEventTap, $.CGEventCreateMouseEvent($(), b[0], p, b[1]));
});`

// macTypeChunk is how much text one helper run types, see linuxTypeChunk.
const macTypeChunk = 200

func macType(text string) ([][]string, error) {
	if _, e := typePlan(text); e != nil {
		return nil, e
	}
	var runs [][]string
	for part := range slices.Chunk([]rune(newlines.Replace(text)), macTypeChunk) {
		runs = append(runs, []string{"-l", "JavaScript", "-e", macTypeJXA, string(part)})
	}
	return runs, nil
}

// macControlLine is the second line of the Mac bar: who is in control and what
// was done last.
func macControlLine(client, action string) string {
	client, action = cleanLabel(client, 60), cleanLabel(action, 60)
	if client != "" && action != "" {
		return client + " · " + action
	}
	return client + action
}
