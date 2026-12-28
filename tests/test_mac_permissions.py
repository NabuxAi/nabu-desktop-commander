"""Check Commander integration on all platforms and run its permission plan with Swift."""
from pathlib import Path
import plistlib
import re
import shutil
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
MAC = ROOT / "macos"
APP = (MAC / "NabuCommander.swift").read_text()
ROUTES = (MAC / "PermissionRoutes.swift").read_text()


class MacPermissions(unittest.TestCase):
    def test_all_rows_visible_regardless_of_setup_selection(self):
        self.assertIn("ForEach(Access.allCases)", APP)
        self.assertNotIn("ForEach(model.required)", APP)
        self.assertNotIn("desktopEnabled", APP)
        self.assertIn("model.permissions[access] == true || model.required.contains(access)", APP)
        self.assertIn("setupPlan.observe(grants: current)", APP)

    def test_settings_anchors_and_api_checks_are_distinct(self):
        self.assertEqual(dict(re.findall(r'case \.(\w+): return "(Privacy_\w+)"', ROUTES)), {
            "accessibility": "Privacy_Accessibility", "screen": "Privacy_ScreenCapture",
            "microphone": "Privacy_Microphone"
        })
        self.assertIn(".screen: CGPreflightScreenCaptureAccess()", APP)
        self.assertIn(".accessibility: AXIsProcessTrusted()", APP)
        self.assertIn(".microphone: AVCaptureDevice.authorizationStatus(for: .audio) == .authorized", APP)
        self.assertIn("access.settingsPath", APP)
        self.assertNotIn("access.rawValue", APP)

    def test_no_redirect_after_request_or_denial(self):
        request = APP.split("func request(_ access: Access)", 1)[1].split("func chooseWorkspace()", 1)[0]
        self.assertNotIn("settings(", request)
        self.assertNotIn("NSWorkspace", request)
        self.assertIn("guard installed else", request)
        self.assertIn("NSApp.isActive", request)
        self.assertIn("== .notDetermined", request)
        self.assertIn("AXIsProcessTrustedWithOptions", request)
        self.assertIn("CGRequestScreenCaptureAccess()", request)
        self.assertIn("AVCaptureDevice.requestAccess(for: .audio)", request)
        self.assertIn("NSApplication.didBecomeActiveNotification", APP)

    def test_apple_bundle_matches_permission_guidance(self):
        info = plistlib.loads((MAC / "Info.plist").read_bytes())
        capabilities = plistlib.loads((MAC / "Entitlements.plist").read_bytes())
        self.assertIn("voice", info["NSMicrophoneUsageDescription"].lower())
        self.assertTrue(capabilities["com.apple.security.device.audio-input"])
        self.assertFalse(any("assistive" in key for key in capabilities))
        self.assertIn('os.majorVersion == 27 && os.minorVersion >= 3', ROUTES)
        self.assertIn('System & App Protection Override', ROUTES)
        self.assertIn('Choose Apps', ROUTES)

    def test_local_build_includes_permission_routes(self):
        self.assertIn("PermissionRoutes.swift NabuCommander.swift", (MAC / "build.sh").read_text())
        self.assertIn("tests/test_mac_permissions.py", (ROOT / "Build-Mac.command").read_text())

    @unittest.skipUnless(sys.platform == "darwin" or shutil.which("swiftc"), "Swift compiler unavailable")
    def test_permission_plan(self):
        compiler = ["xcrun", "swiftc"] if sys.platform == "darwin" else ["swiftc"]
        if sys.platform.startswith("linux") and not shutil.which("ld.gold") and shutil.which("ld.bfd"):
            compiler.append("-use-ld=bfd")
        with tempfile.TemporaryDirectory() as tmp:
            binary = Path(tmp) / "permission-checks"
            subprocess.run(compiler + ["-swift-version", "5", "-parse-as-library",
                           str(MAC / "PermissionRoutes.swift"), str(ROOT / "tests" / "MacPermissionTests.swift"),
                           "-o", str(binary)], check=True, timeout=180)
            subprocess.run([str(binary)], check=True, timeout=15)


if __name__ == "__main__":
    unittest.main()
