package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func observed(seen, thought, args string) string {
	return "Observation: " + seen + "\n" + owlOutput(thought, args)
}

// The observe prompt differs from the published GUI-Owl prompt only in the
// response format; the tool description the model was trained on is kept.
func TestObserveSystem(t *testing.T) {
	if guiOwlObserveSystem == guiOwlSystem || !strings.Contains(guiOwlSystem, guiOwlFormat) {
		t.Fatal("the GUI-Owl response format was not found, so the observe prompt is unchanged")
	}
	tools := guiOwlSystem[:strings.Index(guiOwlSystem, guiOwlFormat)]
	if !strings.HasPrefix(guiOwlObserveSystem, tools) || !strings.Contains(guiOwlObserveSystem, "Output exactly in the order: Observation, Action, <tool_call>.") {
		t.Fatalf("observe prompt: %q", guiOwlObserveSystem[len(tools):])
	}
	if owlSystemFor("guiowl") != guiOwlSystem || owlSystemFor("guiowl-observe") != guiOwlObserveSystem || owlDialect("") || owlDialect("nabu") {
		t.Fatal("dialect routing")
	}
}

func TestParseObserve(t *testing.T) {
	out := observed(`The form shows an empty Name field and the status "Saved".`, `Click the "Save" button.`, `{"action": "left_click", "coordinate": [500, 700]}`)
	a, thought, e := parsePilotOutput("guiowl-observe", out, [2]int{500, 500})
	if e != nil || a.Kind != "click" || *a.X != 500 || *a.Y != 700 || thought != `Click the "Save" button.` {
		t.Fatalf("%+v %q %v", a, thought, e)
	}
	if got := owlObservation(out); got != `The form shows an empty Name field and the status "Saved".` {
		t.Fatalf("observation %q", got)
	}
	// The stock model gives no observation; that is still a valid answer.
	if got := owlObservation(owlOutput("Click.", `{"action": "left_click", "coordinate": [1, 2]}`)); got != "" {
		t.Fatalf("observation from a plain answer: %q", got)
	}
}

// The loop sends the observe prompt, prints what the model saw, and keeps only
// the Action line in the summarized history.
func TestRunPilotObserve(t *testing.T) {
	answers := []string{
		observed("A dialog with a Save button.", "Click Save.", `{"action": "left_click", "coordinate": [500, 700]}`),
		observed("The dialog says Saved.", "Everything is saved.", `{"action": "terminate", "status": "success"}`),
	}
	var bodies []string
	i := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": answers[i]}}}})
		i++
	}))
	defer s.Close()
	nano, _ := tierByName("nano")
	logDir := t.TempDir()
	var out bytes.Buffer
	d := &fakeDesktop{}
	res, e := runPilotLoop(context.Background(), d, Config{}, pilotOptions{Task: "save it", Tier: nano, MaxSteps: 4, Out: &out, LogDir: logDir,
		Local: pilotEndpoint{URL: s.URL, Dialect: "guiowl-observe"}})
	if e != nil || res != "done: Everything is saved." || !reflect.DeepEqual(d.done, []string{"click"}) {
		t.Fatalf("%q %v %v", res, e, d.done)
	}
	if !strings.Contains(bodies[0], "Output exactly in the order: Observation, Action") {
		t.Fatalf("the observe prompt was not sent: %.200s", bodies[0])
	}
	if !strings.Contains(out.String(), "seen: A dialog with a Save button.") {
		t.Fatalf("the observation was not printed: %s", out.String())
	}
	f, _ := os.Open(filepath.Join(logDir, "steps.jsonl"))
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var st PilotLogStep
		json.Unmarshal(sc.Bytes(), &st)
		if st.Dialect != "guiowl-observe" {
			t.Fatalf("step %d logged dialect %q", st.Step, st.Dialect)
		}
	}
}

// Examples from observe runs carry the observe prompt, and still match what
// the loop sends.
func TestExportObserve(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "run1")
	outputs := []string{
		observed("An empty form.", "Click Save.", `{"action": "left_click", "coordinate": [500, 700]}`),
		observed("The form says Saved.", "Done.", `{"action": "terminate", "status": "success"}`),
	}
	pngs := writeRunDialect(t, dir, "guiowl-observe", "save it", outputs, -1)
	ex, e := exportTrajectory(dir, base)
	if e != nil || len(ex) != 2 {
		t.Fatal(len(ex), e)
	}
	steps := []owlStep{{Thought: owlThought(outputs[0]), Output: outputs[0], PNG: pngs[0]}}
	got := flattenExport(t, base, ex[1].Messages[:len(ex[1].Messages)-1])
	want := flattenInference(t, guiOwlMessages(guiOwlObserveSystem, "save it", steps, pngs[1]))
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("export differs from the observe conversation:\n got %q\nwant %q", got, want)
	}
	if !strings.Contains(got[0], "Observation, Action") {
		t.Fatal("system prompt is not the observe one")
	}
}
