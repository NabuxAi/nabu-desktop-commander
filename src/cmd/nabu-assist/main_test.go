package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T) *session {
	t.Helper()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return &session{native: func(context.Context, object) (nativeReply, error) { return nativeReply{OK: true}, nil }, root: root, until: time.Now().Add(time.Minute)}
}
func call(t *testing.T, s *session, tool string, args object, want bool) string {
	t.Helper()
	b, _ := json.Marshal(args)
	out, err := s.call(context.Background(), tool, b)
	if (err == nil) != want {
		t.Fatalf("%s: %v, out: %v", tool, err, out)
	}
	if err != nil {
		return ""
	}
	return out[0]["text"].(string)
}
func TestPrivateProtocol(t *testing.T) {
	s := fixture(t)
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"mac_status"}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"mac_terminal","arguments":{"command":"pwd","args":["extra"]}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"mac_stop"}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"mac_status"}}`,
	}, "\n")
	var out bytes.Buffer
	if e := serve(context.Background(), s, strings.NewReader(input), &out); e != nil {
		t.Fatal(e)
	}
	results := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(results) != 5 || !strings.Contains(results[0], "2025-06-18") || strings.Count(results[1], `"inputSchema"`) != 8 ||
		!strings.Contains(results[2], "remaining_seconds") || !strings.Contains(results[3], `"isError":true`) || !s.stopped {
		t.Fatal(out.String())
	}
	call(t, s, "mac_status", object{}, false)
}
func TestFrameIsSingleUseAndTargetBound(t *testing.T) {
	s := fixture(t)
	var b bytes.Buffer
	jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 3)), nil)
	count := 0
	s.native = func(ctx context.Context, q object) (nativeReply, error) {
		if q["kind"] == "screen" {
			return nativeReply{OK: true, JPEG: base64.StdEncoding.EncodeToString(b.Bytes()), Target: "document-A"}, nil
		}
		if q["target"] != "document-A" {
			t.Fatal("lost window binding")
		}
		count++
		return nativeReply{OK: true}, nil
	}
	for _, a := range []object{
		{"action": "move", "x": 0, "y": 1000}, {"action": "click", "x": 10, "y": 10}, {"action": "scroll", "x": 1, "y": 1, "lines": -2},
		{"action": "type", "text": "آزمایش"}, {"action": "key", "key": "down"},
	} {
		call(t, s, "mac_screen", object{}, true)
		a["frame"] = s.frame
		call(t, s, "mac_input", a, true)
		call(t, s, "mac_input", a, false)
	}
	for _, a := range []object{{"action": "shell"}, {"action": "key", "key": "enter"}, {"action": "click", "x": 1001, "y": 0}, {"action": "type", "text": "cmd\n"}, {"action": "scroll", "x": 1, "y": 1, "lines": 0}} {
		call(t, s, "mac_screen", object{}, true)
		a["frame"] = s.frame
		call(t, s, "mac_input", a, false)
	}
	call(t, s, "mac_screen", object{}, true)
	s.freshUntil = time.Now().Add(-time.Second)
	call(t, s, "mac_input", object{"frame": s.frame, "action": "type", "text": "test"}, false)
	if count != 5 {
		t.Fatal(count)
	}
}
func TestDenialAndTimeout(t *testing.T) {
	s := fixture(t)
	called := 0
	s.native = func(context.Context, object) (nativeReply, error) {
		called++
		return nativeReply{}, errors.New("declined")
	}
	call(t, s, "mac_screen", object{}, false)
	call(t, s, "mac_terminal", object{"command": "pwd"}, false)
	call(t, s, "mac_terminal", object{"command": "pwd; date"}, false)
	call(t, s, "mac_list", object{}, false)
	call(t, s, "mac_screen", object{"quiet": true}, false)
	s.until = time.Now().Add(-time.Second)
	call(t, s, "mac_terminal", object{"command": "date"}, false)
	if called != 3 {
		t.Fatal(called)
	}
}
func TestFilesAndReview(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("Unix permissions")
	}
	if os.Geteuid() == 0 {
		t.Skip("owner-only Mac workspace")
	}
	s := fixture(t)
	write := func(n, d string, mode os.FileMode) {
		if err := os.WriteFile(filepath.Join(s.root.Name(), n), []byte(d), mode); err != nil {
			t.Fatal(err)
		}
	}
	write("راهنما.md", "before", 0600)
	write(".hidden.txt", "hidden", 0600)
	write("bin.txt", "binary\x00data", 0600)
	write("run.txt", "text", 0700)
	write("twin.txt", "skip", 0600)
	if err := s.root.Symlink("راهنما.md", "link.txt"); err != nil {
		t.Fatal(err)
	}
	if err := s.root.Link("twin.txt", "double.txt"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"../secret.txt", ".hidden.txt", "link.txt", "twin.txt", "bin.txt", "run.txt", "dir/a.txt", "/etc/hosts", "x.sh", "double.txt"} {
		call(t, s, "mac_read", object{"name": bad}, false)
	}
	list := call(t, s, "mac_list", object{}, true)
	if !strings.Contains(list, "راهنما.md") || strings.Contains(list, "link.txt") {
		t.Fatal(list)
	}
	read := call(t, s, "mac_read", object{"name": "راهنما.md"}, true)
	if !strings.Contains(read, digest("before")) {
		t.Fatal(read)
	}
	q := object{"name": "راهنما.md", "sha256": digest("before"), "find": "before", "replace": "بعد"}
	s.native = func(context.Context, object) (nativeReply, error) { return nativeReply{}, errors.New("declined") }
	call(t, s, "mac_edit", q, false)
	s.native = func(_ context.Context, r object) (nativeReply, error) {
		if r["before"] != "before" || r["after"] != "بعد" {
			t.Fatal("incorrect review")
		}
		write("راهنما.md", "concurrent", 0600)
		return nativeReply{OK: true}, nil
	}
	call(t, s, "mac_edit", q, false)
	if data, _, _ := snapshot(s.root, "راهنما.md"); data != "concurrent" {
		t.Fatal("lost concurrent edit")
	}
	write("راهنما.md", "before", 0600)
	s.native = func(context.Context, object) (nativeReply, error) { return nativeReply{OK: true}, nil }
	call(t, s, "mac_edit", q, true)
	call(t, s, "mac_edit", q, false)
	if data, _, _ := snapshot(s.root, "راهنما.md"); data != "بعد" {
		t.Fatal("edit failed")
	}
}
