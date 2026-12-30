"""Attach the existing beta files to their original GitHub release, without overwrites."""
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile
from urllib.request import urlopen

REPO = "NabuxAi/nabu-desktop-commander"
TAG = "mobile-v0.7.0-beta.6"
RELEASE_ID = 503922861
COMMIT = "63b3278d007e198233dcb30922ab3712afc9065ed8f0004cff414fced9015343"
BASE = f"https://raw.githubusercontent.com/{REPO}/{COMMIT}/downloads/{TAG}"
SUMS = "ab6524662efb6a12dfca733c228d0743c471e5542a9fe3c2b354904cc88d0930"


def download(root):
    def fetch(name, digest):
        with urlopen(f"{BASE}/{name}", timeout=60) as response:
            data = response.read(32 * 1024 * 1024)
        if hashlib.sha256(data).hexdigest() != digest:
            raise ValueError(f"File failed verification. Stopped before upload of {name}.")
        (root / name).write_bytes(data)
        return data

    manifest = fetch("SHA256SUMS", SUMS)
    expected = {}
    for line in manifest.decode("ascii").splitlines():
        digest, name = line.split("  ")
        if Path(name).name != name or not name.startswith("Nabu-"):
            raise ValueError("Invalid filename")
        fetch(name, digest)
        expected[name] = digest
    expected["SHA256SUMS"] = SUMS
    print(f"Verified all {len(expected)} original files from {TAG}.", flush=True)
    return expected


def missing(expected):
    release = json.loads(subprocess.check_output(
        ["gh", "api", f"repos/{REPO}/releases/tags/{TAG}"]))
    if release["id"] != RELEASE_ID or release["tag_name"] != TAG or release["draft"]:
        raise ValueError("Unexpected GitHub release")
    pending = dict(expected)
    for asset in release["assets"]:
        name = asset["name"]
        if name not in expected:
            continue
        actual = asset.get("digest")
        if not actual:
            data = subprocess.check_output(["gh", "release", "download", TAG, "--repo", REPO,
                                            "--pattern", name, "--output", "-"])
            actual = "sha256:" + hashlib.sha256(data).hexdigest()
        if asset["state"] != "uploaded" or actual != "sha256:" + expected[name]:
            raise ValueError(f"Conflicting asset {name}. No files were replaced.")
        pending.pop(name)
    return list(pending)


def sync(upload):
    with tempfile.TemporaryDirectory(prefix="nabu-assets-") as tmp:
        root = Path(tmp)
        expected = download(root)
        if not upload:
            return
        pending = missing(expected)
        if pending:
            # GitHub may accept a subset before a network failure. A rerun fills the gaps.
            subprocess.run(["gh", "release", "upload", TAG, "--repo", REPO,
                            *(root / name for name in pending)], check=True)
            if missing(expected):
                raise ValueError("Some assets are still missing. Retry the assets command.")
        print(f"Verified {len(expected)} attached files at https://github.com/{REPO}/releases/tag/{TAG}")
