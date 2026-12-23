package main

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestVKTableCoversKeyNamed(t *testing.T) {
	seen := map[uint16]string{}
	for name, k := range vkKeys {
		if _, named := keyNamed[name]; !named && !keyMods[name] {
			t.Errorf("%s is not a key name", name)
		}
		if k.VK == 0 || seen[k.VK] != "" {
			t.Errorf("%s and %s share key code %#x", name, seen[k.VK], k.VK)
		}
		seen[k.VK] = name
	}
	if len(vkKeys) != len(keyNamed)+len(keyMods) {
		t.Errorf("%d key codes for %d names", len(vkKeys), len(keyNamed)+len(keyMods))
	}
	if len(usPlain) != len(usShifted) {
		t.Errorf("%d plain characters, %d shifted", len(usPlain), len(usShifted))
	}
	// Every printable character must work with a modifier.
	for c := byte('!'); c <= '~'; c++ {
		if _, e := vkChord([]string{"ctrl", strings.ToLower(string(rune(c)))}, nil); e != nil {
			t.Errorf("ctrl + %c: %v", c, e)
		}
	}
}

func strokes(s []vkStroke) string {
	var out []string
	for _, k := range s {
		sign, ext := "-", ""
		if k.Down {
			sign = "+"
		}
		if k.Ext {
			ext = "e"
		}
		out = append(out, fmt.Sprintf("%s%02X%s", sign, k.VK, ext))
	}
	return strings.Join(out, " ")
}

func TestVKChord(t *testing.T) {
	for _, c := range []struct{ keys, want string }{
		{"ctrl c", "+11 +43 -43 -11"},
		{"cmd", "+5Be -5Be"},
		{"cmd d", "+5Be +44 -44 -5Be"},
		{"shift left", "+10 +25e -25e -10"},
		{"ctrl shift esc", "+11 +10 +1B -1B -10 -11"},
		{"alt f4", "+12 +73 -73 -12"},
		{"ctrl 0", "+11 +30 -30 -11"},
		{"ctrl /", "+11 +BF -BF -11"},
		{"ctrl +", "+11 +10 +BB -BB -10 -11"}, // needs Shift on a US keyboard
		{"ctrl shift +", "+11 +10 +BB -BB -10 -11"},
		{"enter", "+0D -0D"},
		{"a", "+41 -41"},
		{"ctrl delete", "+11 +2Ee -2Ee -11"},
	} {
		got, e := vkChord(strings.Fields(c.keys), nil)
		if e != nil || strokes(got) != c.want {
			t.Errorf("%s: %s %v, want %s", c.keys, strokes(got), e, c.want)
		}
	}
	// The control layer passes a lone modifier with an empty main key.
	if got, e := vkChord([]string{"cmd", ""}, nil); e != nil || strokes(got) != "+5Be -5Be" {
		t.Errorf("lone cmd: %s %v", strokes(got), e)
	}
	for _, keys := range []string{"ctrl alt delete", "alt ctrl delete", "ctrl alt shift delete"} {
		if _, e := vkChord(strings.Fields(keys), nil); !errors.Is(e, errSASChord) {
			t.Errorf("%s: %v", keys, e)
		}
	}
	stop := [][]string{{"ctrl", "alt", "shift", "esc"}}
	for _, keys := range []string{"ctrl alt shift esc", "shift ctrl alt escape"} {
		if _, e := vkChord(strings.Fields(keys), stop); !errors.Is(e, errStopChord) {
			t.Errorf("%s: %v", keys, e)
		}
	}
	if _, e := vkChord([]string{"ctrl", "shift", "esc"}, stop); e != nil {
		t.Errorf("a different shortcut was refused: %v", e)
	}
	if _, e := vkChord([]string{"ctrl", "nosuchkey"}, nil); e == nil {
		t.Error("unknown key accepted")
	}
}

func TestChordText(t *testing.T) {
	for _, c := range []struct{ keys, want string }{
		{"/", "/"}, {"shift /", "?"}, {"shift ?", "?"}, {"+", "+"}, {"!", "!"},
		{"a", ""}, {"5", ""}, {"shift 5", ""}, {"ctrl /", ""}, {"enter", ""}, {"cmd", ""}, {"shift ctrl /", ""},
	} {
		if got, ok := chordText(strings.Fields(c.keys)); got != c.want || ok != (c.want != "") {
			t.Errorf("%s: %q %v", c.keys, got, ok)
		}
	}
}

func TestChordLabel(t *testing.T) {
	if s := chordLabel([]string{"ctrl", "alt", "shift", "esc"}); s != "Ctrl+Alt+Shift+Esc" {
		t.Error(s)
	}
	if s := chordLabel(nil); s != "" {
		t.Error(s)
	}
}

func TestTypePlan(t *testing.T) {
	unit := func(us ...uint16) (out []typeStep) {
		for _, u := range us {
			out = append(out, typeStep{Unit: u})
		}
		return out
	}
	got, e := typePlan("a\tb\r\nc")
	if want := []typeStep{{Unit: 'a'}, {VK: vkTab}, {Unit: 'b'}, {VK: vkReturn}, {Unit: 'c'}}; e != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%v %v", got, e)
	}
	if got, _ = typePlan("\n\r"); !reflect.DeepEqual(got, []typeStep{{VK: vkReturn}, {VK: vkReturn}}) {
		t.Errorf("line ends: %v", got)
	}
	if got, e = typePlan("سلام"); e != nil || !reflect.DeepEqual(got, unit(0x633, 0x644, 0x627, 0x645)) {
		t.Errorf("Persian: %v %v", got, e)
	}
	if got, e = typePlan("😀"); e != nil || !reflect.DeepEqual(got, unit(0xD83D, 0xDE00)) {
		t.Errorf("emoji: %v %v", got, e)
	}
	for text, want := range map[string]string{"\x01": "U+0001", "a\x7f": "U+007F", "\xff": "UTF-8"} {
		if _, e = typePlan(text); e == nil || !strings.Contains(e.Error(), want) {
			t.Errorf("%q: %v", text, e)
		}
	}
}

func TestTypeChunks(t *testing.T) {
	plan, _ := typePlan("abc😀d")
	var sizes []int
	var joined []typeStep
	for _, c := range typeChunks(plan, 4) {
		sizes = append(sizes, len(c))
		joined = append(joined, c...)
	}
	if !reflect.DeepEqual(sizes, []int{3, 3}) || !reflect.DeepEqual(joined, plan) {
		t.Errorf("%v %v", sizes, joined)
	}
	if typeChunks(nil, 4) != nil {
		t.Error("nothing to type must give no chunks")
	}
}
