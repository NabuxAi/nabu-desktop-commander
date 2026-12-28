"""Exercise the release controller without using real credentials or Apple services."""
import base64
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import plistlib
import subprocess
import tempfile
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("publisher", ROOT / "scripts/prepare-stable-mac.py")
publisher = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(publisher)
TEST_PIN = base64.b64encode(bytes(range(32))).decode()
FINGERPRINT = hashlib.sha256(bytes(range(32))).hexdigest()
VERSION = plistlib.loads((ROOT / "macos/Info.plist").read_bytes())["CFBundleShortVersionString"]


class StablePublisher(unittest.TestCase):
    def test_architecture_passes_to_go_and_swift(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "src").mkdir()
            mac = root / "macos"
            mac.mkdir()
            script = (ROOT / "macos/build.sh").read_text().split('mkdir -p "$app/Contents/Resources"', 1)[0]
            (mac / "Info.plist").touch()
            stubs = """
go() { echo "$GOOS-$GOARCH"; }
xcrun() { echo "$@"; }
plutil() { :; }
"""
            (mac / "test.sh").write_text(stubs + script.replace("/usr/libexec/PlistBuddy", "true"))
            for arch, cpu in (("arm64", "arm64"), ("amd64", "x86_64"), ("other", "")):
                result = subprocess.run(["/bin/bash", mac / "test.sh"], capture_output=True, text=True,
                                        env={"PATH": "/usr/bin:/bin", "NABU_MAC_ARCH": arch})
                if not cpu:
                    self.assertNotEqual(result.returncode, 0)
                    continue
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertIn("darwin-" + arch, result.stdout)
                self.assertEqual(result.stdout.count(cpu + "-apple-macos13.0"), 2)

    def test_require_the_existing_public_pin(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(Path, "home", return_value=Path(tmp)), \
                patch.dict(os.environ, OTA_PUBLIC_KEY=TEST_PIN):
            saved = Path(tmp) / "Library/Application Support/NabuCommander/Publisher/mac-ota-public.txt"
            with self.assertRaises(ValueError):
                publisher.publisher_pin()
            saved.parent.mkdir(parents=True)
            saved.write_text("different")
            with self.assertRaises(ValueError):
                publisher.publisher_pin()
            saved.write_text(TEST_PIN)
            self.assertEqual(publisher.publisher_pin(), (TEST_PIN, FINGERPRINT))

    def test_all_six_or_no_output(self):
        for failure in ("key", "notary", "verification", ""):
            with self.subTest(failure=failure), tempfile.TemporaryDirectory() as tmp:
                destination = Path(tmp) / "stable"
                verified = []

                def stub(*cmd, **settings):
                    exe = Path(cmd[0]).name
                    if cmd[1] == "macos/build.sh":
                        contents = cmd[2] / publisher.APP / "Contents"
                        contents.mkdir(parents=True)
                        (contents / "Info.plist").write_bytes((ROOT / "macos/Info.plist").read_bytes())
                    if cmd[1] == "build":
                        Path(cmd[-2]).write_bytes(b"test")
                    if cmd[1] == "notarytool":
                        return json.dumps({"status": "Rejected" if failure == "notary" else "Accepted"})
                    if exe == "ditto" and cmd[1] == "-c":
                        cmd[-1].write_bytes(b"mac")
                    if exe == "owner-signer":
                        self.assertEqual(cmd[1:4], ("sign-release", VERSION, "all"))
                        self.assertEqual(len(list(cmd[-1].glob("*.zip"))), 6)
                        (cmd[-1] / "ota-manifest.json").write_bytes(b"fixture")
                    if exe == "nabu-commander":
                        if cmd[2] == "--verify-release":
                            verified.append(cmd[0])
                            if failure == "verification":
                                raise ValueError("fixture verification failed")
                            return
                        arch = "amd64" if "amd64" in cmd[0].parts else "arm64"
                        return json.dumps(dict(platform="darwin-" + arch, version=VERSION, mode="pinned",
                                               public_key_sha256="wrong" if failure == "key" else FINGERPRINT))

                with patch.object(publisher.sys, "platform", "darwin"), \
                        patch.object(publisher.platform, "machine", return_value="arm64"), \
                        patch.object(publisher.os, "getuid", return_value=501, create=True), \
                        patch.object(publisher, "publisher_pin", return_value=(TEST_PIN, FINGERPRINT)), \
                        patch.dict(os.environ, SIGN_IDENTITY="Developer ID Application: Test", NOTARY_PROFILE="test"), \
                        patch.object(publisher, "run", side_effect=stub):
                    if failure:
                        with self.assertRaises(ValueError):
                            publisher.prepare(destination)
                        self.assertFalse(destination.exists())
                    else:
                        publisher.prepare(destination)
                        self.assertEqual(len(verified), 2)
                        self.assertEqual(len(list(destination.iterdir())), 7)


if __name__ == "__main__":
    unittest.main()
