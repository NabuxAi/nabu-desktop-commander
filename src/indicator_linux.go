package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// newIndicator must stay cheap: status calls it to read Level.
func newIndicator() Indicator {
	session := detectLinuxSession(os.Getenv)
	if session == "none" {
		return noIndicator{linuxNoSession}
	}
	tool := linuxIndicatorTool(session, linuxLook)
	if tool == "" {
		return noIndicator{linuxNoIndicator}
	}
	return &linuxIndicator{session: session, tool: tool, raised: tool == "yad",
		stopped: make(chan string, 1), ended: make(chan struct{})}
}

// linuxIndicator is a small dialog of another program. A window of our own
// would need cgo or an X11 library. The end of that program, for whatever
// reason, is a Stop.
type linuxIndicator struct {
	session, tool string
	stopped       chan string
	ended         chan struct{} // closed when the program has ended

	windows sync.Mutex // one window operation at a time
	screen  screenRect // the display the bar is on; guarded by windows

	mu      sync.Mutex // the rest
	process *os.Process
	window  string // X11 window id, "" = unknown
	rect    screenRect
	raised  bool
	hidden  bool
	closing bool
}

var errIndicatorGone = errors.New("the on-screen indicator was closed")

func (b *linuxIndicator) over() bool {
	select {
	case <-b.ended:
		return true
	default:
		return false
	}
}

// Show starts the program and returns once its window is up. Its text cannot
// change later, so a second Show does nothing.
func (b *linuxIndicator) Show(o indicatorOptions) error {
	b.windows.Lock()
	defer b.windows.Unlock()
	b.mu.Lock()
	begun, closing := b.process != nil, b.closing
	b.mu.Unlock()
	if closing || begun && b.over() {
		return errIndicatorGone
	}
	if begun {
		return nil
	}
	title := "Nabu Commander " + token()[:12] // unique, so the search finds this window only
	text := linuxIndicatorText(o)
	_, stop := indicatorText(o.Lang, 0, "")
	focus := b.focus()
	if e := b.start(linuxIndicatorArgs(b.tool, title, text, stop)); e != nil {
		return e
	}
	e := b.appear(title)
	b.mu.Lock()
	if e == nil && b.closing { // Close may have come before there was a program to end
		e = errIndicatorGone
	}
	b.mu.Unlock()
	if e != nil {
		b.Close()
		return e
	}
	if b.session == "x11" {
		b.settle(b.tool != "yad", focus)
	} else if linuxLook("notify-send") {
		go quickTool("notify-send", linuxNotifyArgs(text)...)
	}
	return nil
}

func (b *linuxIndicator) start(args []string) error {
	cmd := exec.Command(b.tool, args...)
	cmd.Env = helperEnv(os.Environ())
	// The bar must not outlive a crashed agent. The kernel ties that to the
	// thread that started it, so this goroutine keeps its thread.
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	started := make(chan error)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		e := cmd.Start()
		if e == nil {
			b.mu.Lock()
			b.process = cmd.Process
			b.mu.Unlock()
		}
		started <- e
		if e != nil {
			return
		}
		e = cmd.Wait()
		b.mu.Lock()
		closing := b.closing
		b.mu.Unlock()
		if !closing {
			why := "closed"
			if e == nil {
				why = "button"
			}
			b.stopped <- why
		}
		close(b.ended)
	}()
	return <-started
}

// appear waits for the window. Without xdotool the most that can be known is
// that the program did not give up at once.
func (b *linuxIndicator) appear(title string) error {
	if b.session != "x11" || !linuxLook("xdotool") {
		select {
		case <-b.ended:
			return errors.New("the on-screen indicator (" + b.tool + ") could not be shown")
		case <-time.After(time.Second):
			return nil
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	go func() {
		select {
		case <-b.ended:
			cancel()
		case <-ctx.Done():
		}
	}()
	out, e := runTool(ctx, nil, "xdotool", "search", "--sync", "--onlyvisible", "--limit", "1", "--name", title)
	id := parseWindowID(string(out))
	if e != nil || id == "" || b.over() {
		return errors.New("the on-screen indicator (" + b.tool + ") could not be shown")
	}
	b.mu.Lock()
	b.window = id
	b.mu.Unlock()
	return nil
}

// focus is the active X11 window, or "".
func (b *linuxIndicator) focus() string {
	if b.session != "x11" {
		return ""
	}
	out, _ := quickTool("xdotool", "getactivewindow")
	return parseWindowID(out)
}

// settle puts a window that has just appeared above the others and in its
// place, and gives the keyboard back to the window that had it: keys the AI
// types must not reach the Stop button.
func (b *linuxIndicator) settle(raise bool, focus string) {
	b.mu.Lock()
	id, rect := b.window, b.rect
	b.mu.Unlock()
	if id == "" {
		return
	}
	if raise {
		_, e := quickTool("xdotool", "windowstate", "--add", "ABOVE", id)
		if e != nil { // xdotool before 2021 has no windowstate
			_, e = quickTool("wmctrl", "-i", "-r", id, "-b", "add,above,sticky")
		}
		b.mu.Lock()
		b.raised = e == nil
		b.mu.Unlock()
	}
	if rect.W == 0 {
		out, _ := quickTool("xdotool", "getwindowgeometry", "--shell", id)
		v := parseShellInts(out)
		rect = screenRect{v["X"], v["Y"], v["WIDTH"], v["HEIGHT"]}
		if ds, e := linuxShared.Displays(); e == nil && rect.W > 0 {
			b.screen = ds[0].Rect
			rect.X, rect.Y = dodgeAnchor(b.screen, rect.W, rect.H, b.screen.X, b.screen.Y+b.screen.H)
		}
	}
	b.move(rect)
	if focus != "" && focus != id && b.focus() != focus {
		quickTool("xdotool", "windowactivate", focus)
	}
}

func (b *linuxIndicator) move(to screenRect) {
	if to.W == 0 {
		return
	}
	if _, e := quickTool("xdotool", "windowmove", b.window, strconv.Itoa(to.X), strconv.Itoa(to.Y)); e != nil {
		return
	}
	b.mu.Lock()
	b.rect = to
	b.mu.Unlock()
}

func (b *linuxIndicator) Update(string) {} // the text of the dialog is fixed

func (b *linuxIndicator) Level() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return linuxIndicatorLevel(b.session, b.tool, b.raised)
}

func (b *linuxIndicator) Visible() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.process != nil && !b.hidden && !b.closing && !b.over()
}

func (b *linuxIndicator) Rect() screenRect {
	if !b.Visible() {
		return screenRect{}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.rect
}

func (b *linuxIndicator) Dodge(x, y int) {
	const margin = 12
	b.windows.Lock()
	defer b.windows.Unlock()
	r := b.Rect()
	if r.W > 0 && (screenRect{r.X - margin, r.Y - margin, r.W + 2*margin, r.H + 2*margin}).contains(x, y) {
		r.X, r.Y = dodgeAnchor(b.screen, r.W, r.H, x, y)
		b.move(r)
	}
}

// HideForCapture takes the window off an X11 screen. On Wayland no program can
// hide another one's window; ending the dialog and starting it again would
// leave the person without a Stop button at every screenshot and take the
// keyboard each time, so there the bar stays in the picture.
func (b *linuxIndicator) HideForCapture() (restore func()) {
	b.windows.Lock()
	defer b.windows.Unlock()
	b.mu.Lock()
	id := b.window
	b.mu.Unlock()
	if id == "" || !b.Visible() {
		return func() {}
	}
	focus := b.focus()
	if _, e := quickTool("xdotool", "windowunmap", "--sync", id); e != nil {
		quickTool("xdotool", "windowmap", id)
		return func() {}
	}
	b.setHidden(true)
	time.Sleep(100 * time.Millisecond) // the programs below repaint
	return sync.OnceFunc(func() {
		b.windows.Lock()
		defer b.windows.Unlock()
		if b.over() {
			return
		}
		if _, e := quickTool("xdotool", "windowmap", "--sync", id); e != nil {
			b.kill() // no way back to a visible bar, so the session ends
			return
		}
		b.setHidden(false)
		b.settle(true, focus) // window managers forget "above" and the place of a hidden window
	})
}

func (b *linuxIndicator) setHidden(v bool) {
	b.mu.Lock()
	b.hidden = v
	b.mu.Unlock()
}

func (b *linuxIndicator) HotkeyLabel() string { return "" }

func (b *linuxIndicator) Stopped() <-chan string { return b.stopped }

func (b *linuxIndicator) Close() {
	b.mu.Lock()
	b.closing = true
	b.mu.Unlock()
	b.kill()
}

// kill ends the program this indicator started, and nothing else.
func (b *linuxIndicator) kill() {
	b.mu.Lock()
	p := b.process
	b.mu.Unlock()
	if p == nil {
		return
	}
	p.Signal(syscall.SIGTERM)
	select {
	case <-b.ended:
	case <-time.After(2 * time.Second):
		p.Kill()
		<-b.ended
	}
}
