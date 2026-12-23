package main

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// fakeTools makes a PATH that holds only the given shell scripts, inside an
// X11 session. Each script finds its log in $LOG. No real program is run.
func fakeTools(t *testing.T, session string, scripts map[string]string) (log func() string) {
	t.Helper()
	dir := t.TempDir()
	for name, body := range scripts {
		if e := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); e != nil {
			t.Fatal(e)
		}
	}
	file := filepath.Join(dir, "log")
	for k, v := range map[string]string{"PATH": dir, "LOG": file, "TMPDIR": dir, "NABU_LINUX_BACKEND": session, "DISPLAY": ":nabu-test",
		"WAYLAND_DISPLAY": "", "XDG_CURRENT_DESKTOP": "", "XDG_RUNTIME_DIR": dir, "YDOTOOL_SOCKET": "", "NABU_HUD_LANG": "en", "LC_ALL": "C.UTF-8"} {
		t.Setenv(k, v)
	}
	forget := func() {
		linuxLock.Lock()
		linuxLock.at = time.Time{}
		linuxLock.Unlock()
	}
	forget()
	t.Cleanup(forget)
	return func() string {
		b, _ := os.ReadFile(file)
		return string(b)
	}
}

const logged = `echo "$(/usr/bin/basename "$0") $*" >> "$LOG"` + "\n"

func TestLinuxStatus(t *testing.T) {
	fakeTools(t, "x11", map[string]string{"xdotool": "", "import": "", "yad": "", "zenity": "", "loginctl": "echo no"})
	s := newNativeBackend().Status()
	if s.Backend != "x11" || !s.Capture || !s.Pointer || !s.Keyboard || !s.Unicode || s.Indicator != "topmost" || s.Consent != "dialog" || s.Session != "ok" ||
		!slices.Equal(s.Tools, []string{"import", "xdotool"}) || !slices.Equal(s.Problems, []string{linuxNoHotkey}) {
		t.Errorf("%+v", s)
	}
	caps := controlCapabilities(Config{AllowRemoteInput: true, AllowRemoteAudio: true})
	if !slices.Contains(caps, "control:click") || slices.Contains(caps, "control:set_mute") {
		t.Error(caps)
	}
	shot := Config{AllowRemoteScreenshot: true, CloudAdvancedOptIns: []CloudAdvancedCapability{cloudScreenshot}}
	if len(cloudAdvancedLocalOptIns(shot)) != 1 {
		t.Error("screenshots are not offered")
	}

	fakeTools(t, "wayland", map[string]string{"xdotool": "", "import": "", "ydotool": "", "loginctl": "echo yes"})
	s = newNativeBackend().Status()
	if s.Backend != "wayland" || s.Capture || s.Pointer || s.Keyboard || s.Indicator != "none" || s.Session != "protected" {
		t.Errorf("%+v", s)
	}
	for _, p := range []string{waylandNoCapture, waylandNoInput, linuxNoIndicator, errLinuxLocked.Error()} {
		if !slices.Contains(s.Problems, p) {
			t.Errorf("missing problem: %s", p)
		}
	}
	if s.Consent == "none" && len(controlCapabilities(Config{AllowRemoteInput: true}))+len(cloudAdvancedLocalOptIns(shot)) != 0 {
		t.Error("control offered without a way to ask")
	}
}

func TestLinuxYdotoolDaemon(t *testing.T) {
	fakeTools(t, "wayland", map[string]string{"ydotool": ""})
	if linuxLook("ydotool") {
		t.Fatal("ydotool counts as ready without its daemon")
	}
	path := ydotoolSocket(os.Getenv)
	old, e := net.Listen("unix", path) // ydotoold before 1.0
	if e != nil {
		t.Skip("no socket here: ", e)
	}
	if linuxLook("ydotool") {
		t.Error("the old daemon counts as ready")
	}
	old.Close()
	os.Remove(path)
	c, e := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: path, Net: "unixgram"})
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	if !linuxLook("ydotool") {
		t.Error("the daemon was not found")
	}
	c.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
	if n, e := c.Read(make([]byte, 64)); e == nil {
		t.Errorf("the check sent %d bytes to the daemon", n)
	}
}

func TestLinuxInput(t *testing.T) {
	log := fakeTools(t, "x11", map[string]string{"xdotool": logged + `case "$*" in *"mousemove 9 9"*) exit 1;; esac`})
	b := &linuxBackend{}
	ctx := t.Context()
	if e := b.Click(ctx, 5, 6, "left", 1); e != nil {
		t.Fatal(e)
	}
	if e := b.ReleaseAll(ctx); e != nil || strings.Contains(log(), "keyup") {
		t.Error("released although nothing is down", e)
	}
	if e := b.Drag(ctx, 1, 1, 9, 9, "left"); e == nil {
		t.Error("a failed drag was reported as done")
	}
	if !strings.HasSuffix(strings.TrimSpace(log()), "mouseup 1 mouseup 2 mouseup 3") {
		t.Errorf("the button was not released:\n%s", log())
	}

	before := log()
	resume := pauseInput()
	for name, f := range map[string]func() error{
		"move":   func() error { return b.MoveTo(ctx, 1, 1) },
		"click":  func() error { return b.Click(ctx, 1, 1, "left", 1) },
		"drag":   func() error { return b.Drag(ctx, 1, 1, 2, 2, "left") },
		"scroll": func() error { return b.Scroll(ctx, 1, 1, 0, 1) },
		"type":   func() error { return b.TypeText(ctx, "a") },
		"key":    func() error { return b.KeyChord(ctx, []string{"esc"}) },
	} {
		if e := f(); !errors.Is(e, errInputPaused) {
			t.Errorf("%s while paused: %v", name, e)
		}
	}
	resume()
	ended, cancel := context.WithCancel(ctx)
	cancel()
	if e := b.TypeText(ended, "a"); !errors.Is(e, context.Canceled) {
		t.Error(e)
	}
	if after := log(); after != before {
		t.Errorf("input was sent:\n%s", strings.TrimPrefix(after, before))
	}
}

func TestLinuxLockedInput(t *testing.T) {
	log := fakeTools(t, "x11", map[string]string{"xdotool": logged, "import": logged, "zenity": logged, "loginctl": "echo yes"})
	b := &linuxBackend{}
	if e := b.TypeText(t.Context(), "a"); e != errLinuxLocked {
		t.Error(e)
	}
	if _, e := b.Capture(t.Context(), screenRect{W: 1, H: 1}); e != errLinuxLocked {
		t.Error(e)
	}
	if got := osConfirm(t.Context(), confirmSpec{Timeout: time.Second}); got != "protected" {
		t.Error(got)
	}
	t.Setenv("NABU_WIN_INPUT", "powershell") // the older helpers do not look for a lock screen
	if e := (sysDesktop{}).Do(t.Context(), Action{Kind: "type", Text: "a"}); e != errLinuxLocked {
		t.Error(e)
	}
	if log() != "" {
		t.Error("something ran on a locked screen:", log())
	}
}

// A screen that is locked while a long text is being typed ends the typing.
func TestLinuxLockedWhileTyping(t *testing.T) {
	log := fakeTools(t, "x11", map[string]string{"loginctl": `[ -e "$LOG" ] && echo yes || echo no`, "xdotool": logged + "/bin/sleep 1.1"})
	b := &linuxBackend{}
	if e := b.TypeText(t.Context(), strings.Repeat("a", 500)); e != errLinuxLocked {
		t.Error(e)
	}
	// The answer of loginctl counts for two seconds.
	if n := strings.Count(log(), "xdotool type"); n < 1 || n > 2 {
		t.Errorf("%d helper runs:\n%s", n, log())
	}
}

// Keys that a helper is still sending must not land in the prompt.
func TestLinuxPromptWaitsForTyping(t *testing.T) {
	log := fakeTools(t, "x11", map[string]string{"xdotool": `[ "$1" = type ] || exit 0; echo begin >> "$LOG"; /bin/sleep 0.5; echo end >> "$LOG"`})
	typed := make(chan error, 1)
	go func() { typed <- (&linuxBackend{}).TypeText(t.Context(), strings.Repeat("a", 500)) }()
	for end := time.Now().Add(20 * time.Second); log() == ""; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("no helper started")
		}
	}
	asked := ""
	withConfirm(t, func(context.Context, confirmSpec) string {
		asked = log()
		if e := <-typed; !errors.Is(e, errInputPaused) {
			t.Errorf("typing under an open prompt: %v", e)
		}
		return "no"
	})
	promptConsent(t.Context(), consentRequest{})
	if !strings.HasSuffix(asked, "end\n") || log() != asked {
		t.Errorf("when asked: %q, in the end: %q", asked, log())
	}
}

// The older path on macOS must not leave the button down when it is stopped.
func TestMacDoFinishesClick(t *testing.T) {
	log := fakeTools(t, "x11", map[string]string{"osascript": `echo down >> "$LOG"; /bin/sleep 0.5; echo up >> "$LOG"`})
	x := 5
	for _, kind := range []string{"click", "drag"} {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		before := log()
		done := make(chan error, 1)
		go func() { done <- macDo(ctx, Action{Kind: kind, Button: "left", Count: 1, X: &x, Y: &x, X2: &x, Y2: &x}) }()
		for log() == before && len(done) == 0 {
			time.Sleep(5 * time.Millisecond)
		}
		cancel()
		if e := <-done; e != nil || log() != before+"down\nup\n" {
			t.Errorf("%s: %v %q", kind, e, log())
		}
		if e := macDo(ctx, Action{Kind: kind, X: &x, Y: &x, X2: &x, Y2: &x}); !errors.Is(e, context.Canceled) || log() != before+"down\nup\n" {
			t.Errorf("%s after Stop: %v %q", kind, e, log())
		}
	}
}

func TestLinuxConfirm(t *testing.T) {
	const slow = "/bin/sleep 1.2\n"
	for _, c := range []struct {
		name    string
		scripts map[string]string
		want    string
	}{
		{"yes", map[string]string{"zenity": slow + "exit 0"}, "yes"},
		{"no", map[string]string{"zenity": "exit 1", "kdialog": "echo allow"}, "no"},
		{"its own timeout", map[string]string{"zenity": "exit 5"}, "timeout"},
		{"broken", map[string]string{"zenity": "exit 255", "kdialog": "echo allow"}, "error"},
		{"exit codes from outside", map[string]string{"zenity": slow + `exit ${ZENITY_CANCEL:-1}`}, "no"},
		{"no screen, then kdialog", map[string]string{"zenity": "echo cannot open display >&2; exit 1", "kdialog": slow + "echo allow"}, "yes"},
		{"kdialog enter", map[string]string{"kdialog": slow + "echo deny"}, "no"},
		{"kdialog cancel", map[string]string{"kdialog": "exit 1"}, "no"},
		{"never answered", map[string]string{"zenity": "exec /bin/sleep 60"}, "timeout"},
		{"yes too fast to be meant", map[string]string{"zenity": `[ -e "$LOG" ] && { /bin/sleep 1.2; exit 1; }; : > "$LOG"; exit 0`}, "no"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakeTools(t, "x11", c.scripts)
			t.Setenv("ZENITY_CANCEL", "0")
			start := time.Now()
			if got := osConfirm(t.Context(), confirmSpec{Title: "T", Body: "B", Yes: "Allow", No: "Deny", Timeout: 5 * time.Second}); got != c.want {
				t.Errorf("%s, want %s", got, c.want)
			}
			if took := time.Since(start); took > 8*time.Second {
				t.Error("took", took)
			}
		})
	}
	t.Run("request ends", func(t *testing.T) {
		fakeTools(t, "x11", map[string]string{"zenity": "/bin/sleep 60"}) // sleep keeps the pipes open
		ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
		defer cancel()
		start := time.Now()
		if got := osConfirm(ctx, confirmSpec{Timeout: 30 * time.Second}); got != "timeout" || time.Since(start) > 4*time.Second {
			t.Error(got, time.Since(start))
		}
	})
}

const fakeXdotool = logged + `case "$1" in
search) echo 77;;
getactivewindow) echo 55;;
getwindowgeometry) printf 'WINDOW=77\nX=0\nY=0\nWIDTH=300\nHEIGHT=60\nSCREEN=0\n';;
getdisplaygeometry) echo 1000 800;;
esac`

func waitStopped(t *testing.T, ind Indicator) string {
	t.Helper()
	select {
	case why := <-ind.Stopped():
		return why
	case <-time.After(5 * time.Second):
		return "nothing"
	}
}

func TestLinuxIndicatorProcess(t *testing.T) {
	log := fakeTools(t, "x11", map[string]string{"xdotool": fakeXdotool, "zenity": `echo "pid $$" >> "$LOG"` + "\nexec /bin/sleep 60"})
	ind := newIndicator()
	if ind.Level() != "window" || ind.Visible() {
		t.Error("before Show:", ind.Level(), ind.Visible())
	}
	if e := ind.Show(indicatorOptions{Client: "Test"}); e != nil {
		t.Fatal(e)
	}
	defer ind.Close()
	top := screenRect{350, 8, 300, 60}
	if ind.Level() != "topmost" || !ind.Visible() || ind.Rect() != top {
		t.Error("after Show:", ind.Level(), ind.Visible(), ind.Rect())
	}
	ind.Dodge(500, 700)
	if ind.Rect() != top {
		t.Error("moved for a click elsewhere")
	}
	ind.Dodge(500, 30)
	if r := ind.Rect(); r.contains(500, 30) || r.Y != 800-60-8 {
		t.Error("did not move away:", r)
	}
	restore := ind.HideForCapture()
	if ind.Visible() || !strings.Contains(log(), "windowunmap --sync 77") {
		t.Error("still visible for the capture")
	}
	restore()
	restore()
	if !ind.Visible() || strings.Count(log(), "windowmap --sync 77") != 1 || !strings.HasSuffix(strings.TrimSpace(log()), "windowmove 77 350 732\nxdotool getactivewindow") {
		t.Errorf("not restored:\n%s", log())
	}
	_, pid, _ := strings.Cut(log(), "pid ")
	pid, _, _ = strings.Cut(pid, "\n")
	n, _ := strconv.Atoi(pid)
	if n == 0 {
		t.Fatal("no process")
	}
	p, _ := os.FindProcess(n)
	p.Kill()
	if why := waitStopped(t, ind); why != "closed" || ind.Visible() {
		t.Error(why, ind.Visible())
	}
	if ind.Show(indicatorOptions{}) == nil {
		t.Error("a closed indicator came back")
	}
}

func TestLinuxIndicatorEnds(t *testing.T) {
	log := fakeTools(t, "x11", map[string]string{"xdotool": fakeXdotool, "yad": "/bin/sleep 1; exit 0"})
	ind := newIndicator()
	if e := ind.Show(indicatorOptions{}); e != nil || ind.Level() != "topmost" {
		t.Fatal(e, ind.Level())
	}
	if strings.Contains(log(), "windowstate") {
		t.Error("yad stays on top by itself")
	}
	if why := waitStopped(t, ind); why != "button" {
		t.Error(why)
	}
	ind.Close()

	fakeTools(t, "x11", map[string]string{"xdotool": fakeXdotool, "yad": "exec /bin/sleep 60"})
	ind = newIndicator()
	if e := ind.Show(indicatorOptions{}); e != nil {
		t.Fatal(e)
	}
	start := time.Now()
	ind.Close()
	ind.Close()
	if ind.Visible() || time.Since(start) > 2*time.Second {
		t.Error("Close took", time.Since(start))
	}
	select {
	case why := <-ind.Stopped():
		t.Error("Close counts as Stop:", why)
	default:
	}

	// Closed while it is still on its way.
	fakeTools(t, "x11", map[string]string{"xdotool": `[ "$1" = getactivewindow ] && /bin/sleep 0.5` + "\n" + fakeXdotool, "yad": "exec /bin/sleep 60"})
	late := newIndicator().(*linuxIndicator)
	shown := make(chan error, 1)
	go func() { shown <- late.Show(indicatorOptions{}) }()
	time.Sleep(200 * time.Millisecond)
	late.Close()
	if e := <-shown; e == nil || !late.over() {
		t.Error("the bar outlives its session:", e)
	}

	for name, scripts := range map[string]map[string]string{
		"no window": {"xdotool": "exit 1", "yad": "exec /bin/sleep 60"},
		"no screen": {"xdotool": fakeXdotool + "\n/bin/sleep 1", "yad": "exit 1"},
	} {
		fakeTools(t, "x11", scripts)
		if ind = newIndicator(); ind.Show(indicatorOptions{}) == nil || ind.Visible() {
			t.Error(name, "counts as shown")
		}
	}
	fakeTools(t, "x11", map[string]string{"xdotool": fakeXdotool})
	if ind = newIndicator(); ind.Level() != "none" || ind.Show(indicatorOptions{}) == nil {
		t.Error("an indicator without a program")
	}
}

func TestLinuxCapture(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "big"), testPNG(40, 20), 0o600)
	os.WriteFile(filepath.Join(dir, "small"), testPNG(20, 10), 0o600)
	t.Setenv("SHOTS", dir)

	fakeTools(t, "x11", map[string]string{"import": `/bin/cat "$SHOTS/big"`, "xdotool": "echo 40 20",
		"xrandr": `echo " 0: +*A 25/1x20/1+0+0  A"; echo " 1: +B 15/1x20/1+25+0  B"`})
	b := &linuxBackend{}
	ds, e := b.Displays()
	if e != nil || len(ds) != 2 || ds[1].Rect != (screenRect{25, 0, 15, 20}) {
		t.Fatal(ds, e)
	}
	f, e := b.Capture(t.Context(), ds[1].Rect)
	if e != nil || f.Image.Rect.Dx() != 15 || f.Image.Rect.Dy() != 20 {
		t.Fatal(f, e)
	}

	// A tool that is still writing its file when it exits.
	fakeTools(t, "x11", map[string]string{"scrot": `(/bin/sleep 0.3; /bin/cat "$SHOTS/big" > "$1") > /dev/null 2>&1 &`})
	if f, e = b.Capture(t.Context(), screenRect{0, 0, 40, 20}); e != nil {
		t.Error(e)
	}

	// Two pixels for each input unit.
	fakeTools(t, "wayland", map[string]string{"grim": `[ "$1" = -s ] && exec /bin/cat "$SHOTS/small"; exec /bin/cat "$SHOTS/big"`})
	if ds, e = b.Displays(); e != nil || len(ds) != 1 || ds[0].Rect != (screenRect{0, 0, 20, 10}) {
		t.Fatal(ds, e)
	}
	if f, e = b.Capture(t.Context(), ds[0].Rect); e != nil || f.Image.Rect.Dx() != 40 || f.Area.W != 20 {
		t.Error(f, e)
	}
}

// The terminal prompt, on a terminal of its own: this test runs itself again as
// a child that has a new pseudo terminal.
func TestLinuxTerminalPrompt(t *testing.T) {
	if os.Getenv("NABU_TEST_TTY") != "" {
		kind, _ := osConsent()
		limit, _ := time.ParseDuration(os.Getenv("NABU_TEST_TTY"))
		os.Stderr.WriteString(kind + "=" + osConfirm(t.Context(), confirmSpec{Title: "T", Body: "Body\x1b[2J", Timeout: limit}) + ".")
		return
	}
	fakeTools(t, "none", nil)
	for _, c := range []struct{ before, after, limit, want string }{
		{"", "allow\n", "20s", "terminal=yes."}, {"", "y\n", "20s", "terminal=no."}, {"", "\n", "20s", "terminal=no."}, {"", "allow", "3s", "terminal=timeout."},
		{"allow\nallow\nal", "", "3s", "terminal=timeout."}, // typed before the question was there
	} {
		t.Setenv("NABU_TEST_TTY", c.limit)
		screen, exit := onTerminal(t, c.before, c.after)
		if exit != nil || !strings.Contains(screen, c.want) || !strings.Contains(screen, `Body\u001b[2J`) {
			t.Errorf("%q, %q: %v\n%s", c.before, c.after, exit, screen)
		}
	}
	t.Setenv("NABU_TEST_TTY", "")
	if null, e := os.Open(os.DevNull); e == nil {
		saved := os.Stdin
		os.Stdin = null
		if kind, problem := osConsent(); kind != "none" || problem != linuxNoConsent {
			t.Error("/dev/null counts as a terminal:", kind, problem)
		}
		os.Stdin = saved
		null.Close()
	}
}

// onTerminal types before the child starts, and again once the question has
// been readable for a moment.
func onTerminal(t *testing.T, before, after string) (screen string, exit error) {
	t.Helper()
	m, e := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if e != nil {
		t.Skip("no pseudo terminals here: ", e)
	}
	defer m.Close()
	raw, _ := m.SyscallConn()
	var unlock, n int32
	raw.Control(func(fd uintptr) {
		syscall.Syscall(syscall.SYS_IOCTL, fd, syscall.TIOCSPTLCK, uintptr(unsafe.Pointer(&unlock)))
		syscall.Syscall(syscall.SYS_IOCTL, fd, syscall.TIOCGPTN, uintptr(unsafe.Pointer(&n)))
	})
	s, e := os.OpenFile("/dev/pts/"+strconv.Itoa(int(n)), os.O_RDWR|syscall.O_NOCTTY, 0)
	if e != nil {
		t.Skip("no pseudo terminals here: ", e)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestLinuxTerminalPrompt$")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = s, s, s
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	m.WriteString(before)
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	s.Close()
	buf := make([]byte, 4096)
	for asked := false; ; {
		n, e := m.Read(buf) // fails when the child closes the terminal
		screen += string(buf[:n])
		if e != nil {
			return screen, cmd.Wait()
		}
		if !asked && strings.Contains(screen, "press Enter") {
			asked = true
			time.Sleep(consentMinRead + 200*time.Millisecond)
			m.WriteString(after)
		}
	}
}
