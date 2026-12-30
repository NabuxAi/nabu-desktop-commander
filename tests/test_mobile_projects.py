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

    def test_downloads_and_bundled_board(self):
        gradle = (ANDROID / "app/build.gradle.kts").read_text()
        version = re.search(r'versionName\s*=\s*"([^"]+)"',gradle)[1]
        landing = (ROOT / "src/landing.html").read_text()
        release = f"https://github.com/NabuxAi/nabu-desktop-commander/releases/tag/mobile-v{version}"
        self.assertIn(release, landing)
        entries = re.findall(r'href="(https://raw\.githubusercontent\.com/NabuxAi/nabu-desktop-commander/[0-9a-f]{40,64}/downloads/mobile-v[^"]+)"',landing)
        self.assertEqual(len(entries),3)
        self.assertEqual(len({item.rsplit("/",1)[0] for item in entries}),1)
        self.assertEqual({item.rsplit("/",1)[1] for item in entries}, {
            f"Nabu-Android-{version}.apk",f"Nabu-iOS-Xcode-{version}.zip",f"Nabu-Android-Studio-{version}.zip"})
        for file in ("README.md","readme.me"):
            doc=(ROOT/file).read_text()
            for link in [release,*entries]:
                self.assertIn(link,doc)
        board=(ROOT/"src/pilot_mobile.html").read_text()
        for bundled in (IOS/"pilot.html",ANDROID/"app/src/main/assets/pilot.html"):
            self.assertEqual(bundled.read_text(),board)
        self.assertIn(version.replace("-beta."," β"),board)
        # Even the cloud-only functions are parsed by Android's offline WebView.
        self.assertNotRegex(board,r"\?\.[a-zA-Z_$]|\?\?|catch\s*\{|\.replaceChildren\(")
        for source in (IOS/"PilotView.swift",ANDROID/"app/src/main/java/com/nabuxai/commander/android/PilotActivity.kt"):
            self.assertIn("https://link.nabuxai.com/#platforms",source.read_text())
        self.assertIn("https://link.nabuxai.com/#platforms",board)

    def test_quick_sketch_available_without_webview(self):
        main = ANDROID / "app/src/main"
        code = main / "java/com/nabuxai/commander/android"
        sketch = (code / "QuickSketch.kt").read_text()
        activity = (code / "PilotActivity.kt").read_text()
        self.assertIn("putExtra(PilotActivity.SIMPLE, true)", (code / "MainActivity.kt").read_text())
        self.assertLess(activity.index("getBooleanExtra(SIMPLE"), activity.index("WebView(this)"))
        self.assertIn("onRenderProcessGone", activity)
        self.assertIn("removeView(old)", activity)
        self.assertLess(activity.index("removeView(old)"), activity.index("old.destroy()"))
        self.assertNotRegex(sketch, r"import (android\.webkit|java\.net|android\.net)\.")
        self.assertIn("Intent.ACTION_CREATE_DOCUMENT", activity)
        self.assertIn("Bitmap.CompressFormat.PNG", sketch)
        def messages(locale):
            path = main / "res" / locale / "sketch.xml"
            return {x.attrib["name"] for x in ET.parse(path).getroot() if x.text}
        self.assertEqual(messages("values"), messages("values-fa"))
        self.assertTrue({"quick_sketch", "sketch_recovery", "sketch_save", "sketch_undo"} <= messages("values"))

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
            tool("xcrun",'echo "${SDK:-26.0}"')
            tool("xcodebuild",'echo "$*" >>"$HOME/calls"' + '\necho "Xcode ${XCODE:-26.1}"')
            tool("codesign",'echo "TeamIdentifier=$SIGNER"')
            tool("plutil",'''case "$*" in
                *CFBundleVersion*) echo "${ARCHIVE_BUILD:-707}";;
                *CFBundleShortVersionString*) echo 0.7.0;;
                *) echo com.nabuxai.commander.ios;;
            esac''')
            tool("open",":")
            calls = root/"calls"
            def run(mode, team="A123456789", signer="A123456789", **env):
                calls.write_text("")
                proc = subprocess.run(["/bin/bash",script,mode],capture_output=True,timeout=10,
                    env=dict(HOME=tmp,PATH=tmp+":/usr/bin:/bin",NABU_APPLE_TEAM_ID=team,SIGNER=signer, **env))
                return proc.returncode, calls.read_text()
            rc, args = run("--simulator")
            self.assertEqual(rc,0)
            self.assertIn("CODE_SIGNING_ALLOWED=NO",args)
            self.assertNotIn("-exportArchive",args)
            for team, signer in (("invalid","bad"),("A123456789","B123456789")):
                rc,args = run("--upload",team,signer)
                self.assertNotEqual(rc,0)
                self.assertNotIn("-exportArchive",args)
            for options in ({"SDK":"18.5"}, {"XCODE":"16.4"}, {"NABU_IOS_BUILD_NUMBER":"0707"},
                            {"NABU_IOS_BUILD_NUMBER":"707","ARCHIVE_BUILD":"706"}):
                rc,args=run("--upload",**options)
                self.assertNotEqual(rc,0)
                self.assertNotIn("-exportArchive",args)
            rc,args=run("--upload",NABU_IOS_BUILD_NUMBER="707")
            self.assertEqual(rc,0)
            self.assertIn("CURRENT_PROJECT_VERSION=707",args)
            self.assertIn("-exportArchive",args)
            rc,args=run("--archive")
            self.assertEqual(rc,0)
            self.assertNotIn("-exportArchive",args)
            rc,args=run("--upload")
            self.assertEqual(rc,0)
            self.assertEqual(args.count("-exportArchive"),1)
            files = list(root.glob("Downloads/*/ExportOptions.plist"))
            self.assertEqual(len(files), 2)
            for options in files:
                data=plistlib.loads(options.read_bytes())
                self.assertEqual(data["method"],"app-store-connect")
                self.assertEqual(data["teamID"],"A123456789")
                self.assertEqual(data["destination"],"upload")


if __name__ == "__main__":
    unittest.main()
