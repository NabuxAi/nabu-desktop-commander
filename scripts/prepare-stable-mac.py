"""Prepare six verified Commander archives on the existing Apple Silicon publisher.

No release uploads or key generation. Apple receives only the two signed Mac
bundles. Use the normal protected workflow for CI-owned signing keys.
"""
import base64
import hashlib
import json
import os
from pathlib import Path
import platform
import plistlib
import re
import subprocess
import sys
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]
APP = "Nabu Desktop Commander.app"


def require(condition, message):
    if not condition:
        raise ValueError(message)


def run(*command, capture=False, **settings):
    return subprocess.run(command, cwd=ROOT, check=True, text=True,
                          stdout=subprocess.PIPE if capture else None,
                          **settings).stdout


def check_build(cli, version, arch, fingerprint):
    info = json.loads(run(cli, "update", "--status", capture=True))
    require(info["version"] == version and info["platform"] == "darwin-" + arch
            and info["mode"] == "pinned" and info.get("public_key_sha256") == fingerprint,
            "Wrong Mac architecture, version or public key")


def package_mac(work, output, arch, version, fingerprint):
    build = work / arch
    run("/bin/bash", "macos/build.sh", build,
        env=dict(os.environ, NABU_MAC_ARCH=arch, NABU_RELEASE_VERSION=version))
    app = build / APP
    contents = app / "Contents"
    require(plistlib.loads((contents / "Info.plist").read_bytes())["CFBundleShortVersionString"] == version,
            "Mac bundle version mismatch")
    for name in ("NabuCommander", "nabu-commander", "nabu-pilot-hud", "nabu-assist", "NabuReview"):
        run("xcrun", "lipo", contents / "MacOS" / name, "-verify_arch", "arm64" if arch == "arm64" else "x86_64")
    check_build(contents / "MacOS/nabu-commander", version, arch, fingerprint)
    submission = build / "submission.zip"
    run("/usr/bin/ditto", "-c", "-k", "--keepParent", app, submission)
    response = run("xcrun", "notarytool", "submit", submission, "--keychain-profile",
                   os.environ["NOTARY_PROFILE"], "--wait", "--output-format", "json", capture=True)
    require(json.loads(response)["status"] == "Accepted", "Apple did not accept the app")
    run("xcrun", "stapler", "staple", app)
    archive = output / f"nabu-commander-darwin-{arch}.zip"
    run("/usr/bin/ditto", "-c", "-k", "--keepParent", app, archive)
    extracted = build / "unpacked"
    run("/usr/bin/ditto", "-x", "-k", archive, extracted)
    verified = extracted / APP
    run("xcrun", "stapler", "validate", verified)
    run("/usr/bin/codesign", "--verify", "--deep", "--strict", verified)
    run("/usr/sbin/spctl", "--assess", "--type", "execute", verified)
    cli = verified / "Contents/MacOS/nabu-commander"
    check_build(cli, version, arch, fingerprint)
    return cli


def package_cli(work, output, target, version, pin):
    system, arch = target.split("-")
    binary = "bin/nabu-commander-" + target + (".exe" if system == "windows" else "")
    run("go", "build", "-C", "src", "-trimpath", "-ldflags",
        f"-X main.version={version} -X main.updatePublicKey={pin}", "-o", work / binary, ".",
        env=dict(os.environ, GOOS=system, GOARCH=arch, CGO_ENABLED="0"))
    with zipfile.ZipFile(output / f"nabu-commander-{target}.zip", "x", zipfile.ZIP_DEFLATED) as bundle:
        bundle.write(work / binary, binary)
        for name in ("README.md", "LICENSE", "agent.example.json"):
            bundle.write(ROOT / name, name)
        for folder, pattern in (("installers", "*"), ("src/web", "*-OFL.txt")):
            for path in sorted((ROOT / folder).glob(pattern)):
                if path.is_file():
                    bundle.write(path, path.relative_to(ROOT))


def publisher_pin():
    pin = os.environ.get("OTA_PUBLIC_KEY", "")
    raw = base64.b64decode(pin, validate=True)
    require(len(raw) == 32 and base64.b64encode(raw).decode() == pin, "Supply the established OTA_PUBLIC_KEY")
    saved = Path.home() / "Library/Application Support/NabuCommander/Publisher/mac-ota-public.txt"
    require(saved.is_file() and not saved.is_symlink() and saved.read_text() == pin,
            "Missing or mismatched local publisher key")
    return pin, hashlib.sha256(raw).hexdigest()


def prepare(destination):
    os.environ.pop("OTA_SIGNING_SEED", None)
    require(sys.platform == "darwin" and platform.machine() == "arm64" and os.getuid() != 0,
            "Use the original Apple Silicon publisher account with Intel translation available")
    require(not os.path.lexists(destination) and destination.parent.is_dir(), "Choose a new output folder")
    require(os.environ.get("SIGN_IDENTITY", "").startswith("Developer ID Application: ")
            and os.environ.get("NOTARY_PROFILE"), "Developer ID and a saved notary profile are required")
    os.environ["TMPDIR"] = str(Path(tempfile.gettempdir()).resolve(strict=True))
    pin, fingerprint = publisher_pin()
    version = plistlib.loads((ROOT / "macos/Info.plist").read_bytes())["CFBundleShortVersionString"]
    require(re.fullmatch(r"(?:0|[1-9][0-9]*)(?:\.(?:0|[1-9][0-9]*)){2}", version), "Invalid version")
    print(f"Preparing v{version} with OTA fingerprint {fingerprint}", flush=True)
    run("/usr/bin/arch", "-x86_64", "/usr/bin/true")
    with tempfile.TemporaryDirectory(prefix=".commander-", dir=destination.parent) as temp:
        work = Path(temp)
        output = work / "release"
        output.mkdir(mode=0o700)
        (work / "bin").mkdir()
        run("go", "test", "-C", "src", "-count=1", "./...")
        run("go", "vet", "-C", "src", "./...")
        run(sys.executable, "-B", "-m", "unittest", "discover", "-s", "tests")
        run(sys.executable, "-E", "-s", "-B", "macos/prepare_pilot.py", work)
        signer = work / "owner-signer"
        run("xcrun", "swiftc", "-swift-version", "5", "-target", "arm64-apple-macos13.0",
            "macos/OwnerSigner.swift", "-o", signer)
        run("/usr/bin/codesign", "--force", "--sign", "-", signer)
        for system in ("linux", "windows"):
            for arch in ("amd64", "arm64"):
                package_cli(work, output, system + "-" + arch, version, pin)
        clients = [package_mac(work, output, arch, version, fingerprint) for arch in ("amd64", "arm64")]
        run(signer, "sign-release", version, "all", output)
        for client in clients:
            run(client, "update", "--verify-release", output)
        require(not os.path.lexists(destination), "Destination changed while building")
        output.rename(destination)
    print(f"Verified v{version} in {destination}. No release was published.")


if __name__ == "__main__":
    os.umask(0o077)
    try:
        require(len(sys.argv) == 2, "Usage: python3 scripts/prepare-stable-mac.py NEW_OUTPUT_DIRECTORY")
        prepare(Path(sys.argv[1]).absolute())
    except (ValueError, KeyError, OSError, subprocess.CalledProcessError) as exc:
        sys.exit(f"Stopped before publication. {exc}")
