package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Studio has its own closed input vocabulary. No executable, peer address,
// interpreter arguments, script, path or environment ever comes from chat.
const studioLimit = 32 << 10

var studioID = regexp.MustCompile("^[a-f0-9]{32}$")
var studioDigest = regexp.MustCompile("^[a-f0-9]{64}$")
var studioColor = regexp.MustCompile("^#[0-9a-fA-F]{6}$")
var studioMu sync.Mutex

type studioInput struct {
	Action   string `json:"action"`
	Note     string `json:"note,omitempty"`
	Expected string `json:"expected_sha256,omitempty"`
	Text     string `json:"text,omitempty"`
	Shape    string `json:"shape,omitempty"`
	Color    string `json:"color,omitempty"`
}

func (a studioInput) capability() string {
	switch a.Action {
	case "date", "architecture", "uptime":
		return "checks"
	case "create_note", "edit_note":
		return "notes"
	case "blender_scene":
		return "blender"
	case "peer_tools", "peer_scene", "peer_info":
		return "peer"
	}
	return ""
}
func (a studioInput) valid() bool {
	switch a.Action {
	case "create_note", "edit_note":
		if len(a.Text) == 0 || len(a.Text) > studioLimit || !utf8.ValidString(a.Text) || strings.ContainsRune(a.Text, 0) || a.Shape != "" || a.Color != "" {
			return false
		}
		if a.Action == "create_note" {
			return a.Note == "" && a.Expected == ""
		}
		return studioID.MatchString(a.Note) && studioDigest.MatchString(a.Expected)
	case "blender_scene", "peer_scene":
		return slices.Contains([]string{"cube", "sphere", "torus", "cone", "cylinder"}, a.Shape) && studioColor.MatchString(a.Color) && a.Text == "" && a.Note == "" && a.Expected == ""
	default:
		return a.capability() != "" && a == (studioInput{Action: a.Action})
	}
}

type studioService struct {
	dir       string
	enabled   []string
	peer      string
	peerToken string
	stdio     string
}
type studioOutput struct {
	Value string   `json:"value,omitempty"`
	Note  string   `json:"note,omitempty"`
	SHA   string   `json:"sha256,omitempty"`
	Bytes int64    `json:"bytes,omitempty"`
	File  string   `json:"file,omitempty"`
	Tools []string `json:"tools,omitempty"`
}

func newStudio(dir, grants, peer string) (*studioService, error) {
	if dir == "" {
		home, e := os.UserConfigDir()
		if e != nil {
			return nil, e
		}
		dir = filepath.Join(home, "NabuCommander", "Studio")
	}
	s := &studioService{dir: dir, peer: peer}
	for _, c := range strings.Split(grants, ",") {
		if !slices.Contains([]string{"checks", "notes", "blender", "peer"}, c) || slices.Contains(s.enabled, c) {
			return nil, errors.New("choose distinct Studio capabilities")
		}
		s.enabled = append(s.enabled, c)
	}
	if slices.Contains(s.enabled, "peer") {
		if filepath.IsAbs(peer) {
			if len(peer) > 2048 || strings.ContainsAny(peer, "\r\n") {
				return nil, errors.New("invalid local executable")
			}
			info, err := os.Lstat(peer)
			if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 || info.Mode().Perm()&0022 != 0 {
				return nil, errors.New("choose a trusted private executable")
			}
			s.peer, s.stdio = "", peer
		} else {
			if _, e := studioURL(peer); e != nil {
				return nil, e
			}
			if os.Getenv("NABU_STUDIO_PEER_URL") == peer {
				s.peerToken = os.Getenv("NABU_STUDIO_PEER_TOKEN")
			}
		}
	} else if peer != "" {
		return nil, errors.New("peer not selected")
	}
	return s, nil
}
func (s *studioService) directory() (string, error) {
	if !filepath.IsAbs(s.dir) || os.MkdirAll(s.dir, 0700) != nil {
		return "", errors.New("cannot create private Studio directory")
	}
	info, e := os.Lstat(s.dir)
	if e != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return "", errors.New("Studio requires a private directory")
	}
	return s.dir, nil
}
func (s *studioService) run(ctx context.Context, a studioInput) (studioOutput, error) {
	var out studioOutput
	if s == nil || !a.valid() || !slices.Contains(s.enabled, a.capability()) {
		return out, errors.New("operation not granted or invalid input")
	}
	if e := ctx.Err(); e != nil {
		return out, e
	}
	switch a.capability() {
	case "checks":
		commands := map[string][]string{"date": {"/bin/date", "-u"}, "architecture": {"/usr/bin/uname", "-m"}, "uptime": {"/usr/bin/uptime"}}
		argv := commands[a.Action]
		timed, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(timed, argv[0], argv[1:]...)
		cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin"}
		data, err := cmd.Output()
		if err != nil || len(data) > 1024 {
			return out, errors.New("diagnostic failed")
		}
		out.Value = strings.TrimSpace(string(data))
		return out, nil
	case "notes":
		return s.note(ctx, a)
	case "blender":
		return s.blender(ctx, a)
	case "peer":
		return s.route(ctx, a)
	}
	return out, errors.New("unsupported operation")
}

func studioRead(root *os.Root, name string) ([]byte, error) {
	info, e := root.Lstat(name)
	if e != nil || !info.Mode().IsRegular() || info.Size() > studioLimit || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("note unavailable")
	}
	file, e := root.Open(name)
	if e != nil {
		return nil, e
	}
	defer file.Close()
	opened, e := file.Stat()
	if e != nil || !os.SameFile(info, opened) {
		return nil, errors.New("note changed")
	}
	return io.ReadAll(io.LimitReader(file, studioLimit+1))
}
func (s *studioService) note(ctx context.Context, a studioInput) (studioOutput, error) {
	studioMu.Lock()
	defer studioMu.Unlock()
	var out studioOutput
	dir, e := s.directory()
	if e != nil {
		return out, e
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return out, e
	}
	defer root.Close()
	id := a.Note
	if a.Action == "create_note" {
		id = token()[:32]
	}
	name := "note-" + id + ".txt"
	tmp := ".pending-" + token()[:32]
	file, e := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return out, errors.New("cannot stage note")
	}
	defer root.Remove(tmp)
	_, e = file.WriteString(a.Text)
	if e == nil {
		e = file.Sync()
	}
	closeErr := file.Close()
	if e != nil || closeErr != nil {
		return out, errors.New("cannot save note")
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if a.Action == "create_note" {
		e = root.Link(tmp, name)
	} else {
		data, err := studioRead(root, name)
		if err != nil || hash(string(data)) != a.Expected {
			return out, errors.New("note unavailable or changed since last result")
		}
		e = root.Rename(tmp, name)
	}
	if e != nil {
		return out, errors.New("could not commit note")
	}
	data, e := studioRead(root, name)
	if e != nil || !bytes.Equal(data, []byte(a.Text)) {
		return out, errors.New("note verification failed")
	}
	return studioOutput{Note: id, SHA: hash(string(data)), Bytes: int64(len(data)), File: name}, nil
}

//go:embed studio_scene.py
var studioScene []byte

func (s *studioService) blender(ctx context.Context, a studioInput) (studioOutput, error) {
	var out studioOutput
	bin := "/Applications/Blender.app/Contents/MacOS/Blender"
	if runtime.GOOS == "linux" {
		bin = "/usr/bin/blender"
	}
	dir, e := s.directory()
	if e != nil {
		return out, e
	}
	temp, e := os.MkdirTemp(dir, ".scene-")
	if e != nil {
		return out, e
	}
	defer os.RemoveAll(temp)
	script := filepath.Join(temp, "scene.py")
	if e = os.WriteFile(script, studioScene, 0600); e != nil {
		return out, e
	}
	file := "scene-" + token()[:32] + ".blend"
	output := filepath.Join(temp, "scene.blend")
	timed, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(timed, bin, "--background", "--factory-startup", "--disable-autoexec", "--python-exit-code", "1", "--python", script, "--", a.Shape, a.Color, output)
	cmd.Dir = temp
	cmd.Env = []string{"HOME=" + temp, "TMPDIR=" + temp, "PATH=/usr/bin:/bin", "BLENDER_USER_CONFIG=" + temp, "BLENDER_USER_SCRIPTS=" + temp}
	if err := cmd.Run(); err != nil {
		return out, errors.New("Blender did not complete. Check the standard installation and free space")
	}
	f, e := os.Open(output)
	if e != nil {
		return out, errors.New("missing scene")
	}
	defer f.Close()
	var head [7]byte
	st, e := f.Stat()
	if _, err := io.ReadFull(f, head[:]); e != nil || err != nil || string(head[:]) != "BLENDER" || !st.Mode().IsRegular() {
		return out, errors.New("invalid Blender result")
	}
	if ctx.Err() != nil || os.Chmod(output, 0600) != nil || os.Link(output, filepath.Join(dir, file)) != nil {
		return out, errors.New("could not publish new scene")
	}
	return studioOutput{Value: a.Shape, File: file, Bytes: st.Size()}, nil
}

func studioStrict(data []byte, v any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if len(data) == 0 || data[0] != '{' || !utf8.Valid(data) || decoder.Decode(v) != nil || decoder.Decode(new(any)) != io.EOF {
		return fmt.Errorf("expected one known object")
	}
	return nil
}
