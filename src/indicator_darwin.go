package main

import (
	"errors"
	"sync"
	"time"
)

// newIndicator must stay cheap: status calls it to read Level.
func newIndicator() Indicator {
	path := findHUD()
	if path == "" || !fileExists(path) {
		return noIndicator{macNoHUD}
	}
	return &macIndicator{path: path, stopped: make(chan string, 1), done: make(chan struct{})}
}

// macIndicator shows a control session on the overlay the pilot uses,
// macos/NabuPilotHUD.swift. The end of that helper is a Stop.
type macIndicator struct {
	path    string
	stopped chan string
	done    chan struct{} // closed by Close
	once    sync.Once

	mu     sync.Mutex // also keeps messages in order
	hud    *procHUD
	opts   indicatorOptions
	line   string
	hidden bool
}

// macShowWait covers a slow first start of the helper.
const macShowWait = 10 * time.Second

func (b *macIndicator) Show(o indicatorOptions) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.over() || b.hud != nil && !b.hud.Shown() {
		return errors.New("the on-screen indicator was closed")
	}
	b.opts = o
	if b.hud != nil {
		if !b.hidden {
			b.hud.Notify(b.message())
		}
		return nil
	}
	h := startHUD(b.path)
	if h == nil {
		return errors.New("the on-screen indicator app (nabu-pilot-hud) could not be started")
	}
	// Notify returns early only when the helper has applied the message, or has
	// gone.
	for end := time.Now().Add(macShowWait); ; {
		sent := time.Now()
		h.Notify(b.message())
		if h.Shown() && time.Since(sent) < 600*time.Millisecond {
			break
		}
		if !h.Shown() || time.Now().After(end) {
			h.Close()
			return errors.New("the on-screen indicator app (nabu-pilot-hud) did not respond")
		}
	}
	b.hud = h
	go b.watch(h)
	return nil
}

func (b *macIndicator) over() bool {
	select {
	case <-b.done:
		return true
	default:
		return false
	}
}

// watch reports the Stop button (the helper does not tell it from Escape
// pressed twice) and the end of the helper.
func (b *macIndicator) watch(h *procHUD) {
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-b.done:
			return
		case <-h.Stopped():
			b.stopped <- "button"
			return
		case <-tick.C:
			if h.Shown() {
				continue
			}
			select {
			case <-h.Stopped():
				b.stopped <- "button"
			default:
				b.stopped <- "closed"
			}
			return
		}
	}
}

func (b *macIndicator) message() hudMsg {
	m := hudMsg{State: "control", Detail: macControlLine(b.opts.Client, b.line)}
	if !b.opts.Expires.IsZero() {
		m.Left = max(1, int((time.Until(b.opts.Expires)+time.Second-1)/time.Second))
	}
	return m
}

func (b *macIndicator) send(m hudMsg) {
	if b.hud != nil && !b.hidden {
		b.hud.Notify(m)
	}
}

func (b *macIndicator) Update(line string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.line = line
	b.send(b.message())
}

func (b *macIndicator) Level() string { return "topmost" }

func (b *macIndicator) Visible() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.hud != nil && !b.hidden && !b.over() && b.hud.Shown()
}

func (b *macIndicator) Rect() screenRect { return screenRect{} } // only the helper knows

// Dodge tells the helper where the click goes; it moves the bar when needed.
func (b *macIndicator) Dodge(x, y int) {
	d, e := macShared.main()
	if e != nil {
		return
	}
	nx, ny := x*1000/max(d.Rect.W-1, 1), y*1000/max(d.Rect.H-1, 1)
	b.mu.Lock()
	defer b.mu.Unlock()
	m := b.message()
	m.X, m.Y = &nx, &ny
	b.send(m)
}

func (b *macIndicator) HideForCapture() (restore func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.hud == nil || b.hidden {
		return func() {}
	}
	b.hud.Notify(hudMsg{State: "hide"})
	b.hidden = true
	return sync.OnceFunc(func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.hidden = false
		b.send(b.message())
	})
}

// HotkeyLabel: the helper hears Escape only with the Accessibility permission.
// The shortcut in the settings is not used on macOS.
func (b *macIndicator) HotkeyLabel() string {
	if control, _ := macShared.permissions(); control == "yes" {
		return "Esc twice"
	}
	return ""
}

func (b *macIndicator) Stopped() <-chan string { return b.stopped }

func (b *macIndicator) Close() {
	b.once.Do(func() {
		close(b.done)
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.hud != nil {
			b.hud.Close()
		}
	})
}
