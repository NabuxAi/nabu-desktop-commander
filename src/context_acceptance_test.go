package main

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestLeanPreview(t *testing.T) {
	r := Result{ExitCode: 7, Truncated: true, Data: "PRIVATE", SHA256: "HASH", Error: "fatal one", Stderr: " note \nFAIL فارسی\nnote", Stdout: "ok\nError two\n panic!\n\nok"}
	want := "exit=7 truncated=true\nfatal one\nFAIL فارسی\nError two\npanic!\nnote\nok"
	if got := compactResult(r, 4096); got != want {
		t.Fatalf("got %q", got)
	}
	for i := -1; i < len(want)+2; i++ {
		got := compactResult(r, i)
		if !utf8.ValidString(got) || len(got) > max(0, i) || !strings.HasPrefix(want, got) {
			t.Fatalf("budget %d: %q", i, got)
		}
	}
	if !utf8.ValidString(compactResult(Result{Stdout: "bad\xfftext"}, 100)) {
		t.Fatal("invalid utf8")
	}
	if got := compactResult(Result{}, 100); got != "exit=0 truncated=false" {
		t.Fatalf("%q", got)
	}
}
func TestLeanOverflow(t *testing.T) {
	for _, ch := range []string{"ی", "€", "🎈"} {
		for keep := 1; keep <= len(ch); keep++ {
			for split := 0; split <= len(ch); split++ {
				var l limited
				prefix := bytes.Repeat([]byte("a"), maxOutput-keep)
				l.Write(prefix)
				for _, p := range []string{ch[:split], ch[split:], "!", "later"} {
					if n, e := l.Write([]byte(p)); n != len(p) || e != nil {
						t.Fatal(n, e)
					}
				}
				if !l.truncated || !utf8.Valid(l.b.Bytes()) || l.b.Len() != len(prefix)+map[bool]int{true: len(ch)}[keep == len(ch)] {
					t.Fatalf("keep %d split %d length %d", keep, split, l.b.Len())
				}
			}
		}
	}
	var l limited
	b := bytes.Repeat([]byte{0xff}, maxOutput)
	l.Write(b)
	if l.truncated || !bytes.Equal(b, l.b.Bytes()) {
		t.Fatal("exact")
	}
	l.Write([]byte("more"))
	if !bytes.Equal(b, l.b.Bytes()) {
		t.Fatal("binary")
	}
}
