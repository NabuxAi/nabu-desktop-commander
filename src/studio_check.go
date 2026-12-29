package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A local test runs the same packaged MCP executable the operator would use.
// Only the parent Mac app can observe whether the session remained locked.
func studioCheck(args []string) error {
	if len(args) != 1 {
		return errors.New("choose notes, blender, peer or send")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Second)
	defer cancel()
	if args[0] == "peer" || args[0] == "send" {
		var peer string
		data, err := io.ReadAll(io.LimitReader(os.Stdin, 8193))
		if err != nil || len(data) > 8192 || json.Unmarshal(data, &peer) != nil || peer == "" {
			return errors.New("missing peer")
		}
		svc, err := newStudio("", "peer", peer)
		if err != nil {
			return err
		}
		in := studioInput{Action: "peer_tools"}
		if args[0] == "send" {
			in = studioInput{Action: "peer_scene", Shape: "torus", Color: "#814BFC"}
		}
		out, err := svc.run(ctx, in)
		if err != nil {
			return err
		}
		if args[0] == "send" {
			fmt.Println("The selected peer acknowledged blender_scene. Verify the file on that peer.")
			return nil
		}
		fmt.Printf("MCP returned %d tools · %.1400s\n", len(out.Tools), strings.Join(out.Tools, ", "))
		return nil
	}
	allow := "checks,notes"
	if args[0] == "blender" {
		allow = "blender"
	} else if args[0] != "notes" {
		return errors.New("unknown local check")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	w, stop, err := studioConnect(ctx, "", exe, []string{"studio", "--allow", allow}, "")
	if err != nil {
		return err
	}
	defer stop()
	if _, err = w.discover(ctx); err != nil {
		return err
	}
	call := func(name string, args map[string]string) (studioOutput, error) {
		var out studioOutput
		if args == nil {
			args = map[string]string{}
		}
		raw, err := w.request(ctx, "tools/call", map[string]any{"name": name, "arguments": args})
		if err != nil {
			return out, err
		}
		var response struct {
			IsError bool
			Content []struct{ Text string }
		}
		if json.Unmarshal(raw, &response) != nil || response.IsError || len(response.Content) != 1 || studioStrict([]byte(response.Content[0].Text), &out) != nil {
			return out, errors.New("local MCP check failed for " + name)
		}
		return out, nil
	}
	if args[0] == "blender" {
		scene, err := call("blender_scene", map[string]string{"shape": "torus", "color": "#814BFC"})
		if err != nil || scene.Bytes <= 0 {
			return errors.New("Blender check failed. Check its standard installation.")
		}
		fmt.Printf("Created %s · %d bytes\n", scene.File, scene.Bytes)
		return nil
	}
	date, err := call("date", nil)
	if err != nil || date.Value == "" {
		return errors.New("date failed")
	}
	first, err := call("create_note", map[string]string{"text": "Nabu Studio test"})
	if err != nil || first.SHA != hash("Nabu Studio test") {
		return errors.New("create failed")
	}
	text := "Nabu Studio · edit verified · " + date.Value
	last, err := call("edit_note", map[string]string{"note": first.Note, "expected_sha256": first.SHA, "text": text})
	if err != nil || last.Note != first.Note || last.SHA != hash(text) || last.File != "note-"+last.Note+".txt" || !studioID.MatchString(last.Note) {
		return errors.New("edit failed")
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	read, err := os.ReadFile(filepath.Join(base, "NabuCommander", "Studio", last.File))
	if err != nil || string(read) != text {
		return errors.New("readback failed")
	}
	fmt.Printf("%s · date, create, edit and readback passed · %s · SHA-256 %s\n", date.Value, last.File, last.SHA)
	return nil
}
