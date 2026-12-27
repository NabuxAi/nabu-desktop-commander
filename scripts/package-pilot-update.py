"""Build a deterministic, platform-neutral Pilot application update from this checkout."""

import argparse
import io
import json
import subprocess
import sys
import zipfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "ink"))
import pilot_updates as pu


def build(version):
    if pu.number(version) <= pu.number(pu.VERSION):
        raise SystemExit(f"Use a later Pilot beta than {pu.VERSION}")
    manifest = {
        "app": "NabuPilot",
        "version": version,
        "runtime": pu.compatibility(pu.ROOT),
    }
    if (
        manifest["runtime"]
        != "0daba66f302801c384a18929283043d1dc0e843fbf550681c3687627eec50e6b"
    ):
        raise SystemExit(
            "Runtime has changed. Build a new full installer for this release."
        )
    files = {
        name: (pu.ROOT / name).read_bytes().replace(b"\r\n", b"\n")
        for name in pu.MODULES
    }
    files["pilot.json"] = json.dumps(manifest, sort_keys=True).encode()
    stream = io.BytesIO()
    with zipfile.ZipFile(stream, "w") as archive:
        for name in sorted(files):
            item = zipfile.ZipInfo(name)
            item.external_attr = 0o100644 << 16
            archive.writestr(item, files[name], compress_type=zipfile.ZIP_DEFLATED)
    data = stream.getvalue()
    ref = {"version": version, "size": len(data), "sha256": pu.digest(data)}
    pu.validate(pu.ROOT, ref, data)
    return ref, data


def command(*args):
    return subprocess.check_output(args, cwd=ROOT, text=True).strip()


def publish(path, ref):
    # Publish only a tag already reviewed and pushed to the official repository.
    tag = "pilot-v" + ref["version"]
    endpoint = "repos/" + pu.REPO
    if command(
        "git", "status", "--porcelain", "--", "ink", "scripts/package-pilot-update.py"
    ):
        raise SystemExit("Commit changes before publishing")
    commit = command("git", "rev-parse", "HEAD")
    remote = command("gh", "api", endpoint + "/commits/" + tag, "--jq", ".sha")
    if remote != commit:
        raise SystemExit("The remote release tag does not match HEAD")
    if (
        command("gh", "api", endpoint + "/immutable-releases", "--jq", ".enabled")
        != "true"
    ):
        raise SystemExit("The repository must have immutable releases enabled")
    command(
        "gh",
        "release",
        "create",
        tag,
        str(path),
        "--repo",
        pu.REPO,
        "--verify-tag",
        "--draft",
        "--prerelease",
        "--latest=false",
        "--title",
        "Nabu Pilot " + ref["version"],
        "--notes",
        "Desktop application update for the compatible Pilot beta runtime.",
    )
    api = endpoint + "/releases/tags/" + tag
    drafts = [
        r
        for r in json.loads(command("gh", "api", endpoint + "/releases?per_page=100"))
        if r["draft"] and r["tag_name"] == tag
    ]
    if len(drafts) != 1:
        raise SystemExit("Expected a single staged release. Left unpublished.")
    draft = drafts[0]
    assets = draft["assets"]
    if (
        draft["draft"] is not True
        or len(assets) != 1
        or assets[0]["name"] != path.name
        or assets[0]["size"] != ref["size"]
        or assets[0]["digest"] != "sha256:" + ref["sha256"]
    ):
        raise SystemExit("Draft asset mismatch. Left unpublished.")
    command(
        "gh",
        "release",
        "edit",
        tag,
        "--repo",
        pu.REPO,
        "--draft=false",
        "--latest=false",
    )
    if pu.select([json.loads(command("gh", "api", api))], pu.number(pu.VERSION)) != ref:
        raise SystemExit("Release verification failed")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("version")
    parser.add_argument("--out", type=Path, default=Path.cwd())
    parser.add_argument(
        "--publish", action="store_true", help="Publish the already tagged build via gh"
    )
    args = parser.parse_args()
    ref, data = build(args.version)
    path = args.out.resolve() / pu.filename(args.version)
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_bytes(data)
    print(path, ref["size"], ref["sha256"])
    if args.publish:
        publish(path, ref)


if __name__ == "__main__":
    main()
