"""Device-local model planner, verified downloads and isolated llama.cpp runtime."""

from dataclasses import dataclass
import hashlib
import json
import os
from pathlib import Path
import platform
import shutil
import subprocess
import sys
import tarfile
import tempfile
import urllib.request
import zipfile

import psutil

HERE = Path(__file__).resolve().parent
CACHE = Path.home() / ".nabu-ink-models"
CATALOG = json.loads((HERE / "catalog.json").read_text("utf-8"))
GB = 1 << 30
NO_WINDOW = getattr(subprocess, "CREATE_NO_WINDOW", 0)


@dataclass(frozen=True)
class Hardware:
    os: str
    arch: str
    cores: int
    ram: float
    available: float
    vram: float
    disk: float
    tiny: bool


def probe():
    system, arch = platform.system(), platform.machine().lower()
    arm = arch in ("arm64", "aarch64")
    gpu = 0
    if system in ("Windows", "Linux") and shutil.which("nvidia-smi"):
        try:
            result = subprocess.check_output(
                ["nvidia-smi", "--query-gpu=memory.free", "--format=csv,noheader,nounits"],
                timeout=3,
                text=True,
                stderr=subprocess.DEVNULL,
                creationflags=NO_WINDOW,
            )
            gpu = max(float(line.strip()) / 1024 for line in result.splitlines())
        except (ValueError, OSError, subprocess.SubprocessError):
            pass
    mem = psutil.virtual_memory()
    native = (system == "Windows" and arch in ("amd64", "x86_64") and bundled_tiny()) or (system == "Linux" and arch == "x86_64") or (
        system == "Darwin" and arm and int(platform.mac_ver()[0].split(".")[0] or 0) >= 14
    )
    return Hardware(
        system,
        "arm64" if arm else "x64",
        os.cpu_count() or 1,
        mem.total / GB,
        mem.available / GB,
        gpu,
        shutil.disk_usage(Path.home()).free / GB,
        native and sys.version_info >= (3, 12),
    )


def runtime(h):
    if h.os == "Darwin":
        return "runtime-macos-" + h.arch
    if h.os == "Windows" and h.arch == "x64":
        return "runtime-win-vulkan-x64" if h.vram >= 3 else "runtime-win-cpu-x64"
    if h.os == "Linux" and h.arch == "x64":
        return "runtime-ubuntu-x64"


def packages(name):
    return [row for row in CATALOG if row["tier"] == name]


def required(names):
    return sum(row["size"] for name in names for row in packages(name) if not present(row, check=False))


def fits(h, names):
    return h.disk >= required(names) / GB + 0.75


def plan(h):
    """Use available memory, not only installed RAM. Conservative estimates."""
    speech = "vosk"
    whisper = (
        "whisper-small"
        if h.available >= 9 and h.cores >= 8
        else "whisper-base"
        if h.available >= 4 and h.cores >= 4
        else "whisper-tiny"
    )
    if h.tiny and fits(h, ["tinyasr"]):
        speech = "tinyasr"
    elif h.available >= 1.2 and fits(h, [whisper]):
        speech = whisper
    elif h.available >= 1.2 and fits(h, ["whisper-tiny"]):
        speech = "whisper-tiny"
    vision = ""
    if runtime(h) and h.cores >= 4 and h.ram >= 7.4:
        if h.os == "Darwin" and h.arch == "arm64":
            available = min(h.ram * 0.65, h.available - 0.65)
        elif h.os == "Windows" and h.vram >= 3:
            available = h.vram if h.available >= 3 else 0
        else:
            available = min(3, h.available - 1.25)
        # Reserve memory for speech, desktop, context and the vision projector.
        for tier, threshold in [(32, 26), (8, 9), (4, 5), (2, 3)]:
            name = f"guiowl-{tier}b"
            if available >= threshold and fits(h, [runtime(h), name, speech]):
                vision = name
                break
    return speech, vision, whisper


def digest(path):
    h = hashlib.sha256()
    with path.open("rb") as f:
        for block in iter(lambda: f.read(2**20), b""):
            h.update(block)
    return h.hexdigest()


def bundled_tiny():
    return sys.platform=="win32" and (HERE/"tiny-fa/tinyasr.dll").is_file() and all(
        (HERE/"tiny-fa"/row["file"]).is_file() for row in packages("tinyasr")
    )


def language_picker():
    if bundled_tiny():return True
    if sys.platform!="darwin" or sys.version_info<(3,12) or platform.machine().lower() not in ("arm64","aarch64"):return False
    import importlib.util
    return importlib.util.find_spec("tinyasr") is not None and all((HERE/"tiny-fa"/row["file"]).is_file() for row in packages("tinyasr"))

def model_path(row):
    if row["tier"]=="tinyasr" and language_picker():
        return HERE/"tiny-fa"/row["file"]
    return CACHE / row["tier"] / row["file"]


def present(row, check=True):
    path = model_path(row)
    return (
        path.is_file()
        and path.stat().st_size == row["size"]
        and (not check or digest(path) == row["sha256"])
    )


def fetch(row, report, cancel):
    dest = model_path(row)
    dest.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    if present(row):
        return dest
    if row["tier"]=="tinyasr" and bundled_tiny():
        raise ValueError("Damaged Persian model. Reinstall Nabu Pilot.")
    if not row["url"].startswith(
        ("https://github.com/ggml-org/llama.cpp/releases/", "https://huggingface.co/")
    ):
        raise ValueError("unexpected source")
    tmp = dest.with_suffix(dest.suffix + ".part")
    start = tmp.stat().st_size if tmp.is_file() else 0
    if start >= row["size"]:
        start = 0
    req = urllib.request.Request(row["url"], headers={"User-Agent": "NabuInk/2"})
    if start:
        req.add_header("Range", f"bytes={start}-")
    with urllib.request.urlopen(req, timeout=45) as response:
        if not response.url.startswith("https://"):
            raise ValueError("HTTPS required")
        if response.status != 206:
            start = 0
        elif not response.headers.get("Content-Range", "").startswith(f"bytes {start}-"):
            raise ValueError("invalid partial download")
        with tmp.open("ab" if start else "wb") as stream:
            while True:
                if cancel.is_set():
                    raise InterruptedError("cancelled")
                data = response.read(512 * 1024)
                if not data:
                    break
                start += len(data)
                if start > row["size"]:
                    raise ValueError("download too long")
                stream.write(data)
                report(row["tier"], start, row["size"])
    if tmp.stat().st_size != row["size"] or digest(tmp) != row["sha256"]:
        tmp.unlink(missing_ok=True)
        raise ValueError("checksum mismatch")
    tmp.replace(dest)
    return dest


def runtime_path(name):
    (record,) = packages(name)
    folder = CACHE / name / record["sha256"][:12]
    return folder / ("llama-mtmd-cli.exe" if name.startswith("runtime-win") else "llama-mtmd-cli")


def unpack(name, archive):
    # Only the fixed, checksum-pinned llama.cpp distributions are unpacked.
    dest = runtime_path(name)
    if dest.is_file():
        return

    def copy_file(src, filename, folder):
        base = Path(filename).name
        if (
            base
            and base not in (".", "..")
            and (
                base == dest.name
                or any(ext in base.lower() for ext in (".so", ".dylib", ".dll", "license"))
            )
        ):
            with (folder / base).open("wb") as out:
                shutil.copyfileobj(src, out)

    with tempfile.TemporaryDirectory(dir=dest.parent.parent) as tmp:
        root = Path(tmp) / "runtime"
        root.mkdir()
        if archive.suffix == ".zip":
            with zipfile.ZipFile(archive) as z:
                for entry in z.infolist():
                    if not entry.is_dir():
                        with z.open(entry) as fh:
                            copy_file(fh, entry.filename, root)
        else:
            with tarfile.open(archive, "r:gz") as tf:
                for item in tf:
                    if item.isfile() or item.issym() or item.islnk():
                        with tf.extractfile(item) as fh:
                            copy_file(fh, item.name, root)
        (root / dest.name).chmod(0o755)
        if dest.parent.exists():
            raise FileExistsError("incomplete runtime directory")
        root.rename(dest.parent)


def install(names, report, cancel):
    for name in dict.fromkeys(names):
        if name in ("", "vosk"):
            continue
        if not packages(name):
            raise ValueError("unknown package")
        for row in packages(name):
            if cancel.is_set():
                raise InterruptedError("cancelled")
            path = fetch(row, report, cancel)
            if name.startswith("runtime-"):
                unpack(name, path)


def model_files(name):
    if not packages(name) or not all(present(row, check=False) for row in packages(name)):
        raise FileNotFoundError(name)
    return [model_path(row) for row in packages(name)]
