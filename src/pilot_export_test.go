package main

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func owlOutput(thought, args string) string {
	return "Action: " + thought + "\n<tool_call>\n{\"name\": \"computer_use\", \"arguments\": " + args + "}\n</tool_call>"
}

// writeRun logs a run the way runPilotLoop does and returns the screenshots.
func writeRun(t *testing.T, dir, task string, outputs []string, bad int) [][]byte {
	t.Helper()
	return writeRunDialect(t, dir, "", task, outputs, bad)
}

func writeRunDialect(t *testing.T, dir, dialect, task string, outputs []string, bad int) [][]byte {
	t.Helper()
	var pngs [][]byte
	for i, out := range outputs {
		png := []byte(fmt.Sprintf("screen-%s-%d", filepath.Base(dir), i))
		s := PilotLogStep{Task: task, OS: "linux", Step: i + 1, Dialect: dialect, Output: out, Action: &Action{Kind: "wait"}}
		if i == bad {
			s.Action, s.Error = nil, "could not parse"
		}
		if e := recordStep(dir, s, png); e != nil {
			t.Fatal(e)
		}
		pngs = append(pngs, png)
	}
	return pngs
}

// flatten reduces a conversation to comparable parts: role, then text or the
// bytes of the image.
func flattenExport(t *testing.T, base string, msgs []exportMessage) []string {
	t.Helper()
	var out []string
	for _, m := range msgs {
		for _, p := range m.Content {
			if p.Type == "image" {
				b, e := os.ReadFile(filepath.Join(base, filepath.FromSlash(p.Image)))
				if e != nil {
					t.Fatal(e)
				}
				out = append(out, m.Role+" image "+string(b))
			} else {
				out = append(out, m.Role+" text "+p.Text)
			}
		}
	}
	return out
}

func flattenInference(t *testing.T, msgs []any) []string {
	t.Helper()
	var out []string
	for _, raw := range msgs {
		m := raw.(map[string]any)
		role := m["role"].(string)
		if s, ok := m["content"].(string); ok {
			out = append(out, role+" text "+s)
			continue
		}
		for _, rawPart := range m["content"].([]any) {
			p := rawPart.(map[string]any)
			if p["type"] == "text" {
				out = append(out, role+" text "+p["text"].(string))
				continue
			}
			url := p["image_url"].(map[string]string)["url"]
			b, e := base64.StdEncoding.DecodeString(strings.TrimPrefix(url, "data:image/png;base64,"))
			if e != nil {
				t.Fatal(e)
			}
			out = append(out, role+" image "+string(b))
		}
	}
	return out
}

// The exported context of every step must be the conversation the pilot sends
// at that step, or the model is trained on a layout it never sees in use.
func TestExportMatchesInference(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "run1")
	task := "Type hello, then click Save."
	outputs := []string{
		owlOutput("Click the name field.", `{"action": "left_click", "coordinate": [100, 200]}`),
		owlOutput("Type the text.", `{"action": "type", "text": "hello"}`),
		owlOutput("Click Save.", `{"action": "left_click", "coordinate": [500, 700]}`),
		owlOutput("Scroll down.", `{"action": "scroll", "pixels": -1}`),
		owlOutput("The task is complete.", `{"action": "terminate", "status": "success"}`),
	}
	pngs := writeRun(t, dir, task, outputs, -1)

	examples, e := exportTrajectory(dir, base)
	if e != nil {
		t.Fatal(e)
	}
	if len(examples) != len(outputs) {
		t.Fatalf("got %d examples for %d steps", len(examples), len(outputs))
	}
	var steps []owlStep
	for i, ex := range examples {
		if ex.ID != fmt.Sprintf("run1-%d", i+1) || ex.Task != task {
			t.Errorf("example %d: id %q task %q", i, ex.ID, ex.Task)
		}
		last := ex.Messages[len(ex.Messages)-1]
		if last.Role != "assistant" || len(last.Content) != 1 || last.Content[0].Text != outputs[i] {
			t.Errorf("example %d: the last message is not the step's answer: %+v", i, last)
		}
		got := flattenExport(t, base, ex.Messages[:len(ex.Messages)-1])
		want := flattenInference(t, guiOwlMessages(guiOwlSystem, task, steps, pngs[i]))
		if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
			t.Errorf("example %d differs from the inference conversation:\n got %q\nwant %q", i, got, want)
		}
		steps = append(steps, owlStep{Thought: owlThought(outputs[i]), Output: outputs[i], PNG: pngs[i]})
	}
	// With five steps the first ones must have left the image window.
	lastUser := flattenExport(t, base, examples[4].Messages)
	if !strings.Contains(lastUser[1], "Step 1: Click the name field.\nStep 2: Type the text.") {
		t.Errorf("older steps are not summarized: %q", lastUser[1])
	}
}

func TestPilotExportFilters(t *testing.T) {
	base := t.TempDir()
	in := filepath.Join(base, "runs")
	ok := owlOutput("Click Save.", `{"action": "left_click", "coordinate": [1, 2]}`)
	meta := func(dir, body string) {
		if e := os.WriteFile(filepath.Join(dir, "meta.json"), []byte(body), 0o600); e != nil {
			t.Fatal(e)
		}
	}
	writeRun(t, filepath.Join(in, "a-solved"), "t", []string{ok, ok}, -1)
	meta(filepath.Join(in, "a-solved"), `{"solved": true}`)
	writeRun(t, filepath.Join(in, "b-failed"), "t", []string{ok}, -1)
	meta(filepath.Join(in, "b-failed"), `{"solved": false}`)
	writeRun(t, filepath.Join(in, "c-unchecked"), "t", []string{ok}, -1)
	writeRun(t, filepath.Join(in, "d-broken"), "t", []string{ok, ok, ok}, 1)
	meta(filepath.Join(in, "d-broken"), `{"solved": true}`)

	ids := func(args ...string) []string {
		out := filepath.Join(base, "train.jsonl")
		if e := pilotExport(append([]string{"--in", in, "--out", out}, args...)); e != nil {
			t.Fatal(e)
		}
		f, e := os.Open(out)
		if e != nil {
			t.Fatal(e)
		}
		defer f.Close()
		var got []string
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			var ex exportExample
			if e := json.Unmarshal(sc.Bytes(), &ex); e != nil {
				t.Fatal(e)
			}
			for _, m := range ex.Messages {
				for _, p := range m.Content {
					if p.Type != "image" {
						continue
					}
					if _, e := os.Stat(filepath.Join(base, filepath.FromSlash(p.Image))); e != nil {
						t.Errorf("%s: image path does not resolve from the output file: %v", ex.ID, e)
					}
				}
			}
			got = append(got, ex.ID)
		}
		return got
	}
	// Only runs checked as solved are training data; a run with a failed
	// step is dropped whole.
	if got := strings.Join(ids(), " "); got != "a-solved-1 a-solved-2" {
		t.Errorf("default export: %q", got)
	}
	if got := strings.Join(ids("--all"), " "); got != "a-solved-1 a-solved-2 b-failed-1 c-unchecked-1" {
		t.Errorf("--all export: %q", got)
	}
	if e := pilotExport([]string{"--in", in}); e == nil {
		t.Error("a missing --out must be an error")
	}
}
