"""Publish from an owner-controlled computer. Keep credentials outside this checkout."""
import argparse
import hashlib
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
import xml.etree.ElementTree as ET
from zipfile import ZipFile, BadZipFile

import mobile_assets

ROOT = Path(__file__).resolve().parents[1]
VERSION = "0.7.0"
PACKAGE = "com.nabuxai.commander.android"
BUNDLE = "com.nabuxai.commander.ios"
PREVIEW_SHA = "c24888b17ad07b40a3aa72effb81a44013fd07586393861377cab282810ac670"
SIGNING = ("NABU_ANDROID_STORE", "NABU_ANDROID_ALIAS", "NABU_ANDROID_STORE_PASSWORD",
           "NABU_ANDROID_KEY_PASSWORD")
ACTIONS = {
    "check": "Check local tools and settings without uploading",
    "verify-downloads": "Download and verify all five original beta 6 files",
    "assets": "Attach verified beta 6 files to the existing GitHub release",
    "play-check": "Build and validate an unsigned test bundle locally",
    "play-build": "Sign and verify the Google Play bundle locally",
    "play-validate": "Send a signed bundle to Google for validation only",
    "play-publish": "Submit the signed bundle to the Google Play production track",
    "ios-archive": "Build and verify a signed Xcode archive",
    "ios-upload": "Upload a signed archive to App Store Connect",
    "ios-submit": "Submit the processed iOS build for review with automatic release",
}


def check():
    print("Nabu mobile publisher   •   Local checks only")
    print("Tools on this computer")
    for name in ["gh", "java", "fastlane", "xcodebuild", "xcrun"]:
        print(f"  {name:<29} {shutil.which(name) or 'unavailable'}")
    print("Publisher settings (values are hidden)")
    for key in (*SIGNING, "NABU_ANDROID_CERT_SHA256", "NABU_PLAY_JSON", "NABU_APPLE_TEAM_ID",
                "NABU_APPLE_API_JSON", "NABU_BUNDLETOOL"):
        print(f"  {key:<29} {'set' if os.environ.get(key) else 'unset'}")
    print("Only your selected action needs its settings. See docs/MOBILE_PUBLISHING.md.")


def required(name):
    value = os.environ.get(name)
    if not value or not value.strip():
        raise ValueError(f"Set {name} in the local publisher environment.")
    return value


def private_file(key):
    path = Path(required(key)).expanduser().resolve(strict=True)
    if not path.is_file() or ROOT in path.parents:
        raise ValueError(f"{key} must point to a file outside the repository.")
    return str(path)


def fingerprint():
    value = required("NABU_ANDROID_CERT_SHA256").lower().replace(":", "").strip()
    if not re.fullmatch("[a-f0-9]{64}", value) or value == PREVIEW_SHA:
        raise ValueError("Use the SHA-256 of your registered Play upload certificate. Preview keys are rejected.")
    return value


def validate_manifest(data, build):
    android = "{http://schemas.android.com/apk/res/android}"
    manifest = ET.fromstring(data)
    app = manifest.find("application")
    sdk = manifest.find("uses-sdk")
    if (manifest.get("package") != PACKAGE or manifest.get(android + "versionCode") != str(build)
            or manifest.get(android + "versionName") != VERSION or sdk is None
            or sdk.get(android + "targetSdkVersion") != "36" or app is None
            or app.get(android + "debuggable", "false") != "false"):
        raise ValueError("Unexpected application ID, version, SDK or debuggable bundle")
    if any(e.get(android + "name", "").endswith((".REQUEST_INSTALL_PACKAGES", ".UpdateProvider"))
           for e in manifest.iter()):
        raise ValueError("The Play build contains the direct installer")


def stage(platform, root):
    dest = root / platform
    shutil.copytree(ROOT / platform, dest, ignore=shutil.ignore_patterns(
        "build", ".gradle", ".kotlin", "xcuserdata", "*.p8", "*.p12", "*.jks", "*.keystore",
        "*.mobileprovision", ".idea", "local.properties", "__pycache__"))
    board = dest / ("app/src/main/assets/pilot.html" if platform == "android" else "pilot.html")
    text = board.read_text(encoding="utf-8")
    label = f"Nabu Commander · {VERSION} β6"
    if text.count(label) != 1:
        raise ValueError("Check the bundled Pilot version before publishing")
    board.write_text(text.replace(label, f"Nabu Commander · {VERSION}"), encoding="utf-8")
    return dest


def fastlane(args, workdir):
    env = dict(os.environ, FASTLANE_SKIP_UPDATE_CHECK="1", FASTLANE_OPT_OUT_USAGE="1")
    for key in SIGNING:
        env.pop(key, None)
    subprocess.run(["fastlane", *args], cwd=workdir, env=env, check=True)


def play(action, build, tmp):
    signed = action != "play-check"
    send = action in ("play-validate", "play-publish")
    env = os.environ.copy()
    if signed:
        for key in SIGNING:
            required(key)
        env["NABU_ANDROID_STORE"] = private_file("NABU_ANDROID_STORE")
        expected = fingerprint()
    else:
        for key in SIGNING:
            env.pop(key, None)
    if send:
        play_json = private_file("NABU_PLAY_JSON")
    tool = ["bundletool"]
    if os.environ.get("NABU_BUNDLETOOL"):
        tool = ["java", "-jar", str(Path(required("NABU_BUNDLETOOL")).expanduser().resolve(strict=True))]
    elif not shutil.which("bundletool"):
        raise ValueError("Install bundletool or set NABU_BUNDLETOOL to its JAR path.")
    project = stage("android", tmp)
    subprocess.run(["bash", "gradlew", "--no-daemon", "--max-workers=2", "-PplayBuild=true",
                    f"-PstoreVersionCode={build}", ":app:bundleRelease", ":app:lintRelease"],
                   cwd=project, env=env, check=True)
    aab = project / "app/build/outputs/bundle/release/app-release.aab"
    subprocess.run([*tool, "validate", f"--bundle={aab}"], stdout=subprocess.DEVNULL, check=True)
    validate_manifest(subprocess.check_output([*tool, "dump", "manifest", f"--bundle={aab}"]), build)
    with ZipFile(aab) as archive:
        if archive.read("base/assets/pilot.html") != (project / "app/src/main/assets/pilot.html").read_bytes():
            raise ValueError("The bundled Pilot board differs from the staged version.")
    if signed:
        subprocess.run(["java", ROOT / "scripts/VerifyPlayBundle.java", aab, expected], check=True)
    out = Path.home() / "Downloads"
    out.mkdir(exist_ok=True)
    folder = Path(tempfile.mkdtemp(prefix="Nabu-Play-", dir=out))
    suffix = "signed" if signed else "UNSIGNED"
    result = folder / f"Nabu-Android-{VERSION}-{build}-{suffix}.aab"
    shutil.copyfile(aab, result)
    print(f"Validated {result}\nSHA-256 {hashlib.sha256(aab.read_bytes()).hexdigest()}", flush=True)
    if send:
        args = ["supply", "--json_key", play_json, "--package_name", PACKAGE, "--aab", str(aab),
                "--track", "production", "--release_status", "completed", "--skip_upload_apk",
                "--skip_upload_changelogs", "--skip_upload_metadata", "--skip_upload_images",
                "--skip_upload_screenshots"]
        if action == "play-validate":
            args.append("--validate_only")
        fastlane(args, tmp)
        print("Check Play Console for the result of this request.")


def ios(action, build, tmp):
    bundle = os.environ.get("NABU_IOS_BUNDLE_ID", BUNDLE)
    if not re.fullmatch(r"[a-zA-Z0-9-]+(?:\.[a-zA-Z0-9-]+)+", bundle):
        raise ValueError("Invalid bundle ID")
    if action == "ios-submit":
        fastlane(["deliver", "--api_key_path", private_file("NABU_APPLE_API_JSON"),
                  "--app_identifier", bundle, "--app_version", VERSION, "--build_number", str(build),
                  "--skip_binary_upload", "--skip_metadata", "--skip_screenshots", "--submit_for_review",
                  "--automatic_release", "--force", "--precheck_include_in_app_purchases", "false"], tmp)
        print("Check App Store Connect for review status.")
        return
    if sys.platform != "darwin":
        raise ValueError("Use a Mac with Xcode and the publishing team's Apple account.")
    project = stage("ios", tmp)
    mode = "--upload" if action == "ios-upload" else "--archive"
    subprocess.run(["bash", project / "Publish-TestFlight.command", mode], check=True,
                   env=dict(os.environ, NABU_IOS_BUILD_NUMBER=str(build)))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", nargs="?", choices=ACTIONS)
    parser.add_argument("--build", type=int, help="Unused build number 707–9999, or processed build for ios-submit")
    options = parser.parse_args()
    action, build = options.action, options.build
    if not action and sys.stdin.isatty():
        check()
        for name, description in ACTIONS.items():
            print(f"  {name:20} {description}")
        action = input("Enter an action name or press Return to exit  ").strip()
        if not action:
            return
        if action not in ACTIONS:
            parser.error("Unknown action")
        if action.startswith(("play-", "ios-")) and build is None:
            build = int(input("Build number  "))
    if not action or action == "check":
        return check()
    if action in ("assets", "verify-downloads"):
        return mobile_assets.sync(action == "assets")
    if build is None or not 707 <= build <= 9999:
        parser.error("Use --build with a number from 707 to 9999.")
    print(f"{ACTIONS[action]}   •   {VERSION} ({build})", flush=True)
    with tempfile.TemporaryDirectory(prefix="nabu-mobile-") as tmp:
        handler = play if action.startswith("play-") else ios
        handler(action, build, Path(tmp))


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, BadZipFile, ET.ParseError, EOFError) as exc:
        sys.exit(f"Nabu stopped. {exc}")
    except subprocess.CalledProcessError as exc:
        sys.exit(f"Nabu stopped. {exc.cmd[0]} exited with status {exc.returncode}.")
