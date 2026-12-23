package main

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func fakeEnv(kv ...string) func(string) string {
	return func(k string) string {
		for _, e := range kv {
			if name, v, _ := strings.Cut(e, "="); name == k {
				return v
			}
		}
		return ""
	}
}

func fakeLook(names string) func(string) bool {
	return func(n string) bool { return slices.Contains(strings.Fields(names), n) }
}

func TestDetectLinuxSession(t *testing.T) {
	for want, envs := range map[string][][]string{
		"x11":     {{"DISPLAY=:0"}, {"DISPLAY=:0", "XDG_SESSION_TYPE=x11"}, {"WAYLAND_DISPLAY=wayland-0", "NABU_LINUX_BACKEND=x11"}},
		"wayland": {{"WAYLAND_DISPLAY=wayland-0", "DISPLAY=:0"}, {"XDG_SESSION_TYPE=wayland", "DISPLAY=:0"}, {"WAYLAND_DISPLAY=wayland-0"}, {"DISPLAY=:0", "NABU_LINUX_BACKEND=wayland"}, {"WAYLAND_DISPLAY=w", "NABU_LINUX_BACKEND=auto"}},
		"none":    {{}, {"XDG_SESSION_TYPE=tty"}, {"NABU_LINUX_BACKEND=auto"}},
	} {
		for _, env := range envs {
			if got := detectLinuxSession(fakeEnv(env...)); got != want {
				t.Errorf("%v: %s, want %s", env, got, want)
			}
		}
	}
}

func TestLinuxDetect(t *testing.T) {
	const (
		noSession   = "No graphical session found (DISPLAY and WAYLAND_DISPLAY are both empty). Desktop control needs the agent to run inside the signed-in desktop session."
		xNoInput    = "xdotool is not installed. Install it to allow mouse and keyboard control."
		xNoCapture  = "No screenshot tool found. Install ImageMagick (import), maim, or scrot."
		wNoCapture  = "This is a Wayland session and no supported screenshot tool is installed. Install grim (sway, Hyprland), or use gnome-screenshot on GNOME or spectacle on KDE. XWayland screenshots are not used because they miss native Wayland windows."
		wNoInput    = "This is a Wayland session and ydotool is not installed or its daemon (ydotoold) is not running. Wayland does not let programs send input without it. Install ydotool and start ydotoold, or sign in with an X11 session."
		wNoUnicode  = "Typing non-English text on this Wayland desktop needs wtype, which works on wlroots compositors only. For Persian text on GNOME or KDE, sign in with an X11 session."
		every       = "import maim scrot grim gnome-screenshot spectacle xdotool ydotool wtype"
		x11         = "DISPLAY=:0"
		wlroots     = "XDG_CURRENT_DESKTOP=sway"
		gnome       = "XDG_CURRENT_DESKTOP=ubuntu:GNOME"
		kde         = "XDG_CURRENT_DESKTOP=KDE"
		aim, scaled = waylandAim, waylandAimScaling
	)
	xdo := func(capture string, problems ...string) linuxPlan {
		return linuxPlan{"x11", capture, "xdotool", "xdotool", "xdotool", true, problems}
	}
	for _, c := range []struct {
		env, tools string
		want       linuxPlan
	}{
		{x11, every, xdo("import")},
		{x11, "maim scrot xdotool", xdo("maim")},
		{x11, "scrot xdotool", xdo("scrot")},
		{x11, "xdotool grim", xdo("", xNoCapture)},
		{x11, "import ydotool wtype", linuxPlan{Session: "x11", Capture: "import", Problems: []string{xNoInput}}},
		{wlroots, every, linuxPlan{"wayland", "grim", "ydotool", "wtype", "wtype", true, []string{aim}}},
		{wlroots, "grim ydotool", linuxPlan{"wayland", "grim", "ydotool", "ydotool", "ydotool", false, []string{aim, wNoUnicode}}},
		{wlroots, "grim wtype", linuxPlan{"wayland", "grim", "", "wtype", "wtype", true, []string{wNoInput}}},
		{gnome, every, linuxPlan{"wayland", "gnome-screenshot", "ydotool", "ydotool", "ydotool", false, []string{aim, scaled, wNoUnicode}}},
		{kde, every, linuxPlan{"wayland", "spectacle", "ydotool", "ydotool", "ydotool", false, []string{aim, scaled, wNoUnicode}}},
		{kde, "spectacle", linuxPlan{Session: "wayland", Capture: "spectacle", Problems: []string{wNoInput}}},
		{gnome, "import maim scrot xdotool grim wtype", linuxPlan{Session: "wayland", Problems: []string{wNoInput, wNoCapture}}},
		{"", every, linuxPlan{Session: "none", Problems: []string{noSession}}},
	} {
		env := []string{c.env}
		if strings.HasPrefix(c.env, "XDG") {
			env = append(env, "WAYLAND_DISPLAY=wayland-0", "DISPLAY=:0")
		}
		if got := planLinuxBackend(fakeEnv(env...), fakeLook(c.tools)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s with %s:\n got %+v\nwant %+v", c.env, c.tools, got, c.want)
		}
	}
	if got := xdo("import").tools(); !slices.Equal(got, []string{"import", "xdotool"}) {
		t.Error("tools", got)
	}
	for session, want := range map[string][2]string{"x11": {xNoInput, xNoCapture}, "wayland": {wNoInput, wNoCapture}, "none": {noSession, noSession}} {
		p := linuxPlan{Session: session}
		if p.inputProblem().Error() != want[0] || p.captureProblem().Error() != want[1] {
			t.Error("wrong problem for", session)
		}
	}
}

func TestYdotoolSocket(t *testing.T) {
	for want, env := range map[string][]string{
		"/s/y":                        {"YDOTOOL_SOCKET=/s/y", "XDG_RUNTIME_DIR=/run/user/1"},
		"/run/user/1/.ydotool_socket": {"XDG_RUNTIME_DIR=/run/user/1"},
		"/tmp/.ydotool_socket":        nil,
	} {
		if got := ydotoolSocket(fakeEnv(env...)); got != want {
			t.Errorf("%v: %s", env, got)
		}
	}
}

// Every command line for a pointer or keyboard action.
func TestLinuxInputCommands(t *testing.T) {
	x := linuxPlan{Session: "x11", Pointer: "xdotool", Text: "xdotool", Keys: "xdotool"}
	y := linuxPlan{Session: "wayland", Pointer: "ydotool", Text: "ydotool", Keys: "ydotool"}
	w := linuxPlan{Session: "wayland", Pointer: "ydotool", Text: "wtype", Keys: "wtype"}
	show := func(calls []toolCall, e error) string {
		if e != nil {
			return "error: " + e.Error()
		}
		var out []string
		for _, c := range calls {
			s := c.Name + " " + strings.Join(c.Args, " ")
			if c.Stdin != "" {
				s += " < " + c.Stdin
			}
			out = append(out, s)
		}
		return strings.Join(out, "\n")
	}
	const at = "xdotool mousemove 1917 1079 sleep 0.05"
	const yat = "ydotool mousemove --absolute 1917 1079"
	for _, c := range []struct{ name, got, want string }{
		{"x move", show(linuxMove(x, 1917, 1079)), at},
		{"x click", show(linuxClick(x, 1917, 1079, "right", 2)), at + " click --repeat 2 --delay 80 3"},
		{"x drag", show(linuxDrag(x, 1917, 1079, 5, 6, "left")), at + " mousedown 1 sleep 0.1 mousemove 5 6 sleep 0.05 sleep 0.1 mouseup 1"},
		{"x drag middle", show(linuxDrag(x, 1917, 1079, 5, 6, "middle")), at + " mousedown 2 sleep 0.1 mousemove 5 6 sleep 0.05 sleep 0.1 mouseup 2"},
		{"x down", show(linuxScroll(x, 1917, 1079, 0, 3)), at + " click --repeat 3 --delay 30 5"},
		{"x up", show(linuxScroll(x, 1917, 1079, 0, -3)), at + " click --repeat 3 --delay 30 4"},
		{"x right", show(linuxScroll(x, 1917, 1079, 2, 0)), at + " click --repeat 2 --delay 30 7"},
		{"x up and left", show(linuxScroll(x, 1917, 1079, -2, -1)), at + " click --repeat 1 --delay 30 4 click --repeat 2 --delay 30 6"},
		{"x type", show(linuxType(x, "-a سلام\r\n")), "xdotool type --clearmodifiers --delay 12 -- -a سلام\n"},
		{"x key", show(linuxKeys(x, []string{"ctrl", "shift", "left"})), "xdotool key --clearmodifiers ctrl+shift+Left"},
		{"x super", show(linuxKeys(x, []string{"cmd"})), "xdotool key --clearmodifiers super"},

		{"y move", show(linuxMove(y, 1917, 1079)), yat},
		{"y click", show(linuxClick(y, 1917, 1079, "left", 1)), yat + "\nydotool click -r 1 0xC0"},
		{"y triple", show(linuxClick(y, 1917, 1079, "middle", 3)), yat + "\nydotool click -r 3 0xC2"},
		{"y drag", show(linuxDrag(y, 100, 100, 70, 140, "right")), "ydotool mousemove --absolute 100 100\nydotool click 0x41\n" +
			"ydotool mousemove -- -3 5\nydotool mousemove -- -18 24\nydotool mousemove -- -9 11\nydotool click 0x81"},
		{"y scroll", show(linuxScroll(y, 1917, 1079, -1, 2)), yat + "\nydotool mousemove --wheel -- -1 -2"},
		{"y type", show(linuxType(y, `a\n"b"`)), `ydotool type -d 8 -f - < a\n"b"`},
		{"y type Persian", show(linuxType(y, "سلام")), "error: " + waylandNoUnicode},
		{"y key", show(linuxKeys(y, []string{"ctrl", "alt", "delete"})), "ydotool key 29:1 56:1 111:1 111:0 56:0 29:0"},
		{"y shifted", show(linuxKeys(y, []string{"ctrl", "+"})), "ydotool key 29:1 42:1 13:1 13:0 42:0 29:0"},
		{"y super", show(linuxKeys(y, []string{"cmd"})), "ydotool key 125:1 125:0"},

		{"w type", show(linuxType(w, "سلام -")), "wtype -d 4 - < سلام -"},
		{"w key", show(linuxKeys(w, []string{"cmd", "shift", "enter"})), "wtype -M logo -M shift -k Return -m logo -m shift"},
		{"w super", show(linuxKeys(w, []string{"cmd"})), "wtype -k Super_L"},

		{"control character", show(linuxType(x, "a\x1b")), show(linuxType(w, "a\x1b"))},
		{"bad button", show(linuxClick(y, 1, 1, "side", 1)), `error: cannot click "side" 1 times`},
		{"no pointer", show(linuxMove(linuxPlan{Session: "wayland"}, 1, 1)), "error: " + waylandNoInput},
		{"no keys", show(linuxKeys(linuxPlan{Session: "x11"}, []string{"esc"})), "error: " + x11NoInput},
		{"no text", show(linuxType(linuxPlan{Session: "none"}, "a")), "error: " + linuxNoSession},
	} {
		if c.got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, c.got, c.want)
		}
	}
	if got := show(linuxType(x, "a\x1b")); !strings.HasPrefix(got, "error: ") {
		t.Error("control character typed:", got)
	}
}

func TestLinuxTypeChunks(t *testing.T) {
	text := strings.Repeat("سلام ", 41)
	calls, e := linuxType(linuxPlan{Text: "wtype"}, text)
	if e != nil || len(calls) != 5 {
		t.Fatal(len(calls), e)
	}
	got := ""
	for _, c := range calls {
		got += c.Stdin
	}
	if got != text {
		t.Error("text changed in pieces")
	}
}

func TestEvdevCodes(t *testing.T) {
	// From the kernel's include/uapi/linux/input-event-codes.h.
	for k, want := range map[string]int{"1": 2, "0": 11, "-": 12, "=": 13, "q": 16, "p": 25, "[": 26, "]": 27, "a": 30, "l": 38, ";": 39, "'": 40, "`": 41,
		`\`: 43, "z": 44, "m": 50, ",": 51, ".": 52, "/": 53, "f1": 59, "f10": 68, "f11": 87, "f12": 88} {
		if evdevCodes[k] != want {
			t.Errorf("%s is %d, want %d", k, evdevCodes[k], want)
		}
	}
	for name := range keyNamed {
		if _, e := evdevKeys([]string{name}); e != nil {
			t.Error(e)
		}
	}
	for i := range usPlain {
		plain, e1 := evdevKeys([]string{"ctrl", usPlain[i : i+1]})
		shifted, e2 := evdevKeys([]string{"ctrl", usShifted[i : i+1]})
		if e1 != nil || e2 != nil || len(plain) != 2 || !slices.Equal(shifted, []int{29, 42, plain[1]}) {
			t.Errorf("%c %c: %v %v %v %v", usPlain[i], usShifted[i], plain, shifted, e1, e2)
		}
	}
}

func TestLinuxRelease(t *testing.T) {
	if got := linuxRelease(linuxPlan{Pointer: "xdotool"}); len(got) != 1 || strings.Contains(strings.Join(got[0].Args, " "), "down") {
		t.Error(got)
	}
	if got := linuxRelease(linuxPlan{Pointer: "ydotool"}); len(got) != 2 || strings.Contains(strings.Join(got[0].Args, " "), ":1") {
		t.Error(got)
	}
	if got := linuxRelease(linuxPlan{Text: "wtype"}); len(got) != 0 {
		t.Error(got)
	}
}

func TestLinuxCaptureArgs(t *testing.T) {
	for tool, want := range map[string]string{
		"import": "-silent -window root png:-", "maim": "-u", "grim": "-",
		"scrot": "> F", "gnome-screenshot": "> -f F", "spectacle": "> -b -n -o F",
	} {
		args, toFile := linuxCaptureArgs(tool, "F")
		got := strings.Join(args, " ")
		if toFile {
			got = "> " + got
		}
		if got != want {
			t.Errorf("%s: %s, want %s", tool, got, want)
		}
	}
}

func TestCropFrame(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 8, 4))
	img.SetRGBA(6, 2, color.RGBA{1, 2, 3, 255})
	desktop := screenRect{W: 4, H: 2} // two pixels for each input unit
	f, e := cropFrame(img, desktop, screenRect{2, 0, 2, 2})
	if e != nil || f.Image.Rect != image.Rect(0, 0, 4, 4) || f.Image.RGBAAt(2, 2) != (color.RGBA{1, 2, 3, 255}) || f.Area != (screenRect{2, 0, 2, 2}) {
		t.Fatalf("%+v %v", f, e)
	}
	if f, e = cropFrame(img, desktop, desktop); e != nil || f.Image != img {
		t.Error("whole desktop was copied", e)
	}
	for _, bad := range []screenRect{{3, 0, 2, 2}, {-1, 0, 2, 2}, {0, 0, 0, 2}, {0, 0, 4, 3}} {
		if _, e = cropFrame(img, desktop, bad); e == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	if _, e = cropFrame(image.NewRGBA(image.Rectangle{}), desktop, desktop); e == nil {
		t.Error("empty screenshot accepted")
	}
}

func TestParseMonitors(t *testing.T) {
	got := parseMonitors("Monitors: 3\n 0: +HDMI-1 2560/597x1440/336+1920+0  HDMI-1\n 1: +*eDP-1 1920/344x1080/193+0+360  eDP-1\n 2: +DP-2 1280/300x1024/200+-1280+0  DP-2\n")
	want := []displayInfo{
		{Index: 0, Primary: true, Name: "eDP-1", Rect: screenRect{0, 360, 1920, 1080}},
		{Index: 1, Name: "DP-2", Rect: screenRect{-1280, 0, 1280, 1024}},
		{Index: 2, Name: "HDMI-1", Rect: screenRect{1920, 0, 2560, 1440}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
	if got = parseMonitors(" 0: screen 1280/320x800/200+0+0\n"); len(got) != 1 || !got[0].Primary {
		t.Errorf("one display must be the primary: %+v", got)
	}
	if got = parseMonitors("RandR 1.5 not supported\n"); got != nil {
		t.Errorf("%+v", got)
	}
}

func TestToolAnswers(t *testing.T) {
	v := parseShellInts("WINDOW=12\nX=-5\nY=7\nWIDTH=300\nnoise\nNAME=x\n")
	if v["X"] != -5 || v["Y"] != 7 || v["WIDTH"] != 300 || len(v) != 4 {
		t.Error(v)
	}
	for out, want := range map[string]string{"123\n": "123", "123\n456\n": "123", "": "", "0x12": "", "-5": "", "1; rm": ""} {
		if got := parseWindowID(out); got != want {
			t.Errorf("%q: %q", out, got)
		}
	}
}

func TestHelperEnv(t *testing.T) {
	in := []string{"PATH=/bin", "ZENITY_CANCEL=0", "DIALOG_ESC=0", "YAD_OPTIONS=--no-buttons", "DISPLAY=:0"}
	if got := helperEnv(in); !slices.Equal(got, []string{"PATH=/bin", "DISPLAY=:0"}) || in[1] != "ZENITY_CANCEL=0" {
		t.Error(got, in)
	}
}

func TestLinuxIndicator(t *testing.T) {
	for _, c := range []struct{ session, tools, want string }{
		{"x11", "yad zenity kdialog", "yad"}, {"x11", "kdialog zenity", "zenity"}, {"x11", "kdialog", "kdialog"}, {"x11", "", ""},
		{"wayland", "yad zenity kdialog", "zenity"}, {"wayland", "yad kdialog", "kdialog"}, {"wayland", "yad", "yad"}, {"none", "yad zenity", ""},
	} {
		if got := linuxIndicatorTool(c.session, fakeLook(c.tools)); got != c.want {
			t.Errorf("%s with %s: %q", c.session, c.tools, got)
		}
	}
	for _, c := range []struct {
		session, tool string
		raised        bool
		want          string
	}{{"x11", "yad", true, "topmost"}, {"x11", "zenity", false, "window"}, {"wayland", "zenity", true, "window"}, {"x11", "", true, "none"}} {
		if got := linuxIndicatorLevel(c.session, c.tool, c.raised); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}

	until := time.Date(2026, 12, 23, 9, 5, 0, 0, time.Local)
	for _, c := range []struct {
		o    indicatorOptions
		want string
	}{
		{indicatorOptions{Lang: "en"}, "AI is controlling this computer"},
		{indicatorOptions{Lang: "en", Client: "Helper\n\u202etool", Expires: until}, "AI is controlling this computer\nHelper tool, until 09:05"},
		{indicatorOptions{Lang: "fa", Client: "دستیار", Expires: until}, "هوش مصنوعی در حال کنترل این رایانه است\nدستیار، تا ساعت ۰۹:۰۵"},
	} {
		if got := linuxIndicatorText(c.o); got != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}

	const text = "Tom & <b>Ann</b> C:\\new\nuntil 09:05"
	for tool, want := range map[string]string{
		"yad":     `--title=T|--text=Tom & <b>Ann</b> C:\\new` + "\n" + `until 09:05|--no-markup|--button=Stop:0|--on-top|--sticky|--undecorated|--skip-taskbar|--no-focus|--no-escape|--borders=8`,
		"zenity":  `--info|--no-markup|--title=T|--text=` + text + `|--ok-label=Stop`,
		"kdialog": `--title|T|--ok-label|Stop|--msgbox|<div>Tom &amp; &lt;b&gt;Ann&lt;/b&gt; C:\\new<br>until 09:05</div>`,
	} {
		if got := strings.Join(linuxIndicatorArgs(tool, "T", text, "Stop"), "|"); got != want {
			t.Errorf("%s:\n got %s\nwant %s", tool, got, want)
		}
	}
	if got := linuxNotifyArgs(`a <b> \n`); got[len(got)-1] != `a &lt;b&gt; \\n` {
		t.Error(got)
	}
}

func TestWrapLine(t *testing.T) {
	if got := wrapLine("one two  three", 7); !slices.Equal(got, []string{"one two", "three"}) {
		t.Errorf("%q", got)
	}
	if got := wrapLine(strings.Repeat("س", 20), 8); len(got) != 3 || got[0] != strings.Repeat("س", 8) || got[2] != strings.Repeat("س", 4) {
		t.Errorf("%q", got)
	}
	if got := wrapLine("", 8); !slices.Equal(got, []string{""}) {
		t.Errorf("%q", got)
	}
}

// ---- Approval prompts ----

func TestLinuxPrompters(t *testing.T) {
	c := confirmSpec{Title: "T", Body: "<b>x</b>\n--ok-label=Deny", Yes: "Allow", No: "Deny", Timeout: 1500 * time.Millisecond}
	both := linuxPrompters(c, "x11", fakeLook("zenity kdialog"))
	if len(both) != 2 {
		t.Fatal(both)
	}
	if got := strings.Join(both[0].Args, "|"); both[0].Name != "zenity" ||
		got != "--question|--no-markup|--title=T|--text=<b>x</b>\n--ok-label=Deny|--ok-label=Allow|--cancel-label=Deny|--default-cancel|--timeout=2|--width=420" {
		t.Error(got)
	}
	if got := strings.Join(both[1].Args, "|"); both[1].Name != "kdialog" ||
		got != "--title|T|--radiolist|<div>&lt;b&gt;x&lt;/b&gt;<br>--ok-label=Deny</div>|deny|• Deny|on|allow|• Allow|off" {
		t.Error(got)
	}
	c.RTL = true
	if got := linuxPrompters(c, "wayland", fakeLook("kdialog")); len(got) != 1 || !strings.HasPrefix(got[0].Args[3], `<div dir="rtl">`) {
		t.Error(got)
	}
	if linuxPrompters(c, "none", fakeLook("zenity")) != nil || linuxPrompters(c, "x11", fakeLook("")) != nil {
		t.Error("a dialog without a screen or a program")
	}
}

func TestLinuxPromptAnswer(t *testing.T) {
	const noScreen = "zenity: Gtk-WARNING **: cannot open display: :9"
	for _, c := range []struct {
		tool           string
		code           int
		stdout, stderr string
		want           string
	}{
		{"zenity", 0, "", "Gtk-WARNING: theme", "yes"},
		{"zenity", 1, "", "", "no"},
		{"zenity", 5, "", "", "timeout"},
		{"zenity", 1, "", noScreen, "unavailable"},
		{"zenity", 255, "", "This option is not available", "error"},
		{"zenity", -1, "", "", "error"},
		{"zenity", 2, "allow", "", "error"},
		{"kdialog", 0, "allow\n", "", "yes"},
		{"kdialog", 0, "deny\n", "", "no"},
		{"kdialog", 0, "", "", "no"},
		{"kdialog", 0, "deny allow\n", "", "no"},
		{"kdialog", 1, "allow\n", "", "no"},
		{"kdialog", 1, "", "qt.qpa.xcb: could not connect to display :9", "unavailable"},
		{"kdialog", 5, "", "", "error"},
		{"kdialog", 134, "", "qt.qpa.xcb: could not connect to display :9", "unavailable"},
		{"other", 0, "allow", "", "error"},
	} {
		if got := linuxPromptAnswer(c.tool, c.code, c.stdout, c.stderr); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
}

func TestTerminalPrompt(t *testing.T) {
	for line, want := range map[string]string{"allow\n": "yes", " Allow \r\n": "yes", "\n": "no", "y\n": "no", "yes\n": "no", "allowed\n": "no", "allow it": "no"} {
		if got := terminalAnswer(line); got != want {
			t.Errorf("%q: %s", line, got)
		}
	}
	c := confirmSpec{Title: "T", Body: "B", Timeout: 30 * time.Second}
	if got := linuxTerminalText(c); !strings.Contains(got, "T\n\nB\n\nType allow and press Enter within 30 seconds") {
		t.Errorf("%q", got)
	}
	c.RTL = true
	if got := linuxTerminalText(c); !strings.Contains(got, "۳۰ ثانیه") {
		t.Errorf("%q", got)
	}
	if got := visibleText("a\nb\x1b[2K\r\u202eم\u200cن\t"); got != "a\nb\\u001b[2K\\u000d\\u202eم\u200cن\\u0009" {
		t.Errorf("%q", got)
	}
}

func TestAskReadably(t *testing.T) {
	asked := 0
	if got := askReadably(func() string {
		if asked++; asked == 1 {
			return "yes" // a click meant for something else
		}
		return "no"
	}); got != "no" || asked != 2 {
		t.Error(got, asked)
	}
	if got := askReadably(func() string { time.Sleep(consentMinRead); return "yes" }); got != "yes" {
		t.Error(got)
	}
}

// The older approval path must use the same prompt on every OS, with input
// paused, and pass only on a clear yes.
func TestApproveLocalMessage(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	const msg = "request <b>&\n{}"
	for _, answer := range []string{"yes", "no", "timeout", "unavailable", "protected", "error", "", "YES"} {
		withConfirm(t, func(_ context.Context, c confirmSpec) string {
			if c.Body != msg || c.Yes != "Approve" || c.No != "Deny" || c.Timeout != 30*time.Second {
				t.Errorf("%+v", c)
			}
			if !errors.Is(inputGate(), errInputPaused) {
				t.Error("input is not paused during the prompt")
			}
			return answer
		})
		if e := approveLocalMessage(ctx, msg); (e == nil) != (answer == "yes") {
			t.Errorf("%q: %v", answer, e)
		}
		if e := inputGate(); e != nil {
			t.Error("input stays paused", e)
		}
	}
	withConfirm(t, func(_ context.Context, c confirmSpec) string {
		if c.Body != `open \u202egpj.exe` {
			t.Errorf("hidden characters are not shown: %q", c.Body)
		}
		return "no"
	})
	approveLocalMessage(ctx, "open \u202egpj.exe")
	withConfirm(t, func(context.Context, confirmSpec) string { cancel(); return "yes" })
	if approveLocalMessage(ctx, msg) == nil {
		t.Error("approved after the request had ended")
	}
}

// ---- macOS ----

func TestMacConfirm(t *testing.T) {
	c := confirmSpec{Title: "T", Body: `"; do shell script "x`, Yes: "Allow", No: "Deny", Timeout: 30 * time.Second}
	args := macConfirmArgs(c)
	if !slices.Equal(args[2:], []string{"T", c.Body, "Deny", "Allow", "30"}) || args[1] != macConfirmScript {
		t.Errorf("%q", args)
	}
	if !strings.Contains(macConfirmScript, "default button 1 cancel button 1") {
		t.Error("Deny is not the default")
	}
	for _, c := range []struct {
		code           int
		stdout, stderr string
		want           string
	}{
		{0, "yes\n", "", "yes"}, {0, "no\n", "", "no"}, {0, "timeout\n", "", "timeout"}, {0, "", "", "error"}, {0, "yes sir\n", "", "error"},
		{1, "", "execution error: User canceled. (-128)", "no"}, {1, "yes\n", "", "error"}, {-1, "", "", "error"},
		{1, "", "execution error: No user interaction allowed. (-1713)", "unavailable"},
	} {
		if got := macConfirmAnswer(c.code, c.stdout, c.stderr); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
}

func TestMacCommands(t *testing.T) {
	d := screenRect{W: 1512, H: 982}
	for _, p := range [][2]int{{0, 0}, {1, 1}, {755, 490}, {1510, 980}, {1511, 981}} {
		args := macPointerArgs(macMouseJXA, d, macPointer{Action: "drag"}, p[0], p[1], p[1], p[0]*981/1511)
		var got macPointer
		if e := json.Unmarshal([]byte(args[4]), &got); e != nil || args[3] != macMouseJXA {
			t.Fatal(args, e)
		}
		// The scripts multiply by (size - 1) / 1000.
		x, y := got.X*float64(d.W-1)/1000, got.Y*float64(d.H-1)/1000
		if max(x-float64(p[0]), float64(p[0])-x, y-float64(p[1]), float64(p[1])-y) > 0.001 {
			t.Errorf("%v became %v %v", p, x, y)
		}
	}
	args := macPointerArgs(macMouseJXA, screenRect{W: 1001, H: 1001}, macPointer{Action: "click", Button: "right", Count: 2}, 10, 20)
	if args[4] != `{"action":"click","x":10,"y":20,"x2":0,"y2":0,"button":"right","count":2}` {
		t.Error(args[4])
	}
	if got := macCheckArgs("CoreGraphics", "F")[3]; got != "ObjC.import('CoreGraphics'); ObjC.bindFunction('F', ['bool', []]); $.F()" {
		t.Error(got)
	}
	runs, e := macType(strings.Repeat("a", 200) + "\r\nب")
	if e != nil || len(runs) != 2 || runs[1][4] != "\nب" {
		t.Errorf("%q %v", runs, e)
	}
	if _, e = macType("a\x00"); e == nil {
		t.Error("control character typed")
	}
}

func TestMacAnswers(t *testing.T) {
	for out, want := range map[string]string{"true\n": "yes", "1\n": "yes", "false\n": "no", "0": "no", "": "", "undefined\n": ""} {
		if got := macPermission([]byte(out), nil); got != want {
			t.Errorf("%q: %q", out, got)
		}
	}
	if got := macPermission([]byte("true"), errors.New("failed")); got != "" {
		t.Error("a failed check counts as an answer:", got)
	}
	d, e := parseMacDisplay("1512 982 2\n")
	if e != nil || !d.Primary || d.Rect != (screenRect{W: 1512, H: 982}) || d.Scale != 200 {
		t.Error(d, e)
	}
	for _, bad := range []string{"", "1512", "0 0 2", "a b c"} {
		if _, e = parseMacDisplay(bad); e == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	for want, in := range map[string][2]string{"App · click": {"App", "click"}, "App": {"App", ""}, "click": {"", "click"}, "": {}} {
		if got := macControlLine(in[0], in[1]); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	b, _ := json.Marshal(hudMsg{State: "control", Left: 90})
	if string(b) != `{"state":"control","seconds_left":90}` {
		t.Error(string(b))
	}
}
