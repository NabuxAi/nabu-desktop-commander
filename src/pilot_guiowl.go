package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
)

// GUI-Owl 1.5 (and the Qwen3-VL family it is built on) is trained to answer
// in its own format: a line "Action: ..." followed by a computer_use tool
// call. Until Nabu's own fine-tuned weights exist, the local tiers run these
// models as they are, so the pilot speaks their dialect and converts every
// answer into the Nabu action format. The trajectory log therefore holds
// Nabu-format actions whichever model produced them.
//
// guiOwlSystem and the user message layout are the ones published for the
// model in the Mobile-Agent-v3.5 cookbook (github.com/X-PLUG/MobileAgent, MIT
// License, Copyright (c) 2022 mPLUG). They are kept verbatim because the
// model was trained on them.
const guiOwlSystem = "" +
	"# Tools\n" +
	"\n" +
	"You may call one or more functions to assist with the user query.\n" +
	"\n" +
	"You are provided with function signatures within <tools></tools> XML tags:\n" +
	"<tools>\n" +
	"{\"type\": \"function\", \"function\": {\"name\": \"computer_use\", \"description\": \"Use a mouse and keyboard to interact with a computer, and take screenshots.\n" +
	"* This is an interface to a desktop GUI. You do not have access to a terminal or applications menu. You must click on desktop icons to start applications.\n" +
	"* Some applications may take time to start or process actions, so you may need to wait and take successive screenshots to see the results of your actions. E.g. if you click on Firefox and a window doesn't open, try wait and taking another screenshot.\n" +
	"* The screen's resolution is 1000x1000.\n" +
	"* Whenever you intend to move the cursor to click on an element like an icon, you should consult a screenshot to determine the coordinates of the element before moving the cursor.\n" +
	"* If you tried clicking on a program or link but it failed to load, even after waiting, try adjusting your cursor position so that the tip of the cursor visually falls on the element that you want to click.\n" +
	"* Make sure to click any buttons, links, icons, etc with the cursor tip in the center of the element. Don't click boxes on their edges unless asked.\", \"parameters\": {\"properties\": {\"action\": {\"description\": \"The action to perform. The available actions are:\n" +
	"* `key`: Performs key down presses on the arguments passed in order, then performs key releases in reverse order.\n" +
	"* `type`: Type a string of text on the keyboard.\n" +
	"* `mouse_move`: Move the cursor to a specified (x, y) pixel coordinate on the screen.\n" +
	"* `left_click`: Click the left mouse button at a specified (x, y) pixel coordinate on the screen.\n" +
	"* `left_click_drag`: Click and drag the cursor to a specified (x, y) pixel coordinate on the screen.\n" +
	"* `right_click`: Click the right mouse button at a specified (x, y) pixel coordinate on the screen.\n" +
	"* `middle_click`: Click the middle mouse button at a specified (x, y) pixel coordinate on the screen.\n" +
	"* `double_click`: Double-click the left mouse button at a specified (x, y) pixel coordinate on the screen.\n" +
	"* `triple_click`: Triple-click the left mouse button at a specified (x, y) pixel coordinate on the screen (simulated as double-click since it's the closest action).\n" +
	"* `scroll`: Performs a scroll of the mouse scroll wheel.\n" +
	"* `hscroll`: Performs a horizontal scroll (mapped to regular scroll).\n" +
	"* `wait`: Wait specified seconds for the change to happen.\n" +
	"* `interact`: Resolve the blocking window by interacting with the user.\n" +
	"* `terminate`: Terminate the current task and report its completion status.\n" +
	"* `answer`: Answer a question.\", \"enum\": [\"key\", \"type\", \"mouse_move\", \"left_click\", \"left_click_drag\", \"right_click\", \"middle_click\", \"double_click\", \"triple_click\", \"scroll\", \"hscroll\", \"wait\", \"interact\", \"terminate\", \"answer\"], \"type\": \"string\"}, \"keys\": {\"description\": \"Required only by `action=key`.\", \"type\": \"array\"}, \"text\": {\"description\": \"Required only by `action=type`, `action=interact`, and `action=answer`.\", \"type\": \"string\"}, \"coordinate\": {\"description\": \"(x, y): The x (pixels from the left edge) and y (pixels from the top edge) coordinates to move the mouse to. Required only by `action=mouse_move` and `action=left_click_drag`.\", \"type\": \"array\"}, \"pixels\": {\"description\": \"The amount of scrolling to perform. Positive values scroll up, negative values scroll down. Required only by `action=scroll` and `action=hscroll`.\", \"type\": \"number\"}, \"time\": {\"description\": \"The seconds to wait. Required only by `action=wait`.\", \"type\": \"number\"}, \"status\": {\"description\": \"The status of the task. Required only by `action=terminate`.\", \"type\": \"string\", \"enum\": [\"success\", \"failure\"]}}, \"required\": [\"action\"], \"type\": \"object\"}}}\n" +
	"</tools>\n" +
	"\n" +
	"For each function call, return a json object with function name and arguments within <tool_call></tool_call> XML tags:\n" +
	"<tool_call>\n" +
	"{\"name\": <function-name>, \"arguments\": <args-json-object>}\n" +
	"</tool_call>\n" +
	"\n" +
	"# Response format\n" +
	"\n" +
	"Response format for every step:\n" +
	"1) Action: a short imperative describing what to do in the UI.\n" +
	"2) A single <tool_call>...</tool_call> block containing only the JSON: {\"name\": <function-name>, \"arguments\": <args-json-object>}.\n" +
	"\n" +
	"Rules:\n" +
	"- Output exactly in the order: Action, <tool_call>.\n" +
	"- Be brief: one for Action.\n" +
	"- Do not output anything else outside those two parts.\n" +
	"- If finishing, use action=terminate in the tool call.\n" +
	""

// guiOwlObserveSystem is the prompt of the fine-tuned Nabu Pilot model
// (dialect "guiowl-observe"): the same computer_use tool as GUI-Owl, but every
// answer starts with what the model sees, so that the step is grounded in the
// screenshot before it is turned into a command.
var guiOwlObserveSystem = strings.Replace(guiOwlSystem, guiOwlFormat, guiOwlObserveFormat, 1)

const guiOwlFormat = "" +
	"Response format for every step:\n" +
	"1) Action: a short imperative describing what to do in the UI.\n" +
	"2) A single <tool_call>...</tool_call> block containing only the JSON: {\"name\": <function-name>, \"arguments\": <args-json-object>}.\n" +
	"\n" +
	"Rules:\n" +
	"- Output exactly in the order: Action, <tool_call>.\n" +
	"- Be brief: one for Action.\n" +
	"- Do not output anything else outside those two parts.\n"

const guiOwlObserveFormat = "" +
	"Response format for every step:\n" +
	"1) Observation: one sentence on what the screenshot shows that matters for the instruction: the state of the relevant controls and whether the goal is already reached.\n" +
	"2) Action: a short imperative describing what to do in the UI.\n" +
	"3) A single <tool_call>...</tool_call> block containing only the JSON: {\"name\": <function-name>, \"arguments\": <args-json-object>}.\n" +
	"\n" +
	"Rules:\n" +
	"- Output exactly in the order: Observation, Action, <tool_call>.\n" +
	"- Be brief: one sentence for Observation, one for Action.\n" +
	"- Describe only what is visible in the screenshot.\n" +
	"- Do not output anything else outside those three parts.\n"

// owlDialect reports whether a dialect uses GUI-Owl tool calls.
func owlDialect(d string) bool { return d == "guiowl" || d == "guiowl-observe" }

// owlSystemFor is the system prompt for a GUI-Owl-style dialect.
func owlSystemFor(d string) string {
	if d == "guiowl-observe" {
		return guiOwlObserveSystem
	}
	return guiOwlSystem
}

// owlObservation is the model's description of the screenshot, if it gave one.
func owlObservation(output string) string {
	i := strings.Index(output, "Observation:")
	if i < 0 {
		return ""
	}
	line := strings.SplitN(output[i+len("Observation:"):], "\n", 2)[0]
	return strings.TrimSpace(strings.SplitN(line, "Action:", 2)[0])
}

// owlStep is one earlier step of the run as GUI-Owl needs to see it again:
// its own answer and, for the most recent steps, the screenshot it answered.
type owlStep struct {
	Thought string
	Output  string
	PNG     []byte
}

// pilotImageTurns is how many earlier screenshots go back to the model with
// the current one. The reference runner uses 4; each one costs roughly a
// thousand tokens of context, so small machines keep fewer.
const pilotImageTurns = 2

func guiOwlInstruction(task string, earlier []owlStep) string {
	prev := "None"
	if len(earlier) > 0 {
		var b []string
		for i, s := range earlier {
			b = append(b, fmt.Sprintf("Step %d: %s", i+1, s.Thought))
		}
		prev = strings.Join(b, "\n")
	}
	return "Please generate the next move according to the UI screenshot, instruction and previous actions.\n\nInstruction: " + task + "\n\nPrevious actions:\n" + prev
}

// owlFirstKept is the index of the first step replayed with its screenshot;
// the steps before it are only summarized.
func owlFirstKept(steps []owlStep, hasImage func(owlStep) bool) int {
	first := len(steps)
	for first > 0 && len(steps)-first < pilotImageTurns && hasImage(steps[first-1]) {
		first--
	}
	return first
}

// owlThought is the model's one-line description of its step.
func owlThought(output string) string {
	i := strings.Index(output, "Action:")
	if i < 0 {
		return ""
	}
	line := strings.SplitN(output[i+len("Action:"):], "\n", 2)[0]
	return strings.TrimSpace(strings.SplitN(line, "<tool_call>", 2)[0])
}

// guiOwlMessages lays the conversation out as the reference runner does
// (computer_use/utils.py build_messages): steps older than the image window
// are summarized in the instruction, the recent ones are replayed as
// screenshot and answer turns, and the current screenshot comes last.
func guiOwlMessages(system, task string, steps []owlStep, png []byte) []any {
	image := func(b []byte) map[string]any {
		return map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)}}
	}
	first := owlFirstKept(steps, func(s owlStep) bool { return s.PNG != nil })
	text := map[string]any{"type": "text", "text": guiOwlInstruction(task, steps[:first])}
	messages := []any{map[string]any{"role": "system", "content": system}}
	for i, s := range steps[first:] {
		content := []any{image(s.PNG)}
		if i == 0 {
			content = []any{text, image(s.PNG)}
		}
		messages = append(messages, map[string]any{"role": "user", "content": content}, map[string]any{"role": "assistant", "content": s.Output})
	}
	if first == len(steps) {
		return append(messages, map[string]any{"role": "user", "content": []any{text, image(png)}})
	}
	return append(messages, map[string]any{"role": "user", "content": []any{image(png)}})
}

type guiOwlCall struct {
	Name      string `json:"name"`
	Arguments struct {
		Action     string    `json:"action"`
		Keys       []string  `json:"keys"`
		Text       string    `json:"text"`
		Coordinate []float64 `json:"coordinate"`
		Pixels     float64   `json:"pixels"`
		Time       float64   `json:"time"`
		Status     string    `json:"status"`
	} `json:"arguments"`
}

// parseGUIOwl converts one GUI-Owl answer into a Nabu action. ptr is where
// the pointer was left by the previous actions: the model drags and scrolls
// "from where the mouse is". It also returns the model's own one-line
// description of the step, which is what the model expects to see again as
// history.
func parseGUIOwl(output string, ptr [2]int) (Action, string, error) {
	var a Action
	thought := owlThought(output)
	body := output
	if i := strings.Index(output, "<tool_call>"); i >= 0 {
		body = output[i:]
	}
	raw, e := extractJSON(body)
	if e != nil {
		return a, thought, e
	}
	var call guiOwlCall
	if e = json.Unmarshal([]byte(raw), &call); e != nil {
		return a, thought, e
	}
	g := call.Arguments
	if g.Action == "" {
		return a, thought, errors.New("tool call without an action")
	}
	point := func() (x, y *int, err error) {
		if len(g.Coordinate) == 0 {
			return &ptr[0], &ptr[1], nil
		}
		if len(g.Coordinate) != 2 {
			return nil, nil, errors.New("coordinate must be [x, y]")
		}
		px, py := int(math.Round(g.Coordinate[0])), int(math.Round(g.Coordinate[1]))
		return &px, &py, nil
	}
	click := func(button string, count int) error {
		x, y, err := point()
		a = Action{Kind: "click", X: x, Y: y, Button: button, Count: count}
		return err
	}
	switch g.Action {
	case "left_click":
		e = click("left", 1)
	case "right_click":
		e = click("right", 1)
	case "middle_click":
		e = click("middle", 1)
	case "double_click":
		e = click("left", 2)
	case "triple_click":
		e = click("left", 3)
	case "mouse_move":
		var x, y *int
		x, y, e = point()
		a = Action{Kind: "move", X: x, Y: y}
	case "left_click_drag":
		var x, y *int
		x, y, e = point()
		a = Action{Kind: "drag", X: &ptr[0], Y: &ptr[1], X2: x, Y2: y}
	case "scroll", "hscroll":
		// Positive scrolls up in this dialect. Large values are pixel-like
		// amounts; bring both kinds into wheel steps.
		n := -g.Pixels
		if math.Abs(n) > 20 {
			n /= 100
		}
		dy := int(math.Round(math.Max(-10, math.Min(10, n))))
		if dy == 0 && n != 0 {
			dy = int(math.Copysign(1, n))
		}
		a = Action{Kind: "scroll", X: &ptr[0], Y: &ptr[1], DY: dy}
	case "key":
		a = Action{Kind: "key", Keys: g.Keys}
	case "type":
		a = Action{Kind: "type", Text: g.Text}
	case "wait":
		ms := int(g.Time * 1000)
		if ms < 1 {
			ms = 1000
		}
		if ms > 30000 {
			ms = 30000
		}
		a = Action{Kind: "wait", MS: ms}
	case "terminate":
		if g.Status == "failure" {
			a = Action{Kind: "ask", Text: "The model gave up on this task."}
		} else {
			a = Action{Kind: "done", Text: "Task finished."}
			if thought != "" {
				a.Text = thought
			}
		}
	case "answer":
		a = Action{Kind: "done", Text: g.Text}
	case "interact":
		a = Action{Kind: "ask", Text: g.Text}
	default:
		return a, thought, fmt.Errorf("unknown GUI-Owl action %q", g.Action)
	}
	if e != nil {
		return a, thought, e
	}
	return a, thought, validateAction(&a)
}

// parsePilotOutput turns a model answer into a validated action and the line
// to remember as history, according to the endpoint's dialect.
func parsePilotOutput(dialect, output string, ptr [2]int) (Action, string, error) {
	if owlDialect(dialect) {
		a, thought, e := parseGUIOwl(output, ptr)
		if e == nil && thought == "" {
			b, _ := json.Marshal(a)
			thought = string(b)
		}
		return a, thought, e
	}
	a, e := parseAction(output)
	b, _ := json.Marshal(a)
	return a, string(b), e
}
