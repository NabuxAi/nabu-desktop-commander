package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type updateTransport func(*http.Request) (*http.Response, error)

func (fn updateTransport) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func TestAutoDefaultsAndOptOut(t *testing.T) {
	off := false
	for _, platform := range []string{"windows", "darwin"} {
		if !autoUpdateAllowed(newDesktopConfig(), false, platform, "") ||
			autoUpdateAllowed(Config{AutoUpdate: &off}, false, platform, "") ||
			autoUpdateAllowed(Config{}, true, platform, "") ||
			autoUpdateAllowed(Config{}, false, platform, "Contents/MacOS/nabu-commander") {
			t.Fatal(platform)
		}
	}
	if autoUpdateAllowed(Config{}, false, "linux", "") {
		t.Fatal("unexpected agent platform")
	}
	if otaApplyAndResume([]string{"relative", "", "a", "b", "config"}) == nil {
		t.Fatal("unsafe handoff")
	}
}

// End-to-end with a disposable key, an in-memory release server and an isolated target.
func TestAutoSignedUpgradeAndRevalidation(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Unix smoke fixture for the shared installer")
	}
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", root)
	pub, private, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	oldKey := updatePublicKey
	t.Cleanup(func() { updatePublicKey = oldKey })
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	platform := runtime.GOOS + "-" + runtime.GOARCH
	h := &zip.FileHeader{Name: "bin/nabu-commander-" + platform}
	h.SetMode(0700)
	f, e := z.CreateHeader(h)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = io.WriteString(f, "#!/bin/sh\nprintf '9.9.9\\n'\n"); e != nil {
		t.Fatal(e)
	}
	if e = z.Close(); e != nil {
		t.Fatal(e)
	}
	data := buf.Bytes()
	digest := sha256.Sum256(data)
	asset := otaAsset{Name: "nabu.zip", Size: int64(len(data)), SHA256: hex.EncodeToString(digest[:])}
	manifest := otaManifest{Version: "9.9.9", Expires: time.Now().Add(time.Hour).UTC().Format(time.RFC3339), Assets: map[string]otaAsset{platform: asset}}
	sign := func() []byte {
		raw, _ := json.Marshal(manifest)
		env, _ := json.Marshal(otaEnvelope{base64.StdEncoding.EncodeToString(raw), base64.StdEncoding.EncodeToString(ed25519.Sign(private, raw))})
		return env
	}
	calls := 0
	client := &http.Client{Transport: updateTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		payload := data
		switch r.URL.String() {
		case updateManifest:
			payload = sign()
		case updateRepo + "download/v9.9.9/nabu.zip":
		default:
			t.Fatal("unexpected origin", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(payload)), Request: r}, nil
	})}
	ctx := context.Background()
	updatePublicKey = ""
	if _, e = otaCheck(ctx, client, true); e == nil || calls != 0 {
		t.Fatal("unsigned build attempted update")
	}
	updatePublicKey = base64.StdEncoding.EncodeToString(pub)
	manifest.Version = version
	if p, e := otaCheck(ctx, client, true); e != nil || p != nil || calls != 1 {
		t.Fatal("reinstalled current version", e)
	}
	manifest.Version = "9.9.9"
	pkg, e := otaCheck(ctx, client, true)
	if e != nil || pkg == nil || calls != 3 {
		t.Fatal("download failed", e)
	}
	target := filepath.Join(root, "commander")
	self, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	if e = otaCopyExecutable(self, target); e != nil {
		t.Fatal(e)
	}
	meta := filepath.Join(root, "manifest.json")
	if e = os.WriteFile(meta, pkg.manifest, 0600); e != nil {
		t.Fatal(e)
	}
	args := []string{target, "", pkg.archive, meta}
	if e = os.WriteFile(pkg.archive, []byte("bad"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = otaApply(args); e == nil || !strings.Contains(e.Error(), "changed") {
		t.Fatal("changed download accepted", e)
	}
	if e = os.WriteFile(pkg.archive, data, 0600); e != nil {
		t.Fatal(e)
	}
	if e = otaApply(args); e != nil {
		t.Fatal(e)
	}
	if e = otaProbe(target, "9.9.9"); e != nil {
		t.Fatal(e)
	}
}
