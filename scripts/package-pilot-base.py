"""Build a clean Windows x64 and universal Mac Pilot base with the in-tree agent."""

import argparse
import hashlib
import json
import os
import re
from pathlib import Path
import shutil
import subprocess
import sys
import tarfile
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "ink"))
import pilot_updates as updates
from install_panel import verify


def windows_origin(value):
    # Only a host chosen by the person building a private Windows bundle.
    # Keep whitespace, quotes and linker flags out of the Go linker argument.
    if not re.fullmatch(r"https://[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.chatgpt\.site", value):
        raise ValueError("Expected an owner-only https://<site>.chatgpt.site origin")
    return value


def native(base, system, arch, name, package, origin=None):
    flags = f"-s -w -X main.version={updates.VERSION}"
    if origin is not None:
        if system != "windows" or package != ".":
            raise ValueError("Private site is for the Windows agent only")
        flags += " -X main.accessOrigin=" + windows_origin(origin)
    subprocess.run(
        [
            "go", "build", "-trimpath", "-buildvcs=false",
            "-ldflags", flags,
            "-o", str(base / name), package,
        ],
        cwd=ROOT / "src",
        env=dict(os.environ, CGO_ENABLED="0", GOOS=system, GOARCH=arch),
        check=True,
    )


def speech(base, assets):
    """Only include the pinned models, Python source distribution and notices."""
    dst = base / "tiny-fa"
    src = dst / "source"
    src.mkdir(parents=True)
    catalog = json.loads((base / "catalog.json").read_text("utf8"))
    packs = json.loads((base / "tiny-packs.json").read_text("utf8"))["packs"]
    files = {r["file"]: r["sha256"] for r in catalog if r["tier"] == "tinyasr"}
    for name in ("ar.tzf.gz", "en-ru-uk.tzf.gz"):
        files[name] = packs[name]["sha256"]
    archive = "tinyasr-0.2.0.tar.gz"
    files[archive] = "f39c8d30e19eb3864e2cee4b2c545d82adda86744664e5fcf7705c9694efaf35"
    for name, expected in files.items():
        dest = (src if name == archive else dst) / name
        shutil.copyfile(assets / name, dest)
        if hashlib.sha256(dest.read_bytes()).hexdigest() != expected:
            raise ValueError(f"Unexpected digest for {name}")
    with tarfile.open(src / archive) as tar:
        for name in ("LICENSE", "LICENSE-SILERO", "NOTICE.md", "THIRD_PARTY_LICENSES"):
            with tar.extractfile("tinyasr-0.2.0/" + name) as notice:
                (src / name).write_bytes(notice.read())
    # Include the exact corresponding tracked sources and build scripts.
    subprocess.run(
        ["git", "archive", "--format=zip", "--output", str(src / "Pilot-source.zip"), "HEAD"],
        cwd=ROOT, check=True,
    )


def build(output, mac=False, assets=None, origin=None):
    if origin is not None:
        if mac:
            raise ValueError("The Mac bundle does not include Windows Access")
        windows_origin(origin)
    output.mkdir(exist_ok=True, parents=True)
    with tempfile.TemporaryDirectory() as tmp:
        base = Path(tmp) / "Pilot"
        base.mkdir()
        files = (
            updates.MODULES
            | set(updates.FROZEN)
            | {
                "commander.svg",
                "Vazirmatn.ttf",
                "Vazirmatn-OFL.txt",
                "README.md",
                "Install-Mac.command",
                "Start-Mac.command",
            }
        )
        if not mac:
            files |= {"Install-Windows.cmd", "Start-Windows.cmd", "Listen-Windows.cmd"}
        for name in sorted(files):
            shutil.copy2(updates.ROOT / name, base / name)
        (base / "bin").mkdir()
        shutil.copyfile(ROOT / "LICENSE", base / "LICENSE")
        shutil.copytree(ROOT / "chrome/extension", base / "Chrome")
        shutil.copyfile(ROOT / "chrome/README.md", base / "Chrome/README.md")
        for arch in ("arm64", "amd64"):
            native(base, "darwin", arch, f"bin/nabu-darwin-{arch}", ".")
            native(base, "darwin", arch, f"bin/nabuchrome-{arch}", "./cmd/chrome-pilot")
        if not mac:
            native(base, "windows", "amd64", "bin/nabu-windows-amd64.exe", ".", origin)
            native(base, "windows", "amd64", "NabuChrome.exe", "./cmd/chrome-pilot")
            native(base, "windows", "amd64", "NabuPilot.exe", "./cmd/pilot-launcher")
        if assets:
            speech(base, assets)
        checksums = {
            p.relative_to(base).as_posix(): hashlib.sha256(p.read_bytes()).hexdigest()
            for p in sorted(base.rglob("*"))
            if p.is_file()
        }
        (base / "bundle.json").write_text(
            json.dumps(
                {"version": updates.VERSION, "files": checksums}, sort_keys=True
            ),
            encoding="utf8",
        )
        verify(base)
        if updates.compatibility(base) != updates.compatibility(updates.ROOT):
            raise ValueError("Incomplete runtime")
        kind = "Mac" if mac else "Base"
        if origin:
            kind = "PrivateBase"
        path = output / f"Nabu-Pilot-{kind}-{updates.VERSION}.zip"
        with zipfile.ZipFile(path, "w", zipfile.ZIP_DEFLATED) as archive:
            for name in sorted([*checksums, "bundle.json"]):
                item = zipfile.ZipInfo("Pilot/" + name)
                item.create_system = 3
                executable = name.startswith("bin/") or name.endswith(".command")
                item.external_attr = (0o100755 if executable else 0o100644) << 16
                archive.writestr(item, (base / name).read_bytes(), zipfile.ZIP_DEFLATED)
        print(path, hashlib.sha256(path.read_bytes()).hexdigest())


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--mac", action="store_true", help="Only package the two Mac targets")
    parser.add_argument("--tiny-models", type=Path, help="Directory of verified TinyASR assets")
    parser.add_argument("--windows-access-origin", type=windows_origin,
                        help="Bind a private build to your owner-only Windows Access site")
    args = parser.parse_args()
    if args.windows_access_origin and args.mac:
        parser.error("Windows Access requires the Windows core")
    if args.tiny_models and subprocess.check_output(["git", "status", "--porcelain", "--untracked-files=no"], cwd=ROOT):
        parser.error("Commit tracked changes before bundling corresponding source")
    build(args.out.resolve(), args.mac, args.tiny_models, args.windows_access_origin)
