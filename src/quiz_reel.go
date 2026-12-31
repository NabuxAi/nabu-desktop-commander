package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Quiz reels: NabuMotion's own renderer turns <project>/quiz.json into videos.
// A request names a project folder and a video number and nothing else. The
// program, its script, the projects folder and every path come from the local
// configuration, and the output always goes to <project>/OUTPUT.
const quizReelOp = "quiz_reel"
const quizReelMax = 50
const quizReelScript = "src/quiz-reel/cli.ts"

var quizReelProject = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}\p{M}\x{200C} _.-]{0,79}$`)

// QuizReelCommand travels as JSON in Job.Path, like the other typed actions.
type QuizReelCommand struct {
	Project     string `json:"project"`
	Preview     bool   `json:"preview,omitempty"`
	Video       int    `json:"video,omitempty"`
	GeneratedBG bool   `json:"generated_background,omitempty"`
}

func validateQuizReel(c QuizReelCommand) error {
	if !utf8.ValidString(c.Project) || !quizReelProject.MatchString(c.Project) || strings.Contains(c.Project, "..") || strings.HasSuffix(c.Project, ".") || strings.HasSuffix(c.Project, " ") {
		return errors.New("project must be the name of one folder in the quiz projects folder")
	}
	if c.Preview == (c.Video != 0) || c.Video < 0 || c.Video > quizReelMax {
		return fmt.Errorf("choose preview, or one video from 1 to %d", quizReelMax)
	}
	return nil
}
func parseQuizReel(raw string) (QuizReelCommand, error) {
	var c QuizReelCommand
	if len(raw) > 1024 {
		return c, errors.New("quiz reel request too large")
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&c) != nil || d.Decode(new(any)) != io.EOF {
		return c, errors.New("invalid quiz reel request")
	}
	return c, validateQuizReel(c)
}

// quizReelProgram checks the local configuration. It is asked again before
// every render, because the files can change while the agent runs.
func quizReelProgram(cfg Config) (node, script string, e error) {
	if !cfg.AllowQuizReel {
		return "", "", errors.New("quiz reels are disabled in local agent configuration")
	}
	for name, path := range map[string]string{"nabumotion_node": cfg.NabuMotionNode, "nabumotion_dir": cfg.NabuMotionDir, "quiz_reel_root": cfg.QuizReelRoot} {
		if !filepath.IsAbs(path) {
			return "", "", fmt.Errorf("set %s to an absolute path", name)
		}
	}
	script = filepath.Join(cfg.NabuMotionDir, filepath.FromSlash(quizReelScript))
	for _, path := range []string{cfg.NabuMotionNode, script} {
		if info, e := os.Stat(path); e != nil || !info.Mode().IsRegular() {
			return "", "", fmt.Errorf("not found: %s", path)
		}
	}
	return cfg.NabuMotionNode, script, nil
}
func quizReelCapabilities(cfg Config) []string {
	if _, _, e := quizReelProgram(cfg); e != nil {
		return nil
	}
	return []string{quizReelOp}
}
func quizReelDispatchAllowed(d *Device, j *Job) bool {
	if j.Operation != quizReelOp {
		return true
	}
	_, e := parseQuizReel(j.Path)
	return e == nil && cloudOnline(d) && slices.Contains(d.DesktopActions, quizReelOp)
}

// quizReelFolder makes one output folder, and refuses a link in its place.
func quizReelFolder(path string) error {
	if e := os.Mkdir(path, 0755); e != nil && !os.IsExist(e) {
		return e
	}
	info, e := os.Lstat(path)
	if e != nil {
		return e
	}
	if !info.IsDir() {
		return fmt.Errorf("%s must be a folder, not a link or a file", filepath.Base(path))
	}
	return nil
}

// quizReelArgs is the whole command line after the program.
func quizReelArgs(cfg Config, c QuizReelCommand) ([]string, error) {
	_, script, e := quizReelProgram(cfg)
	if e != nil {
		return nil, e
	}
	if e = validateQuizReel(c); e != nil {
		return nil, e
	}
	project, e := withinRoot(cfg.QuizReelRoot, c.Project)
	if e != nil {
		return nil, fmt.Errorf("project %q: %w", c.Project, e)
	}
	quiz := filepath.Join(project, "quiz.json")
	if info, e := os.Lstat(quiz); e != nil || !info.Mode().IsRegular() || info.Size() > 256<<10 {
		return nil, errors.New("the project needs a quiz.json of at most 256 KiB")
	}
	out := filepath.Join(project, "OUTPUT")
	if e = quizReelFolder(out); e != nil {
		return nil, e
	}
	args := []string{script, "--project", project, "--data", quiz}
	if c.Preview {
		out = filepath.Join(out, "_preview")
		if e = quizReelFolder(out); e != nil {
			return nil, e
		}
		args = append(args, "--preview")
	} else {
		args = append(args, "--only", strconv.Itoa(c.Video))
	}
	if c.GeneratedBG {
		args = append(args, "--generated-bg")
	}
	return append(args, "--out", out), nil
}

// quizReelEnv passes on what Chrome and ffmpeg need to be found. Tokens and
// NODE_OPTIONS stay behind.
func quizReelEnv() []string {
	env := []string{"ELECTRON_RUN_AS_NODE=1"} // the installed app can stand in for Node
	for _, name := range []string{"PATH", "HOME", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "SYSTEMROOT", "WINDIR", "TEMP", "TMP", "TMPDIR", "LANG", "PLAYWRIGHT_BROWSERS_PATH", "NABUMOTION_CHROME_PATH", "NABUMOTION_FFMPEG"} {
		if v, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+v)
		}
	}
	return env
}
func runQuizReel(ctx context.Context, cfg Config, c QuizReelCommand, progress io.Writer) Result {
	r := Result{ExitCode: -1}
	args, e := quizReelArgs(cfg, c)
	if e != nil {
		r.Error = e.Error()
		return r
	}
	cmd := exec.CommandContext(ctx, cfg.NabuMotionNode, args...)
	cmd.Dir = cfg.NabuMotionDir
	cmd.Env = quizReelEnv()
	cmd.WaitDelay = 5 * time.Second
	var out, errout limited
	cmd.Stdout = &out
	cmd.Stderr = &errout
	if progress != nil {
		cmd.Stderr = io.MultiWriter(&errout, progress)
	}
	e = cmd.Run()
	r.Stdout, r.Stderr, r.Truncated = out.b.String(), errout.b.String(), out.truncated || errout.truncated
	if cmd.ProcessState != nil {
		r.ExitCode = cmd.ProcessState.ExitCode()
	}
	switch {
	case ctx.Err() != nil:
		r.Error = ctx.Err().Error()
	case r.ExitCode == 2:
		r.Error = "made, but it needs a look: see problems in the report"
	case e != nil:
		r.Error = e.Error()
	}
	return r
}
func executeQuizReel(ctx context.Context, j *Job, cfg Config) Result {
	c, e := parseQuizReel(j.Path)
	if e != nil {
		return Result{ExitCode: -1, Error: e.Error()}
	}
	if len(j.Argv) != 0 || j.Cwd != "" || j.Data != "" || j.Timeout < 1 || j.Timeout > 900 {
		return Result{ExitCode: -1, Error: "invalid job"}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(j.Timeout)*time.Second)
	defer cancel()
	return runQuizReel(ctx, cfg, c, nil)
}

// quizReelCLI runs a render on this machine, with no gateway and no account.
func quizReelCLI(args []string) error {
	f := flag.NewFlagSet("quiz-reel", flag.ContinueOnError)
	path := f.String("config", "agent.json", "configuration file")
	var c QuizReelCommand
	f.StringVar(&c.Project, "project", "", "folder name in quiz_reel_root")
	f.BoolVar(&c.Preview, "preview", false, "two pictures of each video and one sheet")
	f.IntVar(&c.Video, "video", 0, "number of the video to render")
	f.BoolVar(&c.GeneratedBG, "generated-background", false, "draw the background, ignore the BG folder")
	if e := f.Parse(args); e != nil {
		return e
	}
	b, e := os.ReadFile(*path)
	if e != nil {
		return e
	}
	var cfg Config
	if e = json.Unmarshal(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), &cfg); e != nil {
		return e
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	ctx, stop := context.WithTimeout(ctx, 15*time.Minute)
	defer stop()
	r := runQuizReel(ctx, cfg, c, os.Stderr)
	fmt.Print(r.Stdout)
	if r.Error != "" {
		return errors.New(r.Error)
	}
	return nil
}

func quizReelTool(schema func(map[string]any, ...string) map[string]any) map[string]any {
	return map[string]any{
		"name":        "render_quiz_reel",
		"description": "Render quiz reels with NabuMotion on an enrolled device that allows it. Start with preview (pictures of every video), then queue one job per video. Read the report with get_job. Files stay on the device in <project>/OUTPUT.",
		"inputSchema": schema(map[string]any{
			"device_id":            map[string]any{"type": "string"},
			"project":              map[string]any{"type": "string", "description": "Folder name inside the device's quiz projects folder; it holds quiz.json"},
			"preview":              map[string]any{"type": "boolean"},
			"video":                map[string]any{"type": "integer", "minimum": 1, "maximum": quizReelMax},
			"generated_background": map[string]any{"type": "boolean"},
		}, "device_id", "project"),
	}
}

// quizReelJob turns the tool's arguments into the body of POST /v1/jobs.
func quizReelJob(arguments map[string]any) (map[string]any, error) {
	device, _ := arguments["device_id"].(string)
	if device == "" {
		return nil, errors.New("device_id required")
	}
	rest := map[string]any{}
	for k, v := range arguments {
		if k != "device_id" {
			rest[k] = v
		}
	}
	raw, e := json.Marshal(rest)
	if e != nil {
		return nil, e
	}
	if _, e = parseQuizReel(string(raw)); e != nil {
		return nil, e
	}
	return map[string]any{"device_id": device, "operation": quizReelOp, "path": string(raw), "timeout_seconds": 900}, nil
}
