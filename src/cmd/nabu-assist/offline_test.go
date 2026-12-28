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
	for _, a := range [][2]string{{"8", "500 1001"}, {"9", "a\nb"}, {"10", "-5 3"}, {"11", "foo"}, {"9", ""}, {"8", "1 2 3"}} {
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
