package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestLocalMacPublisherVerification(t *testing.T) {
	dir := t.TempDir()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	originalKey, originalVersion := updatePublicKey, version
	t.Cleanup(func() { updatePublicKey, version = originalKey, originalVersion })
	updatePublicKey, version = base64.StdEncoding.EncodeToString(pub), "0.6.3"
	id := runtime.GOOS + "-" + runtime.GOARCH
	name := "nabu-commander-" + id + ".zip"
	archive := []byte("test release archive")
	digest := sha256.Sum256(archive)
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(name, archive)
	payload, err := json.Marshal(otaManifest{
		Version: version,
		Expires: time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
		Assets: map[string]otaAsset{id: {Name: name, SHA256: hex.EncodeToString(digest[:]), Size: int64(len(archive))}},
	})
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := json.Marshal(otaEnvelope{
		Payload:   base64.StdEncoding.EncodeToString(payload),
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(key, payload)),
	})
	if err != nil {
		t.Fatal(err)
	}
	write("ota-manifest.json", envelope)
	if err = update([]string{"--verify-local", dir}); err != nil {
		t.Fatal(err)
	}
	if err = update([]string{"--verify-local="}); err == nil || !strings.Contains(err.Error(), "folder required") {
		t.Fatal("empty offline path was not rejected")
	}
	for _, option := range []string{"--install", "--download", "--apply-app"} {
		if err = update([]string{option, "--verify-local", dir}); err == nil || !strings.Contains(err.Error(), "offline verification") {
			t.Fatalf("unsafe mixed flags %s: %v", option, err)
		}
	}
	version = "0.6.4"
	if err = otaVerifyLocal(dir); err == nil {
		t.Fatal("accepted another version")
	}
	version = "0.6.3"
	archive[0] ^= 1
	write(name, archive)
	if err = otaVerifyLocal(dir); err == nil {
		t.Fatal("accepted modified archive")
	}
	archive[0] ^= 1
	write(name, archive)
	updatePublicKey = ""
	if err = otaVerifyLocal(dir); err == nil {
		t.Fatal("accepted a package without a pinned key")
	}
}
