"""Local filename search. No file contents or search results leave the device."""

import os
from pathlib import Path
import re
import sys


def roots(home):
    paths = [
        home / s
        for s in (
            "Downloads",
            "Documents",
            "Desktop",
            "Models",
            "models",
            "Projects",
            "Nabu",
            "Developer",
            "Code",
            "AI",
            ".cache/huggingface/hub",
            ".lmstudio/models",
            ".nabu-ink-models",
        )
    ]
    if sys.platform == "darwin":
        paths.append(home / "Library/Application Support/NabuCommander")
    if sys.platform == "win32":
        paths.append(Path(os.environ.get("LOCALAPPDATA", home)) / "NabuCommander")
    return list(dict.fromkeys(paths))


def search(folders, cancel, status):
    found, seen, count, denied = [], set(), 0, 0

    def error(exc):
        nonlocal denied
        denied += 1

    for base in folders:
        if not base.is_dir() or base.is_symlink():
            continue
        status("جست‌وجو    " + base.name)
        for folder, dirs, files in os.walk(base, onerror=error, followlinks=False):
            count += 1
            if cancel.is_set() or count > 40000 or len(found) >= 120:
                return found, denied, True
            dirs[:] = [
                d
                for d in dirs
                if d not in {".git", "node_modules", "venv", ".venv", "__pycache__"}
                and not os.path.islink(os.path.join(folder, d))
                and not getattr(os.path, "isjunction", lambda p: False)(os.path.join(folder, d))
            ]
            for name in files:
                path = Path(folder) / name
                if not re.search(
                    r"(?:\.gguf|\.safetensors|adapter_config\.json|\.tzf\.gz|\.onnx)$", name, re.I
                ):
                    continue
                if not re.search(
                    r"nabu|gui[-_ ]?owl|pilot|adapter_model|tinyasr|whisper|mmproj|\.tzf\.gz",
                    str(path),
                    re.I,
                ):
                    continue
                if path not in seen:
                    seen.add(path)
                    found.append(str(path))
    return found, denied, False
