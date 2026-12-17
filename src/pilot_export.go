package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// exportMeta is the optional meta.json beside a trajectory: whether the run
// was checked to have achieved its task. Unchecked runs are not training data.
type exportMeta struct {
	Solved bool   `json:"solved"`
	Kind   string `json:"kind,omitempty"`
	Lang   string `json:"lang,omitempty"`
}

type exportPart struct {
	Type  string `json:"type"`
	Text  string `json:"text,omitempty"`
	Image string `json:"image,omitempty"`
}

type exportMessage struct {
	Role    string       `json:"role"`
	Content []exportPart `json:"content"`
}

// exportExample is one supervised step: the conversation exactly as the pilot
// would send it (system prompt, summarized older steps, recent screenshots and
// answers, current screenshot) and, as the last message, the answer to learn.
type exportExample struct {
	ID       string          `json:"id"`
	Task     string          `json:"task"`
	Messages []exportMessage `json:"messages"`
}

// exportTrajectory turns one logged run into training examples, one per step.
// Image paths are relative to base. Only GUI-Owl-dialect steps are exported.
func exportTrajectory(dir, base string) ([]exportExample, error) {
	f, e := os.Open(filepath.Join(dir, "steps.jsonl"))
	if e != nil {
		return nil, e
	}
	defer f.Close()
	var logged []PilotLogStep
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var s PilotLogStep
		if e = json.Unmarshal(sc.Bytes(), &s); e != nil {
			return nil, e
		}
		logged = append(logged, s)
	}
	if e = sc.Err(); e != nil {
		return nil, e
	}
	rel, e := filepath.Rel(base, filepath.Join(dir, "screens"))
	if e != nil {
		return nil, e
	}
	image := func(sha string) exportPart {
		return exportPart{Type: "image", Image: filepath.ToSlash(filepath.Join(rel, sha+".png"))}
	}
	var out []exportExample
	var steps []owlStep
	shas := map[int]string{}
	for _, s := range logged {
		if s.Error != "" || s.Action == nil || !strings.Contains(s.Output, "<tool_call>") {
			return nil, fmt.Errorf("step %d is not a clean GUI-Owl step", s.Step)
		}
		if _, e = os.Stat(filepath.Join(dir, "screens", s.Screen+".png")); e != nil {
			return nil, e
		}
		first := owlFirstKept(steps, func(owlStep) bool { return true })
		text := exportPart{Type: "text", Text: guiOwlInstruction(s.Task, steps[:first])}
		dialect := s.Dialect
		if dialect == "" {
			dialect = "guiowl" // logs written before the dialect was recorded
		}
		if !owlDialect(dialect) {
			return nil, fmt.Errorf("step %d uses dialect %q, not a GUI-Owl one", s.Step, dialect)
		}
		msgs := []exportMessage{{Role: "system", Content: []exportPart{{Type: "text", Text: owlSystemFor(dialect)}}}}
		for i, st := range steps[first:] {
			content := []exportPart{image(shas[first+i])}
			if i == 0 {
				content = []exportPart{text, image(shas[first+i])}
			}
			msgs = append(msgs, exportMessage{Role: "user", Content: content}, exportMessage{Role: "assistant", Content: []exportPart{{Type: "text", Text: st.Output}}})
		}
		if first == len(steps) {
			msgs = append(msgs, exportMessage{Role: "user", Content: []exportPart{text, image(s.Screen)}})
		} else {
			msgs = append(msgs, exportMessage{Role: "user", Content: []exportPart{image(s.Screen)}})
		}
		msgs = append(msgs, exportMessage{Role: "assistant", Content: []exportPart{{Type: "text", Text: s.Output}}})
		out = append(out, exportExample{ID: fmt.Sprintf("%s-%d", filepath.Base(dir), s.Step), Task: s.Task, Messages: msgs})
		shas[len(steps)] = s.Screen
		steps = append(steps, owlStep{Thought: owlThought(s.Output), Output: s.Output})
	}
	return out, nil
}

// pilotExport writes every checked trajectory under --in as JSON lines.
func pilotExport(args []string) error {
	f := flag.NewFlagSet("pilot export", flag.ContinueOnError)
	in := f.String("in", "", "directory holding trajectory folders (each with steps.jsonl and screens/)")
	outPath := f.String("out", "", "JSON lines file to write; image paths are relative to its directory")
	all := f.Bool("all", false, "also export runs without a meta.json that marks them solved")
	if e := f.Parse(args); e != nil {
		return e
	}
	if *in == "" || *outPath == "" {
		return errors.New("usage: pilot export --in DIR --out FILE.jsonl")
	}
	dirs, _ := filepath.Glob(filepath.Join(*in, "*", "steps.jsonl"))
	sort.Strings(dirs)
	out, e := os.OpenFile(*outPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if e != nil {
		return e
	}
	defer out.Close()
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	base := filepath.Dir(*outPath)
	runs, examples, skipped := 0, 0, 0
	for _, p := range dirs {
		dir := filepath.Dir(p)
		var meta exportMeta
		if b, e := os.ReadFile(filepath.Join(dir, "meta.json")); e == nil {
			json.Unmarshal(b, &meta)
		}
		if !meta.Solved && !*all {
			skipped++
			continue
		}
		ex, e := exportTrajectory(dir, base)
		if e != nil {
			fmt.Fprintf(os.Stderr, "skipped %s: %v\n", dir, e)
			skipped++
			continue
		}
		for _, x := range ex {
			if e = enc.Encode(x); e != nil {
				return e
			}
		}
		runs++
		examples += len(ex)
	}
	fmt.Printf("%d examples from %d runs, %d runs skipped\n", examples, runs, skipped)
	return out.Close()
}
