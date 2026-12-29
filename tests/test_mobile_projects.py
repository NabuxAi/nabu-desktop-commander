"""Offline release configuration checks. Never open an account or upload artifacts."""
import json
import os
from pathlib import Path
import plistlib
import re
import subprocess
import tempfile
import unittest
import xml.etree.ElementTree as ET

ROOT = Path(__file__).resolve().parents[1]
IOS = ROOT / "ios"
ANDROID = ROOT / "android"


class Projects(unittest.TestCase):
    def test_mobile_project_versions_and_resources(self):
        project = IOS / "NabuMobileCommander.xcodeproj"
        pbx = (project / "project.pbxproj").read_text()
        scheme = ET.parse(project / "xcshareddata/xcschemes/NabuMobileCommander.xcscheme")
        for ref in scheme.iter("BuildableReference"):
            self.assertIn(ref.get("BlueprintIdentifier")+" = {", pbx)
        for file in [*IOS.glob("*.swift"), IOS/"pilot.html", IOS/"Assets.xcassets"]:
            self.assertTrue(file.exists())
            self.assertIn(file.name, pbx)
            self.assertIn(file.name, (IOS/"project.yml").read_text())
        icons = IOS / "Assets.xcassets/AppIcon.appiconset"
        for image in json.loads((icons/"Contents.json").read_text())["images"]:
            self.assertTrue((icons/image["filename"]).is_file())
        gradle = (ANDROID / "app/build.gradle.kts").read_text()
        code = re.search(r'versionCode\s*=\s*(\d+)', gradle)[1]
        self.assertIn('CURRENT_PROJECT_VERSION: "'+code+'"', (IOS/"project.yml").read_text())
        self.assertEqual(pbx.count('CURRENT_PROJECT_VERSION = '+code+';'), 2)
        self.assertIn('distributionSha256Sum=', (ANDROID / "gradle/wrapper/gradle-wrapper.properties").read_text())
        self.assertTrue((ANDROID / "gradlew").stat().st_mode & 0o100)

    def test_play_variant_excludes_direct_installer(self):
        manifest = ET.parse(ANDROID/"app/src/play/AndroidManifest.xml")
        removed = {node.get("{http://schemas.android.com/apk/res/android}name") for node in manifest.iter()
                   if node.get("{http://schemas.android.com/tools}node") == "remove"}
        self.assertEqual(removed,{"android.permission.REQUEST_INSTALL_PACKAGES",".UpdateProvider"})

    def test_publish_routes_and_signer_mismatch(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            project = root/"NabuMobileCommander.xcodeproj"
            project.mkdir()
            (project/"project.pbxproj").touch()
            script = root/"test.sh"
            script.write_text((IOS/"Publish-TestFlight.command").read_text()
                              .replace("/usr/bin/codesign","codesign").replace("/usr/bin/plutil","plutil"))
            def tool(name, code):
                path = root / name
                path.write_text('#!/bin/bash\nset -eu\n'+code+'\n')
                path.chmod(0o700)
            tool("uname","echo Darwin")
            tool("xcrun",":")
            tool("xcodebuild",'echo "$*" >>"$HOME/calls"')
            tool("codesign",'echo "TeamIdentifier=$SIGNER"')
            tool("plutil",'echo com.nabuxai.commander.ios')
            tool("open",":")
            calls = root/"calls"
            def run(mode, team="A123456789", signer="A123456789"):
                calls.write_text("")
                proc = subprocess.run(["/bin/bash",script,mode],capture_output=True,timeout=10,
                    env=dict(HOME=tmp,PATH=tmp+":/usr/bin:/bin",NABU_APPLE_TEAM_ID=team,SIGNER=signer))
                return proc.returncode, calls.read_text()
            rc, args = run("--simulator")
            self.assertEqual(rc,0)
            self.assertIn("CODE_SIGNING_ALLOWED=NO",args)
            self.assertNotIn("-exportArchive",args)
            for team, signer in (("invalid","bad"),("A123456789","B123456789")):
                rc,args = run("--upload",team,signer)
                self.assertNotEqual(rc,0)
                self.assertNotIn("-exportArchive",args)
            rc,args=run("--archive")
            self.assertEqual(rc,0)
            self.assertNotIn("-exportArchive",args)
            rc,args=run("--upload")
            self.assertEqual(rc,0)
            self.assertEqual(args.count("-exportArchive"),1)
            options,=root.glob("Downloads/*/ExportOptions.plist")
            data=plistlib.loads(options.read_bytes())
            self.assertEqual(data["method"],"app-store-connect")
            self.assertEqual(data["teamID"],"A123456789")
            self.assertEqual(data["destination"],"upload")


if __name__ == "__main__":
    unittest.main()
