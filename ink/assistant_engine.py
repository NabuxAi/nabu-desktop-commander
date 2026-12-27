"""Nabu Pilot integration. Each inference is cancellable and runs on this device."""

from desktop_locale import tr
import json
import os
from pathlib import Path
import platform
import subprocess
import sys
import tempfile
import threading
import time
from PySide6.QtCore import QThread, Signal

import models


def binary():
    arch = "arm64" if platform.machine().lower() in ("aarch64", "arm64") else "amd64"
    system = {"win32": "windows", "darwin": "darwin", "linux": "linux"}[sys.platform]
    exe = f"nabu-{system}-{arch}" + (".exe" if system == "windows" else "")
    return models.HERE / "bin" / exe


def pilot(request, cfg=None):
    cmd = [str(binary()), "pilot", "ink"]
    if cfg:
        cmd.extend(["--config", str(cfg)])
    p = subprocess.run(
        cmd,
        input=json.dumps(request, ensure_ascii=False).encode(),
        capture_output=True,
        timeout=11,
        creationflags=models.NO_WINDOW,
    )
    if p.returncode:
        raise RuntimeError("Nabu Pilot rejected the step or desktop permissions are missing")
    return json.loads(p.stdout)


def run_command(argv, cancel, timeout, env=None):
    with subprocess.Popen(
        argv,
        stdin=subprocess.DEVNULL,
        stdout=subprocess.PIPE,
        stderr=subprocess.DEVNULL,
        env=env,
        creationflags=models.NO_WINDOW,
    ) as proc:
        until = time.monotonic() + timeout
        while True:
            if cancel.is_set() or time.monotonic() >= until:
                proc.kill()
                proc.communicate()
                if cancel.is_set():
                    raise InterruptedError("cancelled")
                raise TimeoutError("operation timed out")
            try:
                out, _ = proc.communicate(timeout=0.16)
                break
            except subprocess.TimeoutExpired:
                continue
        if proc.returncode:
            raise RuntimeError("process failed")
        return out.decode("utf-8", errors="replace")


def infer(task, png, pointer, history, settings, cancel):
    rt = models.runtime_path(settings["runtime"])
    if settings.get("custom"):
        weights, projector = map(Path, settings["custom"])
    else:
        files = models.model_files(settings["vision"])
        weights = next(p for p in files if "Q4_K_M" in p.name)
        projector = next(p for p in files if "mmproj" in p.name)
    if not all(f.is_file() for f in (rt, weights, projector, binary())):
        raise FileNotFoundError("missing Pilot or vision model")
    prompt = pilot(dict(op="prompt", task=task, history=history[-12:], observe=bool(settings.get("custom"))))
    env = dict(os.environ)
    if sys.platform == "linux":
        env["LD_LIBRARY_PATH"] = str(rt.parent)
    with tempfile.TemporaryDirectory(prefix="NabuInk-") as tmp:
        image = Path(tmp) / "frame.png"
        message = Path(tmp) / "task.txt"
        image.write_bytes(png)
        message.write_text(prompt["prompt"], encoding="utf-8")
        args = [
            str(rt),
            "-m",
            str(weights),
            "--mmproj",
            str(projector),
            "--image",
            str(image),
            "-sys",
            prompt["system"],
            "-f",
            str(message),
            "--temp",
            "0",
            "--no-warmup",
            "-t",
            str(min(os.cpu_count() or 2, 6)),
            "-c",
            "4096",
            "-n",
            "220",
        ]
        text = run_command(args, cancel, 180, env)
    if cancel.is_set():
        raise InterruptedError()
    return pilot(dict(op="parse", output=text, pointer=pointer))


class Worker(QThread):
    success = Signal(object)
    failure = Signal(str)
    progress = Signal(str)

    def __init__(self, owner, fn):
        super().__init__(owner)
        self.fn = fn
        self.cancel = threading.Event()

    def run(self):
        try:
            value = self.fn(self.cancel, self.progress.emit)
        except Exception as error:
            if not self.cancel.is_set():
                self.failure.emit(type(error).__name__ + " · " + str(error)[:140])
        else:
            if not self.cancel.is_set():
                self.success.emit(value)
        finally:
            self.fn = None


def install(settings, cancel, status):
    names = [settings["speech"]]
    if settings.get("fallback"):
        names.append(settings["fallback"])
    if settings.get("vision"):
        names.append(settings["runtime"])
        if not settings.get("custom"):
            names.append(settings["vision"])
    if not models.fits(models.probe(), names):
        raise ValueError(tr('فضای خالی کافی نیست'))
    speech = [n for n in names if n.startswith(("whisper-", "tinyasr"))]
    if speech:
        if sys.prefix == sys.base_prefix:
            raise ValueError("Use the Nabu Ink launcher to set up an isolated environment")
        status(tr('نصب موتور گفتار در محیط برنامه…'))
        reqs = (models.HERE / "speech-requirements.txt").read_text().splitlines()
        deps = []
        if "tinyasr" in speech and not models.bundled_tiny():
            deps.append(reqs[1].split(";")[0].strip())
        if any(n.startswith("whisper-") for n in speech):
            deps.append(reqs[0])
        import importlib.util

        missing = [
            dep for dep in deps if not importlib.util.find_spec(dep.split("==")[0].replace("-", "_"))
        ]
        if missing:
            run_command(
                [
                    sys.executable,
                    "-m",
                    "pip",
                    "install",
                    "--disable-pip-version-check",
                    "--only-binary=:all:",
                    *missing,
                ],
                cancel,
                800,
            )

    def report(name, n, total):
        status(f"{name}    {n * 100 // total}%    {n // 1048576} / {total // 1048576} MiB")

    models.install(names, report, cancel)
    return settings
