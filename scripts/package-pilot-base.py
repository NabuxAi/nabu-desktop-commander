"""Build a clean Windows x64 and universal Mac Pilot base with the in-tree agent."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "ink"))
import pilot_updates as updates
from install_panel import verify


def build(output):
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
                "Install-Windows.cmd",
                "Start-Mac.command",
                "Start-Windows.cmd",
            }
        )
        for name in sorted(files):
            shutil.copy2(updates.ROOT / name, base / name)
        (base / "bin").mkdir()
        for system, arch in (
            ("windows", "amd64"),
            ("darwin", "arm64"),
            ("darwin", "amd64"),
        ):
            name = f"nabu-{system}-{arch}" + (".exe" if system == "windows" else "")
            subprocess.run(
                [
                    "go",
                    "build",
                    "-ldflags",
                    f"-s -w -X main.version={updates.VERSION}",
                    "-o",
                    str(base / "bin" / name),
                    ".",
                ],
                cwd=ROOT / "src",
                env=dict(
                    os.environ,
                    GOFLAGS=os.getenv("GOFLAGS", "-trimpath"),
                    CGO_ENABLED="0",
                    GOOS=system,
                    GOARCH=arch,
                ),
                check=True,
            )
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
        path = output / ("Nabu-Pilot-Base-" + updates.VERSION + ".zip")
        with zipfile.ZipFile(path, "w", zipfile.ZIP_DEFLATED) as archive:
            for name in sorted([*checksums, "bundle.json"]):
                archive.write(base / name, "Pilot/" + name)
        print(path, hashlib.sha256(path.read_bytes()).hexdigest())


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True)
    build(parser.parse_args().out.resolve())
