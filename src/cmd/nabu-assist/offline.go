package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const offlineMenu = `
  Nabu  /  Mac Offline                    فقط روی این مک
  1  macOS       2  CPU        3  Uptime
  4  Disk        5  Folder     6  Date
  7  Preview     8  Move       9  Type      10  Click
  11 Paste text from this Mac (including multiple lines)
  s  Status      q  Quit

  ۷ پیش‌نمایش صفحه   ۸ حرکت موس   ۹ تایپ   ۱۰ کلیک
  ۱۱ درج متن چندخطی از کلیپ‌بورد مک
  برای خروج q و سپس Enter را بزنید.
`

func offlineConsole(parent context.Context, s *session, in io.Reader, out io.Writer, delay time.Duration) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	lines := make(chan string)
	go func() {
		defer close(lines)
		reader := bufio.NewReader(in)
		for {
			line, err := reader.ReadString('\n')
			if line != "" {
				line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
				select {
				case lines <- line:
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	prompt := func(label string) (string, bool) {
		fmt.Fprint(out, label)
		select {
		case <-ctx.Done():
			return "", false
		case line, ok := <-lines:
			return line, ok
		}
	}
	fmt.Fprintln(out, "Nabu Offline • Local only. Each action needs approval. Press q to quit.")
	status := func() {
		check, done := context.WithTimeout(ctx, 8*time.Second)
		defer done()
		r, err := s.native(check, object{"kind": "status"})
		if err != nil {
			fmt.Fprintln(out, err)
			return
		}
		fmt.Fprintf(out, "Screen: %t   Accessibility: %t\n", r.Screen, r.Input)
	}
	status()
	cmds := []string{"sw_vers", "uname", "uptime", "df", "pwd", "date"}
	for ctx.Err() == nil {
		fmt.Fprint(out, offlineMenu)
		selection, ok := prompt("Nabu > ")
		if !ok {
			break
		}
		// The foreground menu can stay open. Each user selection gets an
		// independent, bounded action with no shared preview or MCP lease.
		action := &session{native: s.native, root: s.root, until: time.Now().Add(2 * time.Minute)}
		choice := asciiDigits(strings.TrimSpace(selection))
		switch choice {
		case "q", "Q":
			return nil
		case "s", "S":
			status()
			continue
		case "1", "2", "3", "4", "5", "6":
			i, _ := strconv.Atoi(choice)
			raw, _ := json.Marshal(object{"command": cmds[i-1]})
			result, err := action.command(ctx, raw)
			if err != nil {
				fmt.Fprintln(out, err)
				continue
			}
			fmt.Fprintln(out, result.(object)["stdout"])
			continue
		case "7", "8", "9", "10", "11":
			var arg string
			if choice == "9" {
				arg, ok = prompt("One line of text (use 11 for multiple lines) > ")
			} else if choice == "8" || choice == "10" {
				arg, ok = prompt("X Y  (0–1000, top left = 0 0, center = 500 500) > ")
			}
			if !ok {
				return nil
			}
			request, err := offlineAction(choice, arg)
			if err == nil {
				err = offlinePreview(ctx, action, out, request, delay)
			}
			if err != nil {
				fmt.Fprintln(out, err)
			}
		default:
			fmt.Fprintln(out, "Enter 1–11, s or q.")
		}
	}
	fmt.Fprintln(out, "Nabu Offline closed.")
	return nil
}

func asciiDigits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '۰' && r <= '۹' {
			return '0' + r - '۰'
		}
		if r >= '٠' && r <= '٩' {
			return '0' + r - '٠'
		}
		return r
	}, s)
}

func offlineAction(choice, arg string) (object, error) {
	switch choice {
	case "7":
		return nil, nil
	case "11":
		if arg != "" {
			return nil, errors.New("Paste uses the local clipboard only")
		}
		return object{"action": "paste"}, nil
	case "9":
		if arg == "" || !utf8.ValidString(arg) || strings.IndexFunc(arg, func(r rune) bool { return !unicode.IsPrint(r) && r != '\u200c' }) >= 0 {
			return nil, errors.New("Enter one line of text or use 11 for multiline clipboard text.")
		}
		return object{"action": "type", "text": arg}, nil
	case "8", "10":
		fields := strings.Fields(asciiDigits(arg))
		bad := errors.New("Expected two coordinates from 0 to 1000.")
		if len(fields) != 2 {
			return nil, bad
		}
		x, e := strconv.Atoi(fields[0])
		y, f := strconv.Atoi(fields[1])
		if e != nil || f != nil || x < 0 || x > 1000 || y < 0 || y > 1000 {
			return nil, bad
		}
		action := "move"
		if choice == "10" {
			action = "click"
		}
		return object{"action": action, "x": x, "y": y}, nil
	}
	return nil, errors.New("Unsupported selection.")
}

// The preview and the one permitted action stay in this process.
func offlinePreview(ctx context.Context, s *session, out io.Writer, request object, delay time.Duration) error {
	defer func() { s.frame = ""; s.target = "" }()
	fmt.Fprintln(out, "Switch to the document now. برای انتخاب سند ۵ ثانیه فرصت دارید.")
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(delay):
	}
	contents, err := s.call(ctx, "mac_screen", []byte("{}"))
	if err != nil {
		return err
	}
	var meta struct{ Width, Height int }
	if err = json.Unmarshal([]byte(contents[0]["text"].(string)), &meta); err != nil {
		return err
	}
	fmt.Fprintf(out, "Local preview: %d × %d\n", meta.Width, meta.Height)
	if request == nil {
		return nil
	}
	if s.frame == "" {
		return errors.New("Focus an editable document before the preview.")
	}
	// The offline editor stays outside the MCP protocol. Let the native
	// helper confirm the action and read clipboard data only after approval.
	if request["action"] == "paste" || request["action"] == "type" {
		if !time.Now().Before(s.freshUntil) || ctx.Err() != nil {
			return errors.New("The document preview expired")
		}
		review, cancel := context.WithDeadline(ctx, s.freshUntil)
		defer cancel()
		target := s.target
		s.frame, s.target = "", ""
		command := object{"kind": "input", "target": target, "action": request["action"]}
		if request["action"] == "type" {
			command["text"] = request["text"]
			if raw, err := json.Marshal(command); err != nil || len(raw) >= 2_000_000 {
				return errors.New("For very long text, copy it on this Mac and select 11")
			}
		}
		if _, err := s.native(review, command); err != nil {
			return err
		}
		fmt.Fprintln(out, "Text sent. Check the document for the result.")
		return nil
	}
	request["frame"] = s.frame
	raw, err := json.Marshal(request)
	if err != nil {
		return err
	}
	if _, err = s.call(ctx, "mac_input", raw); err != nil {
		return err
	}
	fmt.Fprintln(out, "Action sent. Check the document for the result.")
	return nil
}
