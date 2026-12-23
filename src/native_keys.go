package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// winNorm maps a virtual-desktop pixel to SendInput's 0..65535 range. This
// form lands on pixel p exactly when Windows maps back with n*size/65536; the
// common p*65535/(size-1) can be one pixel off.
func winNorm(p, origin, size int) int32 {
	n := 65536*(p-origin)/max(size, 1) + 1 // size is 0 when Windows shows no desktop
	return int32(min(max(n, 0), 65535))
}

// ---- Typing ----

// typeStep is one key press while typing: a UTF-16 unit, or a real key.
type typeStep struct {
	Unit uint16 // UTF-16 unit, when VK == 0
	VK   uint16 // vkReturn or vkTab, when Unit == 0
}

const (
	vkTab      = 0x09
	vkReturn   = 0x0D
	vkShift    = 0x10
	vkControl  = 0x11
	vkAlt      = 0x12
	vkWin      = 0x5B
	vkRightWin = 0x5C
)

// typePlan turns text into key presses that do not depend on the keyboard
// layout. Newlines and tabs become their real keys, because programs disagree
// about what an injected newline character means.
func typePlan(text string) ([]typeStep, error) {
	if !utf8.ValidString(text) {
		return nil, errors.New("text is not valid UTF-8")
	}
	var plan []typeStep
	for _, r := range strings.ReplaceAll(text, "\r\n", "\n") {
		switch {
		case r == '\n' || r == '\r':
			plan = append(plan, typeStep{VK: vkReturn})
		case r == '\t':
			plan = append(plan, typeStep{VK: vkTab})
		case r < 0x20 || r == 0x7F:
			return nil, fmt.Errorf("text contains control character U+%04X", r)
		default:
			for _, u := range utf16.AppendRune(nil, r) {
				plan = append(plan, typeStep{Unit: u})
			}
		}
	}
	return plan, nil
}

// typeChunks cuts a plan into pieces of at most n steps without separating the
// two halves of a surrogate pair. n must be at least 2.
func typeChunks(plan []typeStep, n int) [][]typeStep {
	var out [][]typeStep
	for len(plan) > 0 {
		end := min(n, len(plan))
		if u := plan[end-1].Unit; end < len(plan) && u >= 0xD800 && u < 0xDC00 {
			end--
		}
		out = append(out, plan[:end])
		plan = plan[end:]
	}
	return out
}

// ---- Shortcuts ----

type vkKey struct {
	VK  uint16
	Ext bool // needs the extended-key flag
}

// vkKeys covers exactly the names in keyMods and keyNamed.
var vkKeys = map[string]vkKey{
	"ctrl": {vkControl, false}, "alt": {vkAlt, false}, "shift": {vkShift, false}, "cmd": {vkWin, true},
	"enter": {vkReturn, false}, "tab": {vkTab, false}, "space": {0x20, false}, "backspace": {0x08, false}, "esc": {0x1B, false},
	"delete": {0x2E, true}, "home": {0x24, true}, "end": {0x23, true}, "pageup": {0x21, true}, "pagedown": {0x22, true},
	"left": {0x25, true}, "up": {0x26, true}, "right": {0x27, true}, "down": {0x28, true},
	"f1": {0x70, false}, "f2": {0x71, false}, "f3": {0x72, false}, "f4": {0x73, false}, "f5": {0x74, false}, "f6": {0x75, false},
	"f7": {0x76, false}, "f8": {0x77, false}, "f9": {0x78, false}, "f10": {0x79, false}, "f11": {0x7A, false}, "f12": {0x7B, false},
}

// vkPunct holds the US positions of punctuation.
var vkPunct = map[byte]uint16{
	';': 0xBA, '=': 0xBB, ',': 0xBC, '-': 0xBD, '.': 0xBE, '/': 0xBF, '`': 0xC0, '[': 0xDB, '\\': 0xDC, ']': 0xDD, '\'': 0xDE,
}

// The characters a US keyboard gives with Shift, index-aligned.
const (
	usPlain   = "`1234567890-=[]\\;',./"
	usShifted = "~!@#$%^&*()_+{}|:\"<>?"
)

// chordKeys joins normalizeKeys output into the form KeyChord takes. A lone
// Windows key has no main key.
func chordKeys(mods []string, key string) []string {
	keys := slices.Clone(mods)
	if key != "" {
		keys = append(keys, key)
	}
	return keys
}

// chordLabel is a shortcut the way people write it: "Ctrl+Alt+Shift+Esc".
func chordLabel(keys []string) string {
	var parts []string
	for _, k := range keys {
		if k != "" {
			parts = append(parts, strings.ToUpper(k[:1])+k[1:])
		}
	}
	return strings.Join(parts, "+")
}

type vkStroke struct {
	VK   uint16
	Ext  bool
	Down bool
}

// chordText reports punctuation pressed alone or with Shift. It is typed as a
// character: the key that carries it differs between keyboard layouts.
func chordText(keys []string) (text string, ok bool) {
	mods, key, e := normalizeKeys(slices.DeleteFunc(slices.Clone(keys), func(k string) bool { return k == "" }))
	if e != nil || len(key) != 1 || len(mods) > 1 || (len(mods) == 1 && mods[0] != "shift") {
		return "", false
	}
	if c := key[0]; (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
		return "", false
	}
	if i := strings.Index(usPlain, key); i >= 0 && len(mods) == 1 {
		key = usShifted[i : i+1]
	}
	return key, true
}

// vkDown lists the keys a shortcut holds down, modifiers first. A character
// that needs Shift on a US keyboard brings Shift with it, so ctrl and + zooms.
func vkDown(keys []string) ([]vkKey, error) {
	mods, key, e := normalizeKeys(slices.DeleteFunc(slices.Clone(keys), func(k string) bool { return k == "" }))
	if e != nil {
		return nil, e
	}
	if i := strings.Index(usShifted, key); key != "" && i >= 0 {
		key = usPlain[i : i+1]
		if !slices.Contains(mods, "shift") {
			mods = append(mods, "shift")
		}
	}
	var down []vkKey
	for _, m := range mods {
		down = append(down, vkKeys[m])
	}
	named, ok := vkKeys[key]
	switch {
	case key == "":
	case ok:
		down = append(down, named)
	case key[0] >= 'a' && key[0] <= 'z':
		down = append(down, vkKey{VK: uint16(key[0]) - 'a' + 'A'})
	case key[0] >= '0' && key[0] <= '9':
		down = append(down, vkKey{VK: uint16(key[0])})
	case vkPunct[key[0]] != 0:
		down = append(down, vkKey{VK: vkPunct[key[0]]})
	default:
		return nil, fmt.Errorf("key %q is not supported in a shortcut", key)
	}
	return down, nil
}

// vkChord builds the key events of one shortcut: modifiers down, key down, and
// everything up in reverse. Letters and digits use fixed key codes, so Ctrl+C
// works while a Persian layout is active. stop holds the shortcuts that belong
// to the user and are refused.
func vkChord(keys []string, stop [][]string) ([]vkStroke, error) {
	down, e := vkDown(keys)
	if e != nil {
		return nil, e
	}
	has := func(name string) bool { return slices.Contains(down, vkKeys[name]) }
	if has("ctrl") && has("alt") && has("delete") {
		return nil, errSASChord
	}
	for _, s := range stop {
		held, e := vkDown(s)
		if e == nil && len(held) == len(down) && !slices.ContainsFunc(held, func(k vkKey) bool { return !slices.Contains(down, k) }) {
			return nil, errStopChord
		}
	}
	var out []vkStroke
	for _, k := range down {
		out = append(out, vkStroke{k.VK, k.Ext, true})
	}
	for _, k := range slices.Backward(down) {
		out = append(out, vkStroke{k.VK, k.Ext, false})
	}
	return out, nil
}
