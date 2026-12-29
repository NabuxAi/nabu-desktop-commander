package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestMacSignedDelivery(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Mac offline feed")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	key := testOTAKey(t)
	const target = "darwin-arm64"
	dir := t.TempDir()
	name := "nabu-commander-" + target + ".zip"
	raw := []byte("example zip data")
	sum := sha256.Sum256(raw)
	m := otaManifest{Version: "9.9.9", Expires: time.Now().Add(time.Hour).Format(time.RFC3339), Assets: map[string]otaAsset{target: {Name: name, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(raw))}}}
	put := func(name string, b []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	manifest := func() { put("ota-manifest.json", testOTAManifest(t, key, m)) }
	if p, e := macLocalPackage(dir, target, true); p != nil || e != nil {
		t.Fatal("empty folder")
	}
	manifest()
	put(name, raw)
	p, e := checkAppSources(context.Background(), nil, dir, target, true)
	if e != nil || p == nil || p.version != m.Version || filepath.Dir(p.archive) == dir {
		t.Fatal(e)
	}
	cached, e := os.ReadFile(p.archive)
	if e != nil || !bytes.Equal(raw, cached) {
		t.Fatal("cache")
	}
	reject := func() {
		t.Helper()
		if p, e := macLocalPackage(dir, target, true); e == nil || p != nil {
			t.Fatal("accepted invalid local update")
		}
	}
	put(name, bytes.Repeat([]byte("x"), len(raw)))
	reject()
	put(name, raw)
	if p, e := macLocalPackage(dir, "darwin-amd64", true); p != nil || e == nil {
		t.Fatal("wrong CPU")
	}
	_, other, _ := ed25519.GenerateKey(nil)
	put("ota-manifest.json", testOTAManifest(t, other, m))
	reject()
	calls := 0
	c := &http.Client{Transport: updateTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(testOTAManifest(t, key, m))), Request: r}, nil
	})}
	m.Assets[runtime.GOOS+"-"+runtime.GOARCH] = m.Assets[target]
	if p, e := checkAppSources(context.Background(), c, dir, target, false); e != nil || p == nil || calls != 1 {
		t.Fatal("public fallback", e)
	}
	m.Expires = time.Now().Add(-time.Hour).Format(time.RFC3339)
	manifest()
	reject()
	m.Expires = time.Now().Add(time.Hour).Format(time.RFC3339)
	m.Version = version
	manifest()
	if p, e := macLocalPackage(dir, target, true); p != nil || e != nil {
		t.Fatal("reinstalled current version")
	}
	m.Version = "9.9.9"
	manifest()
	if os.Remove(filepath.Join(dir, name)) != nil || os.Symlink(p.archive, filepath.Join(dir, name)) != nil {
		t.Fatal("fixture")
	}
	reject()
}
func TestMacReplacementPublisher(t *testing.T) {
	k := testOTAKey(t)
	digest := sha256.Sum256(k.Public().(ed25519.PublicKey))
	info := otaBuildInfo{Mode: "pinned", KeyFingerprint: hex.EncodeToString(digest[:]), Platform: "darwin-" + runtime.GOARCH, Version: "1.0.0"}
	if confirmMacPublisher(info, "1.0.0") != nil {
		t.Fatal("correct key rejected")
	}
	for _, modify := range []func(*otaBuildInfo){
		func(x *otaBuildInfo) { x.Mode = "manual" }, func(x *otaBuildInfo) { x.KeyFingerprint = "other" },
		func(x *otaBuildInfo) { x.Version = "0.1.0" }, func(x *otaBuildInfo) { x.Platform = "linux-arm64" },
	} {
		copy := info
		modify(&copy)
		if confirmMacPublisher(copy, "1.0.0") == nil {
			t.Fatal("invalid staged update accepted")
		}
	}
}
