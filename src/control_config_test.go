package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestControlConfigDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.json")
	for body, want := range map[string]ControlConfig{
		`{}`:                                {Mode: "off", MaxMinutes: 60},
		`{"control":null}`:                  {Mode: "off", MaxMinutes: 60},
		`{"control":{"mode":""}}`:           {Mode: "off", MaxMinutes: 60},
		`{"control":{"mode":"always"}}`:     {Mode: "off", MaxMinutes: 60},
		`{"control":{"mode":"Unattended"}}`: {Mode: "off", MaxMinutes: 60},
		`{"control":{"mode":"ask"}}`:        {Mode: "ask", MaxMinutes: 60},
		`{"control":{"mode":"unattended","max_minutes":10}}`: {Mode: "unattended", MaxMinutes: 10},
		`{"control":{"mode":"ask","max_minutes":600}}`:       {Mode: "ask", MaxMinutes: 60},
		`{"control":{"mode":"ask","stop_hotkey":"ctrl+f9"}}`: {Mode: "ask", MaxMinutes: 60, StopHotkey: "ctrl+f9"},
	} {
		if e := os.WriteFile(path, []byte(body), 0o600); e != nil {
			t.Fatal(e)
		}
		if c, e := loadControlConfig(path); e != nil || c != want {
			t.Errorf("%s: %+v, %v", body, c, e)
		}
	}
	for _, body := range []string{"", "{", "[]", `{"control":"ask"}`, `{"control":{"mode":7}}`} {
		_ = os.WriteFile(path, []byte(body), 0o600)
		if c, e := loadControlConfig(path); e == nil || c.Mode != controlModeOff {
			t.Errorf("%q: %+v, %v", body, c, e)
		}
	}
	if c, e := loadControlConfig(path + "x"); e == nil || c.Mode != controlModeOff {
		t.Errorf("no file: %+v, %v", c, e)
	}
}

func TestControlConfigSaveKeepsOtherKeys(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agent.json")
	const before = `{"server":"https://example.com/?a=1&b=<2>","device_id":"dev1","token":"secret-token","allow_file_write":true,"future":{"big":12345678901234567890,"list":[1,null]},
		"control":{"mode":"off","max_minutes":20,"stop_hotkey":"ctrl+f9","new_key":[1.50],"task":{"local_url":"http://127.0.0.1:1"}}}`
	if e := os.WriteFile(path, []byte(before), 0o600); e != nil {
		t.Fatal(e)
	}
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	read := func() (file, block map[string]json.RawMessage) {
		t.Helper()
		b, _ := os.ReadFile(path)
		if e := json.Unmarshal(b, &file); e != nil {
			t.Fatal(e)
		}
		if e := json.Unmarshal(file["control"], &block); e != nil {
			t.Fatal(e)
		}
		return file, block
	}
	flat := func(v json.RawMessage) string {
		var b bytes.Buffer
		_ = json.Compact(&b, v)
		return b.String()
	}
	old, oldBlock := read()
	for _, mode := range []string{controlModeAsk, controlModeUnattended, controlModeOff} {
		if e := saveControlMode(path, mode, now); e != nil {
			t.Fatal(e)
		}
		file, block := read()
		if len(file) != len(old) {
			t.Fatalf("%s: keys %d, before %d", mode, len(file), len(old))
		}
		for k, v := range old {
			if k != "control" && flat(file[k]) != flat(v) {
				t.Errorf("%s: %s became %s", mode, k, flat(file[k]))
			}
		}
		for k, v := range oldBlock {
			if k != "mode" && flat(block[k]) != flat(v) {
				t.Errorf("%s: control.%s became %s", mode, k, flat(block[k]))
			}
		}
		at, on := block["enabled_at"]
		if on != (mode != controlModeOff) || on && flat(at) != `"2026-12-23T10:00:00Z"` {
			t.Errorf("%s: enabled_at %s", mode, at)
		}
		if c, e := loadControlConfig(path); e != nil || c.Mode != mode {
			t.Fatalf("%s: %+v, %v", mode, c, e)
		}
		if info, _ := os.Stat(path); runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Errorf("%s: permissions %v", mode, info.Mode())
		}
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Errorf("files left behind: %v", left)
	}
}

func TestControlConfigSaveRefuses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.json")
	for name, body := range map[string]string{
		"not JSON":         `{"control":`,
		"a list":           `[]`,
		"a second Control": `{"control":{"mode":"off"},"Control":{"mode":"off"}}`,
		"a second Mode":    `{"control":{"mode":"off","moDe":"off"}}`,
	} {
		_ = os.WriteFile(path, []byte(body), 0o600)
		e := saveControlMode(path, controlModeAsk, time.Now())
		after, _ := os.ReadFile(path)
		// A second spelling may lose against the first, but then the file must say
		// what was asked for; if not, it stays as it is.
		if c, _ := loadControlConfig(path); e == nil && c.Mode != controlModeAsk || e != nil && string(after) != body {
			t.Errorf("%s: %v, file %s", name, e, after)
		}
	}
	_ = os.WriteFile(path, []byte(`{}`), 0o600)
	if e := saveControlMode(path, "always", time.Now()); e == nil {
		t.Error("an unknown mode was saved")
	}
	if e := saveControlMode(path+"x", controlModeOff, time.Now()); e == nil {
		t.Error("a missing file was created")
	}
}

func TestControlConfigExposed(t *testing.T) {
	dir := t.TempDir()
	root, other := filepath.Join(dir, "root"), filepath.Join(dir, "other")
	for _, d := range []string{filepath.Join(root, "deep"), other} {
		if e := os.MkdirAll(d, 0o700); e != nil {
			t.Fatal(e)
		}
	}
	inside, outside := filepath.Join(root, "deep", "agent.json"), filepath.Join(other, "agent.json")
	for _, p := range []string{inside, outside} {
		if e := os.WriteFile(p, []byte("{}"), 0o600); e != nil {
			t.Fatal(e)
		}
	}
	for _, c := range []struct {
		name, path string
		cfg        Config
		want       bool
	}{
		{"allow_exec", outside, Config{AllowExec: true}, true},
		{"allow_exec with a list", outside, Config{AllowExec: true, AllowedExecutables: []string{"git"}}, true},
		{"inside a writable root", inside, Config{AllowFileWrite: true, FileRoot: root}, true},
		{"the root spelled another way", inside, Config{AllowFileWrite: true, FileRoot: filepath.Join(root, "deep", "..") + string(filepath.Separator)}, true},
		{"inside a root that can only be read", inside, Config{FileRoot: root}, false},
		{"next to a writable root", outside, Config{AllowFileWrite: true, FileRoot: root}, false},
		{"an app inside a writable root", outside, Config{AllowFileWrite: true, FileRoot: root, DesktopApps: map[string]string{"Notes": filepath.Join(root, "notes.exe")}}, true},
		{"an app elsewhere", outside, Config{AllowFileWrite: true, FileRoot: root, DesktopApps: map[string]string{"Notes": filepath.Join(dir, "notes.exe")}}, false},
		{"writing without a root", inside, Config{AllowFileWrite: true}, false},
		{"a root that is not there", inside, Config{AllowFileWrite: true, FileRoot: filepath.Join(dir, "none")}, false},
	} {
		if why := controlConfigExposed(c.path, c.cfg); (why != "") != c.want {
			t.Errorf("%s: %q", c.name, why)
		}
	}
	if runtime.GOOS == "windows" {
		if why := controlConfigExposed(strings.ToUpper(inside), Config{AllowFileWrite: true, FileRoot: root}); why == "" {
			t.Error("other letter case is another folder")
		}
	}
	link := filepath.Join(other, "link.json")
	if e := os.Symlink(inside, link); e != nil {
		t.Logf("no symbolic links here: %v", e)
	} else if why := controlConfigExposed(link, Config{AllowFileWrite: true, FileRoot: root}); why == "" {
		t.Error("a link into the root is not seen")
	}
}

// The runtime treats both cases as off, whatever the file says.
func TestControlConfigExposedMeansOff(t *testing.T) {
	r := newFakeControlRig(t, controlModeUnattended, map[string]any{"allow_exec": true})
	if res, g := r.start("s1"); res.Error != "control_off" || !strings.Contains(g.Reason, "allow_exec") {
		t.Fatalf("%+v %+v", res, g)
	}
	r.untouched("allow_exec")
	r.rt.close()
	r = newFakeControlRig(t, controlModeUnattended, nil)
	fakeControlConfig(t, r.path, controlModeUnattended, map[string]any{"server": r.gw.srv.URL, "allow_file_write": true, "file_root": filepath.Dir(r.path)})
	if res, g := r.start("s1"); res.Error != "control_off" || !strings.Contains(g.Reason, "file_root") {
		t.Fatalf("%+v %+v", res, g)
	}
	r.untouched("file_root")
}

// ---- Command ----

type fakeControlConsole struct {
	io.Reader
	out    bytes.Buffer
	closed bool
	typing func() // happens while the person types
}

func (c *fakeControlConsole) Read(b []byte) (int, error) {
	if c.typing != nil {
		c.typing()
		c.typing = nil
	}
	return c.Reader.Read(b)
}
func (c *fakeControlConsole) Write(b []byte) (int, error) { return c.out.Write(b) }
func (c *fakeControlConsole) Close() error                { c.closed = true; return nil }

// fakeControlCommand prepares a configuration file, a console with typed text
// (nil: there is no console) and a place for the output.
func fakeControlCommand(t *testing.T, mode string, typed *string) (path string, console *fakeControlConsole, out *bytes.Buffer) {
	t.Helper()
	fakeControlHome(t)
	path = filepath.Join(t.TempDir(), "agent.json")
	fakeControlConfig(t, path, mode, nil)
	out, console = &bytes.Buffer{}, &fakeControlConsole{Reader: strings.NewReader("")}
	if typed != nil {
		console.Reader = strings.NewReader(*typed)
	}
	fakeControlSet[io.Writer](t, &controlCLIOut, out)
	fakeControlSet(t, &controlCLIConsole, func() (io.ReadWriteCloser, error) {
		if typed == nil {
			return nil, errors.New("no console")
		}
		return console, nil
	})
	return path, console, out
}
func fakeControlMode(t *testing.T, path string) string {
	t.Helper()
	c, e := loadControlConfig(path)
	if e != nil {
		t.Fatal(e)
	}
	return c.Mode
}

func TestControlCLIPhrase(t *testing.T) {
	for _, c := range []struct {
		command, typed string
		ok             bool
	}{
		{"ask", "ENABLE\n", true},
		{"ask", "  ENABLE \r\n", true},
		{"ask", "ENABLE", true},
		{"ask", "enable\n", false},
		{"ask", "\n", false},
		{"ask", "yes\nENABLE\n", false},
		{"ask", controlCLIUnattendedPhrase + "\n", false},
		{"unattended", "ALLOW UNATTENDED CONTROL\n", true},
		{"unattended", "ENABLE\n", false},
		{"unattended", "ALLOW  UNATTENDED CONTROL\n", false},
		{"unattended", "", false},
	} {
		path, console, _ := fakeControlCommand(t, controlModeOff, &c.typed)
		before, _ := os.ReadFile(path)
		e := controlCLI([]string{c.command, "--config", path})
		after, _ := os.ReadFile(path)
		if c.ok != (e == nil) || !console.closed || console.out.Len() == 0 {
			t.Errorf("%s %q: %v", c.command, c.typed, e)
		}
		if c.ok && fakeControlMode(t, path) != c.command || !c.ok && !bytes.Equal(before, after) {
			t.Errorf("%s %q: file %s", c.command, c.typed, after)
		}
		want := map[bool]string{true: "ok", false: "refused"}[c.ok]
		if log := fakeControlFind(fakeControlLog(t), "mode_changed"); len(log) != 1 || log[0].Result != want || log[0].Mode != c.command || !strings.Contains(log[0].Reason, "was off") {
			t.Errorf("%s %q: log %+v", c.command, c.typed, log)
		}
	}
}

func TestControlCLIRefusesStdinPhrase(t *testing.T) {
	for command, phrase := range map[string]string{"ask": controlCLIAskPhrase, "unattended": controlCLIUnattendedPhrase} {
		path, _, _ := fakeControlCommand(t, controlModeOff, nil) // no console, as for a service or a remote job
		before, _ := os.ReadFile(path)
		in, w, e := os.Pipe()
		if e != nil {
			t.Fatal(e)
		}
		if _, e = w.WriteString(phrase + "\n"); e != nil {
			t.Fatal(e)
		}
		w.Close()
		fakeControlSet(t, &os.Stdin, in)
		if e = controlCLI([]string{command, "--config", path}); e == nil {
			t.Fatalf("%s took the phrase from standard input", command)
		}
		if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
			t.Fatalf("%s: file %s", command, after)
		}
		if left, _ := io.ReadAll(in); string(left) != phrase+"\n" {
			t.Fatalf("%s read %q from standard input", command, left)
		}
		in.Close()
	}
	// With a console the phrase on standard input does not help either.
	wrong := "no\n"
	path, _, _ := fakeControlCommand(t, controlModeOff, &wrong)
	if e := controlCLI([]string{"ask", "--config", path}); e == nil || fakeControlMode(t, path) != controlModeOff {
		t.Fatal(e)
	}
}

func TestControlCLIRefusesRaiseDuringLease(t *testing.T) {
	typed := controlCLIUnattendedPhrase + "\n"
	path, console, out := fakeControlCommand(t, controlModeAsk, &typed)
	held := fakeControlMarker(t)
	e := controlCLI([]string{"unattended", "--config", path})
	if e == nil || !strings.Contains(e.Error(), "session") || console.out.Len() != 0 || fakeControlMode(t, path) != controlModeAsk {
		t.Fatalf("%v, console %q", e, console.out.String())
	}
	if e := controlCLI([]string{"off", "--config", path}); e != nil || fakeControlMode(t, path) != controlModeOff {
		t.Fatalf("off during a session: %v", e)
	}
	if e := controlCLI([]string{"status", "--config", path}); e != nil || !strings.Contains(out.String(), "session") {
		t.Fatalf("status: %v, %s", e, out)
	}
	controlLockRemove(held)

	// A session that begins while the phrase is typed.
	path, console, _ = fakeControlCommand(t, controlModeAsk, &typed)
	console.typing = func() { held = fakeControlMarker(t) }
	if e := controlCLI([]string{"unattended", "--config", path}); e == nil || fakeControlMode(t, path) != controlModeAsk {
		t.Fatalf("%v", e)
	}

	// A marker that a crash left behind counts for 61 minutes.
	controlLockRemove(held)
	path, _, _ = fakeControlCommand(t, controlModeAsk, &typed)
	fakeControlMarker(t).Close()
	if e := controlCLI([]string{"unattended", "--config", path}); e == nil {
		t.Fatal("raised right after a crash")
	}
	marker, _ := controlLeaseMarkerPath()
	old := time.Now().Add(-controlLeaseMarkerTTL - time.Minute)
	if e := os.Chtimes(marker, old, old); e != nil {
		t.Fatal(e)
	}
	if e := controlCLI([]string{"unattended", "--config", path}); e != nil || fakeControlMode(t, path) != controlModeUnattended {
		t.Fatalf("%v", e)
	}
}

// The session of one account keeps the mode of every other account of this person.
func TestControlCLIRefusesRaiseOfAnotherProfile(t *testing.T) {
	typed := controlCLIUnattendedPhrase + "\n"
	fakeControlCommand(t, controlModeAsk, &typed)
	other := filepath.Join(t.TempDir(), "agent-b.json")
	fakeControlConfig(t, other, controlModeOff, map[string]any{"device_id": "dev2"})
	held := fakeControlMarker(t)
	if e := controlCLI([]string{"unattended", "--config", other}); e == nil || fakeControlMode(t, other) != controlModeOff {
		t.Fatal(e)
	}
	controlLockRemove(held)
	if e := controlCLI([]string{"unattended", "--config", other}); e != nil || fakeControlMode(t, other) != controlModeUnattended {
		t.Fatal(e)
	}
}

// The command confirms the mode it sets; a file that was edited counts as off and
// can be confirmed with the phrase.
func TestControlCLIConfirms(t *testing.T) {
	typed := controlCLIAskPhrase + "\n"
	path, console, out := fakeControlCommand(t, controlModeOff, &typed)
	fakeControlEdit(t, path, controlModeAsk)
	if e := controlCLI([]string{"status", "--config", path}); e != nil || !strings.HasPrefix(out.String(), "off\n") || !strings.Contains(out.String(), "nabu-commander control") {
		t.Fatalf("%v %s", e, out)
	}
	if e := controlCLI([]string{"ask", "--config", path}); e != nil || console.out.Len() == 0 {
		t.Fatalf("%v; asked for a phrase: %v", e, console.out.Len() > 0)
	}
	out.Reset()
	if e := controlCLI([]string{"status", "--config", path}); e != nil || !strings.HasPrefix(out.String(), "ask\n") {
		t.Fatalf("%v %s", e, out)
	}
	if e := controlCLI([]string{"off", "--config", path}); e != nil {
		t.Fatal(e)
	}
	fakeControlEdit(t, path, controlModeAsk)
	out.Reset()
	if e := controlCLI([]string{"status", "--config", path}); e != nil || !strings.HasPrefix(out.String(), "off\n") {
		t.Fatalf("an old confirmation counts: %v %s", e, out)
	}
}

func TestControlCLIRefusesRaiseWhenExposed(t *testing.T) {
	typed := controlCLIAskPhrase + "\n"
	for name, more := range map[string]map[string]any{"allow_exec": {"allow_exec": true}, "file_root": {"allow_file_write": true}} {
		path, console, out := fakeControlCommand(t, controlModeOff, &typed)
		if name == "file_root" {
			more["file_root"] = filepath.Dir(path)
		}
		fakeControlConfig(t, path, controlModeOff, more)
		if e := controlCLI([]string{"ask", "--config", path}); e == nil || !strings.Contains(e.Error(), name) || console.out.Len() != 0 || fakeControlMode(t, path) != controlModeOff {
			t.Fatalf("%s: %v", name, e)
		}
		fakeControlConfig(t, path, controlModeAsk, more) // written by hand
		out.Reset()
		if e := controlCLI([]string{"status", "--config", path}); e != nil || !strings.HasPrefix(out.String(), "off\n") || !strings.Contains(out.String(), name) {
			t.Fatalf("%s: status %v: %s", name, e, out)
		}
		if e := controlCLI([]string{"off", "--config", path}); e != nil || fakeControlMode(t, path) != controlModeOff {
			t.Fatalf("%s: off %v", name, e)
		}
	}
}

func TestControlCLIStatusAndLog(t *testing.T) {
	path, _, out := fakeControlCommand(t, "", nil)
	if e := controlCLI([]string{"status", "--config", path}); e != nil || !strings.HasPrefix(out.String(), "off\n") {
		t.Fatalf("%v: %s", e, out)
	}
	if strings.Contains(out.String(), fakeControlToken) {
		t.Fatal("the status shows the token")
	}
	for range 2 {
		if e := controlCLI([]string{"off", "--config", path}); e != nil {
			t.Fatal(e)
		}
	}
	out.Reset()
	if e := controlCLI([]string{"log", "--tail", "1", "--config", path}); e != nil || strings.Count(out.String(), "mode_changed") != 1 || !strings.Contains(out.String(), "2 lines; the chain is intact") {
		t.Fatalf("%v: %s", e, out)
	}
	for _, args := range [][]string{nil, {"on"}, {"status", "extra"}, {"log", "--tail", "0"}, {"status", "--config", path, "--profile", "x"}, {"off", "--profile", "../x"}} {
		if e := controlCLI(args); e == nil {
			t.Errorf("%v was accepted", args)
		}
	}
	// Without --config: the file of the signed-in account.
	root, _ := os.UserConfigDir()
	if p, e := controlCLIPath("", "default"); e != nil || p != filepath.Join(root, "NabuCommander", "agent-central.json") {
		t.Fatalf("%s %v", p, e)
	}
}

func TestControlCLITextSaysWhatItMeans(t *testing.T) {
	for _, mode := range []string{controlModeAsk, controlModeUnattended} {
		phrase := map[string]string{controlModeAsk: controlCLIAskPhrase, controlModeUnattended: controlCLIUnattendedPhrase}[mode]
		en, fa := controlCLIText(mode, "en", 60), controlCLIText(mode, "fa", 60)
		if !strings.Contains(en, phrase) || !strings.HasSuffix(fa, en) || !strings.Contains(strings.TrimSuffix(fa, en), phrase) {
			t.Errorf("%s: the phrase is missing", mode)
		}
		if (mode == controlModeUnattended) != strings.Contains(en, "WITHOUT asking") {
			t.Errorf("%s: %s", mode, en)
		}
	}
}
