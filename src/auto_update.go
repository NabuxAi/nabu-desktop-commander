package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

func autoUpdateAllowed(cfg Config, panel bool, platform, relative string) bool {
	return !panel && (cfg.AutoUpdate == nil || *cfg.AutoUpdate) && relative == "" &&
		(platform == "windows" || platform == "darwin")
}

// Never restart an interactive panel session or a child of the native GUI.
// Those lifetimes and session grants belong to the parent application.
func agentUpdates(ctx context.Context, cfg Config, panel bool) <-chan *otaPackage {
	exe, e := os.Executable()
	if e != nil {
		return nil
	}
	exe, e = filepath.EvalSymlinks(exe)
	if e != nil {
		return nil
	}
	_, relative := otaInstallTarget(exe)
	if !autoUpdateAllowed(cfg, panel, runtime.GOOS, relative) {
		return nil
	}
	if _, e = otaKey(); e != nil {
		return nil
	}
	if _, e = otaVersion(version); e != nil {
		return nil
	}
	ready := make(chan *otaPackage)
	go func() {
		delay := 15 * time.Second
		for sleep(ctx, delay) {
			check, cancel := context.WithTimeout(ctx, 6*time.Minute)
			pkg, err := otaCheck(check, otaHTTP(), true)
			cancel()
			delay = time.Hour
			if errors.Is(err, errNoStableManifest) {
				// The publisher has not supplied a stable manifest. Do not
				// retry at the shorter interval for transient failures.
				continue
			}
			if err != nil {
				if ctx.Err() == nil {
					log.Printf("automatic update check: %v", err)
				}
				delay = 15 * time.Minute
				continue
			}
			if pkg != nil {
				select {
				case ready <- pkg:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return ready
}

// The macOS installer validates the entire signed app before selecting the
// native app or its standalone agent. It swaps only after a successful probe.
func otaApplyHere(pkg *otaPackage, app bool) error {
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	exe, e = filepath.EvalSymlinks(exe)
	if e != nil {
		return e
	}
	target, relative := otaInstallTarget(exe)
	if app != (relative != "") {
		return errors.New("wrong installation type")
	}
	dir, e := os.MkdirTemp(filepath.Dir(pkg.archive), ".apply-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	metadata := filepath.Join(dir, "manifest.json")
	if e = os.WriteFile(metadata, pkg.manifest, 0600); e != nil {
		return e
	}
	return otaApply([]string{target, relative, pkg.archive, metadata})
}

func otaRestartAgent(pkg *otaPackage, config string) error {
	cfg, e := filepath.Abs(config)
	if e != nil {
		return e
	}
	if runtime.GOOS == "windows" {
		// Windows may lock the running image. Reuse the existing signed installer.
		// A failed install must not turn into a tight restart loop.
		marker := pkg.archive + ".attempt"
		if info, err := os.Stat(marker); err == nil && time.Since(info.ModTime()) < time.Hour {
			return errors.New("recent update attempt")
		}
		if e = os.Remove(marker); e != nil && !os.IsNotExist(e) {
			return e
		}
		file, e := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		if e = file.Close(); e != nil {
			return e
		}
		_, err := otaLaunchInstaller(pkg.archive, pkg.manifest, cfg)
		return err
	}
	if runtime.GOOS != "darwin" {
		return errors.New("unsupported automatic update platform")
	}
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	if e = otaApplyHere(pkg, false); e != nil {
		return e
	}
	return resumeMacAgent(exe, cfg)
}

func otaApplyAndResume(args []string) error {
	if len(args) == 4 {
		if err := otaApply(args); err != nil {
			return err
		}
		fmt.Println("Installed verified package. Previous version retained at", otaBackupPath(args[0]))
		return nil
	}
	if runtime.GOOS != "windows" || len(args) != 5 || args[1] != "" || !filepath.IsAbs(args[0]) || !filepath.IsAbs(args[4]) {
		return errors.New("invalid update handoff")
	}
	self, e := os.Executable()
	if e != nil {
		return e
	}
	old, e := otaHashFile(self)
	if e != nil {
		return e
	}
	err := otaApply(args[:4])
	if err != nil {
		// A failed check can only resume an exact copy of the existing agent.
		actual, readErr := otaHashFile(args[0])
		if readErr != nil || actual != old {
			return err
		}
		fmt.Fprintln(os.Stderr, "Retaining previous agent:", err)
	}
	cmd := exec.Command(args[0], "agent", "--config", args[4])
	if e = cmd.Start(); e != nil {
		return e
	}
	return cmd.Process.Release()
}
