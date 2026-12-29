"""Test the bundled offline entry point without launching a real desktop action."""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]

class EmbeddedConsole(unittest.TestCase):
    def test_build_and_entry_points(self):
        build = (ROOT / "macos/build.sh").read_text()
        ui = (ROOT / "macos/NabuCommander.swift").read_text()
        for helper in ["NabuReview", "nabu-assist"]:
            self.assertIn(f'forAuxiliaryExecutable: "{helper}"', ui)
            self.assertIn(f'Contents/MacOS/{helper}', build)
        self.assertIn("install -m 755 Nabu-Offline.command", build)
        self.assertIn('withExtension: "command"', ui)
        self.assertGreaterEqual(ui.count("model.openOfflineConsole()"), 2)

    def test_offline_only_and_workspace_checks(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            bundle = root / "Nabu Desktop Commander.app" / "Contents"
            binary = bundle / "MacOS/nabu-assist"
            launcher = bundle / "Resources/Nabu-Offline.command"
            binary.parent.mkdir(parents=True)
            launcher.parent.mkdir()
            binary.write_text('#!/bin/bash\n[[ $# == 1 && $1 == --offline ]] || exit 8\necho offline\n')
            binary.chmod(0o700)
            script = (ROOT / "macos/Nabu-Offline.command").read_text()
            if os.uname().sysname == "Linux":
                script = script.replace("stat -f %Lp", "stat -c %a")
            launcher.write_text(script)
            def run():
                return subprocess.run(["/bin/bash", str(launcher)], env={"HOME": str(root)},
                                      capture_output=True, text=True, timeout=5)
            first = run()
            self.assertEqual((first.returncode, first.stdout), (0, "offline\n"), first.stderr)
            workspace = root / "NabuWorkspace"
            self.assertEqual(workspace.stat().st_mode & 0o777, 0o700)
            workspace.chmod(0o755)
            self.assertNotEqual(run().returncode, 0)
            self.assertEqual(workspace.stat().st_mode & 0o777, 0o755)
            workspace.rename(root / "original")
            workspace.symlink_to(root / "original")
            self.assertNotEqual(run().returncode, 0)

if __name__ == "__main__":
    unittest.main()
