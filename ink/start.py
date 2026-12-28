"""First-use installer and launcher for the optional Nabu Ink companion."""

import hashlib
from pathlib import Path
import os
import platform
import shutil
import subprocess
import sys
import tempfile
import urllib.request
import venv
import zipfile

ROOT = Path(__file__).resolve().parent
MODEL = "vosk-model-small-fa-0.42"
DIGEST = "977cb5faa538f3a835ccfd35f5f6d8284b5c450b89c700b9bd4736b66536ad46"


def prepare_model():
    if (ROOT / MODEL / "am/final.mdl").is_file():
        return
    print("Downloading the Persian speech model (53 MB) …", flush=True)
    with tempfile.TemporaryDirectory(dir=ROOT) as tmp:
        archive = Path(tmp) / "speech.zip"
        with (
            urllib.request.urlopen(
                "https://alphacephei.com/vosk/models/" + MODEL + ".zip", timeout=90
            ) as response,
            archive.open("wb") as out,
        ):
            shutil.copyfileobj(response, out)
        if hashlib.sha256(archive.read_bytes()).hexdigest() != DIGEST:
            raise RuntimeError("Unexpected model archive. Please retry later.")
        with zipfile.ZipFile(archive) as z:
            z.extractall(tmp)
        (Path(tmp) / MODEL).rename(ROOT / MODEL)


def build_helper():
    # A checkout can build the same local helper distributed in preview bundles.
    system = {"win32": "windows", "darwin": "darwin", "linux": "linux"}[sys.platform]
    arch = "arm64" if platform.machine().lower() in ("arm64", "aarch64") else "amd64"
    exe = ROOT / "bin" / (f"nabu-{system}-{arch}" + (".exe" if os.name == "nt" else ""))
    if exe.is_file():
        return
    source = ROOT.parent / "src"
    if not (source / "ink_assist.go").is_file() or not shutil.which("go"):
        print(
            "Pilot helper missing. Use a binary preview bundle or install Go 1.25+ in a source checkout."
        )
        return
    from install_panel import VERSION
    exe.parent.mkdir(exist_ok=True)
    subprocess.run(
        [
            "go",
            "build",
            "-trimpath",
            "-ldflags",
            f"-s -w -X main.version={VERSION}",
            "-o",
            str(exe),
            ".",
        ],
        cwd=source,
        check=True,
    )


def setup():
    if not (3, 9) <= sys.version_info[:2] <= (3, 13):
        raise SystemExit(
            "Install Python 3.12 (64-bit) or uv, then reopen this launcher."
        )
    if sys.maxsize < 2**32:
        raise SystemExit("Use 64-bit Python.")
    env = ROOT / ".venv"
    binary = env / ("Scripts/python.exe" if os.name == "nt" else "bin/python")
    req = ROOT / "requirements.txt"
    stamp = env / "ink-version"
    expected = hashlib.sha256(req.read_bytes()).hexdigest() + platform.machine()
    ready = binary.is_file() and stamp.is_file() and stamp.read_text() == expected
    if ready and "--setup-only" not in sys.argv:
        # On a normal launch an unavailable speech CDN must not block Cloud.
        # Model settings and an explicit setup still support retries.
        build_helper()
        return binary
    if not ready:
        print("Nabu Ink · Setting up a private Python environment …", flush=True)
        venv.EnvBuilder(with_pip=True).create(env)
        subprocess.run(
            [
                str(binary),
                "-m",
                "pip",
                "install",
                "--disable-pip-version-check",
                "-r",
                str(req),
            ],
            check=True,
        )
        stamp.write_text(expected)
    if sys.platform=="darwin" and (ROOT/"tiny-fa").is_dir() and platform.machine().lower()=="arm64" and sys.version_info>=(3,12) and int(platform.mac_ver()[0].split(".")[0] or 0)>=14:
        try:
            subprocess.run([str(binary),"-c","import tinyasr"],check=True,stderr=subprocess.DEVNULL)
        except subprocess.CalledProcessError:
            try:subprocess.run([str(binary),"-m","pip","install","--only-binary=:all:","tinyasr==0.2.0"],check=True)
            except subprocess.CalledProcessError:print("TinyASR unavailable. Continue with Whisper.",flush=True)
    if sys.platform in ("win32","darwin"):
        print("Preparing multilingual speech recognition (Whisper Tiny, 75 MiB)…",flush=True)
        try:
            subprocess.run([str(binary),"-c","import models,threading; models.install(['whisper-tiny'],lambda *args:None,threading.Event())"],cwd=ROOT,check=True)
        except subprocess.CalledProcessError:
            print("Whisper unavailable. Retry in Model settings.",flush=True)
    try:
        prepare_model()
    except Exception as error:
        print("Vosk unavailable. Other installed recognizers remain available.", error, flush=True)
    build_helper()
    return binary


if __name__ == "__main__":
    python = setup()
    if "--setup-only" not in sys.argv:
        gui = python.with_name("pythonw.exe") if os.name == "nt" else python
        subprocess.Popen(
            [str(gui), str(ROOT / "nabu_ink.py")] + (["--listen-once"] if sys.platform=="win32" and "--listen-once" in sys.argv[1:] else []),
            cwd=ROOT,
            stdin=subprocess.DEVNULL,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            start_new_session=os.name != "nt",
            creationflags=getattr(subprocess, "CREATE_NO_WINDOW", 0),
        )
