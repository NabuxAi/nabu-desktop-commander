package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Upstream paths that must stay out of ios/skydive. The reasons are in ios/skydive/UPSTREAM.md.
var droppedSkydivePaths = []string{
	".gitattributes", ".github", ".gitignore",
	"CHANGELOG.md", "CONTRIBUTING.md", "README.md", "project.yml",
	"Config",
	"Docs/Brand", "Docs/demo.md", "Docs/releasing.md",
	"Examples/CellUseDemo", "Examples/SharedBrand", "Examples/SkydiveActivity",
	"Patches/quick-launch.rs",
	"Scripts/bench-responsiveness.sh", "Scripts/build-glide-pairing.sh", "Scripts/build-macos.sh",
	"Scripts/configure-background-identifier.py", "Scripts/enable-quick-launch.py",
	"Scripts/package-unsigned.py", "Scripts/test-audio.sh", "Scripts/test-diagnostics.sh",
	"Scripts/test-glass.sh", "Scripts/test-glide.sh", "Scripts/test-launch-worker.sh",
	"Scripts/test-live.sh", "Scripts/test-login.sh", "Scripts/test-reconnect.sh",
	"Scripts/test-renderer.sh", "Scripts/verify-release.py",
	"Tests/LaunchWorker",
}

// Files of ios/skydive that may name the upstream client: they record the origin,
// or are kept byte for byte.
var skydiveNameAllowed = []string{
	"skydive/UPSTREAM.md", "skydive/UPSTREAM.sha256", "skydive/THIRD_PARTY_NOTICES.md",
	"skydive/Scripts/generate-probe-patch.py",
}

const skydiveModifiedNote = "Modified by NabuxAI, 2026: "

// The folder name in a path such as ../skydive/Scripts, but not in the upstream URL.
var skydiveFolder = regexp.MustCompile(`/skydive([^\w-]|$)`)

func TestVendoredSkydiveClean(t *testing.T) {
	const root = "../ios/skydive"
	if _, err := os.Stat(root); errors.Is(err, fs.ErrNotExist) {
		t.Skip("ios/skydive is not in this checkout")
	}

	for _, path := range droppedSkydivePaths {
		if _, err := os.Lstat(filepath.Join(root, path)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("ios/skydive/%s must not be vendored (stat: %v)", path, err)
		}
	}

	files := iosSourceFiles(t, "skydive")
	manifest, modified := readSkydiveManifest(t, filepath.Join(root, "UPSTREAM.sha256"))
	for _, path := range []string{"LICENSE", "NOTICE", "THIRD_PARTY_NOTICES.md", "Licenses/DeviceHub-MIT.txt"} {
		if manifest[path] == "" || modified[path] {
			t.Errorf("%s must be listed as an unmodified file in UPSTREAM.sha256", path)
		}
	}
	for path, want := range manifest {
		data, ok := files["skydive/"+path]
		if !ok {
			t.Errorf("ios/skydive/%s is in UPSTREAM.sha256 but missing", path)
			continue
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != want {
			t.Errorf("ios/skydive/%s differs from UPSTREAM.sha256; change it through scripts/vendor-skydive.sh", path)
		}
		if bytes.Contains(data, []byte(skydiveModifiedNote)) != modified[path] {
			t.Errorf("ios/skydive/%s: the note %q must be in modified files and only there", path, skydiveModifiedNote)
		}
	}
	for path := range files {
		name := strings.TrimPrefix(path, "skydive/")
		if manifest[name] == "" && name != "UPSTREAM.md" && name != "UPSTREAM.sha256" {
			t.Errorf("ios/%s is not in UPSTREAM.sha256", path)
		}
	}

	// Our adapter must not use the client's names either. It has to call the scripts and
	// templates in ios/skydive, so paths into that folder are not counted as a name.
	if _, err := os.Stat("../ios/phone-control"); err == nil {
		for path, data := range iosSourceFiles(t, "phone-control") {
			files[path] = skydiveFolder.ReplaceAll(data, []byte("$1"))
		}
	}
	for path, data := range files {
		if slices.Contains(skydiveNameAllowed, path) {
			continue
		}
		// The folder name ios/skydive records the origin; the names below it must be neutral.
		text := strings.ToLower(strings.TrimPrefix(path, "skydive/") + "\n" + string(data))
		for _, name := range []string{"openai", "chatgpt", "skydive", "glide"} {
			if strings.Contains(text, name) {
				t.Errorf("ios/%s contains %q", path, name)
			}
		}
	}
}

// iosSourceFiles returns the content of every file under ../ios/<folder>, keyed by its
// path relative to ../ios. Downloaded dependencies and build output are left out.
func iosSourceFiles(t *testing.T, folder string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	err := filepath.WalkDir(filepath.Join("../ios", folder), func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := entry.Name()
		if entry.IsDir() {
			if name == ".build" || name == ".swiftpm" || name == "__pycache__" || strings.HasSuffix(name, ".xcodeproj") {
				return filepath.SkipDir
			}
			return nil
		}
		if name == ".DS_Store" || name == "Package.resolved" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel("../ios", path)
		files[filepath.ToSlash(relative)] = data
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// readSkydiveManifest returns the expected SHA-256 of each file and which files differ from
// upstream. A modified file has a line "# upstream <id> <sha256>  <path>" above its own line.
func readSkydiveManifest(t *testing.T, path string) (sums map[string]string, modified map[string]bool) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sums, modified = map[string]string{}, map[string]bool{}
	changed := false
	lines := bufio.NewScanner(bytes.NewReader(data))
	for lines.Scan() {
		line := lines.Text()
		if strings.HasPrefix(line, "#") {
			changed = strings.HasPrefix(line, "# upstream ")
			continue
		}
		sum, name, ok := strings.Cut(line, "  ")
		if !ok || len(sum) != sha256.Size*2 {
			t.Fatalf("UPSTREAM.sha256: unexpected line %q", line)
		}
		sums[name], modified[name] = sum, changed
		changed = false
	}
	if len(sums) == 0 {
		t.Fatal("UPSTREAM.sha256 lists no files")
	}
	return sums, modified
}
