package main

import (
	"archive/zip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func otaHashFile(name string) (string, error) {
	f, e := os.Open(name)
	if e != nil {
		return "", e
	}
	defer f.Close()
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil {
		return "", e
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Extract only ordinary files and directories into a new private staging directory.
func otaExtract(archive, dir string) error {
	z, e := zip.OpenReader(archive)
	if e != nil {
		return e
	}
	defer z.Close()
	var total uint64
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		if name == "" || path.Clean(name) != name || name == ".." || strings.HasPrefix(name, "../") || strings.HasPrefix(name, "/") || strings.ContainsAny(name, "\\:") {
			return errors.New("unsafe package path")
		}
		if !f.FileInfo().IsDir() && !f.Mode().IsRegular() {
			return errors.New("unsupported package entry")
		}
		if f.UncompressedSize64 > uint64(updateMaxBytes) || total > uint64(updateMaxBytes)-f.UncompressedSize64 {
			return errors.New("package exceeds extraction limit")
		}
		total += f.UncompressedSize64
		dst := filepath.Join(dir, filepath.FromSlash(name))
		if f.FileInfo().IsDir() {
			if e = os.MkdirAll(dst, 0755); e != nil {
				return e
			}
			continue
		}
		if e = os.MkdirAll(filepath.Dir(dst), 0755); e != nil {
			return e
		}
		out, e := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600|f.Mode().Perm()&0111)
		if e != nil {
			return e
		}
		in, e := f.Open()
		if e != nil {
			out.Close()
			return e
		}
		n, e := io.Copy(out, io.LimitReader(in, int64(f.UncompressedSize64)+1))
		in.Close()
		ce := out.Close()
		if e != nil {
			return e
		}
		if ce != nil {
			return ce
		}
		if n != int64(f.UncompressedSize64) {
			return errors.New("unexpected extracted size")
		}
	}
	return nil
}
func otaProbe(exe, want string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, e := exec.CommandContext(ctx, exe, "version").Output()
	if e != nil {
		return fmt.Errorf("new binary failed version probe: %w", e)
	}
	if strings.TrimSpace(string(out)) != strings.TrimPrefix(want, "v") {
		return errors.New("new binary version mismatch")
	}
	return nil
}

// Swap in the same filesystem, retaining the previous version until the
// installed executable passes its smoke test. Never touch user configuration.
func otaSwap(target, staged, relative, want string) error {
	backup := target + ".nabu-previous-" + strings.TrimPrefix(version, "v")
	if _, e := os.Lstat(backup); !os.IsNotExist(e) {
		return errors.New("previous update backup exists; review it before updating")
	}
	if e := os.Rename(target, backup); e != nil {
		return fmt.Errorf("close Commander or stop its user service before updating: %w", e)
	}
	restore := func(cause error) error {
		if e := os.Rename(backup, target); e != nil {
			return fmt.Errorf("%v; rollback failed: %w (backup: %s)", cause, e, backup)
		}
		return cause
	}
	if e := os.Rename(staged, target); e != nil {
		return restore(e)
	}
	if e := otaProbe(filepath.Join(target, relative), want); e != nil {
		failed := target + ".nabu-failed-" + strings.TrimPrefix(want, "v")
		if _, stat := os.Lstat(failed); !os.IsNotExist(stat) {
			return fmt.Errorf("%v; failed-version path already exists (backup: %s)", e, backup)
		}
		if move := os.Rename(target, failed); move != nil {
			return fmt.Errorf("%v; could not move failed update: %w (backup: %s)", e, move, backup)
		}
		return restore(e)
	}
	fmt.Println("Installed", want, ". Previous version retained at", backup)
	return nil
}
func otaCopyExecutable(src, dst string) error {
	in, e := os.Open(src)
	if e != nil {
		return e
	}
	defer in.Close()
	out, e := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0700)
	if e != nil {
		return e
	}
	_, e = io.Copy(out, in)
	ce := out.Close()
	if e != nil {
		return e
	}
	return ce
}
func otaInstallTarget(exe string) (string, string) {
	if runtime.GOOS == "darwin" && strings.HasSuffix(exe, ".app/Contents/MacOS/nabu-commander") {
		return filepath.Dir(filepath.Dir(filepath.Dir(exe))), "Contents/MacOS/nabu-commander"
	}
	return exe, ""
}

// Launch a short-lived copy so Windows can replace the original executable
// after the update command exits. No elevation or background service is added.
func otaLaunchInstaller(archive string, manifest []byte, resumeConfig string) error {
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	exe, e = filepath.EvalSymlinks(exe)
	if e != nil {
		return e
	}
	target, relative := otaInstallTarget(exe)
	if resumeConfig != "" && (runtime.GOOS != "windows" || !filepath.IsAbs(resumeConfig)) {
		return errors.New("invalid agent restart")
	}
	if runtime.GOOS == "darwin" && relative == "" {
		return errors.New("install the verified macOS app package using Finder")
	}
	root, e := os.UserCacheDir()
	if e != nil {
		return e
	}
	dir, e := os.MkdirTemp(filepath.Join(root, "NabuCommander", "updates"), "apply-")
	if e != nil {
		return e
	}
	helper := filepath.Join(dir, "installer")
	if runtime.GOOS == "windows" {
		helper += ".exe"
	}
	if e = otaCopyExecutable(exe, helper); e != nil {
		return e
	}
	metadata := filepath.Join(dir, "manifest.json")
	if e = os.WriteFile(metadata, manifest, 0600); e != nil {
		return e
	}
	args := []string{"update-apply", target, relative, archive, metadata}
	if resumeConfig != "" {
		args = append(args, resumeConfig)
	}
	cmd := exec.Command(helper, args...)
	logFile, e := os.OpenFile(filepath.Join(dir, "install.log"), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	defer logFile.Close()
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if e = cmd.Start(); e != nil {
		return e
	}
	if resumeConfig != "" {
		return cmd.Process.Release()
	}
	fmt.Println("Verified installer started. Close Commander and stop any running user agent. Installation log:", logFile.Name())
	return cmd.Process.Release()
}
func otaApply(args []string) error {
	if len(args) != 4 {
		return errors.New("invalid installer arguments")
	}
	target, relative, archive, metadata := args[0], args[1], args[2], args[3]
	if !filepath.IsAbs(target) || !filepath.IsAbs(archive) || !filepath.IsAbs(metadata) {
		return errors.New("installer paths must be absolute")
	}
	if relative != "" && (runtime.GOOS != "darwin" || relative != "Contents/MacOS/nabu-commander" || !strings.HasSuffix(target, ".app")) {
		return errors.New("invalid application target")
	}
	// Confirm the target is the exact binary from which the helper was copied.
	self, e := os.Executable()
	if e != nil {
		return e
	}
	h, e := otaHashFile(self)
	if e != nil {
		return e
	}
	old := filepath.Join(target, relative)
	oldHash, e := otaHashFile(old)
	if e != nil || oldHash != h {
		return errors.New("original executable changed")
	}
	key, e := base64.StdEncoding.DecodeString(updatePublicKey)
	if e != nil {
		return e
	}
	raw, e := os.ReadFile(metadata)
	if e != nil {
		return e
	}
	m, e := otaVerify(raw, ed25519.PublicKey(key), time.Now())
	if e != nil {
		return e
	}
	newer, e := otaNewer(m.Version, version)
	if e != nil {
		return e
	}
	if !newer {
		return errors.New("not a newer version")
	}
	a, ok := m.Assets[runtime.GOOS+"-"+runtime.GOARCH]
	if !ok {
		return errors.New("no package")
	}
	info, e := os.Stat(archive)
	if e != nil {
		return e
	}
	digest, e := otaHashFile(archive)
	if e != nil || info.Size() != a.Size || digest != a.SHA256 {
		return errors.New("package changed after download")
	}
	dir, e := os.MkdirTemp(filepath.Dir(target), ".nabu-update-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	// Copy to the private staging directory and verify again before extraction.
	local := filepath.Join(dir, "package.zip")
	if e = otaCopyExecutable(archive, local); e != nil {
		return e
	}
	digest, e = otaHashFile(local)
	if e != nil || digest != a.SHA256 {
		return errors.New("staged package checksum mismatch")
	}
	extracted := filepath.Join(dir, "files")
	if e = os.Mkdir(extracted, 0700); e != nil {
		return e
	}
	if e = otaExtract(local, extracted); e != nil {
		return e
	}
	staged := filepath.Join(extracted, "bin", "nabu-commander-"+runtime.GOOS+"-"+runtime.GOARCH)
	if runtime.GOOS == "windows" {
		staged += ".exe"
	}
	if runtime.GOOS == "darwin" {
		staged = filepath.Join(extracted, "Nabu Desktop Commander.app")
		if out, err := exec.Command("/usr/bin/codesign", "--verify", "--deep", "--strict", staged).CombinedOutput(); err != nil {
			return fmt.Errorf("macOS code signature failed: %s", out)
		}
		if relative == "" {
			staged = filepath.Join(staged, "Contents", "MacOS", "nabu-commander")
		}
	}
	if e = otaProbe(filepath.Join(staged, relative), m.Version); e != nil {
		return e
	}
	// Allow the foreground update process or app to quit before swapping.
	time.Sleep(3 * time.Second)
	oldHash, e = otaHashFile(old)
	if e != nil || oldHash != h {
		return errors.New("original executable changed during staging")
	}
	return otaSwap(target, staged, relative, m.Version)
}
