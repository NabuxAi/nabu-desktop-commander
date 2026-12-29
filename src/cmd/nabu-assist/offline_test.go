package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/jpeg"
	"strings"
	"testing"
	"time"
)

func TestOfflineMenu(t *testing.T) {
	s := fixture(t)
	var jpg, output bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 12, 8)), nil); err != nil {
		t.Fatal(err)
	}
	encoded := base64.StdEncoding.EncodeToString(jpg.Bytes())
	var seen []string
	s.native = func(ctx context.Context, q object) (nativeReply, error) {
		switch q["kind"] {
		case "status":
			return nativeReply{OK: true, Screen: true, Input: true}, nil
		case "review":
			seen = append(seen, "review")
			return nativeReply{}, errors.New("declined")
		case "screen":
			seen = append(seen, "preview")
			return nativeReply{OK: true, Target: "document", JPEG: encoded}, nil
		case "input":
			if q["target"] != "document" {
				t.Fatal("window not bound")
			}
			seen = append(seen, q["action"].(string))
			if q["action"] == "move" && q["x"] != 500 {
				t.Fatal(q)
			}
			if q["action"] == "type" && q["text"] != "نابو" {
				t.Fatal(q)
			}
			return nativeReply{OK: true}, nil
		}
		t.Fatal(q)
		return nativeReply{}, nil
	}
	input := "۱\n۷\n۸\n۵۰۰ ۵۰۰\n۹\nنابو\n10\n100 200\nq\n"
	if err := offlineConsole(context.Background(), s, strings.NewReader(input), &output, 0); err != nil {
		t.Fatal(err)
	}
	if strings.Join(seen, ",") != "review,preview,preview,move,preview,type,preview,click" || s.frame != "" || s.target != "" {
		t.Fatal(seen)
	}
	if !strings.Contains(output.String(), "declined") || !strings.Contains(output.String(), "12 × 8") || strings.Contains(output.String(), encoded) {
		t.Fatal("unexpected console content")
	}
}
func TestOfflineSafety(t *testing.T) {
	for _, a := range [][2]string{{"8", "500 1001"}, {"9", "a\nb"}, {"10", "-5 3"}, {"11", "foo"}, {"9", "\xff"}, {"9", ""}, {"8", "1 2 3"}} {
		if _, err := offlineAction(a[0], a[1]); err == nil {
			t.Fatal(a)
		}
	}
	s := fixture(t)
	s.native = func(ctx context.Context, q object) (nativeReply, error) {
		if q["kind"] == "input" {
			t.Fatal("input after denial")
		}
		if q["kind"] == "screen" {
			return nativeReply{}, errors.New("declined")
		}
		return nativeReply{OK: true}, nil
	}
	var out bytes.Buffer
	if err := offlineConsole(context.Background(), s, strings.NewReader("8\n۰ ۰\nq\n"), &out, 0); err != nil || !strings.Contains(out.String(), "declined") {
		t.Fatal(err)
	}
}

func TestLocalDocumentTextAndClipboard(t *testing.T) {
	s := fixture(t)
	// An idle local menu carries no authority to another session.
	s.until = time.Now().Add(-time.Minute)
	var jpg, out bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 16, 8)), nil); err != nil {
		t.Fatal(err)
	}
	longLine := strings.Repeat("متن‌فارسی 👋 ", 12000)
	var actions []string
	s.native = func(ctx context.Context, q object) (nativeReply, error) {
		switch q["kind"] {
		case "status":
			return nativeReply{OK: true}, nil
		case "screen":
			return nativeReply{OK: true, Target: "document", JPEG: base64.StdEncoding.EncodeToString(jpg.Bytes())}, nil
		case "input":
			if q["target"] != "document" || s.frame != "" || s.target != "" {
				t.Fatal("stale or unconsumed target")
			}
			switch q["action"] {
			case "type":
				if q["text"] != longLine {
					t.Fatal("text was clipped or changed")
				}
			case "paste":
				if _, present := q["text"]; present || len(q) != 3 {
					t.Fatal("clipboard payload must remain on Mac")
				}
			default:
				t.Fatal("unexpected action")
			}
			actions = append(actions, q["action"].(string))
			return nativeReply{OK: true}, nil
		}
		t.Fatal("unexpected review")
		return nativeReply{}, nil
	}
	if err := offlineConsole(context.Background(), s, strings.NewReader("۹\n"+longLine+"\n۱۱\nq\n"), &out, 0); err != nil {
		t.Fatal(err)
	}
	if strings.Join(actions, ",") != "type,paste" || strings.Contains(out.String(), longLine) {
		t.Fatal("unexpected local flow")
	}
	if !s.until.Before(time.Now()) {
		t.Fatal("a local action renewed the outer session")
	}
	s.until = time.Now().Add(time.Minute)
	// A remote caller cannot reuse either of the local paths.
	for _, action := range []string{"type", "paste"} {
		call(t, s, "mac_screen", object{}, true)
		args := object{"action": action, "frame": s.frame}
		if action == "type" {
			args["text"] = longLine
		}
		call(t, s, "mac_input", args, false)
	}
	if len(actions) != 2 {
		t.Fatal("local text behavior leaked into MCP")
	}
}

func TestDocumentPasteDenied(t *testing.T) {
	for _, target := range []string{"", "document"} {
		s := fixture(t)
		var b, output bytes.Buffer
		if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 12, 8)), nil); err != nil {
			t.Fatal(err)
		}
		reviews := 0
		s.native = func(ctx context.Context, q object) (nativeReply, error) {
			if q["kind"] == "screen" {
				return nativeReply{OK: true, Target: target, JPEG: base64.StdEncoding.EncodeToString(b.Bytes())}, nil
			}
			reviews++
			return nativeReply{}, errors.New("declined")
		}
		err := offlinePreview(context.Background(), s, &output, object{"action": "paste"}, 0)
		if err == nil || s.frame != "" || s.target != "" || reviews > 1 || (target == "") != (reviews == 0) || strings.Contains(output.String(), "Text sent") {
			t.Fatal("missing target or denial must stop paste")
		}
	}
}
