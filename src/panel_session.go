package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// The resident panel starts a separate, bounded session after local review.
// Only enrollment is reused. Do not implicitly inherit shell, transfer, browser,
// audio, screenshot, pilot or remote input permissions from a full agent.
type panelGrant struct {
	SSHHost    string            `json:"ssh_host"`
	SSHDeploy  bool              `json:"ssh_deploy"`
	Downloads  bool              `json:"downloads"`
	Checks     bool              `json:"checks"`
	DisplayOff bool              `json:"display_off"`
	Brightness bool              `json:"brightness"`
	Media      string            `json:"media"`
	Device     string            `json:"device"`
	Navigate   bool              `json:"navigate"`
	Apps       map[string]string `json:"apps"`
	Folder     string            `json:"folder"`
	Models     []string          `json:"models"`
	Draw       bool              `json:"draw"`
}

func panelConfig(base Config, raw []byte) (Config, error) {
	var g panelGrant
	bad := errors.New("invalid local panel grant")
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&g) != nil || d.Decode(&struct{}{}) != io.EOF || base.Server != nabuOrigin || g.Device == "" || g.Device != base.DeviceID || len(g.Apps) > 20 || len(g.Models) > 12 {
		return Config{}, bad
	}
	if !g.Navigate && (g.Folder != "" || len(g.Apps) != 0) {
		return Config{}, bad
	}
	for _, path := range append(g.Models, g.Folder) {
		if path == "" {
			continue
		}
		if !filepath.IsAbs(path) || filepath.Dir(path) == path || strings.HasPrefix(path, `\\`) {
			return Config{}, bad
		}
		i, err := os.Lstat(path)
		if err != nil || !i.IsDir() || i.Mode()&os.ModeSymlink != 0 {
			return Config{}, bad
		}
	}
	for name, path := range g.Apps {
		if name == "" || len(name) > 150 || !filepath.IsAbs(path) || strings.HasPrefix(path, `\\`) {
			return Config{}, bad
		}
		i, err := os.Lstat(path)
		if err != nil || !(runtime.GOOS == "linux" && i.Mode().IsRegular() && i.Mode().Perm()&0111 != 0 || runtime.GOOS == "darwin" && i.IsDir() && strings.EqualFold(filepath.Ext(path), ".app") || runtime.GOOS == "windows" && i.Mode().IsRegular() && strings.EqualFold(filepath.Ext(path), ".exe")) {
			return Config{}, bad
		}
	}
	cfg := Config{Server: base.Server, DeviceID: base.DeviceID, Token: base.Token, AllowDesktopNavigation: g.Navigate, DesktopApps: g.Apps, DesktopFolderRoot: g.Folder, ModelSearchRoots: g.Models, AllowScreenDraw: g.Draw, AllowRemoteBrightness: g.Brightness && runtime.GOOS == "windows", AllowRemoteDisplayOff: g.DisplayOff && runtime.GOOS == "windows"}
	cfg.AllowDownloadsList = g.Downloads && runtime.GOOS == "windows"
	cfg.ssh = sshSession{host: g.SSHHost, deploy: g.SSHDeploy}
	if cfg.ssh.activate() != nil {
		return Config{}, bad
	}
	if g.Checks {
		cfg.AllowExec = true
		cfg.ExecutionPolicy = "diagnostics"
		cfg.AllowedExecutables = []string{checkAlias}
	}
	if g.Media != "" {
		if !inkNonce.MatchString(g.Media) {
			return Config{}, bad
		}
		cfg.panelMedia = g.Media
		cfg.mediaSince = time.Now()
	}
	return cfg, nil
}

func readPanelGrant(base Config, r io.Reader, stop func()) (Config, error) {
	reader := bufio.NewReaderSize(r, 65536)
	line, err := reader.ReadSlice('\n')
	if err != nil {
		return Config{}, errors.New("missing panel grant")
	}
	cfg, err := panelConfig(base, line)
	if err == nil {
		go func() { _, _ = reader.ReadByte(); stop() }()
	}
	return cfg, err
}
