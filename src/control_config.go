package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

// The local switch for remote control: control.mode in the agent configuration
// file. Only this command raises it; the agent itself can switch it off, never on.

// controlCLIRead reads the whole agent configuration. The file is replaced, not
// rewritten, when the mode changes; on Windows a reader can meet the moment of
// the exchange, so it looks a few times before it gives up.
func controlCLIRead(path string) (cfg Config, e error) {
	var b []byte
	for try := 0; try < 5; try++ {
		if b, e = os.ReadFile(path); e == nil {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if e != nil {
		return Config{}, e
	}
	if e = json.Unmarshal(b, &cfg); e != nil {
		return Config{}, errors.New("the configuration file is not valid JSON")
	}
	return cfg, nil
}

// controlCLISettings is the control block with its defaults. A missing block
// and a mode this version does not know both mean off.
func controlCLISettings(cfg Config) ControlConfig {
	var c ControlConfig
	if cfg.Control != nil {
		c = *cfg.Control
	}
	if controlLeaseRank(c.Mode) == 0 {
		c.Mode = controlModeOff
	}
	if c.MaxMinutes < 1 || c.MaxMinutes > controlMaxMinutes {
		c.MaxMinutes = controlMaxMinutes
	}
	return c
}

// controlLeaseRank orders the modes by how much they allow.
func controlLeaseRank(mode string) int {
	return max(0, slices.Index([]string{controlModeOff, controlModeAsk, controlModeUnattended}, mode))
}

func loadControlConfig(path string) (ControlConfig, error) {
	cfg, e := controlCLIRead(path)
	if e != nil {
		return ControlConfig{Mode: controlModeOff}, e
	}
	return controlCLISettings(cfg), nil
}

// saveControlMode changes the mode and keeps every other key of the file, also
// keys this version does not know.
func saveControlMode(path, mode string, now time.Time) error {
	if mode != controlModeOff && controlLeaseRank(mode) == 0 {
		return errors.New("unknown control mode")
	}
	real, e := filepath.EvalSymlinks(path) // replace the file, not a link to it
	if e != nil {
		return e
	}
	b, e := os.ReadFile(real)
	if e != nil {
		return e
	}
	file := map[string]json.RawMessage{}
	if json.Unmarshal(b, &file) != nil || file == nil {
		return errors.New("the configuration file is not valid JSON")
	}
	block := map[string]json.RawMessage{}
	if old := file["control"]; len(old) > 0 && json.Unmarshal(old, &block) != nil || block == nil {
		block = map[string]json.RawMessage{} // not an object: it never switched anything on
	}
	block["mode"], _ = json.Marshal(mode)
	delete(block, "enabled_at")
	if mode != controlModeOff {
		block["enabled_at"], _ = json.Marshal(now.UTC().Format(time.RFC3339))
	}
	if file["control"], e = json.Marshal(block); e != nil {
		return e
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if e = enc.Encode(file); e != nil {
		return e
	}
	tmp, e := os.CreateTemp(filepath.Dir(real), ".nabu-control-*") // created with 0600
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	_, e = tmp.Write(out.Bytes())
	if e == nil {
		e = tmp.Sync()
	}
	if ce := tmp.Close(); e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	// JSON keys match without regard to case, so a second spelling of a key could
	// still win. Only a file that really says the new mode replaces the old one.
	if c, e := loadControlConfig(tmp.Name()); e != nil || c.Mode != mode {
		return errors.New("the configuration file spells the control settings in more than one way; correct it by hand")
	}
	for try := 0; ; try++ { // a running agent may be reading the file right now
		if e = os.Rename(tmp.Name(), real); e == nil || try == 20 {
			return e
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// controlConfigExposed says why this configuration file cannot promise local
// consent, or "". Whoever can run a program or replace the file from a distance
// could switch control on, so the mode then counts as off.
func controlConfigExposed(cfgPath string, cfg Config) string {
	if cfg.AllowExec {
		return "allow_exec is on, and a remote command could change this setting"
	}
	if !cfg.AllowFileWrite || cfg.FileRoot == "" {
		return ""
	}
	root, e := os.Stat(cfg.FileRoot)
	if errors.Is(e, os.ErrNotExist) {
		return "" // no such folder, so no file job either; the agent looks again every few seconds
	}
	if e != nil {
		return "file_root cannot be compared with the place of the configuration file"
	}
	if within, e := controlInFolder(cfg.FileRoot, root, cfgPath); e != nil {
		return "file_root cannot be compared with the place of the configuration file"
	} else if within {
		return "the configuration file lies inside file_root, where remote file jobs may write"
	}
	// A program that remote jobs may both replace and start could change the setting as well.
	programs := []string{}
	if self, e := os.Executable(); e == nil {
		programs = append(programs, self)
	}
	for _, p := range cfg.DesktopApps {
		if filepath.IsAbs(p) {
			programs = append(programs, p)
		}
	}
	for _, p := range programs {
		if within, e := controlInFolder(cfg.FileRoot, root, p); e != nil || within {
			return "a program that this computer starts lies inside file_root, where remote file jobs may write"
		}
	}
	return ""
}

// controlInFolder reports whether a file lies in a folder. The same folder can
// have several spellings (short names on Windows, letter case on a Mac), so the
// folders themselves are compared too.
func controlInFolder(folder string, info os.FileInfo, file string) (bool, error) {
	path, e := filepath.Abs(file)
	if e != nil {
		return false, e
	}
	if _, e = withinRoot(folder, path); e == nil {
		return true, nil
	}
	ways := []string{path}
	if real, e := filepath.EvalSymlinks(path); e == nil {
		ways = append(ways, real)
	}
	for _, p := range ways {
		for dir := filepath.Dir(p); ; dir = filepath.Dir(dir) {
			if i, e := os.Stat(dir); e == nil && os.SameFile(i, info) {
				return true, nil
			}
			if dir == filepath.Dir(dir) {
				break
			}
		}
	}
	return false, nil
}

// ---- Lease marker ----

// The agent that has a control session holds this file, from the request to the
// end. There is one for every account of the person at this computer, not one for
// every agent: an AI in a session types with that person's keyboard, and a console
// cannot tell its keys from real ones. So while the file is held, the control
// command raises no mode and no other agent asks for approval. After a crash the
// file counts for a while longer, or until an agent starts.
const controlLeaseMarkerTTL = 61 * time.Minute

var errControlLocked = errors.New("another process holds the file")

func controlLeaseMarkerPath() (string, error) {
	root, e := os.UserConfigDir()
	return filepath.Join(root, "NabuCommander", "control.lease"), e
}

// controlLeaseMarkerTake returns errControlLocked when another agent has a session.
func controlLeaseMarkerTake() (*os.File, error) {
	p, e := controlLeaseMarkerPath()
	if e != nil {
		return nil, e
	}
	if e = os.MkdirAll(filepath.Dir(p), 0o700); e != nil {
		return nil, e
	}
	var f *os.File
	for try := 0; ; try++ { // the control command may be looking at it right now
		if f, e = controlLockOpen(p); !errors.Is(e, errControlLocked) || try == 5 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if e != nil {
		return nil, e
	}
	if e = controlLeaseMarkerTouch(f); e != nil {
		controlLockRemove(f)
		return nil, e
	}
	return f, nil
}

func controlLeaseMarkerTouch(f *os.File) error {
	_, e := f.WriteAt([]byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0)
	return e
}

// controlLeaseMarkerClear removes what a crash left behind, and nothing that is held.
func controlLeaseMarkerClear() {
	if p, e := controlLeaseMarkerPath(); e == nil {
		if _, e = os.Stat(p); e == nil {
			if f, e := controlLockOpen(p); e == nil {
				controlLockRemove(f)
			}
		}
	}
}

func controlLeaseMarkerLive() bool {
	p, e := controlLeaseMarkerPath()
	if e != nil || controlLocked(p) {
		return true
	}
	info, e := os.Stat(p)
	if e != nil {
		return !errors.Is(e, os.ErrNotExist)
	}
	return time.Since(info.ModTime()) < controlLeaseMarkerTTL
}

// ---- Confirmed mode ----

// The highest mode that somebody confirmed with the control command, kept beside
// the log. A configuration file that says more was edited by hand or by a program,
// and then control counts as off. This is no lock: whoever runs programs as this
// person can write both files.
func controlConfirmedPath(deviceID string) (string, error) {
	root, e := controlAuditHome(deviceID)
	return filepath.Join(root, "control-"+deviceID+".mode"), e
}

func controlConfirm(deviceID, mode string) error {
	p, e := controlConfirmedPath(deviceID)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(p), 0o700); e != nil {
		return e
	}
	return os.WriteFile(p, []byte(mode+"\n"), 0o600)
}

const controlUnconfirmed = "the mode in the configuration file was not set with the command nabu-commander control"

// controlUnconfirmedWhy says why the mode of a configuration does not count, or "".
func controlUnconfirmedWhy(cfg Config) string {
	rank := controlLeaseRank(controlCLISettings(cfg).Mode)
	if rank == 0 {
		return ""
	}
	if p, e := controlConfirmedPath(cfg.DeviceID); e == nil {
		if b, e := os.ReadFile(p); e == nil && controlLeaseRank(strings.TrimSpace(string(b))) >= rank {
			return ""
		}
	}
	return controlUnconfirmed
}

// ---- Command ----

const controlCLIUsage = "usage: control status | off | ask | unattended [--config PATH | --profile ID], or control log [--tail N] [--config PATH | --profile ID]"

const controlCLIAskPhrase, controlCLIUnattendedPhrase = "ENABLE", "ALLOW UNATTENDED CONTROL"

var controlCLIOut io.Writer = os.Stdout // tests replace this

// controlCLIConsole opens the keyboard and screen of the console itself. The
// phrase is never read from standard input: a pipe, a script or a remote job
// could supply that. Tests replace this.
var controlCLIConsole = func() (io.ReadWriteCloser, error) {
	in, out := "/dev/tty", "/dev/tty"
	if runtime.GOOS == "windows" {
		in, out = "CONIN$", "CONOUT$"
	}
	r, e := os.OpenFile(in, os.O_RDWR, 0)
	if e != nil {
		return nil, e
	}
	w, e := os.OpenFile(out, os.O_RDWR, 0)
	if e != nil {
		r.Close()
		return nil, e
	}
	return controlCLITerminal{r, w}, nil
}

type controlCLITerminal struct{ in, out *os.File }

func (c controlCLITerminal) Read(b []byte) (int, error)  { return c.in.Read(b) }
func (c controlCLITerminal) Write(b []byte) (int, error) { return c.out.Write(b) }
func (c controlCLITerminal) Close() error                { return errors.Join(c.in.Close(), c.out.Close()) }

func controlCLIPath(config, profile string) (string, error) {
	if config != "" {
		if profile != "default" {
			return "", errors.New("give either --config or --profile")
		}
		return filepath.Abs(config)
	}
	root, e := os.UserConfigDir()
	if e != nil {
		return "", e
	}
	dir := filepath.Join(root, "NabuCommander") // the places connectDesktopProfile uses
	if profile != "default" {
		if !regexp.MustCompile("^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$").MatchString(profile) {
			return "", errors.New("invalid account profile")
		}
		dir = filepath.Join(dir, "profiles", profile)
	}
	return filepath.Join(dir, "agent-central.json"), nil
}

// controlCLI implements "nabu-commander control status|off|ask|unattended|log".
func controlCLI(args []string) error {
	if len(args) == 0 || !slices.Contains([]string{"status", "off", "ask", "unattended", "log"}, args[0]) {
		return errors.New(controlCLIUsage)
	}
	f := flag.NewFlagSet("control "+args[0], flag.ContinueOnError)
	config := f.String("config", "", "agent configuration file (default: the one of the signed-in account)")
	profile := f.String("profile", "default", "local account profile")
	tail := 20
	if args[0] == "log" {
		f.IntVar(&tail, "tail", tail, "how many of the last lines to print")
	}
	if e := f.Parse(args[1:]); e != nil {
		return e
	}
	if f.NArg() != 0 || tail < 1 {
		return errors.New(controlCLIUsage)
	}
	path, e := controlCLIPath(*config, *profile)
	if e != nil {
		return e
	}
	cfg, e := controlCLIRead(path)
	if e != nil {
		return fmt.Errorf("control: %w (%s)", e, path)
	}
	switch args[0] {
	case "status":
		return controlCLIStatus(path, cfg)
	case "log":
		return controlCLILog(cfg.DeviceID, tail)
	}
	return controlCLISet(path, args[0], cfg)
}

func controlCLIStatus(path string, cfg Config) error {
	c := controlCLISettings(cfg)
	exposed := cmp.Or(controlConfigExposed(path, cfg), controlUnconfirmedWhy(cfg))
	mode := c.Mode
	if exposed != "" {
		mode = controlModeOff
	}
	fmt.Fprintf(controlCLIOut, "%s\nconfiguration: %s\n", mode, path)
	if exposed != "" {
		fmt.Fprintf(controlCLIOut, "the file says %s; control counts as off because %s\n", c.Mode, exposed)
	}
	if mode != controlModeOff {
		fmt.Fprintf(controlCLIOut, "longest session: %d minutes\n", c.MaxMinutes)
		if c.EnabledAt != "" {
			fmt.Fprintf(controlCLIOut, "switched on: %s\n", controlCleanText(c.EnabledAt, 40))
		}
	}
	if controlLeaseMarkerLive() {
		fmt.Fprintln(controlCLIOut, "a control session is waiting for approval or live now")
	}
	return nil
}

func controlCLILog(deviceID string, tail int) error {
	root, e := controlAuditHome(deviceID)
	if e != nil {
		return e
	}
	lines, total, broken, e := controlAuditTail(filepath.Join(root, "audit", deviceID), tail)
	if e != nil {
		return e
	}
	for _, line := range lines {
		fmt.Fprintf(controlCLIOut, "%s\n", line)
	}
	if broken > 0 {
		fmt.Fprintf(controlCLIOut, "%d lines; the chain is broken at line %d: a line before it was changed or removed\n", total, broken)
		return nil
	}
	fmt.Fprintf(controlCLIOut, "%d lines; the chain is intact\n", total)
	return nil
}

func controlCLISet(path, mode string, cfg Config) error {
	old := controlCLISettings(cfg).Mode
	note := func(result, reason string) error {
		a, e := openControlAudit(cfg.DeviceID)
		if e != nil {
			return e
		}
		return a.append(ControlAuditEntry{Event: "mode_changed", Client: "control command", Mode: mode, Result: result, Reason: reason})
	}
	if mode == controlModeOff {
		confirmed := controlConfirm(cfg.DeviceID, mode)
		if e := saveControlMode(path, mode, time.Now()); e != nil {
			return fmt.Errorf("control: %w (%s)", e, path)
		}
		if confirmed != nil {
			fmt.Fprintf(controlCLIOut, "note: %v\n", confirmed)
		}
		if e := note("ok", "was "+old); e != nil {
			fmt.Fprintf(controlCLIOut, "note: the change could not be written to the control log: %v\n", e)
		}
		fmt.Fprintln(controlCLIOut, "Control is off. A session that is live now ends within a few seconds.")
		return nil
	}
	refuse := func(why string) error {
		_ = note("refused", "was "+old+"; "+why)
		return errors.New("control: not changed: " + why)
	}
	// Both checks come before the question: nobody is asked for a phrase that
	// cannot count.
	blocked := func() string {
		now, e := controlCLIRead(path)
		if e != nil {
			return e.Error()
		}
		if why := controlConfigExposed(path, now); why != "" {
			return why
		}
		if controlLeaseMarkerLive() {
			return "a control session is waiting for approval or live on this computer; end it first"
		}
		return ""
	}
	if why := blocked(); why != "" {
		return refuse(why)
	}
	if mode == old && controlUnconfirmedWhy(cfg) == "" {
		fmt.Fprintf(controlCLIOut, "Control mode is already %s.\n", mode)
		return nil
	}
	console, e := controlCLIConsole()
	if e != nil {
		return refuse("the phrase has to be typed in a terminal window on this computer, and there is none here")
	}
	defer console.Close()
	phrase := controlCLIAskPhrase
	if mode == controlModeUnattended {
		phrase = controlCLIUnattendedPhrase
	}
	fmt.Fprint(console, controlCLIText(mode, controlCLILang(), controlCLISettings(cfg).MaxMinutes))
	typed, _ := bufio.NewReader(io.LimitReader(console, 256)).ReadString('\n')
	if strings.TrimSpace(typed) != phrase {
		return refuse("the phrase was not typed")
	}
	if why := blocked(); why != "" { // it can take a while to type
		return refuse(why)
	}
	if e = note("ok", "was "+old); e != nil {
		return fmt.Errorf("control: not changed: the control log cannot be written: %w", e)
	}
	before := old
	if controlUnconfirmedWhy(cfg) != "" {
		before = controlModeOff
	}
	if e = controlConfirm(cfg.DeviceID, mode); e == nil {
		if e = saveControlMode(path, mode, time.Now()); e != nil {
			e = errors.Join(e, controlConfirm(cfg.DeviceID, before))
		}
	}
	if e != nil {
		_ = note("failed", "still "+old)
		return fmt.Errorf("control: not changed: %w", e)
	}
	fmt.Fprintf(controlCLIOut, "Control mode is now %s. A running agent follows within a few seconds.\n", mode)
	return nil
}

// controlCLIText explains what is about to be switched on. The Persian text is
// followed by the English one, because some console fonts have no Persian.
func controlCLIText(mode, lang string, minutes int) string {
	bar, _ := indicatorText("en", 0, "")
	text := fmt.Sprintf(`
This lets an AI connected to your Nabu account see this screen and use the mouse and keyboard.
During a session it can do whatever a person at this keyboard can do.
Each session first asks for approval on this computer, shows an "%s"
bar with a Stop button, and ends when you press Stop, press the stop key named on the bar
(normally Ctrl+Alt+Shift+Esc), or the time is up (at most %d minutes).
Every action is written to a log on this computer.
Type %s to continue: `, bar, minutes, controlCLIAskPhrase)
	if mode == controlModeUnattended {
		text = fmt.Sprintf(`
WARNING: unattended mode starts control sessions WITHOUT asking on this computer.
Anyone who can sign in to your Nabu account, or who holds one of its access tokens, can see this
screen and use the mouse and keyboard whenever this app is running, and can do whatever a person
at this keyboard can do.
The on-screen bar, the Stop button, the stop key, the time limit and the local log stay on and
cannot be switched off. Use this only on a computer you own and have set aside for this.
Type %s to continue: `, controlCLIUnattendedPhrase)
	}
	if lang != "fa" {
		return text
	}
	bar, stop := indicatorText("fa", 0, "")
	persian := fmt.Sprintf(`
با این کار، هوش مصنوعیِ متصل به حساب Nabu شما می‌تواند صفحه این رایانه را ببیند و از ماوس و صفحه‌کلید آن استفاده کند.
در طول نشست، هر کاری که یک نفر پشت این صفحه‌کلید می‌تواند انجام دهد، از آن هم برمی‌آید.
هر نشست اول روی همین رایانه اجازه می‌گیرد و نواری با متن «%s» و دکمه «%s» نشان می‌دهد.
نشست وقتی تمام می‌شود که «%s» را بزنید، کلید توقفی را که روی نوار نوشته شده فشار دهید (معمولا Ctrl+Alt+Shift+Esc)، یا زمان آن تمام شود (حداکثر %s دقیقه).
همه کارها در گزارشی روی همین رایانه نوشته می‌شود.
برای ادامه بنویسید: %s
`, bar, stop, stop, persianDigits(fmt.Sprint(minutes)), controlCLIAskPhrase)
	if mode == controlModeUnattended {
		persian = fmt.Sprintf(`
هشدار: در این حالت، نشست‌های کنترل بدون پرسیدن از کسی که پشت این رایانه است شروع می‌شوند.
هر کس بتواند وارد حساب Nabu شما شود یا یکی از توکن‌های دسترسی آن را داشته باشد، تا وقتی این برنامه باز است می‌تواند صفحه را ببیند، از ماوس و صفحه‌کلید استفاده کند و هر کاری را انجام دهد که یک نفر پشت این صفحه‌کلید می‌تواند.
نوار روی صفحه، دکمه «%s»، کلید توقف، محدودیت زمان و گزارش محلی روشن می‌مانند و خاموش نمی‌شوند. این حالت را فقط روی رایانه‌ای روشن کنید که مال خودتان است و برای همین کار کنار گذاشته‌اید.
برای ادامه بنویسید: %s
`, stop, controlCLIUnattendedPhrase)
	}
	return persian + text
}

// controlCLILang is the language of the explanation: the one chosen for the
// bar, else the one of the operating system.
func controlCLILang() string {
	for _, name := range []string{"NABU_HUD_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(name); v != "" {
			return indicatorLang(v)
		}
	}
	ask := func(name string, args ...string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		b, _ := exec.CommandContext(ctx, name, args...).Output()
		return strings.ToLower(string(b))
	}
	switch runtime.GOOS {
	case "windows":
		reg := filepath.Join(os.Getenv("SystemRoot"), "System32", "reg.exe")
		if out := ask(reg, "query", `HKCU\Control Panel\International`, "/v", "LocaleName"); strings.Contains(out, "fa-") {
			return "fa"
		}
	case "darwin":
		if out := ask("/usr/bin/defaults", "read", "-g", "AppleLocale"); strings.HasPrefix(out, "fa") {
			return "fa"
		}
	}
	return "en"
}
