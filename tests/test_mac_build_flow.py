"""Run the real Mac build controller in temporary homes without calling Apple APIs."""
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "macos"))
import prepare_pilot


class MacBuildController(unittest.TestCase):
    def run_build(self, mode="--preview", problem=""):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        home = Path(tmp.name).resolve()
        root = home / "Source Archive"
        for sub in ("src", "ink", "macos", "helpers", "tests"):
            (root/sub).mkdir(parents=True, exist_ok=True)
        canonical = home / "private" / "var" / "folder name"
        canonical.mkdir(parents=True)
        (home/"var").symlink_to(home/"private/var", target_is_directory=True)
        script = (ROOT / "Build-Mac.command").read_text()
        version = re.search(r"^version=([.0-9]+)$", script, re.M).group(1)
        script = script.replace("/opt/homebrew/bin:/usr/local/go/bin:/usr/local/bin", "$PWD/helpers")
        # Never detect or launch the developer's actual /Applications copy.
        script = script.replace('"/Applications/Nabu Desktop Commander.app"', '"$HOME/Mock Applications/Nabu Desktop Commander.app"')
        if problem == "installed":
            (home / "Mock Applications" / "Nabu Desktop Commander.app").mkdir(parents=True)
        for name in ("open", "osascript", "plutil", "codesign"):
            script = script.replace("/usr/bin/"+name, name)
        (root/"Build-Mac.command").write_text(script)
        def tool(name, body):
            target = root/"helpers"/name
            target.write_text("#!/bin/bash\nset -eu\n"+body+"\n")
            target.chmod(0o700)
        tool("id", "echo 501")
        tool("uname", "echo Darwin")
        tool("xcrun", ":")
        tool("go", '[[ "$1" != version ]] || echo "go version go1.25"\n[[ "$PROBLEM" != go || "$1" != test ]]')
        tool("codesign", '[[ "$PROBLEM" != signature ]]')
        tool("plutil", 'echo "$VERSION"')
        tool("osascript", 'echo "$*" >> "$HOME/dialogs"\necho Later')
        tool("open", 'echo "$1" > "$HOME/opened"')
        tool("python3.12", r'''
[[ "$TMPDIR" == "$HOME/private/var/folder name" ]]
if [[ "$*" == *macos/upgrade.py* ]]; then
    [[ -z "${NABU_MAC_ARCH:-}" ]]
    if [[ "$*" == *--install* ]]; then
        [[ "$*" == *--expected* && "${OTA_PUBLIC_KEY:-}" == "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=" ]]
        echo "local-upgrade" > "$HOME/upgrade"
        if [[ "$*" == *--enable-auto* ]]; then echo yes > "$HOME/enabled"; fi
    elif [[ "$PROBLEM" == manual ]]; then
        printf '%064d:\n' 0
    else
        printf '%064d:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\n' 0
    fi
fi
if [[ "$*" == *prepare_pilot.py* ]]; then
    [[ "$PROBLEM" != pilot ]] || { echo "Chrome failed" >&2; exit 1; }
    mkdir -p "${!#}/Pilot"
fi
''')
        (root/"macos/build.sh").write_text(r'''
set -eu
mkdir -p "$1/Nabu Desktop Commander.app/Contents/MacOS"
exe="$1/Nabu Desktop Commander.app/Contents/MacOS/nabu-commander"
printf '%s\n' '#!/bin/bash' 'echo "$VERSION"' > "$exe"
chmod 700 "$exe"
''')
        (root/"macos/owner-build.sh").write_text(r'''
prepare_owner_build() {
    tools=$(mktemp -d)
    [[ "$PROBLEM" != keychain ]] || fail "Keychain error"
    echo created > "$HOME/publisher"
    export OTA_PUBLIC_KEY="AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
}
sign_owner_archive() { mkdir "$out/Signed-Mac"; }
''')
        (root/"macos/make-local-dmg.sh").write_text('test "$PROBLEM" != dmg || exit 1\ntouch "$2"\n')
        log = home/"output"
        env = dict(HOME=str(home), PATH="/usr/bin:/bin", TMPDIR=str(home/"var/folder name"),
                   RUNNER_TEMP=str(home), GITHUB_OUTPUT=str(log), VERSION=version, PROBLEM=problem,
                   NABU_MAC_ARCH="amd64", OTA_PUBLIC_KEY="ignore-this-environment-pin")
        proc = subprocess.run(["/bin/bash", str(root/"Build-Mac.command"), mode],
                              env=env, capture_output=True, text=True, timeout=15)
        parent = home if mode == "--ci" else home/"Downloads"
        out, = parent.glob("Nabu-Mac-"+version+".*")
        self.assertIn(version, proc.stdout)
        self.assertTrue((out/"build.log").exists(), proc.stderr)
        return proc, out, home

    def test_versioned_entry_rejects_an_old_or_missing_builder(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp) / "Downloads" / "Nabu Commander"
            root.mkdir(parents=True)
            start = root/"Start-Nabu-0.6.5.command"
            start.write_text((ROOT/start.name).read_text())
            build = root/"Build-Mac.command"
            def start_here():
                return subprocess.run(["/bin/bash", str(start)], cwd=tmp, capture_output=True, text=True)
            self.assertNotEqual(start_here().returncode, 0)
            build.write_text('version=0.6.2\necho "WRONG BUILDER"\n')
            stale = start_here()
            self.assertNotEqual(stale.returncode, 0)
            self.assertNotIn("WRONG BUILDER", stale.stdout)
            actual = re.search(r"^version=[.0-9]+$", (ROOT/build.name).read_text(), re.M).group()
            build.write_text(actual+'\necho "$1"\n')
            result = start_here()
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(result.stdout.strip(), "--owner-sign")

    def test_upgrade_uses_preserved_pin_without_publisher_or_dmg(self):
        proc, out, home = self.run_build("--upgrade", "installed")
        self.assertEqual(proc.returncode, 0, proc.stderr + proc.stdout)
        self.assertEqual((home / "upgrade").read_text().strip(), "local-upgrade")
        self.assertFalse((out / "Signed-Mac").exists())
        self.assertFalse((home / "opened").exists())
        self.assertFalse(list(out.glob("*.dmg")))

    def test_auto_upgrade_preserves_key_or_enrolls_after_review(self):
        for case in ("installed", "manual"):
            proc, out, home = self.run_build("--upgrade-auto", case)
            self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
            self.assertTrue((home/"enabled").exists())
            self.assertEqual((home/"publisher").exists(), case == "manual")
            self.assertEqual((home/"dialogs").exists(), case == "manual")

    def test_preview_never_offers_overwrite_of_existing_app(self):
        proc, out, home = self.run_build("--preview", "installed")
        self.assertEqual(proc.returncode, 0, proc.stderr + proc.stdout)
        self.assertIn("Upgrade-Mac.command", proc.stdout)
        self.assertFalse((home / "opened").exists())

    def test_signed_happy_path(self):
        proc, out, home = self.run_build("--owner-sign")
        self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
        self.assertTrue((out/"Signed-Mac").is_dir())
        self.assertTrue((out/"Pilot").is_dir())
        self.assertTrue(Path((home/"opened").read_text().strip()).is_file())

    def test_chrome_failure_delivers_only_the_checked_local_dmg(self):
        proc, out, home = self.run_build("--owner-sign", "pilot")
        self.assertEqual(proc.returncode, 2, proc.stdout + proc.stderr)
        self.assertTrue(Path((home/"opened").read_text().strip()).is_file())
        self.assertFalse((out/"Signed-Mac").exists())
        self.assertFalse((out/"Pilot").exists())
        self.assertIn("Commander only", (home/"dialogs").read_text())
        self.assertIn("Chrome failed", (out/"pilot-checks.log").read_text())

    def test_critical_failures_never_launch_finder(self):
        for problem in ("go","keychain","signature","dmg"):
            with self.subTest(problem=problem):
                proc, out, home = self.run_build("--owner-sign",problem)
                self.assertNotEqual(proc.returncode,0)
                self.assertFalse((home/"opened").exists())
                self.assertIn("Stopped while", (out/"build.log").read_text())

    def test_ci_cannot_pass_a_partial_build(self):
        failed, out, home = self.run_build("--ci", "pilot")
        self.assertNotEqual(failed.returncode, 0)
        self.assertFalse((home/"output").exists())
        self.assertFalse((home/"opened").exists())
        good, out, home = self.run_build("--ci")
        self.assertEqual(good.returncode,0,good.stdout + good.stderr)
        self.assertIn(str(out), (home/"output").read_text())
        self.assertFalse((home/"opened").exists())


class PilotPackage(unittest.TestCase):
    def test_host_timeout_leaves_no_installable_pilot(self):
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp)
            def package(*args, **kwargs):
                stage = Path(args[0][-1])
                (stage/prepare_pilot.chrome.ZIP_NAME).write_bytes(b"fake")
            with patch.object(prepare_pilot, "run_checks"), \
                 patch.object(prepare_pilot.subprocess, "run", side_effect=package), \
                 patch.object(prepare_pilot, "smoke_test", side_effect=subprocess.TimeoutExpired("host", 12)), \
                 self.assertRaises(subprocess.TimeoutExpired):
                prepare_pilot.prepare(out)
            self.assertEqual(list(out.iterdir()), [])

    def test_final_zip_and_real_python_host_protocol(self):
        # A small stand-in for the Go exec wrapper. Use the production ZIP builder
        # and the Python native messaging implementation from the archive.
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp).resolve()
            binary = out/"tools"
            binary.mkdir()
            go = binary/"go"
            go.write_text(r'''#!/bin/bash
set -eu
while [[ "$1" != -o ]]; do shift; done
cat > "$2" <<'HOST'
#!/bin/bash
set -eu
cd "$(dirname "$0")/.."
exec .venv/bin/python -E -s -u chrome_link.py --native
HOST
chmod 700 "$2"
''')
            go.chmod(0o700)
            with patch.dict(os.environ, PATH=str(binary)+os.pathsep+os.environ["PATH"]), \
                    patch.object(prepare_pilot, "run_checks"):
                prepare_pilot.prepare(out)
            self.assertTrue((out/"Pilot"/prepare_pilot.chrome.ZIP_NAME).is_file())
            self.assertTrue((out/"Pilot/SHA256SUMS").is_file())
            self.assertFalse(any(out.glob(".pilot-*")))
            self.assertFalse((out/".nabu-pilot-chrome").exists())


if __name__ == "__main__":
    unittest.main()
