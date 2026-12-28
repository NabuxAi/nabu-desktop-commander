package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func testOTAKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	original := updatePublicKey
	t.Cleanup(func() { updatePublicKey = original })
	updatePublicKey = base64.StdEncoding.EncodeToString(pub)
	return priv
}

func testOTAManifest(t *testing.T, priv ed25519.PrivateKey, m otaManifest) []byte {
	t.Helper()
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := json.Marshal(otaEnvelope{
		Payload:   base64.StdEncoding.EncodeToString(raw),
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, raw)),
	})
	if err != nil {
		t.Fatal(err)
	}
	return envelope
}

func TestOTACommandOfflineStatus(t *testing.T) {
	key := testOTAKey(t)
	digest := sha256.Sum256(key.Public().(ed25519.PublicKey))
	for _, mode := range []string{"pinned", "manual"} {
		if mode == "manual" {
			updatePublicKey = ""
		}
		var out bytes.Buffer
		// A nil client ensures an offline operation cannot make a request.
		if err := otaCommand([]string{"--status"}, nil, &out); err != nil {
			t.Fatal(err)
		}
		var info otaBuildInfo
		if err := json.Unmarshal(out.Bytes(), &info); err != nil {
			t.Fatal(err)
		}
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode != mode || info.Version != version || info.Platform != runtime.GOOS+"-"+runtime.GOARCH || info.Manifest != updateManifest || info.Executable != exe {
			t.Fatalf("unexpected status: %+v", info)
		}
		if mode == "pinned" && (info.KeyFingerprint != hex.EncodeToString(digest[:]) || strings.Contains(out.String(), updatePublicKey)) {
			t.Fatal("expected a public key fingerprint only")
		}
		if mode == "manual" && info.KeyFingerprint != "" {
			t.Fatal("manual build claimed a pin")
		}
	}
	for _, args := range [][]string{{"--status", "--install"}, {"--verify-release="}, {"--verify-release", "foo", "--download"}, {"--verify-release", "foo", "--verify-local", "bar"}} {
		if err := otaCommand(args, nil, io.Discard); err == nil {
			t.Fatalf("unsafe flags %v", args)
		}
	}
}

func TestOTACommandOutcomes(t *testing.T) {
	key := testOTAKey(t)
	id := runtime.GOOS + "-" + runtime.GOARCH
	name := "nabu-commander-" + id + ".zip"
	digest := sha256.Sum256([]byte("fixture"))
	m := otaManifest{
		Version: "9.9.9",
		Expires: time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
		Assets:  map[string]otaAsset{id: {Name: name, SHA256: hex.EncodeToString(digest[:]), Size: 7}},
	}
	response := http.StatusNotFound
	var data, archive []byte
	var calls []string
	client := &http.Client{Transport: updateTransport(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.String())
		code, body := response, data
		if r.URL.String() != updateManifest {
			code, body = http.StatusNotFound, nil
			if archive != nil {
				code, body = http.StatusOK, archive
			}
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
	})}
	assert := func(want string, requests int, options ...string) {
		t.Helper()
		calls = nil
		var out bytes.Buffer
		err := otaCommand(append([]string{"--json"}, options...), client, &out)
		if len(calls) != requests || calls[0] != updateManifest {
			t.Fatalf("unexpected requests %v", calls)
		}
		var result otaResult
		if e := json.Unmarshal(out.Bytes(), &result); e != nil {
			t.Fatal(e)
		}
		if result.State != want || result.Message == "" || (err != nil) != (want == "error" || want == "no_manifest") {
			t.Fatalf("expected %s, got %+v, err=%v", want, result, err)
		}
		if (want == "no_manifest") != errors.Is(err, errNoStableManifest) {
			t.Fatal("incorrect channel status")
		}
	}
	assert("no_manifest", 1)
	assert("no_manifest", 1, "--install")
	assert("no_manifest", 1, "--apply-app")
	response = http.StatusServiceUnavailable
	assert("error", 1)
	response = http.StatusOK
	data = []byte(`{"payload":"","signature":""}`)
	assert("error", 1)
	data = testOTAManifest(t, key, m)
	assert("available", 1)
	// A missing archive is a broken signed release, never an empty channel.
	assert("error", 2, "--download")
	if calls[1] != updateRepo+"download/v9.9.9/"+name {
		t.Fatalf("wrong package URL: %s", calls[1])
	}
	if runtime.GOOS == "linux" {
		root := t.TempDir()
		t.Setenv("XDG_CACHE_HOME", root)
		archive = []byte("fixture")
		assert("downloaded", 2, "--download")
		got, err := os.ReadFile(filepath.Join(root, "NabuCommander", "updates", m.Version, name))
		if err != nil || !bytes.Equal(got, archive) {
			t.Fatalf("bad cached archive: %v", err)
		}
		archive = []byte("corrupt")
		assert("error", 2, "--download")
	}
	m.Version = version
	data = testOTAManifest(t, key, m)
	assert("current", 1, "--download")
	m.Expires = time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	data = testOTAManifest(t, key, m)
	assert("error", 1)
}

func TestOTAVerifyCompleteRelease(t *testing.T) {
	key := testOTAKey(t)
	dir := t.TempDir()
	m := otaManifest{Version: strings.TrimPrefix(version, "v"), Expires: time.Now().Add(time.Hour).UTC().Format(time.RFC3339), Assets: map[string]otaAsset{}}
	write := func(name string, contents []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), contents, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, platform := range []string{"darwin", "linux", "windows"} {
		for _, arch := range []string{"amd64", "arm64"} {
			id := platform + "-" + arch
			name := "nabu-commander-" + id + ".zip"
			digest := sha256.Sum256([]byte(id))
			m.Assets[id] = otaAsset{Name: name, SHA256: hex.EncodeToString(digest[:]), Size: int64(len(id))}
			write(name, []byte(id))
		}
	}
	verify := func() error {
		t.Helper()
		write("ota-manifest.json", testOTAManifest(t, key, m))
		return otaCommand([]string{"--verify-release", dir}, nil, io.Discard)
	}
	if err := verify(); err != nil {
		t.Fatal(err)
	}
	id := "darwin-arm64"
	asset := m.Assets[id]
	write(asset.Name, []byte("darwin-arm65"))
	if err := verify(); err == nil || !strings.Contains(err.Error(), id) {
		t.Fatal("accepted a damaged archive", err)
	}
	write(asset.Name, []byte(id))
	delete(m.Assets, id)
	if err := verify(); err == nil {
		t.Fatal("accepted incomplete release")
	}
	m.Assets["unexpected"] = asset
	if err := verify(); err == nil {
		t.Fatal("accepted wrong architecture")
	}
}
