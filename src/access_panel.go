package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sync"
	"time"
)

// Set by the local Pilot panel at the beginning of one foreground session.
// No remote request can change these choices.
type panelAccess struct {
	DisplayOff bool `json:"display_off,omitempty"`
	Files      bool `json:"files"`
	Screen     bool `json:"screen"`
	Input      bool `json:"input"`
	Apps       bool `json:"apps"`
}

func (p panelAccess) allowed(op string) bool {
	switch op {
	case displayOffOp:
		return p.DisplayOff
	case "status":
		return true
	case "downloads", "list", "search", "read", "create", "edit", "move", "folder", "mkdir":
		return p.Files
	case "input":
		return p.Input
	case "screen":
		return p.Screen
	case "diagnostic", "app", "url", "mute", "sound", "volume":
		return p.Apps
	}
	return false
}

func (b *accessBridge) status(ctx context.Context) accessOutput {
	s := b.local.perform(ctx, accessRequest{Op: "status"})
	if !b.grants.Apps {
		s["apps"] = []string{}
	}
	if !b.grants.Files {
		s["roots"] = []string{}
	}
	s["permissions"] = b.grants
	return s
}
func (b *accessBridge) event(name, value string) {
	if b.report != nil {
		b.report(name, value)
	}
}

var eventLock sync.Mutex

func panelEvent(name, value string) {
	eventLock.Lock()
	defer eventLock.Unlock()
	// Session values, screenshots, paths, credentials and input never go into the activity log.
	_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"event": name, "detail": value})
}

func panelAccessSession(reader io.Reader, grant string, data localAccess, open func(string) error) error {
	scan := bufio.NewScanner(reader)
	scan.Buffer(make([]byte, 512), 1024)
	var scopes panelAccess
	if !scan.Scan() || pilotDecode(scan.Bytes(), &scopes) != nil || scopes == (panelAccess{}) {
		return errors.New("choose local permissions first")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	answer := make(chan string)
	go func() {
		defer cancel()
		for scan.Scan() {
			line := scan.Text()
			if line == "stop" {
				return
			}
			select {
			case answer <- line:
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
				return
			}
		}
	}()
	bridge := &accessBridge{origin: accessOrigin, key: token(), grantFile: grant, local: data, grants: scopes, report: panelEvent, cancel: cancel, used: make(map[string]time.Time)}
	bridge.approve = func(account string) bool {
		// Display the same short account identifier as the private connection page.
		panelEvent("approval", account[:10])
		select {
		case <-ctx.Done():
			return false
		case <-time.After(60 * time.Second):
			panelEvent("expired", "")
			return false
		case reply := <-answer:
			if ctx.Err() == nil && reply == "allow "+account[:10] {
				return true
			}
			panelEvent("denied", "")
			return false
		}
	}
	return serveAccess(ctx, bridge, open)
}
