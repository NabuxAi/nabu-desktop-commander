"""Exercise the simulator script without Xcode or a developer account."""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]


class SimulatorLaunch(unittest.TestCase):
    def run_launcher(self, *, available=True, alive=True):
        with tempfile.TemporaryDirectory() as tmp:
            d = Path(tmp)
            (d / "Test-iPhone.command").write_bytes((ROOT/"ios/Test-iPhone.command").read_bytes())
            (d / "pilot.html").write_text("bundled board")
            def tool(name, content):
                path=d/name
                path.write_text("#!/bin/bash\nset -eu\n"+content+"\n")
                path.chmod(0o700)
            tool("uname","echo Darwin")
            tool("sleep",":")
            tool("xcodebuild", """
                echo "$*" >>calls
                dir="$NABU_SIMULATOR_OUTPUT/Build/Products/Debug-iphonesimulator/NabuMobileCommander.app"
                mkdir -p "$dir"
                cp pilot.html "$dir/"
            """)
            tool("xcrun", """
                echo "$*" >>calls
                case "$2" in
                    list) echo '{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-15-7":[{"isAvailable":true,"deviceTypeIdentifier":"com.apple.CoreSimulator.SimDeviceType.iPhone-11"}],"com.apple.CoreSimulator.SimRuntime.iOS-18-1":[{"isAvailable":true,"deviceTypeIdentifier":"com.apple.CoreSimulator.SimDeviceType.iPad-mini"},{"isAvailable":'$AVAILABLE',"deviceTypeIdentifier":"com.apple.CoreSimulator.SimDeviceType.iPhone-16"}]}}' ;;
                    create) echo "12345678-0000-0000-0000-111111111111" ;;
                    launch) echo "com.nabuxai.commander.ios: 325" ;;
                    spawn) echo "$PID 0 UIKitApplication:com.nabuxai.commander.ios[identifier]" ;;
                    io) echo test > "$5" ;;
                    boot|bootstatus|install|shutdown|delete) : ;;
                    *) exit 7 ;;
                esac
            """)
            path = tmp+":"+os.environ["PATH"]
            result=subprocess.run(["/bin/bash","Test-iPhone.command"],cwd=d,timeout=12,capture_output=True,
                env=dict(PATH=path, HOME=tmp,NABU_SIMULATOR_OUTPUT=tmp+"/Simulator Test",
                         AVAILABLE=str(available).lower(), PID="325" if alive else "999"))
            return result.returncode,(d/"calls").read_text()

    def test_simulator_smoke(self):
        status,calls=self.run_launcher()
        self.assertEqual(status,0)
        self.assertIn("SimDeviceType.iPhone-16 com.apple.CoreSimulator.SimRuntime.iOS-18-1",calls)
        self.assertIn("-project NabuMobileCommander.xcodeproj",calls)
        self.assertIn(" screenshot ",calls)
        self.assertIn("simctl delete 12345678-0000-0000-0000-111111111111",calls)
        self.assertNotIn("exportArchive",calls)

    def test_no_compatible_runtime(self):
        status,calls=self.run_launcher(available=False)
        self.assertNotEqual(status,0)
        self.assertNotIn("simctl create",calls)
        self.assertNotIn("simctl delete",calls)

    def test_crash_after_launch_fails_and_removes_temporary_simulator(self):
        status,calls=self.run_launcher(alive=False)
        self.assertNotEqual(status,0)
        self.assertNotIn(" screenshot ",calls)
        self.assertIn("simctl delete 12345678-0000-0000-0000-111111111111",calls)

if __name__=="__main__":
    unittest.main()
