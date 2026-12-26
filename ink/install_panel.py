"""Per-user, versioned companion installation. No agent, login item or policy changes."""

import hashlib
import json
import os
from pathlib import Path
import platform
import plistlib
import shlex
import shutil
import subprocess
import sys
from tempfile import TemporaryDirectory

ROOT = Path(__file__).resolve().parent
VERSION = "0.7.0-beta.2"
NAME = "Nabu Pilot " + VERSION


def destination():
    if sys.platform == "darwin":
        return Path.home() / "Library/Application Support/NabuPilot" / VERSION
    if sys.platform == "win32":
        return Path(os.environ["LOCALAPPDATA"]) / "NabuPilot" / VERSION
    raise RuntimeError(
        "Use Start-Mac.command or Start-Windows.cmd on the supported platforms"
    )


def verify(src):
    manifest = json.loads((src / "bundle.json").read_text("utf8"))
    if manifest["version"] != VERSION or not {
        "nabu_ink.py",
        "start.py",
        "commander.svg",
    } <= set(manifest["files"]):
        raise ValueError("Incorrect version or incomplete bundle")
    for rel, digest in manifest["files"].items():
        p = src / rel
        if (
            Path(rel).is_absolute()
            or ".." in Path(rel).parts
            or p.is_symlink()
            or not p.resolve().is_relative_to(src.resolve())
        ):
            raise ValueError("Invalid path in bundle")
        if not p.is_file() or hashlib.sha256(p.read_bytes()).hexdigest() != digest:
            raise ValueError("Damaged file " + rel)
    return manifest


def copy_bundle(src, dst):
    manifest = verify(src)
    if dst.exists():
        # Never replace a different install or user data during a retry.
        if dst.is_symlink() or verify(dst) != manifest:
            raise RuntimeError("Choose a fresh, unmodified version folder")
        return
    dst.parent.mkdir(parents=True, exist_ok=True)
    with TemporaryDirectory(dir=dst.parent) as tmp:
        staging = Path(tmp) / "new"
        for rel in list(manifest["files"]) + ["bundle.json"]:
            out = staging / rel
            out.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(src / rel, out)
        verify(staging)
        staging.rename(dst)


def mac_app(dst, apps):
    target = apps / (NAME + ".app")
    apps.mkdir(exist_ok=True, parents=True)
    if target.exists():
        raise FileExistsError("Already installed. Launch " + str(target))
    with TemporaryDirectory(dir=apps) as tmp:
        root = Path(tmp) / "app"
        folder = root / "Contents"
        (folder / "MacOS").mkdir(parents=True)
        (folder / "Resources").mkdir()
        shutil.copyfile(dst / "commander.icns", folder / "Resources/commander.icns")
        meta = dict(
            CFBundleName="Nabu Pilot",
            CFBundleDisplayName="Nabu Pilot",
            CFBundlePackageType="APPL",
            CFBundleExecutable="NabuPilot",
            CFBundleIconFile="commander.icns",
            CFBundleIdentifier="com.nabuxai.nabupilot.desktop",
            CFBundleShortVersionString="0.7.0",
            CFBundleVersion="702",
            NSMicrophoneUsageDescription="Recognize spoken commands locally while the microphone is enabled.",
            NSHighResolutionCapable=True,
        )
        (folder / "Info.plist").write_bytes(plistlib.dumps(meta))
        runner = folder / "MacOS/NabuPilot"
        runner.write_text(
            "#!/bin/sh\nset -eu\ncd "
            + shlex.quote(str(dst))
            + "\nexec .venv/bin/python nabu_ink.py\n"
        )
        runner.chmod(0o755)
        root.rename(target)
    return target


def windows_link(dst):
    # Pass data through the environment, never interpolate paths into script code.
    command = r"""
    $ErrorActionPreference='Stop'
    $base=$env:NABU_PILOT_FOLDER
    $shell=New-Object -ComObject WScript.Shell
    $path=Join-Path ([Environment]::GetFolderPath('Programs')) ($env:NABU_PILOT_LABEL+'.lnk')
    if(Test-Path -LiteralPath $path){throw "Already installed. Open Nabu Pilot from the Start menu."}
    $link=$shell.CreateShortcut($path)
    $link.TargetPath=Join-Path $base '.venv\Scripts\pythonw.exe'
    $link.Arguments='"'+(Join-Path $base 'nabu_ink.py')+'"'
    $link.WorkingDirectory=$base
    $link.IconLocation=(Join-Path $base 'commander.ico')+',0'
    $link.Description='Nabu Desktop Commander'
    $link.Save()
    if(!(Test-Path -LiteralPath $path)){throw "Failed to create shortcut"}
    """
    shell = (
        Path(os.environ["SystemRoot"])
        / "System32/WindowsPowerShell/v1.0/powershell.exe"
    )
    subprocess.run(
        [str(shell), "-NoProfile", "-NonInteractive", "-Command", command],
        check=True,
        env=dict(os.environ, NABU_PILOT_FOLDER=str(dst), NABU_PILOT_LABEL=NAME),
    )


def install():
    dst = destination()
    print("Installing", NAME, "in", dst, flush=True)
    copy_bundle(ROOT, dst)
    arch = "arm64" if platform.machine().lower() in ("arm64", "aarch64") else "amd64"
    if sys.platform == "darwin":
        (dst / "bin" / ("nabu-darwin-" + arch)).chmod(0o755)
    elif arch != "amd64":
        raise RuntimeError("This Windows build requires x64")
    subprocess.run(
        [sys.executable, str(dst / "start.py"), "--setup-only"], cwd=dst, check=True
    )
    if sys.platform == "darwin":
        path = mac_app(dst, Path.home() / "Applications")
        subprocess.run(["/usr/bin/open", str(path)], check=True)
    else:
        windows_link(dst)
        subprocess.Popen(
            [str(dst / ".venv/Scripts/pythonw.exe"), str(dst / "nabu_ink.py")],
            cwd=dst,
            creationflags=subprocess.CREATE_NO_WINDOW,
        )
    print("Installed", NAME, flush=True)


if __name__ == "__main__":
    install()
