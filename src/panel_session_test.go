package main

import (
	"encoding/json"
	"io"
	"testing"
	"time"
)

func TestPanelIsolation(t *testing.T) {
	cfg := Config{DeviceID: "x", Server: nabuOrigin, Token: "fake", AllowExec: true, AllowDesktop: true, AllowRemoteAudio: true, AllowRemoteInput: true, AllowBrowser: true, AllowPilot: true, FileRoot: "/existing", AllowFileWrite: true, AllowRemoteScreenshot: true}
	dir := t.TempDir()
	b, _ := json.Marshal(panelGrant{Device: "x", Folder: dir, Models: []string{dir}, Navigate: true, Draw: true})
	r, w := io.Pipe()
	defer r.Close()
	done := make(chan struct{})
	go func() { _, _ = w.Write(append(b, '\n')) }()
	s, e := readPanelGrant(cfg, r, func() { close(done) })
	if e != nil || s.AllowExec || s.AllowFileWrite || s.AllowRemoteAudio || s.AllowBrowser || s.AllowRemoteInput || s.AllowRemoteScreenshot || s.AllowDesktop || s.AllowPilot || s.FileRoot != "" || s.Token != "fake" || !s.AllowScreenDraw || !inkSearchEnabled(s) || s.DesktopFolderRoot != dir {
		t.Fatal("wrong panel grants", e)
	}
	w.Close()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("orphan session")
	}
	for _, raw := range []string{`{"device":"y"}`, `{"device":"x","allow_exec":true}`, `{"device":"x","models":[".."]}`, `{"device":"x","navigate":true,"folder":"/"}`, `{"device":"x","folder":"anything"}`, `{"device":"x"}{}`} {
		if _, err := panelConfig(cfg, []byte(raw)); err == nil {
			t.Fatal(raw)
		}
	}
	cfg.Server = "https://not-nabu.invalid"
	if _, err := panelConfig(cfg, b); err == nil {
		t.Fatal("unrelated enrollment")
	}
}
