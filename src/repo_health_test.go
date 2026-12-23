package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"os/exec"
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

func repoHealthRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", path))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// repoHealthGit runs git in the repository; the test is skipped in a copy without git.
func repoHealthGit(t *testing.T, args ...string) []string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", "..", "-c", "core.quotePath=false"}, args...)...).Output()
	if err != nil {
		t.Skipf("git %s: %v", args[0], err)
	}
	return strings.Split(strings.TrimRight(string(out), "\n"), "\n")
}

func TestVersionSingleSource(t *testing.T) {
	source := regexp.MustCompile(`(?m)^var version = "(\d+\.\d+\.\d+)"$`).FindStringSubmatch(repoHealthRead(t, "src/version.go"))
	if source == nil {
		t.Fatal("src/version.go has no plain version line; the release build and macos/build.sh read it")
	}
	for _, path := range []string{"README.md", "macos/README.md"} {
		title, _, _ := strings.Cut(repoHealthRead(t, path), "\n")
		if regexp.MustCompile(`\d+\.\d+`).MatchString(title) {
			t.Errorf("%s: a version in the title gets old: %s", path, title)
		}
	}
	if want := "<key>CFBundleShortVersionString</key><string>" + source[1] + "</string>"; !strings.Contains(repoHealthRead(t, "macos/Info.plist"), want) {
		t.Errorf("macos/Info.plist does not have version %s", source[1])
	}
	if m := regexp.MustCompile(`:-\d[\d.]*`).FindString(repoHealthRead(t, "macos/build.sh")); m != "" {
		t.Errorf("macos/build.sh has its own version: %s", m)
	}
}

// Routes that deploy/nginx.conf must not make public.
var repoHealthPrivateRoutes = []string{
	"/landing", // served as /
	"/v1/devices", "/v1/devices/{id}", "/v1/devices/{id}/pairing",
	"/v1/jobs", "/v1/jobs/{id}", "/v1/jobs/{id}/cancel",
	"/v1/pilot/tasks", "/v1/mcp/status",
}

// repoHealthLocation finds the location nginx picks for a path: an exact one, else the longest prefix.
func repoHealthLocation(conf, path string) (location, body string) {
	for _, m := range regexp.MustCompile(`(?m)^\s*location (=|\^~)? ?(/\S*) \{([^}]*)\}`).FindAllStringSubmatch(conf, -1) {
		if m[1] == "=" && m[2] == path {
			return m[2], m[3]
		}
		if m[1] != "=" && strings.HasPrefix(path, m[2]) && len(m[2]) > len(location) {
			location, body = m[2], m[3]
		}
	}
	return
}

func TestNginxWhitelistCoversRoutes(t *testing.T) {
	conf := repoHealthRead(t, "deploy/nginx.conf")
	routes := []string{ // of CONTRACTS R1 and R2; some are written by other packages
		"/v1/workspace/tokens", "/v1/workspace/tokens/{id}", "/v1/workspace/mcp/status",
		"/v1/agent/control/sync", "/v1/agent/control/frame/{job}", "/v1/agent/vision/{device}/v1/chat/completions",
		"/v1/workspace/control", "/v1/workspace/control/sessions", "/v1/workspace/control/tasks/{id}/frame", "/v1/workspace/transcribe",
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	literal := regexp.MustCompile(`HandleFunc\("(?:[A-Z]+ )?(/[^"]*)"`)
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		for _, m := range literal.FindAllStringSubmatch(repoHealthRead(t, "src/"+name), -1) {
			routes = append(routes, strings.ReplaceAll(m[1], "{$}", ""))
		}
	}
	if len(routes) < 50 {
		t.Fatalf("only %d routes found: the search is broken", len(routes))
	}
	for _, route := range routes {
		location, body := repoHealthLocation(conf, route)
		public := strings.Contains(body, "proxy_pass http://127.0.0.1:8791")
		if private := slices.Contains(repoHealthPrivateRoutes, route); private == public {
			t.Errorf("%s: public %v, private by the list %v (location %q)", route, public, private, location)
		}
	}
	if _, body := repoHealthLocation(conf, "/"); !strings.Contains(body, "8791/landing;") {
		t.Error("the public start page must be the landing page, not the console of the gateway")
	}
	if _, body := repoHealthLocation(conf, "/something-else"); !strings.Contains(body, "return 404;") {
		t.Error("an unknown path must be 404")
	}
	for _, want := range []string{"proxy_set_header X-Real-IP $remote_addr;", "real_ip_header X-Forwarded-For;"} {
		if !strings.Contains(conf, want) {
			t.Errorf("missing: %s", want)
		}
	}
	for _, want := range []string{"worker_connections 16384;", "worker_rlimit_nofile 32768;", "limit_conn visitor 200;", "client_body_timeout 15s;", `location ^~ /auth/nabu/ { error_log /dev/stderr crit;`} {
		if !strings.Contains(conf, want) {
			t.Errorf("one visitor could take the gateway down, or a sign-in code could reach the log; missing: %s", want)
		}
	}
	if script := repoHealthRead(t, "deploy/deploy.sh"); !regexp.MustCompile(`--tmpfs /tmp:\S*size=\d+m --memory \d+g`).MatchString(script) {
		t.Error("the container needs a size for /tmp and for its memory")
	}
	format := regexp.MustCompile(`log_format [^;]*;`).FindString(conf)
	for _, secret := range []string{"$http_authorization", "$request ", "$request_uri", "$args", "$query_string", "$http_cookie", "$request_body", "$http_referer"} {
		if format == "" || strings.Contains(format+" ", secret) {
			t.Errorf("the access log could hold a secret: %s in %q", secret, format)
		}
	}
	if !strings.Contains(repoHealthRead(t, "deploy/settings.env"), "\nNABU_CLOUD_MCP_MODE=public\n") {
		t.Error("deploy/settings.env must turn the public interface on")
	}
}

func TestLineEndingsLF(t *testing.T) {
	for _, line := range repoHealthGit(t, "ls-files", "--eol") {
		info, path, ok := strings.Cut(line, "\t")
		if !ok || strings.Contains(info, "attr/-text") {
			continue
		}
		if f := strings.Fields(info); strings.Contains(f[0], "crlf") || strings.Contains(f[0], "mixed") || strings.Contains(f[1], "crlf") || strings.Contains(f[1], "mixed") {
			t.Errorf("%s has CRLF lines (%s)", path, info)
		}
	}
}

func TestNoStrayArtifactsTracked(t *testing.T) {
	stray := regexp.MustCompile(`(?i)\.(exe|dll|apk|aab|ipa|keystore|jks|p12|pfx|p8|pem|key|mobileprovision|log|test|pyc)$` +
		`|(^|/)(\.env|agent\.json|state\.json|nabuauth-client-secret|node_modules|__pycache__|candidate|release)(/|$)`)
	for _, path := range repoHealthGit(t, "ls-files") {
		if stray.MatchString(path) {
			t.Errorf("%s must not be in the repository", path)
		}
	}
}
