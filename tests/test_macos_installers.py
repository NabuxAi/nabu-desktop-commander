"""Exercise Finder launch guards with isolated files and no macOS services."""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]


class MacInstallerTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.scripts = self.root / "installers"
        self.scripts.mkdir()
        self.login = self.root / "Library/LaunchAgents/com.nabuxai.desktop-commander.plist"
        self.login.parent.mkdir(parents=True)
        self.login.write_text("original login item")
        self.trace = self.root / "trace"

    def simulate(self, name, choice="", code=0):
        original = ROOT / "installers" / (name + "-macos.command")
        source = original.read_text()
        # All commands with host effects are replaced or restricted to this temporary HOME.
        stub = """
dialog() {
    printf '%s\\n' "$*" >> "$HOME/trace"
    printf '%s\\n' "$ANSWER"
    return "$DIALOG_CODE"
}
launchctl() { printf '%s\\n' "launchctl $*" >> "$HOME/trace"; }
"""
        script = self.scripts / original.name
        script.write_text(stub + source.replace("/usr/bin/osascript", "dialog")
                                  .replace("/usr/libexec/PlistBuddy", "false"))
        return subprocess.run(["/bin/bash", str(script)], cwd=self.root, check=False,
                              env=dict(HOME=str(self.root), PATH="/usr/bin:/bin",
                                       ANSWER=choice, DIALOG_CODE=str(code)))

    def test_cancel_unexpected_reply_or_dialog_failure_preserves_login(self):
        for answer, code in (("Cancel", 0), ("", 0), ("Stop and remove", 1), ("other", 0)):
            with self.subTest(answer=answer, code=code):
                self.assertEqual(self.simulate("uninstall", answer, code).returncode, 0)
                self.assertEqual(self.login.read_text(), "original login item")
                trace = self.trace.read_text()
                self.assertIn('default button "Cancel"', trace)
                self.assertNotIn("launchctl bootout", trace)

    def test_explicit_confirmation_in_temporary_home(self):
        self.assertEqual(self.simulate("uninstall", "Stop and remove").returncode, 0)
        self.assertFalse(self.login.exists())
        self.assertEqual(self.trace.read_text().count("launchctl bootout"), 1)

    def test_source_checkout_shows_build_instructions_before_enrollment(self):
        (self.root / "Build-Mac.command").touch()
        self.assertEqual(self.simulate("install").returncode, 1)
        self.assertIn("Build-Mac.command", self.trace.read_text())
        self.assertNotIn("choose file", self.trace.read_text())
        self.assertEqual(self.login.read_text(), "original login item")

    def test_incomplete_package_reports_missing_agent(self):
        self.assertEqual(self.simulate("install").returncode, 1)
        self.assertIn("complete Commander package", self.trace.read_text())
        self.assertNotIn("choose file", self.trace.read_text())
        self.assertEqual(self.login.read_text(), "original login item")


if __name__ == "__main__":
    unittest.main()
