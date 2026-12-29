"""Run the document capability checks on Linux or macOS."""
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]


class MacDocuments(unittest.TestCase):
    @unittest.skipUnless(sys.platform == "darwin" or shutil.which("swiftc"), "Swift compiler unavailable")
    def test_capabilities(self):
        compiler = ["xcrun", "swiftc"] if sys.platform == "darwin" else ["swiftc"]
        if sys.platform.startswith("linux") and not shutil.which("ld.gold") and shutil.which("ld.bfd"):
            compiler.append("-use-ld=bfd")
        with tempfile.TemporaryDirectory() as tmp:
            binary = Path(tmp) / "check-document-input"
            subprocess.run(compiler + ["-swift-version", "5", "-parse-as-library",
                           str(ROOT / "macos/DocumentInput.swift"), str(ROOT / "tests/DocumentInputTests.swift"),
                           "-o", str(binary)], check=True, timeout=180)
            subprocess.run([str(binary)], check=True, timeout=20)

    def test_shared_module_shipped(self):
        for file in ["Assist-Mac.command", "Install-Nabu-Offline.command", "macos/build.sh",
                     "scripts/package-assist.go", "Dockerfile.web", "Dockerfile.web.dockerignore"]:
            self.assertIn("DocumentInput.swift", (ROOT / file).read_text(), file)


if __name__ == "__main__":
    unittest.main()
