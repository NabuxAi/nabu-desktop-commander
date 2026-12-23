package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type localAndroid struct {
	adb     string
	phones  bool
	mu      sync.Mutex
	started []string // emulators this process started, stopped again on close
}

var (
	androidPackage  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)
	androidAVD      = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	androidEmulator = regexp.MustCompile(`^emulator-[0-9]{4,5}$`)
	androidBounds   = regexp.MustCompile(`^\[(-?\d+),(-?\d+)\]\[(-?\d+),(-?\d+)\]$`)
	androidSize     = regexp.MustCompile(`size: (\d+)x(\d+)`)
	androidKeys     = map[string]string{"back": "4", "home": "3", "enter": "66", "delete": "67", "tab": "61", "escape": "111", "recents": "187", "up": "19", "down": "20", "left": "21", "right": "22"}
)

func androidSDKFile(parts ...string) string {
	name := parts[len(parts)-1]
	if runtime.GOOS == "windows" {
		parts[len(parts)-1] = name + ".exe"
	}
	home, _ := os.UserHomeDir()
	for _, root := range []string{os.Getenv("ANDROID_HOME"), os.Getenv("ANDROID_SDK_ROOT"), filepath.Join(os.Getenv("LOCALAPPDATA"), "Android", "Sdk"), filepath.Join(home, "Library", "Android", "sdk"), filepath.Join(home, "Android", "Sdk")} {
		if !filepath.IsAbs(root) {
			continue
		}
		p := filepath.Join(append([]string{root}, parts...)...)
		if st, e := os.Stat(p); e == nil && st.Mode().IsRegular() {
			return p
		}
	}
	p, _ := exec.LookPath(name)
	return p
}

func (a *localAndroid) run(ctx context.Context, args ...string) ([]byte, error) {
	p := a.adb
	if p == "" {
		p = androidSDKFile("platform-tools", "adb")
	}
	if p == "" {
		return nil, errors.New("adb was not found; install the Android SDK platform tools or pass --adb")
	}
	cmd := exec.CommandContext(ctx, p, args...)
	cmd.WaitDelay = 3 * time.Second
	var out, bad bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &bad
	if e := cmd.Run(); e != nil {
		msg := strings.TrimSpace(bad.String() + "\n" + out.String())
		if msg == "" {
			msg = e.Error()
		}
		return out.Bytes(), errors.New("adb: " + localClip(msg, 2000))
	}
	return out.Bytes(), nil
}

// androidQuote protects one word from the shell on the device: adb joins its
// arguments into a single command line there.
func androidQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func (a *localAndroid) shell(ctx context.Context, serial string, words ...string) (string, error) {
	q := make([]string, len(words))
	for i, w := range words {
		q[i] = androidQuote(w)
	}
	out, e := a.run(ctx, "-s", serial, "shell", strings.Join(q, " "))
	return string(out), e
}

// androidAPKPackage reads the app id from an .apk with the newest installed
// build tools, or answers "" when there are none.
func androidAPKPackage(ctx context.Context, apk string) string {
	adb := androidSDKFile("platform-tools", "adb")
	name := "aapt2"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	found, _ := filepath.Glob(filepath.Join(filepath.Dir(filepath.Dir(adb)), "build-tools", "*", name))
	if len(found) == 0 {
		return ""
	}
	out, e := exec.CommandContext(ctx, found[len(found)-1], "dump", "packagename", apk).Output()
	if id := strings.TrimSpace(string(out)); e == nil && androidPackage.MatchString(id) {
		return id
	}
	return ""
}

type androidDevice struct {
	Serial   string `json:"device"`
	State    string `json:"state"`
	Emulator bool   `json:"emulator"`
	Usable   bool   `json:"usable"`
	Ours     bool   `json:"started_here,omitempty"`
}

func parseAndroidDevices(out string, phones bool) []androidDevice {
	list := []androidDevice{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) != 2 || strings.HasPrefix(line, "*") {
			continue
		}
		d := androidDevice{Serial: f[0], State: f[1], Emulator: androidEmulator.MatchString(f[0])}
		d.Usable = d.State == "device" && (d.Emulator || phones)
		list = append(list, d)
	}
	return list
}

func (a *localAndroid) devices(ctx context.Context) ([]androidDevice, error) {
	out, e := a.run(ctx, "devices")
	if e != nil {
		return nil, e
	}
	list := parseAndroidDevices(string(out), a.phones)
	for i := range list {
		list[i].Ours = slices.Contains(a.started, list[i].Serial)
	}
	return list, nil
}

func pickAndroid(list []androidDevice, want string) (string, error) {
	var ok []string
	for _, d := range list {
		if want == d.Serial && !d.Usable {
			if !d.Emulator && d.State == "device" {
				return "", errors.New(want + " is a real phone; its owner must start local mode with --allow-phones first")
			}
			return "", errors.New(want + " is " + d.State)
		}
		if d.Usable && (want == "" || want == d.Serial) {
			ok = append(ok, d.Serial)
		}
	}
	switch len(ok) {
	case 1:
		return ok[0], nil
	case 0:
		return "", errors.New("no usable Android device; use android_device with action start")
	}
	return "", errors.New("several devices are running, so give device: " + strings.Join(ok, ", "))
}

func (a *localAndroid) pick(ctx context.Context, want string) (string, error) {
	list, e := a.devices(ctx)
	if e != nil {
		return "", e
	}
	return pickAndroid(list, want)
}

func (a *localAndroid) close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for _, s := range a.started {
		_, _ = a.run(ctx, "-s", s, "emu", "kill")
	}
	a.started = nil
}

func (a *localAndroid) start(ctx context.Context, avd string, show bool) (string, error) {
	emulator := androidSDKFile("emulator", "emulator")
	if emulator == "" {
		return "", errors.New("the Android emulator is not installed")
	}
	if !androidAVD.MatchString(avd) {
		return "", errors.New("give avd, a name from android_device list")
	}
	before, e := a.devices(ctx)
	if e != nil {
		return "", e
	}
	// Read-only: the saved virtual device is never changed, so tests start
	// clean and cannot spoil it for anyone else.
	args := []string{"-avd", avd, "-read-only", "-no-snapshot-save", "-no-boot-anim", "-no-audio", "-gpu", "host"}
	if !show {
		args = append(args, "-no-window")
	}
	cmd := exec.Command(emulator, args...)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if e = cmd.Start(); e != nil {
		return "", e
	}
	if e = tieToThisProcess(cmd.Process); e != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return "", fmt.Errorf("the emulator could not be tied to this session: %w", e)
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	wait, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	serial, booted := "", false
	for {
		select {
		case <-exited:
			return "", errors.New("the emulator closed before it was ready; check the avd name and free memory")
		case <-wait.Done():
			if serial == "" {
				_ = cmd.Process.Kill()
				return "", errors.New("the emulator did not start in time")
			}
			return "", errors.New(serial + " started but is still too slow to use; this computer may be busy. Try android_look again in a minute, or stop it")
		case <-time.After(2 * time.Second):
		}
		if serial == "" {
			now, e := a.devices(wait)
			if e != nil {
				continue
			}
			for _, d := range now {
				if !d.Emulator || slices.ContainsFunc(before, func(b androidDevice) bool { return b.Serial == d.Serial }) {
					continue
				}
				// Another session may start one at the same moment.
				name, e := a.run(wait, "-s", d.Serial, "emu", "avd", "name")
				if e == nil && strings.TrimSpace(strings.SplitN(string(name), "\n", 2)[0]) == avd {
					serial = d.Serial
					a.started = append(a.started, serial)
					break
				}
			}
			continue
		}
		if !booted {
			out, e := a.shell(wait, serial, "getprop", "sys.boot_completed")
			booted = e == nil && strings.TrimSpace(out) == "1"
			continue
		}
		// Android reports a finished boot long before it answers well, so wait
		// until the screen can really be read.
		list, e := a.readElements(wait, serial)
		if e != nil || len(list) == 0 {
			continue
		}
		// On a busy computer Android's own parts are reported as "not
		// responding" while they start. No tested app runs yet, so keep waiting.
		if el, e := findAndroid(list, "aerr_wait"); e == nil {
			if by, e := a.shrink(wait, serial); e == nil {
				_, _ = a.shell(wait, serial, "input", "tap", strconv.Itoa(el.X*by), strconv.Itoa(el.Y*by))
			}
			continue
		}
		return serial, nil
	}
}

// ---- looking ----

// androidShrink is the whole number by which pictures are made smaller. Every
// coordinate a caller sees or sends is in picture pixels.
func androidShrink(w, h int) int { return (max(w, h) + 1279) / 1280 }

func (a *localAndroid) shrink(ctx context.Context, serial string) (int, error) {
	out, e := a.shell(ctx, serial, "wm", "size")
	if e != nil {
		return 0, e
	}
	m := androidSize.FindAllStringSubmatch(out, -1)
	if m == nil {
		return 0, errors.New("the device did not report its screen size")
	}
	last := m[len(m)-1] // an override size comes after the physical one
	w, _ := strconv.Atoi(last[1])
	h, _ := strconv.Atoi(last[2])
	return max(1, androidShrink(w, h)), nil
}

func shrinkImage(src image.Image, by int) image.Image {
	if by <= 1 {
		return src
	}
	b := src.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx()/by, b.Dy()/by))
	for y := 0; y < out.Rect.Dy(); y++ {
		for x := 0; x < out.Rect.Dx(); x++ {
			var r, g, bl uint32
			for j := 0; j < by; j++ {
				for i := 0; i < by; i++ {
					cr, cg, cb, _ := src.At(b.Min.X+x*by+i, b.Min.Y+y*by+j).RGBA()
					r, g, bl = r+cr>>8, g+cg>>8, bl+cb>>8
				}
			}
			n := uint32(by * by)
			out.SetRGBA(x, y, color.RGBA{uint8(r / n), uint8(g / n), uint8(bl / n), 255})
		}
	}
	return out
}

func (a *localAndroid) screenshot(ctx context.Context, serial string) ([]localPart, error) {
	raw, e := a.run(ctx, "-s", serial, "exec-out", "screencap", "-p")
	if e != nil {
		return nil, e
	}
	// Some devices print a warning before the picture.
	if i := bytes.Index(raw, []byte("\x89PNG")); i > 0 {
		raw = raw[i:]
	}
	img, e := png.Decode(bytes.NewReader(raw))
	if e != nil {
		return nil, fmt.Errorf("the device returned no readable screenshot: %w", e)
	}
	img = shrinkImage(img, max(1, androidShrink(img.Bounds().Dx(), img.Bounds().Dy())))
	var b bytes.Buffer
	if e = jpeg.Encode(&b, img, &jpeg.Options{Quality: 70}); e != nil {
		return nil, e
	}
	return []localPart{{Type: "text", Text: fmt.Sprintf("%s, %dx%d picture pixels", serial, img.Bounds().Dx(), img.Bounds().Dy())},
		{Type: "image", MIME: "image/jpeg", Data: base64.StdEncoding.EncodeToString(b.Bytes())}}, nil
}

type androidElement struct {
	Kind, Text, ID string
	X, Y           int
	Flags          []string
}

func (e androidElement) String() string {
	s := fmt.Sprintf("(%d,%d) %s", e.X, e.Y, e.Kind)
	if e.Text != "" {
		s += " " + strconv.Quote(e.Text)
	}
	if e.ID != "" {
		s += " id=" + e.ID
	}
	if len(e.Flags) > 0 {
		s += " [" + strings.Join(e.Flags, " ") + "]"
	}
	return s
}

func parseAndroidElements(raw []byte, by int) ([]androidElement, error) {
	i, j := bytes.Index(raw, []byte("<?xml")), bytes.LastIndex(raw, []byte("</hierarchy>"))
	if i < 0 || j < i {
		return nil, errors.New("the screen could not be read (it may be moving or protected): " + localClip(strings.TrimSpace(string(raw)), 300))
	}
	var list []androidElement
	d := xml.NewDecoder(bytes.NewReader(raw[i : j+len("</hierarchy>")]))
	for {
		t, e := d.Token()
		if e == io.EOF {
			return list, nil
		}
		if e != nil {
			return nil, e
		}
		s, ok := t.(xml.StartElement)
		if !ok || s.Name.Local != "node" {
			continue
		}
		v := map[string]string{}
		for _, at := range s.Attr {
			v[at.Name.Local] = at.Value
		}
		el := androidElement{Kind: v["class"][strings.LastIndex(v["class"], ".")+1:], Text: v["text"], ID: v["resource-id"]}
		if el.Text == "" {
			el.Text = v["content-desc"]
		}
		if k := strings.Index(el.ID, ":id/"); k >= 0 {
			el.ID = el.ID[k+4:]
		}
		for _, f := range []string{"clickable", "scrollable", "checked", "focused", "selected", "password"} {
			if v[f] == "true" {
				el.Flags = append(el.Flags, f)
			}
		}
		if v["enabled"] == "false" {
			el.Flags = append(el.Flags, "disabled")
		}
		m := androidBounds.FindStringSubmatch(v["bounds"])
		if m == nil || el.Text == "" && el.ID == "" && len(el.Flags) == 0 {
			continue
		}
		n := [4]int{}
		for k := range n {
			n[k], _ = strconv.Atoi(m[k+1])
		}
		if n[2] <= n[0] || n[3] <= n[1] {
			continue
		}
		el.X, el.Y = (n[0]+n[2])/2/by, (n[1]+n[3])/2/by
		list = append(list, el)
	}
}

// elements tries again when a read fails: Android refuses while something on
// the screen is moving, and a busy device drops the reader now and then.
func (a *localAndroid) elements(ctx context.Context, serial string) (list []androidElement, e error) {
	for try := 0; try < 4; try++ {
		if try > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(2 * time.Second):
			}
		}
		if list, e = a.readElements(ctx, serial); e == nil {
			return list, nil
		}
	}
	return nil, e
}

func (a *localAndroid) readElements(ctx context.Context, serial string) ([]androidElement, error) {
	by, e := a.shrink(ctx, serial)
	if e != nil {
		return nil, e
	}
	raw, e := a.run(ctx, "-s", serial, "exec-out", "uiautomator", "dump", "/dev/tty")
	if e != nil {
		return nil, e
	}
	return parseAndroidElements(raw, by)
}

func (a *localAndroid) log(ctx context.Context, serial, pkg string) ([]localPart, error) {
	crash, e := a.shell(ctx, serial, "logcat", "-d", "-b", "crash", "-t", "120")
	if e != nil {
		return nil, e
	}
	args := []string{"logcat", "-d", "-t", "200", "*:W"}
	note := "all apps"
	if pkg != "" {
		note = pkg + " (not running)"
		if pid, e := a.shell(ctx, serial, "pidof", pkg); e == nil && strings.TrimSpace(pid) != "" {
			args = []string{"logcat", "-d", "-t", "200", "--pid=" + strings.Fields(pid)[0]}
			note = pkg
		}
	}
	text, e := a.shell(ctx, serial, args...)
	if e != nil {
		return nil, e
	}
	return localText("crashes:\n%s\nlog of %s:\n%s", localClip(crash, 12000), note, localClip(text, 24000)), nil
}

func (a *localAndroid) view(ctx context.Context, serial, view, pkg string) ([]localPart, error) {
	switch view {
	case "none":
		return localText("done"), nil
	case "screenshot":
		return a.screenshot(ctx, serial)
	case "log":
		return a.log(ctx, serial, pkg)
	case "elements":
		list, e := a.elements(ctx, serial)
		if e != nil {
			return nil, e
		}
		lines := []string{serial}
		for _, el := range list {
			lines = append(lines, el.String())
		}
		return localText("%s", localClip(strings.Join(lines, "\n"), 40000)), nil
	}
	return nil, errors.New("view must be elements, screenshot, log or none")
}

// ---- tools ----

func (a *localAndroid) device(ctx context.Context, raw json.RawMessage) ([]localPart, error) {
	var p struct {
		Action string `json:"action"`
		AVD    string `json:"avd"`
		Device string `json:"device"`
		Show   bool   `json:"show"`
		More   bool   `json:"another"`
	}
	if e := localArgs(raw, &p); e != nil {
		return nil, e
	}
	list, e := a.devices(ctx)
	if e != nil {
		return nil, e
	}
	switch p.Action {
	case "list":
		avds := []string{}
		if em := androidSDKFile("emulator", "emulator"); em != "" {
			out, _ := exec.CommandContext(ctx, em, "-list-avds").Output()
			for _, l := range strings.Fields(string(out)) {
				if androidAVD.MatchString(l) {
					avds = append(avds, l)
				}
			}
		}
		return localJSON(map[string]any{"devices": list, "avds": avds}), nil
	case "start":
		for _, d := range list {
			if d.Emulator && !p.More {
				return nil, errors.New(d.Serial + " is already running and another session may be using it; give device to use it, or another=true to start one more")
			}
		}
		serial, e := a.start(ctx, p.AVD, p.Show)
		if e != nil {
			return nil, e
		}
		return localText("%s is ready", serial), nil
	case "stop":
		if p.Device == "" && len(a.started) == 1 {
			p.Device = a.started[0]
		}
		if !slices.Contains(a.started, p.Device) {
			return nil, errors.New("only an emulator started in this session can be stopped; give its device")
		}
		if _, e := a.run(ctx, "-s", p.Device, "emu", "kill"); e != nil {
			return nil, e
		}
		a.started = slices.DeleteFunc(a.started, func(s string) bool { return s == p.Device })
		return localText("%s stopped", p.Device), nil
	}
	return nil, errors.New("action must be list, start or stop")
}

func (a *localAndroid) app(ctx context.Context, raw json.RawMessage) ([]localPart, error) {
	var p struct {
		Device  string `json:"device"`
		Action  string `json:"action"`
		APK     string `json:"apk"`
		Package string `json:"package"`
		URL     string `json:"url"`
	}
	if e := localArgs(raw, &p); e != nil {
		return nil, e
	}
	needs := func() error {
		if !androidPackage.MatchString(p.Package) {
			return errors.New("give package, for example com.example.app")
		}
		return nil
	}
	serial, e := a.pick(ctx, p.Device)
	if e != nil {
		return nil, e
	}
	switch p.Action {
	case "install":
		st, e := os.Stat(p.APK)
		if e != nil || !st.Mode().IsRegular() || !filepath.IsAbs(p.APK) || !strings.EqualFold(filepath.Ext(p.APK), ".apk") {
			return nil, errors.New("apk must be the full path of an existing .apk file")
		}
		out, e := a.run(ctx, "-s", serial, "install", "-r", "-t", p.APK)
		if e != nil {
			return nil, e
		}
		text := strings.TrimSpace(string(out))
		if name := androidAPKPackage(ctx, p.APK); name != "" {
			text += "\npackage: " + name
		}
		return localText("%s", text), nil
	case "launch":
		if e := needs(); e != nil {
			return nil, e
		}
		out, e := a.shell(ctx, serial, "monkey", "-p", p.Package, "-c", "android.intent.category.LAUNCHER", "1")
		if e != nil || !strings.Contains(out, "Events injected: 1") {
			return nil, errors.New(p.Package + " did not start; is it installed?")
		}
		time.Sleep(2 * time.Second)
		return a.view(ctx, serial, "screenshot", "")
	case "open_url":
		u, e := url.Parse(p.URL)
		if e != nil || u.Scheme == "" || strings.HasPrefix(p.URL, "-") {
			return nil, errors.New("give url: a web address or an app link")
		}
		args := []string{"am", "start", "-W", "-a", "android.intent.action.VIEW", "-d", p.URL}
		if p.Package != "" {
			if e := needs(); e != nil {
				return nil, e
			}
			args = append(args, "-p", p.Package)
		}
		out, e := a.shell(ctx, serial, args...)
		if e != nil || strings.Contains(out, "Error:") {
			return nil, errors.New("the link did not open: " + localClip(strings.TrimSpace(out), 500))
		}
		return a.view(ctx, serial, "screenshot", "")
	case "stop":
		if e := needs(); e != nil {
			return nil, e
		}
		if _, e := a.shell(ctx, serial, "am", "force-stop", p.Package); e != nil {
			return nil, e
		}
		return localText("stopped %s", p.Package), nil
	case "clear_data":
		if e := needs(); e != nil {
			return nil, e
		}
		if !androidEmulator.MatchString(serial) {
			return nil, errors.New("clear_data works only on an emulator")
		}
		out, e := a.shell(ctx, serial, "pm", "clear", p.Package)
		if e != nil || !strings.Contains(out, "Success") {
			return nil, errors.New("the app's data was not cleared; is it installed?")
		}
		return localText("cleared the data of %s", p.Package), nil
	}
	return nil, errors.New("action must be install, launch, open_url, stop or clear_data")
}

func (a *localAndroid) do(ctx context.Context, raw json.RawMessage) ([]localPart, error) {
	var p struct {
		Device string `json:"device"`
		Action string `json:"action"`
		Find   string `json:"find"`
		Text   string `json:"text"`
		Key    string `json:"key"`
		X      *int   `json:"x"`
		Y      *int   `json:"y"`
		ToX    *int   `json:"to_x"`
		ToY    *int   `json:"to_y"`
		Then   string `json:"then"`
	}
	if e := localArgs(raw, &p); e != nil {
		return nil, e
	}
	serial, e := a.pick(ctx, p.Device)
	if e != nil {
		return nil, e
	}
	var words []string
	switch p.Action {
	case "tap", "long_press", "swipe":
		by, e := a.shrink(ctx, serial)
		if e != nil {
			return nil, e
		}
		if p.Find != "" && p.Action != "swipe" {
			list, e := a.elements(ctx, serial)
			if e != nil {
				return nil, e
			}
			el, e := findAndroid(list, p.Find)
			if e != nil {
				return nil, e
			}
			p.X, p.Y = &el.X, &el.Y
		}
		if p.X == nil || p.Y == nil {
			return nil, errors.New(p.Action + " needs x and y, or find")
		}
		at := func(v int) string { return strconv.Itoa(v*by + by/2) }
		switch p.Action {
		case "tap":
			words = []string{"input", "tap", at(*p.X), at(*p.Y)}
		case "long_press":
			words = []string{"input", "swipe", at(*p.X), at(*p.Y), at(*p.X), at(*p.Y), "900"}
		default:
			if p.ToX == nil || p.ToY == nil {
				return nil, errors.New("swipe needs x, y, to_x and to_y")
			}
			words = []string{"input", "swipe", at(*p.X), at(*p.Y), at(*p.ToX), at(*p.ToY), "400"}
		}
	case "type":
		if p.Text == "" || strings.ContainsFunc(p.Text, func(r rune) bool { return r < ' ' || r > '~' }) {
			return nil, errors.New("Android's own input command types only plain English letters, digits and signs; other scripts, Persian included, are not possible this way")
		}
		words = []string{"input", "text", strings.ReplaceAll(p.Text, " ", "%s")}
	case "press":
		code := androidKeys[p.Key]
		if code == "" {
			return nil, errors.New("unknown key " + strconv.Quote(p.Key))
		}
		words = []string{"input", "keyevent", code}
	default:
		return nil, errors.New("action must be tap, long_press, swipe, type or press")
	}
	if _, e = a.shell(ctx, serial, words...); e != nil {
		return nil, e
	}
	time.Sleep(700 * time.Millisecond)
	if p.Then == "" {
		p.Then = "screenshot"
	}
	return a.view(ctx, serial, p.Then, "")
}

// findAndroid wants one exact match on text or id, so a tap never lands on a
// guess.
func findAndroid(list []androidElement, want string) (androidElement, error) {
	var hit []androidElement
	for _, el := range list {
		if el.Text == want || el.ID == want {
			hit = append(hit, el)
		}
	}
	if len(hit) == 1 {
		return hit[0], nil
	}
	if len(hit) == 0 {
		return androidElement{}, fmt.Errorf("nothing on the screen has the text or id %q", want)
	}
	lines := []string{fmt.Sprintf("%d elements match %q; use x and y of one:", len(hit), want)}
	for _, el := range hit {
		lines = append(lines, el.String())
	}
	return androidElement{}, errors.New(strings.Join(lines, "\n"))
}

func (a *localAndroid) tools() []localTool {
	str := func(d string) map[string]any { return map[string]any{"type": "string", "description": d} }
	num := func(d string) map[string]any {
		return map[string]any{"type": "integer", "minimum": 0, "description": d}
	}
	flag := func(d string) map[string]any { return map[string]any{"type": "boolean", "description": d} }
	enum := func(d string, v ...string) map[string]any {
		return map[string]any{"type": "string", "enum": v, "description": d}
	}
	device := str("Device id from android_device list. Needed only when several are running.")
	locked := func(run func(context.Context, json.RawMessage) ([]localPart, error)) func(context.Context, json.RawMessage) ([]localPart, error) {
		return func(ctx context.Context, raw json.RawMessage) ([]localPart, error) {
			a.mu.Lock()
			defer a.mu.Unlock()
			if e := ctx.Err(); e != nil {
				return nil, e
			}
			return run(ctx, raw)
		}
	}
	keys := []string{}
	for k := range androidKeys {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return []localTool{
		{Name: "android_device", Run: locked(a.device), Description: "List running Android devices and installed emulators (avds), or start and stop an emulator. A started emulator is a throwaway copy: nothing done in it is saved, so install the app after each start. Starting takes one to four minutes and much memory; it stops when this session ends.",
			Schema: localObject([]string{"action"}, map[string]any{"action": enum("What to do", "list", "start", "stop"), "avd": str("Emulator name, for start"), "device": str("Device id, for stop. Default: the emulator started in this session."), "show": flag("Show the emulator window"), "another": flag("Start one more although an emulator is already running")})},
		{Name: "android_app", Run: locked(a.app), Description: "Install an .apk from this computer, launch, stop or clear an app, or open a web address or app link on the Android device. install returns the package name. launch and open_url return a screenshot at once, so a slow app may still show its splash screen: look again.",
			Schema: localObject([]string{"action"}, map[string]any{"action": enum("What to do", "install", "launch", "open_url", "stop", "clear_data"), "device": device, "apk": str("Full path of the .apk, for install"), "package": str("App id such as com.example.app"), "url": str("Address for open_url")})},
		{Name: "android_look", ReadOnly: true, Description: "Look at the Android screen: elements (texts, ids and positions), screenshot, or log (crashes and app log). Positions are in screenshot pixels and fit android_do.",
			Schema: localObject([]string{"view"}, map[string]any{"view": enum("What to read", "elements", "screenshot", "log"), "device": device, "package": str("App id, to limit the log to that app")}),
			Run: locked(func(ctx context.Context, raw json.RawMessage) ([]localPart, error) {
				var p struct {
					View    string `json:"view"`
					Device  string `json:"device"`
					Package string `json:"package"`
				}
				if e := localArgs(raw, &p); e != nil {
					return nil, e
				}
				if p.Package != "" && !androidPackage.MatchString(p.Package) {
					return nil, errors.New("package must look like com.example.app")
				}
				serial, e := a.pick(ctx, p.Device)
				if e != nil {
					return nil, e
				}
				return a.view(ctx, serial, p.View, p.Package)
			})},
		{Name: "android_do", Run: locked(a.do), Description: "Do one thing on the Android screen, then return a fresh view. tap and long_press take find (exact text or id) or x and y; swipe takes x, y, to_x, to_y; type writes plain English text at the focus; press takes key.",
			Schema: localObject([]string{"action"}, map[string]any{"action": enum("What to do", "tap", "long_press", "swipe", "type", "press"), "device": device, "find": str("Exact text or id of the element"), "text": str("Text for type"), "key": enum("Key for press", keys...),
				"x": num("From the left, in screenshot pixels"), "y": num("From the top"), "to_x": num("Swipe end"), "to_y": num("Swipe end"), "then": enum("View to return afterwards. Default screenshot.", "screenshot", "elements", "log", "none")})},
	}
}
