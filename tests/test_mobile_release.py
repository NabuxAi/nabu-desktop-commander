"""Test the publishing decisions offline. No account, release or device access."""
import hashlib
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch
from zipfile import ZipFile

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "scripts"))
import mobile_assets as assets
import mobile_release as publish

MANIFEST = b"""<manifest xmlns:android="http://schemas.android.com/apk/res/android"
    package="com.nabuxai.commander.android" android:versionName="0.7.0" android:versionCode="707">
    <uses-sdk android:targetSdkVersion="36"/>
    <application/>
</manifest>"""


class Assets(unittest.TestCase):
    def test_corrupt_download_stops_before_github(self):
        with patch.object(assets, "urlopen", return_value=io.BytesIO(b"modified")), \
                patch.object(assets, "missing") as inspect:
            with self.assertRaisesRegex(ValueError, "verification"):
                assets.sync(True)
            inspect.assert_not_called()

    def test_existing_assets_checked_and_never_clobbered(self):
        data = {"id":assets.RELEASE_ID, "tag_name":assets.TAG, "draft":False,
                "assets":[{"name":"first", "state":"uploaded", "digest":"sha256:expected"}]}
        desired = {"first":"expected", "second":"new"}
        with patch.object(subprocess, "check_output", side_effect=lambda _: json.dumps(data)):
            self.assertEqual(assets.missing(desired), ["second"])
            data["assets"][0]["digest"] = "sha256:different"
            with self.assertRaisesRegex(ValueError, "Conflicting"):
                assets.missing(desired)
            data["id"] += 1
            with self.assertRaisesRegex(ValueError, "Unexpected"):
                assets.missing(desired)

    def test_older_github_digest_and_partial_upload(self):
        with patch.object(subprocess, "check_output", side_effect=[
                json.dumps({"id":assets.RELEASE_ID, "tag_name":assets.TAG, "draft":False,
                            "assets":[{"name":"first","state":"uploaded"}]}), b"first"]):
            self.assertEqual(assets.missing({"first":hashlib.sha256(b"first").hexdigest()}), [])
        with patch.object(assets, "download", return_value={"a":"x","b":"y"}), \
                patch.object(assets, "missing", side_effect=[["b"],["b"],["b"],[],[]]), \
                patch.object(subprocess, "run") as run:
            with self.assertRaisesRegex(ValueError, "still missing"):
                assets.sync(True)
            assets.sync(True)
            assets.sync(True)
            self.assertEqual(run.call_count, 2)
            for call in run.call_args_list:
                args = call.args[0]
                self.assertEqual([f.name for f in args if isinstance(f,Path)], ["b"])
                self.assertNotIn("--clobber",args)


class Publisher(unittest.TestCase):
    def test_manifest_rejects_preview_permissions_and_wrong_identity(self):
        publish.validate_manifest(MANIFEST, 707)
        for wrong in (MANIFEST.replace(b'36', b'35'), MANIFEST.replace(b'707', b'706'),
                      MANIFEST.replace(b'0.7.0', b'0.7.0-beta.6'), MANIFEST.replace(b'nabuxai', b'other'),
                      MANIFEST.replace(b'<application/>', b'<application android:debuggable="true"/>'),
                      MANIFEST.replace(b'<application/>', b'<application><provider android:name=".UpdateProvider"/></application>'),
                      MANIFEST.replace(b'<application/>', b'<application/><uses-permission android:name="android.permission.REQUEST_INSTALL_PACKAGES"/>')):
            with self.assertRaises(ValueError):
                publish.validate_manifest(wrong, 707)

    def test_store_staging_preserves_original_boards(self):
        with tempfile.TemporaryDirectory() as tmp:
            for platform, asset in (("android","app/src/main/assets/pilot.html"),("ios","pilot.html")):
                folder = publish.stage(platform,Path(tmp))
                self.assertNotIn("0.7.0 β6",(folder/asset).read_text())
                self.assertIn("0.7.0 β6",(ROOT/platform/asset).read_text())

    def test_missing_or_preview_credentials_block_upload(self):
        with patch.dict(os.environ,{},clear=True), patch.object(subprocess,"run") as run:
            with self.assertRaisesRegex(ValueError, "NABU_ANDROID_STORE"):
                publish.play("play-publish",707,ROOT)
            with self.assertRaisesRegex(ValueError, "NABU_APPLE_API_JSON"):
                publish.ios("ios-submit",707,ROOT)
            for value in ("invalid", publish.PREVIEW_SHA.upper(), ":".join(publish.PREVIEW_SHA)):
                os.environ["NABU_ANDROID_CERT_SHA256"]=value
                with self.assertRaises(ValueError):
                    publish.fingerprint()
            run.assert_not_called()

    def test_ios_review_selects_only_the_requested_build(self):
        with patch.object(publish,"private_file",return_value="/keys/app.json"), \
                patch.object(publish,"fastlane") as send, patch.dict(os.environ, {},clear=True):
            publish.ios("ios-submit",719,ROOT)
            args = send.call_args.args[0]
            self.assertEqual(args[args.index("--build_number")+1],"719")
            self.assertEqual(args[args.index("--app_identifier")+1],publish.BUNDLE)
            for flag in ("--skip_binary_upload", "--submit_for_review", "--automatic_release"):
                self.assertIn(flag,args)

    def test_play_validation_is_explicit_and_signature_failure_stops_submission(self):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            config = dict.fromkeys(publish.SIGNING,"fixture")
            config.update(NABU_ANDROID_CERT_SHA256="a"*64,NABU_BUNDLETOOL=__file__)
            project = publish.stage("android",folder)
            aab = project/"app/build/outputs/bundle/release/app-release.aab"
            aab.parent.mkdir(parents=True)
            with ZipFile(aab,"w") as z:
                z.write(project/"app/src/main/assets/pilot.html","base/assets/pilot.html")
            with patch.dict(os.environ,config,clear=True), patch.object(Path,"home",return_value=folder), \
                    patch.object(publish,"private_file",return_value="/keys/local"), \
                    patch.object(publish,"stage",return_value=project), patch.object(publish,"fastlane") as send, \
                    patch.object(subprocess,"check_output",return_value=MANIFEST), patch.object(subprocess,"run") as run:
                for action in ("play-validate","play-publish"):
                    publish.play(action,707,folder)
                    self.assertIn("VerifyPlayBundle.java",str(run.call_args.args[0]))
                    args = send.call_args.args[0]
                    self.assertEqual("--validate_only" in args,action=="play-validate")
                    self.assertEqual(args[args.index("--track")+1],"production")
                    self.assertIn(publish.PACKAGE,args)
                send.reset_mock()
                run.side_effect=[None,None,subprocess.CalledProcessError(1,["java"])]
                with self.assertRaises(subprocess.CalledProcessError):
                    publish.play("play-publish",707,folder)
                send.assert_not_called()


if __name__ == "__main__":
    unittest.main()
