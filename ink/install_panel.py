"""Per-user installation. Optional Windows app grant requires a local review."""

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
VERSION = "0.7.0-beta.20"
NAME = "Nabu Pilot " + VERSION


def destination():
    if sys.platform == "darwin":
        return Path.home() / "Library/Application Support/NabuPilot" / VERSION
    if sys.platform == "win32":
        return Path(os.environ["LOCALAPPDATA"]) / "NabuPilot" / VERSION
    if sys.platform == "linux" and platform.machine().lower() in ("x86_64", "amd64"):
        return Path.home() / ".local/share/NabuPilot" / VERSION
    raise RuntimeError("Unsupported platform. The Linux package needs x86-64.")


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
        if (dst / "commander.icns").is_file():
            shutil.copyfile(dst / "commander.icns", folder / "Resources/commander.icns")
        meta = dict(
            CFBundleName="Nabu Pilot",
            CFBundleDisplayName="Nabu Pilot",
            CFBundlePackageType="APPL",
            CFBundleExecutable="NabuPilot",
            CFBundleIconFile="commander.icns",
            CFBundleIdentifier="com.nabuxai.nabupilot.desktop",
            CFBundleShortVersionString="0.7.0",
            CFBundleVersion="718",
            NSMicrophoneUsageDescription="Recognize spoken commands locally while the microphone is enabled.",
            NSHighResolutionCapable=True,
        )
        if not (folder / "Resources/commander.icns").is_file():
            meta.pop("CFBundleIconFile")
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
    if(Test-Path -LiteralPath $path){
        $old=$shell.CreateShortcut($path)
        if ($old.TargetPath -eq (Join-Path $base '.venv\Scripts\pythonw.exe') -and $old.Arguments -eq ('"'+(Join-Path $base 'nabu_ink.py')+'"')) {exit 0}
        throw "A different Start menu shortcut already has this name."
    }
    $link=$shell.CreateShortcut($path)
    $link.TargetPath=Join-Path $base '.venv\Scripts\pythonw.exe'
    $link.Arguments='"'+(Join-Path $base 'nabu_ink.py')+'"'
    $link.WorkingDirectory=$base
    if(Test-Path -LiteralPath (Join-Path $base 'commander.ico')) { $link.IconLocation=(Join-Path $base 'commander.ico')+',0' }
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


def linux_link(dst):
    folder = Path.home() / ".local/share/applications"
    folder.mkdir(parents=True, exist_ok=True)
    target = folder / ("com.nabuxai.Pilot-" + VERSION + ".desktop")
    if any(c in str(dst) for c in '\n\r"\\$' + chr(96) + '%'):
        raise ValueError("Unsupported character in home directory")
    exe = dst / ".venv/bin/python"
    data = (
        "[Desktop Entry]\nType=Application\nName=" + NAME + "\n"
        + 'Exec="' + str(exe) + '" "' + str(dst / "nabu_ink.py") + '"\n'
        + 'TryExec=' + str(exe) + '\n'
        + 'Icon=' + str(dst / "commander.svg") + '\n'
        + "Terminal=false\nCategories=Utility;Graphics;\n"
    )
    if target.is_symlink():
        raise FileExistsError(target)
    if not target.exists():
        with target.open("x", encoding="utf-8") as out:
            out.write(data)
    elif target.read_text("utf-8") != data:
        raise FileExistsError(target)
    return target


def install():
    dst = destination()
    print("Installing", NAME, "in", dst, flush=True)
    copy_bundle(ROOT, dst)
    arch = "arm64" if platform.machine().lower() in ("arm64", "aarch64") else "amd64"
    if sys.platform == "darwin":
        (dst / "bin" / ("nabu-darwin-" + arch)).chmod(0o755)
        chrome=dst/"bin"/("nabuchrome-"+arch)
        if chrome.is_file():chrome.chmod(0o755)
    elif sys.platform == "linux":
        if platform.machine().lower() not in ("amd64", "x86_64"):
            raise RuntimeError("Linux x86-64 required")
        (dst / "bin/nabu-linux-amd64").chmod(0o755)
    elif arch != "amd64":
        raise RuntimeError("This Windows build requires x64")
    subprocess.run(
        [sys.executable, str(dst / "start.py"), "--setup-only"], cwd=dst, check=True
    )
    if sys.platform == "darwin":
        path = mac_app(dst, Path.home() / "Applications")
        subprocess.run(["/usr/bin/open", str(path)], check=True)
    elif sys.platform == "linux":
        print("Applications menu entry", linux_link(dst), flush=True)
        if os.environ.get("XDG_SESSION_TYPE") == "wayland":
            print("Use an X11 session for the screen overlay and desktop control.")
    else:
        windows_link(dst)
        arguments=[]
        if "--review-cloud" in sys.argv[1:]:
            result = subprocess.run(
                [str(dst / ".venv/Scripts/python.exe"), "-E", "-s", str(dst / "launch_settings.py")],
                cwd=dst,
            )
            if result.returncode==11:
                print("Installed. Start the new shortcut after closing the old Pilot.")
                return
            if result.returncode not in (0,10):
                raise RuntimeError("The local access dialog failed to launch.")
            arguments=["--listen-once"] if result.returncode==10 else ["--cloud-open"]
        subprocess.Popen(
            [str(dst / ".venv/Scripts/pythonw.exe"), str(dst / "nabu_ink.py"), *arguments],
            cwd=dst,
            creationflags=subprocess.CREATE_NO_WINDOW,
        )
    print("Installed", NAME, flush=True)


if __name__ == "__main__":
    install()
