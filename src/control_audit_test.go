package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func fakeControlAudit(t *testing.T) *controlAudit {
	t.Helper()
	fakeControlHome(t)
	a, e := openControlAudit("dev1")
	if e != nil {
		t.Fatal(e)
	}
	return a
}

func TestControlAuditChain(t *testing.T) {
	a := fakeControlAudit(t)
	for i := range 20 {
		if e := a.append(ControlAuditEntry{Event: "action", Seq: i + 1, Action: "click", Prev: "made up"}); e != nil {
			t.Fatal(e)
		}
	}
	log := fakeControlLog(t) // fails on a broken chain
	if len(log) != 20 || log[0].Prev != "" || log[1].Prev == "" || log[0].Time.IsZero() {
		t.Fatalf("%d lines, %+v", len(log), log[:2])
	}
	files, _ := controlAuditFiles(a.dir)
	good, _ := os.ReadFile(files[0])
	lines := bytes.SplitAfter(good, []byte("\n"))
	for name, bad := range map[string]struct {
		file   []byte
		broken int
	}{
		"a changed line":     {bytes.Replace(good, []byte(`"seq":7,`), []byte(`"seq":8,`), 1), 8},
		"a removed line":     {bytes.Join(append(append([][]byte{}, lines[:4]...), lines[5:]...), nil), 5},
		"two swapped lines":  {bytes.Join([][]byte{lines[0], lines[2], lines[1], lines[3]}, nil), 2},
		"a line of nonsense": {bytes.Join([][]byte{lines[0], []byte("x\n"), lines[1]}, nil), 2},
	} {
		if e := os.WriteFile(files[0], bad.file, 0o600); e != nil {
			t.Fatal(e)
		}
		if _, _, broken, e := controlAuditTail(a.dir, 5); e != nil || broken != bad.broken {
			t.Errorf("%s: broken at %d, %v; want %d", name, broken, e, bad.broken)
		}
	}
	_ = os.WriteFile(files[0], good, 0o600)
	if tail, total, broken, e := controlAuditTail(a.dir, 3); e != nil || broken != 0 || total != 20 || len(tail) != 3 || !strings.Contains(tail[2], `"seq":20`) {
		t.Fatalf("%v %d %d %v", tail, total, broken, e)
	}
	if _, total, broken, e := controlAuditTail(filepath.Join(a.dir, "none"), 3); e != nil || total != 0 || broken != 0 {
		t.Fatalf("no log yet: %d %d %v", total, broken, e)
	}
}

// The agent and the control command are two processes with one log.
func TestControlAuditTwoWriters(t *testing.T) {
	a := fakeControlAudit(t)
	b, e := openControlAudit("dev1")
	if e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	for _, w := range []*controlAudit{a, b} {
		wg.Go(func() {
			for i := range 25 {
				if e := w.append(ControlAuditEntry{Event: "action", Seq: i}); e != nil {
					t.Error(e)
				}
			}
		})
	}
	wg.Wait()
	if n := len(fakeControlLog(t)); n != 50 {
		t.Fatalf("%d lines", n)
	}
}

func TestControlAuditSurvivesCrash(t *testing.T) {
	a := fakeControlAudit(t)
	_ = a.append(ControlAuditEntry{Event: "action", Seq: 1})
	files, _ := controlAuditFiles(a.dir)
	f, e := os.OpenFile(files[0], os.O_APPEND|os.O_WRONLY, 0o600)
	if e != nil {
		t.Fatal(e)
	}
	_, _ = f.WriteString(`{"event":"act`) // the disk was full, or the power went
	f.Close()
	lock := filepath.Join(a.dir, "lock")
	_ = os.WriteFile(lock, nil, 0o600)
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(lock, old, old)
	if e := a.append(ControlAuditEntry{Event: "action", Seq: 2}); e != nil {
		t.Fatal(e)
	}
	tail, total, broken, e := controlAuditTail(a.dir, 1)
	if e != nil || total != 3 || broken != 2 || !strings.Contains(tail[0], `"seq":2`) {
		t.Fatalf("%v, %d lines, broken at %d, %v", tail, total, broken, e)
	}
}

func TestControlAuditMonthsAndSize(t *testing.T) {
	a := fakeControlAudit(t)
	at := time.Date(2025, 1, 15, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return at }
	for range 15 {
		if e := a.append(ControlAuditEntry{Event: "action"}); e != nil {
			t.Fatal(e)
		}
		at = at.AddDate(0, 1, 0)
	}
	files, _ := controlAuditFiles(a.dir)
	if len(files) != controlAuditMonths || filepath.Base(files[0]) != "control-2025-04.jsonl" || filepath.Base(files[11]) != "control-2026-03.jsonl" {
		t.Fatalf("%v", files)
	}
	if n := len(fakeControlLog(t)); n != controlAuditMonths {
		t.Fatalf("%d lines", n)
	}
	fakeControlSet(t, &controlAuditRoll, 400)
	at = at.AddDate(0, -1, 0)
	for i := range 30 {
		if e := a.append(ControlAuditEntry{Event: "action", Seq: i}); e != nil {
			t.Fatal(e)
		}
	}
	files, _ = controlAuditFiles(a.dir)
	if len(files) < controlAuditMonths+3 {
		t.Fatalf("%v", files)
	}
	log := fakeControlLog(t) // in order and unbroken across all parts
	if len(log) != controlAuditMonths+30 || log[len(log)-1].Seq != 29 {
		t.Fatalf("%d lines", len(log))
	}
}

func TestControlAuditRefusesBadDeviceID(t *testing.T) {
	fakeControlHome(t)
	for _, id := range []string{"", "..", "a/b", `a\b`, "a b", strings.Repeat("a", 65), "dev:1"} {
		if _, e := openControlAudit(id); e == nil {
			t.Errorf("%q was accepted", id)
		}
		if e := controlConfirm(id, controlModeAsk); e == nil {
			t.Errorf("%q names a file", id)
		}
		if controlUnconfirmedWhy(Config{DeviceID: id, Control: &ControlConfig{Mode: controlModeAsk}}) == "" {
			t.Errorf("%q: a mode without a record counts", id)
		}
	}
}

func TestControlAuditNoTypedText(t *testing.T) {
	const secret = "correct horse battery staple سلام"
	r := newFakeControlRig(t, controlModeUnattended, nil)
	r.live("s1")
	if res, _ := r.step(ControlStepRequest{SessionID: "s1", Kind: "type", Text: secret}); res.ExitCode != 0 {
		t.Fatalf("%+v", res)
	}
	r.desk.inputErr = fmt.Errorf("cannot type %q", secret) // an adapter that says too much
	r.step(ControlStepRequest{SessionID: "s1", Kind: "type", Text: secret})
	r.desk.inputErr = nil
	r.step(ControlStepRequest{SessionID: "s1", Kind: "type", Text: secret + "\x1b"}) // refused by the validator
	r.step(ControlStepRequest{SessionID: "nobody", Kind: "type", Text: secret})      // refused without a session
	r.run(opControlStep, map[string]any{"session_id": "s1", "kind": "type", "text": secret, "extra": 1})
	log := r.log()
	typed := 0
	for _, e := range log {
		if b, _ := json.Marshal(e); strings.Contains(string(b), "horse") || strings.Contains(string(b), "سلام") {
			t.Errorf("typed text in the log: %s", b)
		}
		if e.Event == "action" && e.Action == "type" && e.Result == "" {
			typed++
			if e.TextLen != 33 {
				t.Errorf("text_len %d", e.TextLen)
			}
		}
	}
	if typed != 2 || len(fakeControlFind(log, "refused")) != 3 {
		t.Fatalf("%s", fakeControlJSON(log))
	}
	for _, s := range []any{r.ui.shown, r.gw.synced()} {
		if strings.Contains(fakeControlJSON(s), "horse") {
			t.Errorf("typed text on the bar or in a sync: %s", fakeControlJSON(s))
		}
	}
	// Nor in any file at all.
	root, _ := controlAuditHome("dev1")
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, e error) error {
		if e == nil && !d.IsDir() {
			if b, _ := os.ReadFile(p); bytes.Contains(b, []byte("horse")) {
				t.Errorf("typed text in %s", p)
			}
		}
		return nil
	})
}
