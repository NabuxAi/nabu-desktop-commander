package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestContextNative(t *testing.T) {
	for task, want := range map[string]string{"find a file": "low", "fix parser": "medium", "find auth bug": "xhigh", "پرداخت": "xhigh"} {
		_, eff, e := contextRoute("auto", task)
		if e != nil || eff != want {
			t.Fatal(task, eff)
		}
	}
	got := rankContext([]string{"a/foo.go", "a/foo.go", "long/foo.go_test", "x/foo.go.md"}, "foo.go", 25)
	if !strings.HasPrefix(got, "a/foo.go\n") || len(got) > 25 || strings.Count(got, "a/foo.go\n") != 1 {
		t.Fatal(got)
	}
}
func TestContextService(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, k := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"} {
		if os.Getenv(k) != "" {
			t.Skip("external git environment")
		}
	}
	git := func(args ...string) {
		if b, e := exec.Command("git", args...).CombinedOutput(); e != nil {
			t.Fatal(string(b), e)
		}
	}
	git("init", "-q")
	var idx contextIndex
	for _, name := range []string{"hello.go", "hello_test.go", "hello.key"} {
		if err := os.WriteFile(name, []byte("hidden contents"), 0600); err != nil {
			t.Fatal(err)
		}
		git("add", "-f", name)
		s, e := idx.find("hello", 300)
		if e != nil || strings.Contains(s, ".key") || !strings.HasSuffix(name, "key") && !strings.Contains(s, name) {
			t.Fatal(s, e)
		}
	}
	var out strings.Builder
	if e := idx.stdio(strings.NewReader("{\"id\":1,\"method\":\"tools/call\",\"params\":{\"name\":\"nabu_context\",\"arguments\":{\"query\":\"hello\"}}}\n"), &out); e != nil || !json.Valid([]byte(out.String())) || !strings.Contains(out.String(), "hello_test.go") || strings.Contains(out.String(), "hidden contents") {
		t.Fatal(out.String(), e)
	}
}
func TestContextFocus(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("example.go", []byte("package x\nconst N=5\ntype T struct{}\nfunc hidden(){}\nfunc (t T) Show(){}"), 0600); err != nil {
		t.Fatal(err)
	}
	got, e := focusGo("example.go", "N,T,Show", 90)
	if e != nil || strings.Contains(got, "hidden") || !strings.Contains(got, "Show") {
		t.Fatal(got, e)
	}
	for _, bad := range []string{"missing", "N,"} {
		if _, err := focusGo("example.go", bad, 100); err == nil {
			t.Fatal(bad)
		}
	}
	if _, err := focusGo("example.go", "Show", 3); err == nil {
		t.Fatal("partial declaration")
	}
	if _, err := focusGo("../example.go", "Show", 100); err == nil {
		t.Fatal("outside root")
	}
}
