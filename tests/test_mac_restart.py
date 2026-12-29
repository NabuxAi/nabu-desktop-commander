"""Exercise the Finder launcher without closing any real apps."""
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[1]


class MacRestart(unittest.TestCase):
    @unittest.skipUnless(shutil.which("node"), "JavaScript runtime unavailable")
    def test_application_list(self):
        source = (ROOT / "Restart-Nabu.command").read_text()
        jxa = source.split("<<'JXA'\n", 1)[1].split("\nJXA\n", 1)[0]
        setup = """
const assert = require('node:assert/strict')
const ObjC = {import: () => {}, unwrap: value => value}
const path = '/Applications/Nabu Desktop Commander.app'
const app = {bundleURL: {path}, executableURL: {path: path + '/Contents/MacOS/NabuCommander'},
             processIdentifier: 123, isFinishedLaunching: true}
const apps = {objectAtIndex: () => app}
const $ = {NSRunningApplication: {runningApplicationsWithBundleIdentifier: () => apps}}
"""
        tests = """
const status = () => run([path, 'com.nabuxai.commander.mac', 'status'])
for (const count of [0, '0']) { apps.count = count; assert.equal(status(), 'closed') }
for (const count of [1, '1']) { apps.count = count; assert.equal(status(), 'ready-123') }
for (const count of [2, '2', undefined]) { apps.count = count; assert.throws(status) }
apps.count = '1'
app.executableURL.path = '/tmp/NabuCommander'
assert.throws(status)
"""
        subprocess.run(["node", "-e", setup + jxa + tests], check=True, timeout=10)

    def run_launcher(self, case):
        with tempfile.TemporaryDirectory() as temp:
            base = Path(temp).resolve()
            app = base / "Nabu Desktop Commander.app"
            app.mkdir()
            if case == "symlink":
                app.rename(base / "actual")
                app.symlink_to(base / "actual", target_is_directory=True)
            script = (ROOT / "Restart-Nabu.command").read_text()
            script = script.replace("/Applications/Nabu Desktop Commander.app", str(app))
            tools = {
                "codesign": '[[ "$CASE" != broken ]]',
                "plutil": 'echo com.nabuxai.commander.mac',
                "sleep": ":",
                "open": r'''
[[ $# == 1 && "$1" == "$TARGET" ]] || exit 11
echo open >> actions
[[ "$CASE" == launch_failure ]] || echo ready-200 > state
''',
                "osascript": r'''
[[ "$4" == "$TARGET" && "$5" == com.nabuxai.commander.mac ]] || exit 12
case "$6" in
    quit)
        echo quit >> actions
        case "$CASE" in
            foreign) exit 4 ;;
            closed) echo closed ;;
            already_reopened) echo ready-100; echo ready-200 > state ;;
            stuck|cancel) echo ready-100; echo ready-100 > state ;;
            *) echo ready-100 ;;
        esac ;;
    review)
        [[ "$7" == 100 ]] || exit 13
        echo review >> actions
        [[ "$CASE" != cancel ]] || exit 2
        echo closed > state ;;
    status) cat state ;;
    *) exit 14 ;;
esac
''',
            }
            for name, body in tools.items():
                path = base / name
                path.write_text("#!/bin/bash\nset -eu\n" + body + "\n")
                path.chmod(0o700)
                system = "/bin/" if name == "sleep" else "/usr/bin/"
                script = script.replace(system + name, '"./' + name + '"')
            (base / "actions").touch()
            (base / "state").write_text("closed\n")
            result = subprocess.run(
                ["/bin/bash", "-c", script], cwd=base, timeout=10, text=True,
                env=dict(os.environ, TARGET=str(app), CASE=case), capture_output=True)
            return result, (base / "actions").read_text().splitlines()

    def test_restart(self):
        for case, ok, actions in (
            ("running", True, ["quit", "open"]),
            ("closed", True, ["quit", "open"]),
            ("already_reopened", True, ["quit"]),
            ("broken", False, []),
            ("symlink", False, []),
            ("foreign", False, ["quit"]),
            ("cancel", False, ["quit", "review"]),
            ("stuck", True, ["quit", "review", "open"]),
            ("launch_failure", False, ["quit", "open"]),
        ):
            with self.subTest(case=case):
                result, actual = self.run_launcher(case)
                self.assertEqual(result.returncode == 0, ok, result.stdout + result.stderr)
                self.assertEqual(actual, actions)
                self.assertEqual("Reopened" in result.stdout, ok)


if __name__ == "__main__":
    unittest.main()
