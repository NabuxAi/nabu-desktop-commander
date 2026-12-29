package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Only the bundled CLI consumes the Mac publisher's local delivery folder.
// Untrusted files are never executed from there. Copy and verify them first.
func macDeliveryFolder() string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if _, rel := otaInstallTarget(exe); rel == "" {
		return ""
	}
	home, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "NabuCommander", "Signed-Mac")
}

func macLocalPackage(dir, target string, download bool) (*otaPackage, error) {
	if dir == "" {
		return nil, nil
	}
	info, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil || !info.IsDir() {
		return nil, errors.New("invalid Signed-Mac directory")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	const name = "ota-manifest.json"
	info, err = root.Lstat(name)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return nil, errors.New("invalid Signed-Mac manifest")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	f.Close()
	if err != nil || len(data) > 1<<20 {
		return nil, errors.New("cannot read Signed-Mac manifest")
	}
	key, err := otaKey()
	if err != nil {
		return nil, err
	}
	m, err := otaVerify(data, key, time.Now())
	if err != nil {
		return nil, err
	}
	newer, err := otaNewer(m.Version, version)
	if err != nil || !newer {
		return nil, err
	}
	a, ok := m.Assets[target]
	if !ok || a.Name != "nabu-commander-"+target+".zip" {
		return nil, errors.New("no matching signed Mac archive")
	}
	info, err = root.Lstat(a.Name)
	if err != nil || !info.Mode().IsRegular() || info.Size() != a.Size {
		return nil, errors.New("missing or invalid Signed-Mac archive")
	}
	pkg := &otaPackage{version: m.Version, manifest: data}
	if !download {
		return pkg, nil
	}
	archive, err := root.Open(a.Name)
	if err != nil {
		return nil, err
	}
	defer archive.Close()
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	pkg.archive, err = otaCache(archive, a, filepath.Join(cache, "NabuCommander", "updates", m.Version))
	if err != nil {
		return nil, err
	}
	return pkg, nil
}

func checkAppSources(ctx context.Context, c *http.Client, dir, target string, download bool) (*otaPackage, error) {
	local, localErr := macLocalPackage(dir, target, download)
	if local != nil {
		return local, nil
	}
	// An invalid or stale local file must never disable the signed public channel.
	remote, err := otaCheck(ctx, c, download)
	if localErr != nil && remote == nil {
		return nil, errors.New("Signed-Mac: " + localErr.Error() + ". Review the local update folder.")
	}
	return remote, err
}

func confirmMacPublisher(info otaBuildInfo, want string) error {
	key, err := otaKey()
	if err != nil {
		return err
	}
	digest := sha256.Sum256(key)
	if info.Mode != "pinned" || info.KeyFingerprint != hex.EncodeToString(digest[:]) ||
		strings.TrimPrefix(info.Version, "v") != strings.TrimPrefix(want, "v") || info.Platform != "darwin-"+runtime.GOARCH {
		return errors.New("staged Mac package changed the trusted publisher, version or platform")
	}
	return nil
}
func probeMacPublisher(exe, want string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, exe, "update", "--status").Output()
	var info otaBuildInfo
	if err != nil || json.Unmarshal(raw, &info) != nil {
		return errors.New("could not verify staged Mac update settings")
	}
	return confirmMacPublisher(info, want)
}
