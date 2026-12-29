package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Release builds inject this pinned Ed25519 public key through -ldflags.
// An empty or malformed key disables updates rather than trusting unsigned data.
var updatePublicKey string

const updateRepo = "https://github.com/NabuxAi/nabu-desktop-commander/releases/"
const updateManifest = updateRepo + "latest/download/ota-manifest.json"
const updateMaxBytes int64 = 512 << 20

// Only a 404 at the pinned manifest URL has this meaning. A missing package,
// expired metadata, invalid signature or network failure remains a hard error.
var errNoStableManifest = errors.New("No signed stable update manifest is available (HTTP 404). Keep this installation and check again after the publisher releases a signed update.")

type otaAsset struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}
type otaManifest struct {
	Version string              `json:"version"`
	Expires string              `json:"expires"`
	Assets  map[string]otaAsset `json:"assets"`
}
type otaEnvelope struct {
	Payload   string `json:"payload"`
	Signature string `json:"signature"`
}

func otaVersion(v string) ([3]int, error) {
	var out [3]int
	parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if len(parts) != 3 {
		return out, errors.New("invalid stable release version")
	}
	for i, p := range parts {
		n, e := strconv.Atoi(p)
		if e != nil || n < 0 || strconv.Itoa(n) != p {
			return out, errors.New("invalid release version")
		}
		out[i] = n
	}
	return out, nil
}
func otaNewer(next, current string) (bool, error) {
	a, e := otaVersion(next)
	if e != nil {
		return false, e
	}
	b, e := otaVersion(current)
	if e != nil {
		return false, e
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i], nil
		}
	}
	return false, nil
}
func otaVerify(data []byte, key ed25519.PublicKey, now time.Time) (otaManifest, error) {
	var m otaManifest
	var env otaEnvelope
	if len(key) != ed25519.PublicKeySize {
		return m, errors.New("OTA signing key is not configured")
	}
	if err := json.Unmarshal(data, &env); err != nil {
		return m, err
	}
	raw, err := base64.StdEncoding.DecodeString(env.Payload)
	if err != nil {
		return m, err
	}
	sig, err := base64.StdEncoding.DecodeString(env.Signature)
	if err != nil || !ed25519.Verify(key, raw, sig) {
		return m, errors.New("invalid OTA manifest signature")
	}
	if err = json.Unmarshal(raw, &m); err != nil {
		return m, err
	}
	if _, err = otaVersion(m.Version); err != nil {
		return m, err
	}
	until, err := time.Parse(time.RFC3339, m.Expires)
	if err != nil || !now.Before(until) {
		return m, errors.New("OTA manifest expired")
	}
	for _, a := range m.Assets {
		digest, e := hex.DecodeString(a.SHA256)
		if e != nil || len(digest) != 32 || a.Size <= 0 || a.Size > updateMaxBytes || a.Name == "" || strings.ContainsAny(a.Name, "/\\?#%") || a.Name == "." || a.Name == ".." {
			return m, errors.New("invalid signed asset")
		}
	}
	return m, nil
}
func otaHTTP() *http.Client {
	return &http.Client{Timeout: 5 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		h := r.URL.Hostname()
		if r.URL.Scheme != "https" || r.URL.User != nil || r.URL.Port() != "" || len(via) >= 8 || (h != "github.com" && h != "release-assets.githubusercontent.com" && h != "objects.githubusercontent.com") {
			return errors.New("untrusted release redirect")
		}
		return nil
	}}
}
func otaGet(ctx context.Context, c *http.Client, address string) (io.ReadCloser, error) {
	req, e := http.NewRequestWithContext(ctx, "GET", address, nil)
	if e != nil {
		return nil, e
	}
	res, e := c.Do(req)
	if e != nil {
		return nil, e
	}
	if res.StatusCode != 200 {
		res.Body.Close()
		if res.StatusCode == http.StatusNotFound && address == updateManifest {
			return nil, errNoStableManifest
		}
		return nil, fmt.Errorf("update server returned HTTP %d", res.StatusCode)
	}
	return res.Body, nil
}
func otaDownload(ctx context.Context, c *http.Client, m otaManifest, a otaAsset, dir string) (string, error) {
	body, e := otaGet(ctx, c, updateRepo+"download/v"+strings.TrimPrefix(m.Version, "v")+"/"+url.PathEscape(a.Name))
	if e != nil {
		return "", e
	}
	defer body.Close()
	return otaCache(body, a, dir)
}

func otaCache(body io.Reader, a otaAsset, dir string) (string, error) {
	if e := os.MkdirAll(dir, 0700); e != nil {
		return "", e
	}
	file, e := os.CreateTemp(dir, ".ota-*")
	if e != nil {
		return "", e
	}
	tmp := file.Name()
	defer os.Remove(tmp)
	defer file.Close()
	hash := sha256.New()
	n, e := io.Copy(io.MultiWriter(file, hash), io.LimitReader(body, a.Size+1))
	if e != nil {
		return "", e
	}
	expected, _ := hex.DecodeString(a.SHA256)
	if n != a.Size || !bytes.Equal(hash.Sum(nil), expected) {
		return "", errors.New("update size or checksum mismatch")
	}
	if e = file.Sync(); e != nil {
		return "", e
	}
	if e = file.Close(); e != nil {
		return "", e
	}
	target := filepath.Join(dir, a.Name)
	if e = os.Rename(tmp, target); e != nil {
		return "", e
	}
	return target, nil
}

type otaPackage struct {
	version, archive string
	manifest         []byte
}

func otaKey() (ed25519.PublicKey, error) {
	key, e := base64.StdEncoding.DecodeString(updatePublicKey)
	if e != nil || len(key) != ed25519.PublicKeySize {
		return nil, errors.New("OTA unavailable: this build has no trusted release signing key")
	}
	return ed25519.PublicKey(key), nil
}

// Manual and background updates share the same pinned origin, signature,
// platform selection, downgrade protection and size limits.
func otaCheck(ctx context.Context, c *http.Client, download bool) (*otaPackage, error) {
	key, e := otaKey()
	if e != nil {
		return nil, e
	}
	body, e := otaGet(ctx, c, updateManifest)
	if e != nil {
		return nil, e
	}
	data, e := io.ReadAll(io.LimitReader(body, 1<<20+1))
	body.Close()
	if e != nil {
		return nil, e
	}
	if len(data) > 1<<20 {
		return nil, errors.New("manifest too large")
	}
	m, e := otaVerify(data, key, time.Now())
	if e != nil {
		return nil, e
	}
	newer, e := otaNewer(m.Version, version)
	if e != nil || !newer {
		return nil, e
	}
	a, ok := m.Assets[runtime.GOOS+"-"+runtime.GOARCH]
	if !ok {
		return nil, errors.New("no signed package for this platform")
	}
	pkg := &otaPackage{version: m.Version, manifest: data}
	if !download {
		return pkg, nil
	}
	root, e := os.UserCacheDir()
	if e != nil {
		return nil, e
	}
	pkg.archive, e = otaDownload(ctx, c, m, a, filepath.Join(root, "NabuCommander", "updates", m.Version))
	if e != nil {
		return nil, e
	}
	return pkg, nil
}

// Verify the exact build offline with the key embedded in the packaged
// executable. This never installs anything or changes downgrade protection.
func otaVerifyLocal(dir string) error {
	return otaVerifyTargets(dir, []string{runtime.GOOS + "-" + runtime.GOARCH}, false)
}

func otaVerifyRelease(dir string) error {
	targets := []string{"darwin-amd64", "darwin-arm64", "linux-amd64", "linux-arm64", "windows-amd64", "windows-arm64"}
	return otaVerifyTargets(dir, targets, true)
}

func otaVerifyTargets(dir string, targets []string, exact bool) error {
	key, err := otaKey()
	if err != nil {
		return err
	}
	metadata := filepath.Join(dir, "ota-manifest.json")
	info, err := os.Lstat(metadata)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return errors.New("invalid local manifest")
	}
	raw, err := os.ReadFile(metadata)
	if err != nil {
		return err
	}
	m, err := otaVerify(raw, key, time.Now())
	if err != nil {
		return err
	}
	if m.Version != strings.TrimPrefix(version, "v") || (exact && len(m.Assets) != len(targets)) {
		return errors.New("local release target mismatch")
	}
	for _, id := range targets {
		a, ok := m.Assets[id]
		if !ok || a.Name != "nabu-commander-"+id+".zip" {
			return fmt.Errorf("local release target mismatch: %s", id)
		}
		archive := filepath.Join(dir, a.Name)
		info, err = os.Lstat(archive)
		if err != nil || !info.Mode().IsRegular() || info.Size() != a.Size {
			return fmt.Errorf("invalid local archive: %s", id)
		}
		digest, err := otaHashFile(archive)
		if err != nil || digest != a.SHA256 {
			return fmt.Errorf("local archive checksum mismatch: %s", id)
		}
	}
	return nil
}

// Offline diagnostics never load a profile or contact a release server. Use a
// digest of the public key bytes to compare a running build to its publisher.
type otaBuildInfo struct {
	Version        string `json:"version"`
	Platform       string `json:"platform"`
	Executable     string `json:"executable"`
	Manifest       string `json:"manifest"`
	Mode           string `json:"mode"`
	KeyFingerprint string `json:"public_key_sha256,omitempty"`
}

func otaBuildStatus() (otaBuildInfo, error) {
	exe, err := os.Executable()
	if err != nil {
		return otaBuildInfo{}, err
	}
	info := otaBuildInfo{Version: version, Platform: runtime.GOOS + "-" + runtime.GOARCH, Executable: exe, Manifest: updateManifest, Mode: "manual"}
	if updatePublicKey != "" {
		key, err := otaKey()
		if err != nil {
			return otaBuildInfo{}, err
		}
		digest := sha256.Sum256(key)
		info.Mode = "pinned"
		info.KeyFingerprint = hex.EncodeToString(digest[:])
	}
	return info, nil
}

type otaResult struct {
	State   string `json:"state"`
	Message string `json:"message"`
}

// The native UI acts on an explicit outcome, never on a translated sentence,
// an old cached file, or a successful exit alone.
func otaRun(ctx context.Context, c *http.Client, download, install, app bool) (otaResult, error) {
	pkg, err := checkAppSources(ctx, c, macDeliveryFolder(), "darwin-"+runtime.GOARCH, download || install || app)
	if err != nil {
		return otaResult{}, err
	}
	if pkg == nil {
		return otaResult{"current", "Already up to date: " + version}, nil
	}
	msg := fmt.Sprintf("Update available: %s → %s", version, pkg.version)
	if app {
		if runtime.GOOS != "darwin" {
			return otaResult{}, errors.New("requires a macOS app")
		}
		if err := otaApplyHere(pkg, true); err != nil {
			return otaResult{}, err
		}
		return otaResult{"installed", "Installed " + pkg.version + ". Previous version retained for recovery."}, nil
	}
	if install {
		logPath, err := otaLaunchInstaller(pkg.archive, pkg.manifest, "")
		if err != nil {
			return otaResult{}, err
		}
		return otaResult{"installer_started", msg + "\nVerified installer started. Close Commander and stop any running user agent. Installation log: " + logPath}, nil
	}
	if download {
		return otaResult{"downloaded", msg + "\nVerified package downloaded: " + pkg.archive}, nil
	}
	return otaResult{"available", msg}, nil
}

func update(args []string) error {
	return otaCommand(args, otaHTTP(), os.Stdout)
}

func otaCommand(args []string, c *http.Client, out io.Writer) error {
	f := flag.NewFlagSet("update", flag.ContinueOnError)
	verify := f.String("verify-local", "", "verify a local signed release without installing")
	release := f.String("verify-release", "", "verify this version's complete signed six-platform release offline")
	status := f.Bool("status", false, "show this build's local version, path, platform and signing key fingerprint as JSON")
	structured := f.Bool("json", false, "report an online update outcome as JSON")
	download := f.Bool("download", false, "download a verified update package for manual installation")
	install := f.Bool("install", false, "install the signed update after exiting Commander")
	app := f.Bool("apply-app", false, "apply to the idle native macOS app")
	if e := f.Parse(args); e != nil {
		return e
	}
	if f.NArg() != 0 {
		return errors.New("unexpected update argument")
	}
	offline := false
	f.Visit(func(option *flag.Flag) {
		if option.Name == "verify-local" || option.Name == "verify-release" {
			offline = true
		}
	})
	if offline {
		if f.NFlag() != 1 {
			return errors.New("offline verification cannot be combined with other options")
		}
		target := runtime.GOOS + "-" + runtime.GOARCH
		switch {
		case strings.TrimSpace(*verify) != "":
			if err := otaVerifyLocal(*verify); err != nil {
				return err
			}
		case strings.TrimSpace(*release) != "":
			if err := otaVerifyRelease(*release); err != nil {
				return err
			}
			target = "all six platforms"
		default:
			return errors.New("local release folder required")
		}
		_, err := fmt.Fprintln(out, "Verified signed release", version, target)
		return err
	}
	if *status {
		if f.NFlag() != 1 {
			return errors.New("offline status cannot be combined with other options")
		}
		info, err := otaBuildStatus()
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(info)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	result, err := otaRun(ctx, c, *download, *install, *app)
	if *structured {
		if err != nil {
			result = otaResult{"error", err.Error()}
			if errors.Is(err, errNoStableManifest) {
				result.State = "no_manifest"
			}
		}
		if writeErr := json.NewEncoder(out).Encode(result); writeErr != nil {
			return writeErr
		}
	} else if err == nil {
		_, err = fmt.Fprintln(out, result.Message)
	}
	return err
}
