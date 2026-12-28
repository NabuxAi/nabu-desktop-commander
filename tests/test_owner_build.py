"""Exercise publisher control flow in a private temporary folder, without a real keychain."""
from pathlib import Path
import os
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]


class PublisherTests(unittest.TestCase):
    def run_builder(self, problem="", apple=False):
        with tempfile.TemporaryDirectory() as tmp:
            work = Path(tmp).resolve()
            out = work / "My Downloads"
            out.mkdir()
            source = (ROOT / "macos/owner-build.sh").read_text()
            for name in ("codesign", "security", "spctl", "plutil", "ditto"):
                source = source.replace("/usr/bin/"+name, name).replace("/usr/sbin/"+name, name)
            shell = r'''
set -euo pipefail
identity=-
fail(){ echo "$1" >&2; exit 1; }
version=0.6.3
out="$PWD/My Downloads"
app="$out/Nabu Desktop Commander.app"
uname(){ echo arm64; }
security(){ echo "Developer ID Application: Example"; }
codesign(){ :; }
spctl(){ :; }
plutil(){ if [[ "$CASE" = rejected ]]; then echo Invalid; else echo Accepted; fi; }
xcrun(){
    if [[ "$1" = swiftc ]]; then
        cat > "${!#}" <<'SIGN'
#!/bin/bash
set -eu
if [[ "$1" = prepare ]]; then
    if [[ "$CASE" = denied ]]; then exit 2; fi
    echo TEST
else
    [[ "$OTA_PUBLIC_KEY" = TEST && "$2" = 0.6.3 && "$3" = arm64 ]] || exit 3
    echo "{}" > "$4/ota-manifest.json"
fi
SIGN
        chmod 700 "${!#}"
    else
        echo "$*" >> "$PWD/steps"
    fi
}
ditto(){
    if [[ "$1" = -c ]]; then echo fixture > "${!#}"; else
        mkdir -p "${!#}"
        cp -R "$app" "${!#}/"
    fi
}
mkdir -p "$app/Contents/MacOS"
cat > "$app/Contents/MacOS/nabu-commander" <<'CHECK'
#!/bin/bash
set -eu
if [[ "$1" = version ]]; then
    if [[ "$CASE" = wrong ]]; then echo 0.6.1; else echo 0.6.3; fi
    exit 0
fi
[[ "$1" = update && "$2" = --verify-local && -s "$3/ota-manifest.json" &&
   -s "$3/nabu-commander-darwin-arm64.zip" && "$CASE" != damaged ]]
CHECK
chmod 700 "$app/Contents/MacOS/nabu-commander"
'''
            env = dict(PATH="/usr/bin:/bin", TMPDIR=str(work), CASE=problem)
            if apple:
                env.update(SIGN_IDENTITY="Developer ID Application: Example", NOTARY_PROFILE="test")
            cmd = shell + "\n" + source + "\nprepare_owner_build\nsign_owner_archive\n"
            result = subprocess.run(["/bin/bash", "-c", cmd], cwd=work, env=env, capture_output=True, text=True)
            steps = (work/"steps").read_text() if (work/"steps").exists() else ""
            return result, (out/"Signed-Mac").is_dir(), steps

    def test_local_build_uses_no_apple_service(self):
        proc, ready, steps = self.run_builder()
        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertTrue(ready)
        self.assertEqual(steps, "")

    def test_local_failure_never_delivers_a_package(self):
        for reason in ("denied", "wrong", "damaged"):
            with self.subTest(reason=reason):
                proc, ready, _ = self.run_builder(reason)
                self.assertNotEqual(proc.returncode, 0)
                self.assertFalse(ready)

    def test_apple_path_checks_acceptance_before_stapling(self):
        failed, ready, steps = self.run_builder("rejected", True)
        self.assertNotEqual(failed.returncode, 0)
        self.assertFalse(ready)
        self.assertNotIn("stapler", steps)
        proc, ready, steps = self.run_builder(apple=True)
        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertTrue(ready)
        self.assertIn("stapler validate", steps)


if __name__ == "__main__":
    unittest.main()
