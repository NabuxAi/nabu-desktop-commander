"""Exercise Mac build mode selection without a network, credentials or Xcode."""
import base64
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]


class UpdateMode(unittest.TestCase):
    def build(self, key="", identity="-"):
        with tempfile.TemporaryDirectory() as tmp:
            base = Path(tmp)
            mac = base / "macos"
            mac.mkdir()
            (base / "src").mkdir()
            script = (ROOT / "macos/build.sh").read_text()
            # Stop before the HUD. Record the arguments to both compilers.
            script = script.split("# Pilot overlay helper", 1)[0]
            stubs = """
go() { printf 'GO %s\\n' "$*"; }
xcrun() { printf 'SWIFT %s\\n' "$*"; }
plutil() { :; }
"""
            (mac / "Info.plist").touch()
            test = mac / "test.sh"
            test.write_text(stubs + script.replace("/usr/libexec/PlistBuddy", "true"))
            return subprocess.run(["/bin/bash", str(test), str(base/"output folder")],
                text=True, capture_output=True, env=dict(PATH="/usr/bin:/bin", LC_ALL="C",
                SIGN_IDENTITY=identity, OTA_PUBLIC_KEY=key))

    def test_manual_preview(self):
        result = self.build()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("Manual updates only", result.stdout)
        self.assertIn("-D NABU_MANUAL_UPDATES", result.stdout)
        self.assertNotIn("-D NABU_PINNED_UPDATES", result.stdout)

    def test_public_key_reaches_both_compilers(self):
        for identity in ("-", "Developer ID Application: Test"):
            key = base64.b64encode(bytes(range(32))).decode("ascii")
            result = self.build(key, identity)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertIn("main.updatePublicKey=" + key, result.stdout)
            self.assertIn("-D NABU_PINNED_UPDATES", result.stdout)
            self.assertNotIn("OTA_PUBLIC_KEY=", (ROOT / "Build-Mac.command").read_text())

    def test_malformed_build_input_stops_before_compilation(self):
        for key in ("bad", "A"*43, "A"*42+"B=", "A"*43+"= -X main.version=5", "A"*44+"\n"):
            result = self.build(key)
            self.assertNotEqual(result.returncode, 0)
            self.assertNotIn("GO ", result.stdout)

    def test_distribution_requires_public_key(self):
        result = self.build(identity="Developer ID Application: Test")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("OTA_PUBLIC_KEY", result.stderr)

if __name__ == "__main__":
    unittest.main()
