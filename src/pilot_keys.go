package main

import (
	"errors"
	"fmt"
	"strings"
)

// Key names the model may use. Every tier and every OS shares this one
// vocabulary; the tables below translate it for each platform's input tool.
var keyAliases = map[string]string{
	"control": "ctrl", "command": "cmd", "super": "cmd", "win": "cmd", "windows": "cmd", "meta": "cmd",
	"option": "alt", "opt": "alt", "return": "enter", "escape": "esc", "del": "delete",
	"page_up": "pageup", "page_down": "pagedown", "pgup": "pageup", "pgdn": "pagedown",
	"arrowup": "up", "arrowdown": "down", "arrowleft": "left", "arrowright": "right", "spacebar": "space",
}

var keyMods = map[string]bool{"ctrl": true, "alt": true, "shift": true, "cmd": true}

type keyName struct {
	xdo      string
	sendKeys string
	mac      int
}

var keyNamed = map[string]keyName{
	"enter": {"Return", "{ENTER}", 36}, "tab": {"Tab", "{TAB}", 48}, "space": {"space", " ", 49},
	"backspace": {"BackSpace", "{BACKSPACE}", 51}, "delete": {"Delete", "{DELETE}", 117}, "esc": {"Escape", "{ESC}", 53},
	"up": {"Up", "{UP}", 126}, "down": {"Down", "{DOWN}", 125}, "left": {"Left", "{LEFT}", 123}, "right": {"Right", "{RIGHT}", 124},
	"home": {"Home", "{HOME}", 115}, "end": {"End", "{END}", 119}, "pageup": {"Prior", "{PGUP}", 116}, "pagedown": {"Next", "{PGDN}", 121},
	"f1": {"F1", "{F1}", 122}, "f2": {"F2", "{F2}", 120}, "f3": {"F3", "{F3}", 99}, "f4": {"F4", "{F4}", 118},
	"f5": {"F5", "{F5}", 96}, "f6": {"F6", "{F6}", 97}, "f7": {"F7", "{F7}", 98}, "f8": {"F8", "{F8}", 100},
	"f9": {"F9", "{F9}", 101}, "f10": {"F10", "{F10}", 109}, "f11": {"F11", "{F11}", 103}, "f12": {"F12", "{F12}", 111},
}

// macOS virtual key codes of the ANSI keyboard, index-aligned with macKeyChars.
const macKeyChars = "asdfhgzxcvbqweryt123465=97-80]ou[ip" + "lj'k;\\,/nm.`"

var macKeyCodes = []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32, 33, 34, 35,
	37, 38, 39, 40, 41, 42, 43, 44, 45, 46, 47, 50}

var xdoPunct = map[string]string{
	"/": "slash", ".": "period", ",": "comma", "-": "minus", "=": "equal", "+": "plus", ";": "semicolon",
	"'": "apostrophe", "[": "bracketleft", "]": "bracketright", "\\": "backslash", "`": "grave",
}

// normalizeKeys accepts ["ctrl","l"] as well as ["ctrl+l"], and returns the
// modifiers and the single main key. A lone "cmd" is allowed (Start menu).
func normalizeKeys(keys []string) (mods []string, key string, err error) {
	var flat []string
	for _, k := range keys {
		if len(k) > 1 && strings.Contains(k, "+") {
			flat = append(flat, strings.Split(k, "+")...)
		} else {
			flat = append(flat, k)
		}
	}
	if len(flat) == 0 || len(flat) > 5 {
		return nil, "", errors.New("one to five keys required")
	}
	for _, k := range flat {
		k = strings.ToLower(strings.TrimSpace(k))
		if a, ok := keyAliases[k]; ok {
			k = a
		}
		_, named := keyNamed[k]
		switch {
		case keyMods[k] && key == "":
			for _, m := range mods {
				if m == k {
					return nil, "", fmt.Errorf("modifier %q repeated", k)
				}
			}
			mods = append(mods, k)
		case key != "":
			return nil, "", errors.New("only one non-modifier key per action, modifiers first")
		case named || (len(k) == 1 && k[0] > ' ' && k[0] < 0x7f):
			key = k
		default:
			return nil, "", fmt.Errorf("unknown key %q", k)
		}
	}
	if key == "" && !(len(mods) == 1 && mods[0] == "cmd") {
		return nil, "", errors.New("a non-modifier key is required")
	}
	return mods, key, nil
}

func xdoKey(mods []string, key string) (string, error) {
	var parts []string
	for _, m := range mods {
		if m == "cmd" {
			m = "super"
		}
		parts = append(parts, m)
	}
	switch n, named := keyNamed[key]; {
	case key == "":
	case named:
		parts = append(parts, n.xdo)
	case xdoPunct[key] != "":
		parts = append(parts, xdoPunct[key])
	case (key[0] >= 'a' && key[0] <= 'z') || (key[0] >= '0' && key[0] <= '9'):
		parts = append(parts, key)
	default:
		return "", fmt.Errorf("key %q is not supported on Linux yet", key)
	}
	return strings.Join(parts, "+"), nil
}

// sendKeysText escapes text for Windows SendKeys, where + ^ % ~ ( ) { } [ ]
// are control characters.
func sendKeysText(text string) string {
	var b strings.Builder
	for _, r := range strings.ReplaceAll(text, "\r\n", "\n") {
		switch {
		case r == '\n':
			b.WriteString("{ENTER}")
		case r == '\t':
			b.WriteString("{TAB}")
		case strings.ContainsRune("+^%~(){}[]", r):
			b.WriteString("{" + string(r) + "}")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func sendKeysCombo(mods []string, key string) (string, error) {
	if key == "" {
		return "^{ESC}", nil // lone cmd: Start menu
	}
	var b strings.Builder
	for _, m := range mods {
		switch m {
		case "ctrl":
			b.WriteByte('^')
		case "alt":
			b.WriteByte('%')
		case "shift":
			b.WriteByte('+')
		default:
			return "", errors.New("Windows-key combinations are not supported yet")
		}
	}
	if n, named := keyNamed[key]; named {
		b.WriteString(n.sendKeys)
	} else {
		b.WriteString(sendKeysText(key))
	}
	return b.String(), nil
}

// macKeyScript returns an AppleScript and its arguments. The key character is
// passed as an argument, never spliced into the script text.
func macKeyScript(mods []string, key string) (script string, args []string, err error) {
	if key == "" {
		return "", nil, errors.New("a lone modifier key is not supported on macOS")
	}
	using := ""
	if len(mods) > 0 {
		var m []string
		for _, v := range mods {
			m = append(m, map[string]string{"ctrl": "control", "alt": "option", "shift": "shift", "cmd": "command"}[v]+" down")
		}
		using = " using {" + strings.Join(m, ", ") + "}"
	}
	if n, named := keyNamed[key]; named {
		return fmt.Sprintf("tell application \"System Events\" to key code %d%s", n.mac, using), nil, nil
	}
	// A physical key code works under any keyboard layout, which matters for
	// shortcuts such as cmd+l while a non-Latin layout is active.
	if i := strings.Index(macKeyChars, key); i >= 0 {
		return fmt.Sprintf("tell application \"System Events\" to key code %d%s", macKeyCodes[i], using), nil, nil
	}
	return "on run argv\ntell application \"System Events\" to keystroke (item 1 of argv)" + using + "\nend run", []string{key}, nil
}
