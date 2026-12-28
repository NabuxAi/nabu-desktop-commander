package main

import (
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"
)

func isDesktopOperation(operation string) bool {
	switch operation {
	case checksOp, displayOffOp, brightnessOp, "open_url", "search_web", "open_folder", "open_app", "draw", "find_model", "media", "android_tasker", "android_action", "android_file":
		return true
	}
	return false
}

// An Explorer/Finder grant must not enable the file transfer APIs.
func navigationRoot(cfg Config) string {
	if cfg.navigation != nil {
		return cfg.navigation.root
	}
	if cfg.DesktopFolderRoot != "" {
		return cfg.DesktopFolderRoot
	}
	return cfg.FileRoot
}

func desktopCapabilities(cfg Config) ([]string, []string) {
	if !cfg.AllowDesktopNavigation || !slices.Contains([]string{"darwin", "windows", "linux"}, runtime.GOOS) {
		return nil, nil
	}
	if runtime.GOOS == "linux" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return nil, nil
	}
	actions := []string{"open_url", "search_web"}
	if navigationRoot(cfg) != "" {
		actions = append(actions, "open_folder")
	}
	var apps []string
	for name, path := range cfg.DesktopApps {
		if filepath.IsAbs(path) {
			apps = append(apps, name)
		}
	}
	if len(apps) > 0 {
		slices.Sort(apps)
		actions = append(actions, "open_app")
	}
	return actions, apps
}

func desktopURL(target string) (*url.URL, error) {
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil {
		return nil, errors.New("enter a complete HTTP or HTTPS URL without credentials")
	}
	return u, nil
}

func validateDesktopTarget(operation, target string) error {
	if target == "" || len(target) > 2048 || strings.IndexFunc(target, unicode.IsControl) >= 0 {
		return errors.New("enter a destination between 1 and 2048 bytes")
	}
	if operation == checksOp && !validCheck(target) {
		return errors.New(checksHelp)
	}
	if operation == displayOffOp && target != "both" {
		return errors.New(displayOffHelp)
	}
	if operation == brightnessOp {
		_, err := parseBrightness(target)
		return err
	}
	if operation == "media" && !validMedia(target) { return errors.New(mediaHelp) }
	if operation == "find_model" && !inkFamily(target) {
		return errors.New("invalid family. " + inkFindHelp)
	}
	if operation == "draw" && !inkPattern.MatchString(target) {
		return errors.New("invalid drawing. " + inkHelp)
	}
	if operation == "android_file" && target != "selected_document" {return errors.New("only user-selected document is supported")}
	if operation == "android_action" && !validAndroidAction(target) {return errors.New("invalid Android native action")}
	if operation == "android_tasker" && !validAndroidTask(target) {
		return errors.New("invalid approved Android task alias")
	}
	if operation == "open_url" {
		_, err := desktopURL(target)
		return err
	}
	return nil
}

func desktopCommand(ctx context.Context, job *Job, cfg Config) (*exec.Cmd, error) {
	actions, apps := desktopCapabilities(cfg)
	if !slices.Contains(actions, job.Operation) {
		return nil, errors.New("desktop action disabled in the agent or desktop session unavailable")
	}
	if err := validateDesktopTarget(job.Operation, job.Path); err != nil {
		return nil, err
	}
	target := job.Path
	switch job.Operation {
	case "open_url":
		u, _ := desktopURL(target)
		target = u.String()
	case "search_web":
		u := url.URL{Scheme: "https", Host: "www.google.com", Path: "/search", RawQuery: url.Values{"q": {target}}.Encode()}
		target = u.String()
	case "open_folder":
		path, err := navigationDestination(cfg, job)
		if err != nil {
			return nil, err
		}
		if runtime.GOOS == "darwin" {
			if macApplicationFolder(path) {
				return nil, errors.New("use a locally approved app alias to open an application")
			}
			return exec.CommandContext(ctx, "/usr/bin/open", "-a", "/System/Library/CoreServices/Finder.app", path), nil
		}
		target = path
	case "open_app":
		if !slices.Contains(apps, target) {
			return nil, errors.New("app is not enabled on this device")
		}
		target = cfg.DesktopApps[target]
	}

	switch runtime.GOOS {
	case "darwin":
		return exec.CommandContext(ctx, "/usr/bin/open", target), nil
	case "windows":
		switch job.Operation {
		case "open_app":
			return exec.CommandContext(ctx, target), nil
		case "open_folder":
			return exec.CommandContext(ctx, "explorer.exe", target), nil
		default:
			return exec.CommandContext(ctx, "rundll32.exe", "url.dll,FileProtocolHandler", target), nil
		}
	default:
		if job.Operation == "open_app" {
			return exec.CommandContext(ctx, target), nil
		}
		return exec.CommandContext(ctx, "xdg-open", target), nil
	}
}

func desktopJob(ctx context.Context, job *Job, cfg Config) Result {
	if job.Operation == checksOp {
		return diagnosticJob(ctx, job, cfg)
	}
	if job.Operation == displayOffOp {
		return displayOffJob(ctx, job, cfg)
	}
	if job.Operation == brightnessOp {
		return brightnessJob(ctx, job, cfg)
	}
	if job.Operation == "media" { return mediaJob(ctx, job, cfg) }
	if job.Operation == "find_model" {
		return inkFind(ctx, job, cfg)
	}
	if job.Operation == "draw" {
		return inkJob(ctx, job, cfg)
	}
	result := Result{ExitCode: -1}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd, err := desktopCommand(ctx, job, cfg)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	if job.Operation == "open_app" && runtime.GOOS != "darwin" {
		// A foreground app can outlive its job. The enrolled user owns its lifetime.
		cmd.Cancel = nil
		if err = cmd.Start(); err == nil {
			go func() { _ = cmd.Wait() }()
		}
	} else {
		var stderr limited
		cmd.Stderr = &stderr
		cmd.WaitDelay = 2 * time.Second
		err = cmd.Run()
		if job.Operation != "open_folder" {
			result.Stderr = stderr.b.String()
		}
		result.Truncated = stderr.truncated
		// Windows Explorer can report 1 after handing the folder to an existing process.
		var exit *exec.ExitError
		if runtime.GOOS == "windows" && job.Operation == "open_folder" && errors.As(err, &exit) && exit.ExitCode() == 1 {
			err = nil
		}
	}
	if err != nil {
		result.Error = err.Error()
		return result
	}
	result.ExitCode = 0
	result.Stdout = "Open request handed to the desktop."
	return result
}
