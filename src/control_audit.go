package main

import (
	"bufio"
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The local record of remote control: one JSON object per line, append only,
// each line holding a hash of the one before it, so a changed or removed line
// shows. The agent and the control command write to the same files.

// ControlAuditEntry is one line. There is no field for typed text: only its
// length is kept. X, Y, X2 and Y2 are in input units.
type ControlAuditEntry struct {
	Time time.Time `json:"t"`
	// mode_changed session_requested session_granted session_denied session_ended
	// action task_started task_step task_ended refused
	Event   string `json:"event"`
	Session string `json:"session,omitempty"`
	Seq     int    `json:"seq,omitempty"`
	Job     string `json:"job,omitempty"`
	Client  string `json:"client,omitempty"`
	Mode    string `json:"mode,omitempty"`
	Action  string `json:"action,omitempty"`
	X       *int   `json:"x,omitempty"`
	Y       *int   `json:"y,omitempty"`
	X2      *int   `json:"x2,omitempty"`
	Y2      *int   `json:"y2,omitempty"`
	Display *int   `json:"display,omitempty"`
	Keys    string `json:"keys,omitempty"` // of session_granted: the stop shortcut the bar really has
	TextLen int    `json:"text_len,omitempty"`
	Goal    string `json:"goal,omitempty"`
	Result  string `json:"result,omitempty"` // ok failed stopped refused
	Reason  string `json:"reason,omitempty"`
	Prev    string `json:"prev,omitempty"` // first 16 hex digits of the SHA-256 of the previous line
}

const controlAuditMonths = 12

var controlAuditRoll int64 = 50 << 20 // tests lower this

type controlAudit struct {
	mu  sync.Mutex
	dir string
	now func() time.Time

	path string // where this process wrote last, how long the file was then,
	size int64  // and the hash of that line: saves reading it again
	prev string
}

// controlAuditHome is the folder of Nabu Commander's own files. The device id
// becomes part of file names, so it has to look like one.
func controlAuditHome(deviceID string) (string, error) {
	if !regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`).MatchString(deviceID) {
		return "", errors.New("the configuration holds no usable device id")
	}
	root, e := os.UserConfigDir()
	return filepath.Join(root, "NabuCommander"), e
}

func openControlAudit(deviceID string) (*controlAudit, error) {
	root, e := controlAuditHome(deviceID)
	if e != nil {
		return nil, e
	}
	a := &controlAudit{dir: filepath.Join(root, "audit", deviceID), now: time.Now}
	return a, os.MkdirAll(a.dir, 0o700)
}

func controlAuditHash(line []byte) string {
	h := sha256.Sum256(line)
	return hex.EncodeToString(h[:8])
}

// append writes one line. An error means it is not in the log, and whatever it
// describes must not happen.
func (a *controlAudit) append(e ControlAuditEntry) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	unlock, err := a.lock()
	if err != nil {
		return err
	}
	defer unlock()
	now := a.now().UTC()
	path := filepath.Join(a.dir, "control-"+now.Format("2006-01")+".jsonl")
	files, err := controlAuditFiles(a.dir)
	if err != nil {
		return err
	}
	newline := ""
	e.Prev = ""
	if len(files) > 0 {
		newest := files[len(files)-1]
		var whole bool
		if e.Prev, whole, err = a.last(newest); err != nil {
			return err
		}
		if !whole && newest == path {
			newline = "\n" // a line cut off by a crash or a full disk stays a line of its own
		}
	}
	if !slices.Contains(files, path) {
		controlAuditPrune(files)
	} else if info, err := os.Stat(path); err != nil {
		return err
	} else if info.Size() >= controlAuditRoll {
		next := 1
		for slices.Contains(files, path+"."+strconv.Itoa(next)) {
			next++
		}
		if err = os.Rename(path, path+"."+strconv.Itoa(next)); err != nil {
			return err
		}
		newline = ""
	}
	e.Time = now
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(newline + string(line) + "\n")
	if err == nil && (strings.HasPrefix(e.Event, "session_") || e.Event == "mode_changed") {
		err = f.Sync()
	}
	info, statErr := f.Stat()
	if err = errors.Join(err, statErr, f.Close()); err != nil {
		a.path = ""
		return err
	}
	a.path, a.size, a.prev = path, info.Size(), controlAuditHash(line)
	return nil
}

// lock keeps the agent and the control command from writing at the same time,
// which would break the chain. A lock left behind by a crash is taken over.
func (a *controlAudit) lock() (unlock func(), err error) {
	const stale = 5 * time.Second
	p := filepath.Join(a.dir, "lock")
	for start := time.Now(); ; time.Sleep(5 * time.Millisecond) {
		f, e := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if e == nil {
			f.Close()
			return func() { os.Remove(p) }, nil
		}
		if errors.Is(e, os.ErrNotExist) { // the folder is gone
			return nil, e
		}
		waited := time.Since(start)
		if info, se := os.Stat(p); se == nil {
			if time.Since(info.ModTime()) > stale {
				os.Remove(p)
			}
			if waited > 2*stale {
				return nil, errors.New("the control log is locked")
			}
		} else if waited > time.Second { // Windows refuses for a moment while the other side removes it
			return nil, e
		}
	}
}

// last returns the hash of the last line of a file and whether that line ends
// with a newline.
func (a *controlAudit) last(path string) (prev string, whole bool, err error) {
	f, e := os.Open(path)
	if e != nil {
		return "", false, e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil {
		return "", false, e
	}
	if path == a.path && info.Size() == a.size {
		return a.prev, true, nil
	}
	if info.Size() == 0 {
		return "", true, nil
	}
	b := make([]byte, min(info.Size(), 64<<10)) // far longer than any line
	if _, e = f.ReadAt(b, info.Size()-int64(len(b))); e != nil && e != io.EOF {
		return "", false, e
	}
	line, whole := bytes.CutSuffix(b, []byte("\n"))
	return controlAuditHash(line[bytes.LastIndexByte(line, '\n')+1:]), whole, nil
}

var controlAuditName = regexp.MustCompile(`^control-(\d{4}-\d{2})\.jsonl(?:\.(\d+))?$`)

// controlAuditFiles lists the log files, oldest first.
func controlAuditFiles(dir string) ([]string, error) {
	entries, e := os.ReadDir(dir)
	if e != nil {
		return nil, e
	}
	type file struct {
		month, name string
		part        int
	}
	var files []file
	for _, d := range entries {
		if m := controlAuditName.FindStringSubmatch(d.Name()); m != nil {
			part := 1 << 30 // the file still being written is the newest of its month
			if m[2] != "" {
				part, _ = strconv.Atoi(m[2])
			}
			files = append(files, file{m[1], d.Name(), part})
		}
	}
	slices.SortFunc(files, func(a, b file) int {
		return cmp.Or(strings.Compare(a.month, b.month), cmp.Compare(a.part, b.part))
	})
	var out []string
	for _, f := range files {
		out = append(out, filepath.Join(dir, f.name))
	}
	return out, nil
}

// controlAuditPrune makes room for a new month.
func controlAuditPrune(files []string) {
	month := func(p string) string { return controlAuditName.FindStringSubmatch(filepath.Base(p))[1] }
	var months []string
	for _, p := range files {
		months = append(months, month(p))
	}
	months = slices.Compact(months)
	if len(months) < controlAuditMonths {
		return
	}
	for _, p := range files {
		if month(p) < months[len(months)-controlAuditMonths+1] {
			os.Remove(p)
		}
	}
}

// controlAuditTail returns the last n lines, the number of all lines, and the
// number of the first line that does not follow from the one before it (0: the
// chain is intact). What the very first line refers to may have been removed
// with an old month and is not checked.
func controlAuditTail(dir string, n int) (tail []string, total, broken int, err error) {
	files, e := controlAuditFiles(dir)
	if errors.Is(e, os.ErrNotExist) {
		return nil, 0, 0, nil
	}
	if e != nil {
		return nil, 0, 0, e
	}
	prev := ""
	for _, p := range files {
		f, e := os.Open(p)
		if e != nil {
			return nil, 0, 0, e
		}
		for r := bufio.NewReader(f); ; {
			line, e := r.ReadBytes('\n')
			if line = bytes.TrimSuffix(line, []byte("\n")); len(line) > 0 {
				total++
				var entry ControlAuditEntry
				if bad := json.Unmarshal(line, &entry) != nil || total > 1 && entry.Prev != prev; bad && broken == 0 {
					broken = total
				}
				prev = controlAuditHash(line)
				if tail = append(tail, string(line)); len(tail) > n {
					tail = tail[1:]
				}
			}
			if e == io.EOF {
				break
			}
			if e != nil {
				f.Close()
				return nil, 0, 0, e
			}
		}
		f.Close()
	}
	return tail, total, broken, nil
}
