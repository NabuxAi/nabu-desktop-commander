package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

type linkRequest struct {
	Device   Device
	Existing bool
}

func (g *Gateway) startLink(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name string }
	if !decode(w, r, &in) {
		return
	}
	id := r.Header.Get("X-Device-ID")
	key := bearer(r)
	if len(id) != 24 || len(key) != 64 || len(in.Name) > 100 || strings.TrimSpace(in.Name) == "" || r.Header.Get("Origin") != "" {
		fail(w, 400, "Invalid device request")
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	d := g.state.Devices[id]
	if d != nil && g.authDevice(r) == nil {
		fail(w, 401, "Device credentials rejected")
		return
	}
	if d != nil && d.Owner != "" {
		write(w, 200, map[string]bool{"linked": true})
		return
	}
	if d == nil && r.URL.Path != "/v1/agent/register" {
		fail(w, 401, "Device has been removed")
		return
	}
	if g.links == nil {
		g.links = make(map[string]linkRequest)
	}
	now := time.Now()
	for k, v := range g.links {
		if now.After(*v.Device.PairExpires) || (v.Device.ID == id && v.Device.TokenHash == hash(key)) {
			delete(g.links, k)
		}
	}
	if len(g.links) >= 512 {
		fail(w, 429, "Try again later")
		return
	}
	candidate := Device{ID: id, Name: in.Name, TokenHash: hash(key)}
	if d != nil {
		candidate = *d
	}
	expires := now.Add(10 * time.Minute)
	candidate.PairExpires = &expires
	code := token()
	g.links[hash(code)] = linkRequest{candidate, d != nil}
	write(w, 201, map[string]string{"verify": code})
}

func (g *Gateway) verifyLink(w http.ResponseWriter, r *http.Request) {
	var in struct{ Verify string }
	if !decode(w, r, &in) {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	k := hash(in.Verify)
	pending, ok := g.links[k]
	d := pending.Device
	if !ok || time.Now().After(*d.PairExpires) {
		fail(w, 410, "Link expired. Open Commander again on your computer.")
		return
	}
	old := g.state.Devices[d.ID]
	if pending.Existing {
		if old == nil || old.Owner != "" || old.TokenHash != d.TokenHash {
			fail(w, 409, "Device is no longer available")
			return
		}
		d = *old
	} else if old != nil {
		fail(w, 409, "Device already registered")
		return
	}
	if r.URL.Path == "/v1/workspace/preview" {
		write(w, 200, map[string]string{"name": d.Name})
		return
	}
	d.Owner = workspaceSubject(r)
	if !g.canAddDevice(d.Owner) {
		fail(w, 429, "Device limit reached")
		return
	}
	d.PairHash = ""
	d.PairExpires = nil
	g.state.Devices[d.ID] = &d
	if !g.persist(w) {
		if old == nil {
			delete(g.state.Devices, d.ID)
		} else {
			g.state.Devices[d.ID] = old
		}
		return
	}
	delete(g.links, k)
	write(w, 200, map[string]string{"device_id": d.ID})
}

func openLink(address string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("/usr/bin/open", address).Run()
	case "windows":
		return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", address).Run()
	default:
		return exec.Command("xdg-open", address).Run()
	}
}

func connectDesktop(launchOnly bool) error {
	return connectDesktopProfile(launchOnly, nil)
}

func connectDesktopProfile(launchOnly bool, args []string) error {
	flags := flag.NewFlagSet("connect", flag.ContinueOnError)
	var ssh sshSession
	ssh.flags(flags)
	checks := flags.Bool("checks-stdin", false, "temporary system check setting from the Mac app")
	studio := flags.Bool("studio-stdin", false, "temporary Studio permission from the app")
	folder := flags.Bool("folder-stdin", false, "temporary Finder navigation grant from the Mac app")
	noBrowser := flags.Bool("no-browser", false, "pair from another browser using a separate server profile with fixed diagnostics")
	chrome := flags.Bool("chrome", false, "open the macOS account verification page in Google Chrome")
	profile := flags.String("profile", "default", "local account profile")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *checks && (launchOnly || *noBrowser) {
		return errors.New("system check settings require an interactive app connection")
	}
	if *studio && (launchOnly || *noBrowser) { return errors.New("Studio requires an interactive app connection") }
	if *noBrowser && (*folder || *chrome || ssh.host != "" || ssh.deploy) {
		return errors.New("--no-browser cannot be combined with Finder, Chrome or SSH access")
	}
	if err := ssh.activate(); err != nil {
		return err
	}
	if launchOnly && *folder {
		return errors.New("verification cannot start a folder session")
	}
	if launchOnly && ssh.valid() {
		return errors.New("verification cannot start an SSH session")
	}
	if flags.NArg() != 0 || (*profile != "default" && !regexp.MustCompile("^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$").MatchString(*profile)) {
		return errors.New("invalid account profile")
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(root, "NabuCommander")
	if *profile != "default" {
		dir = filepath.Join(dir, "profiles", *profile)
	}
	if *noBrowser {
		dir = filepath.Join(dir, "headless")
		unlock, err := lockServerProfile(dir)
		if err != nil {
			return err
		}
		defer unlock()
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(dir, "agent-central.json")
	pending := path + ".pending"
	var cfg Config
	data, err := os.ReadFile(path)
	fresh := os.IsNotExist(err)
	if fresh {
		data, err = os.ReadFile(pending)
		if os.IsNotExist(err) {
			cfg = newDesktopConfig()
			if *noBrowser {
				cfg.AllowDesktopNavigation = false
			}
			data, err = json.Marshal(cfg)
			if err != nil {
				return err
			}
			file, e := os.OpenFile(pending, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if e != nil {
				return e
			}
			_, e = file.Write(data)
			closeErr := file.Close()
			if e != nil {
				return e
			}
			if closeErr != nil {
				return closeErr
			}
		}
	}
	if err != nil {
		return err
	}
	if err = json.Unmarshal(data, &cfg); err != nil {
		return err
	}
	if cfg.Server != nabuOrigin {
		return errors.New("unexpected cloud address")
	}
	c, err := newClient(cfg.Server, cfg.DeviceID, cfg.Token)
	if err != nil {
		return err
	}
	host, err := os.Hostname()
	if err != nil {
		return err
	}
	endpoint := "/v1/agent/link"
	if fresh {
		endpoint = "/v1/agent/register"
	}
	var reply struct {
		Linked bool
		Verify string
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if err = c.call(ctx, "POST", endpoint, map[string]string{"name": host}, &reply); err != nil {
		return err
	}
	address := nabuOrigin + "/connect"
	if !reply.Linked {
		if !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(reply.Verify) {
			return errors.New("invalid verification response")
		}
		address += "#verify=" + reply.Verify
	}
	if *noBrowser {
		if !reply.Linked {
			fmt.Fprintln(os.Stderr, "Open this private link in your browser and verify the device within 10 minutes. Do not share it.")
			fmt.Fprintln(os.Stderr, address)
		}
	} else if runtime.GOOS == "darwin" && *chrome {
		err = exec.Command("/usr/bin/open", "-b", "com.google.Chrome", address).Run()
	} else {
		err = openLink(address)
	}
	if err != nil {
		return fmt.Errorf("open the verification browser: %w", err)
	}
	// Existing profiles can also need a new browser confirmation. Opening
	// the browser does not mean the account has accepted the link.
	if !reply.Linked {
		if err = waitForLink(ctx, c, 3*time.Second); err != nil {
			return err
		}
	}
	if fresh {
		if err = os.Rename(pending, path); err != nil {
			return err
		}
	}
	if *noBrowser {
		fmt.Fprintln(os.Stderr, "Account linked. Server profile:", path)
	}
	if launchOnly {
		return nil
	}
	agentArgs := []string{"--config", path}
	if *checks {
		agentArgs = append(agentArgs, "--checks-stdin")
	}
	if *studio { agentArgs = append(agentArgs, "--studio-stdin") }
	if *folder {
		agentArgs = append(agentArgs, "--folder-stdin")
	}
	if ssh.valid() {
		agentArgs = append(agentArgs, "--ssh-host", ssh.host)
		if ssh.deploy {
			agentArgs = append(agentArgs, "--ssh-deploy")
		}
	}
	return agent(agentArgs)
}

func waitForLink(ctx context.Context, c *Client, interval time.Duration) error {
	for sleep(ctx, interval) {
		var state struct{ Linked bool }
		err := c.call(ctx, "POST", "/v1/agent/link-status", nil, &state)
		if err == nil && state.Linked {
			return nil
		}
		if err != nil && strings.HasPrefix(err.Error(), "HTTP 4") {
			return err
		}
	}
	return errors.New("verification expired")
}

func (g *Gateway) linkStatus(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	d := g.authDevice(r)
	linked := d != nil && d.Owner != ""
	online := linked && !d.LastSeen.IsZero() && time.Since(d.LastSeen) < 45*time.Second
	// Keep the original all-boolean response compatible with existing clients.
	// This is the last agent report, not a grant to the caller or an MCP tool.
	diagnostic := online && d.ExecEnabled && slices.Contains(d.DesktopActions, checksOp)
	w.Header().Set("Cache-Control", "no-store")
	if linked {
		var caps []string
		for _, cap := range studioPolicy()[d.Owner][d.ID] {
			if studioAllowed(d, d.Owner, d.studioSession, cap) {
				caps = append(caps, cap)
			}
		}
		if len(caps) > 0 { w.Header().Set("X-Nabu-Studio", strings.Join(caps, ",")) }
	}
	if online {
		if agentVersionPattern.MatchString(d.AgentVersion) {
			w.Header().Set("X-Nabu-Agent-Version", d.AgentVersion)
		}
		folder := "off"
		if slices.Contains(d.DesktopActions, "open_folder") {
			folder = "on"
		}
		w.Header().Set("X-Nabu-Open-Folder", folder)
	}
	write(w, 200, map[string]bool{"linked": linked, "online": online, "diagnostic": diagnostic})
}
