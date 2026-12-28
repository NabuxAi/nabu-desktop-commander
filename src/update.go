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
			return nil, errors.New("no signed update manifest is available on the stable release channel (HTTP 404)")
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
	if e = os.MkdirAll(dir, 0700); e != nil {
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
	id := runtime.GOOS + "-" + runtime.GOARCH
	a, ok := m.Assets[id]
	if !ok || m.Version != strings.TrimPrefix(version, "v") || a.Name != "nabu-commander-"+id+".zip" {
		return errors.New("local release target mismatch")
	}
	archive := filepath.Join(dir, a.Name)
	info, err = os.Lstat(archive)
	if err != nil || !info.Mode().IsRegular() || info.Size() != a.Size {
		return errors.New("invalid local archive")
	}
	digest, err := otaHashFile(archive)
	if err != nil || digest != a.SHA256 {
		return errors.New("local archive checksum mismatch")
	}
	fmt.Println("Verified signed release", m.Version, id)
	return nil
}

func update(args []string) error {
	f := flag.NewFlagSet("update", flag.ContinueOnError)
	verify := f.String("verify-local", "", "verify a local signed release without installing")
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
		if option.Name == "verify-local" {
			offline = true
		}
	})
	if offline {
		if strings.TrimSpace(*verify) == "" {
			return errors.New("local release folder required")
		}
		if *download || *install || *app {
			return errors.New("offline verification cannot install or download")
		}
		return otaVerifyLocal(*verify)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	pkg, e := otaCheck(ctx, otaHTTP(), *download || *install || *app)
	if e != nil {
		return e
	}
	if pkg == nil {
		fmt.Println("Already up to date:", version)
		return nil
	}
	fmt.Printf("Update available: %s → %s\n", version, pkg.version)
	if *app {
		if runtime.GOOS != "darwin" {
			return errors.New("requires a macOS app")
		}
		return otaApplyHere(pkg, true)
	}
	if *install {
		return otaLaunchInstaller(pkg.archive, pkg.manifest, "")
	}
	if *download {
		fmt.Println("Verified package downloaded:", pkg.archive)
	}
	return nil
}
