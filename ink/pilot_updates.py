"""Fixed GitHub release channel for the Pilot desktop app. This module stays in the installer."""

import hashlib
import io
import json
import os
import re
import runpy
import stat
import sys
import tempfile
import time
import zipfile
from pathlib import Path
from urllib.parse import urlsplit
from urllib.request import HTTPRedirectHandler, Request, build_opener

from install_panel import ROOT, VERSION, destination

REPO = "NabuxAi/nabu-desktop-commander"
INDEX = f"https://api.github.com/repos/{REPO}/releases?per_page=50"
ASSET_ROOT = f"https://github.com/{REPO}/releases/download/"
CDNS = {"release-assets.githubusercontent.com", "objects.githubusercontent.com"}
MAX_BYTES = 3 * 1024 * 1024
CHECK_INTERVAL = 3600
RETRY_INTERVAL = 900
# This channel carries only the Python application layer. Never put credentials,
# native hosts, the launchers, the updater, or the permission broker in this list.
MODULES = frozenset(
    name + ".py"
    for name in [
        "accessibility",
        "artwork",
        "assistant_engine",
        "canvas",
        "commands",
        "compact_voice",
        "localized_commands",
        "nabu_ink",
        "pilot_ui",
        "ready_cue",
        "resident",
        "speech",
        "tiny_languages",
        "voice_hud",
    ]
)
FROZEN = (
    "start.py",
    "bridge.py",
    "cloud_panel.py",
    "session_access.py",
    "find_models.py",
    "setup_panel.py",
    "install_panel.py",
    "requirements.txt",
    "speech-requirements.txt",
    "desktop_locale.py",
    "languages.json",
    "models.py",
    "voice.py",
    "pilot_modes.py",
    "tiny_windows.py",
    "tiny-packs.json",
    "panel_art.py",
    "pilot_access.py",
    "catalog.json",
    "pilot_updates.py",
    "update_ui.py",
    "chrome_link.py",
    "media_inbox.py",
    "offline_shortcuts.py",
    "launch_settings.py",
    "windows_checks.py",
    "windows_access.py",
)


class InvalidUpdate(ValueError):
    pass


def number(version):
    match = re.fullmatch(r"0\.7\.0-beta\.([1-9][0-9]{0,5})", str(version))
    return int(match[1]) if match else -1


def digest(data):
    return hashlib.sha256(data).hexdigest()


def compatibility(root):
    return digest(
        b"".join(
            hashlib.sha256((root / f).read_bytes().replace(b"\r\n", b"\n")).digest()
            for f in FROZEN
        )
    )


def filename(version):
    return f"Nabu-Pilot-Desktop-{version}.zip"


class ReleaseRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        target = urlsplit(newurl)
        if (
            req.full_url == INDEX
            or target.scheme != "https"
            or target.netloc not in CDNS
            or target.fragment
        ):
            raise InvalidUpdate("Unrecognized release redirect")
        return super().redirect_request(req, fp, code, msg, headers, newurl)


def fetch(url, limit):
    request = Request(
        url, headers={"User-Agent": "NabuPilot-Desktop-Updater/" + VERSION}
    )
    deadline = time.monotonic() + 75
    data = bytearray()
    with build_opener(ReleaseRedirect()).open(request, timeout=12) as response:
        if (
            response.status != 200
            or int(response.headers.get("Content-Length", 0)) > limit
        ):
            raise InvalidUpdate("Unexpected HTTP response")
        while True:
            if time.monotonic() > deadline:
                raise TimeoutError("Release download timeout")
            chunk = response.read1(min(65536, limit + 1 - len(data)))
            if not chunk:
                return bytes(data)
            data.extend(chunk)
            if len(data) > limit:
                raise InvalidUpdate("Release too large")


def select(rows, floor):
    if not isinstance(rows, list):
        raise InvalidUpdate("Expected release list")
    choices = []
    for row in rows:
        tag = row.get("tag_name", "")
        if row.get("draft") is not False or not tag.startswith("pilot-v"):
            continue
        version = tag[len("pilot-v") :]
        if number(version) > floor:
            choices.append((number(version), version, row))
    if not choices:
        return None
    _, version, row = max(choices, key=lambda item: item[0])
    assets = [a for a in row["assets"] if a["name"] == filename(version)]
    if row.get("immutable") is not True or len(assets) != 1:
        raise InvalidUpdate("Immutable Pilot release required")
    asset = assets[0]
    expected_url = ASSET_ROOT + "pilot-v" + version + "/" + filename(version)
    if (
        asset.get("state") != "uploaded"
        or asset.get("browser_download_url") != expected_url
        or type(asset.get("size")) is not int
        or not 0 < asset["size"] <= MAX_BYTES
        or not re.fullmatch(r"sha256:[0-9a-f]{64}", str(asset.get("digest")))
    ):
        raise InvalidUpdate("Invalid asset metadata")
    return {"version": version, "sha256": asset["digest"][7:], "size": asset["size"]}


def download(floor):
    ref = select(json.loads(fetch(INDEX, 5 * 1024 * 1024)), floor)
    if not ref:
        return None
    url = ASSET_ROOT + "pilot-v" + ref["version"] + "/" + filename(ref["version"])
    data = fetch(url, ref["size"])
    validate(ROOT, ref, data)
    return ref, data


def validate(root, ref, data):
    if (
        number(ref["version"]) <= number(VERSION)
        or len(data) != ref["size"]
        or len(data) > MAX_BYTES
        or digest(data) != ref["sha256"]
    ):
        raise InvalidUpdate("Update digest, size or version mismatch")
    with zipfile.ZipFile(io.BytesIO(data)) as archive:
        files = archive.infolist()
        names = MODULES | {"pilot.json"}
        if len(files) != len(names) or set(archive.namelist()) != names:
            raise InvalidUpdate("Unexpected package members")
        if sum(f.file_size for f in files) > 8 * 1024 * 1024:
            raise InvalidUpdate("Package exceeds unpacked limit")
        for f in files:
            if (
                f.orig_filename != f.filename
                or f.flag_bits & 1
                or stat.S_IFMT(f.external_attr >> 16) not in (0, stat.S_IFREG)
                or f.compress_type not in (zipfile.ZIP_DEFLATED, zipfile.ZIP_STORED)
            ):
                raise InvalidUpdate("Unsupported member type")
            raw = archive.read(f)
            if f.filename == "pilot.json":
                if json.loads(raw) != {
                    "app": "NabuPilot",
                    "version": ref["version"],
                    "runtime": compatibility(root),
                }:
                    raise InvalidUpdate("Incompatible desktop runtime")
            else:
                compile(raw, f.filename, "exec", dont_inherit=True)


def atomic(path, data):
    with tempfile.NamedTemporaryFile(
        dir=path.parent, delete=False, prefix=".pilot-"
    ) as f:
        tmp = Path(f.name)
        try:
            f.write(data)
            f.flush()
            os.fsync(f.fileno())
            f.close()
            os.replace(tmp, path)
        finally:
            f.close()
            tmp.unlink(missing_ok=True)


class Store:
    """The GUI thread is the sole writer. Bootstrap holds a process lock."""

    def __init__(self, root):
        self.root = root
        self.folder = root / ".pilot-updates"
        if self.folder.is_symlink() or self.folder.resolve().parent != root.resolve():
            raise InvalidUpdate("Update folder is redirected")
        self.folder.mkdir(mode=0o700, exist_ok=True)
        self.path = self.folder / "state.json"
        self.state = {}
        if self.path.exists():
            self.state = json.loads(self.path.read_bytes())
            if not isinstance(self.state, dict):
                raise InvalidUpdate("Invalid update state")
        self.running = VERSION
        self.restart = False

    def save(self, **changes):
        merged = {**self.state, **changes}
        atomic(self.path, json.dumps(merged, sort_keys=True).encode())
        self.state = merged

    @property
    def floor(self):
        return max(
            number(self.running),
            number(VERSION),
            number(self.state.get("blocked")),
            number((self.state.get("pending") or {}).get("version")),
        )

    def due(self, now):
        last = self.state.get("checked", 0)
        wait = RETRY_INTERVAL if self.state.get("error") else CHECK_INTERVAL
        return (
            self.state.get("enabled", True) is True
            and not self.state.get("pending")
            and not self.state.get("trial")
            and not self.state.get("restore")
            and (last <= 0 or now < last or now - last >= wait)
        )

    def package(self, ref):
        if not re.fullmatch(r"[a-f0-9]{64}", str(ref["sha256"])):
            raise InvalidUpdate("Bad package key")
        return self.folder / (ref["sha256"] + ".zip")

    def stage(self, ref, data):
        if (
            number(ref["version"]) <= self.floor
            or self.state.get("trial")
            or self.state.get("restore")
        ):
            raise InvalidUpdate("Not a newer update")
        validate(self.root, ref, data)
        atomic(self.package(ref), data)
        self.save(pending=ref, error=False, checked=time.time())

    def discard(self):
        ref = self.state.get("pending")
        if ref:
            self.save(pending=None, blocked=ref["version"])

    def rollback(self):
        if self.state.get("current") and not self.state.get("trial"):
            self.save(restore=True, pending=None)

    def failed(self, ref):
        blocked = max((ref["version"], self.state.get("blocked")), key=number)
        self.save(blocked=blocked, trial=None, pending=None, restored=True)

    def healthy(self):
        ref = self.state.get("trial")
        if ref and self.running == ref["version"]:
            self.save(
                current=ref,
                previous=self.state.get("current"),
                trial=None,
                restored=False,
            )

    def choose(self):
        # An interrupted trial never displaced the last working version.
        if self.state.get("trial"):
            self.failed(self.state["trial"])
        if self.state.get("restore"):
            self.failed(self.state["current"])
            self.save(current=self.state.get("previous"), previous=None, restore=False)
        for slot in ("pending", "current", "previous"):
            ref = self.state.get(slot)
            if not ref:
                continue
            try:
                path = self.package(ref)
                if path.is_symlink() or path.stat().st_size > MAX_BYTES:
                    raise InvalidUpdate("Invalid local file")
                validate(self.root, ref, path.read_bytes())
            except Exception:  # noqa: BLE001 - isolate package and cache errors from the desktop
                self.failed(ref)
                self.save(**{slot: None})
                continue
            if slot == "pending":
                self.save(pending=None, trial=ref)
            elif slot == "previous":
                self.save(current=ref, previous=None)
            self.running = ref["version"]
            return path
        return None

    def clean(self):
        keep = {
            self.package(self.state[k])
            for k in ("pending", "trial", "current", "previous")
            if self.state.get(k)
        }
        for p in self.folder.glob("*.zip"):
            if re.fullmatch(r"[0-9a-f]{64}\.zip", p.name) and p not in keep:
                try:
                    p.unlink()
                except OSError:
                    pass


store = None
_lock = None


def version():
    return store.running if store else VERSION


def relaunch():
    """Start a clean interpreter without inheriting any one-shot microphone request."""
    import subprocess

    if _lock and _lock.isLocked():
        _lock.unlock()
    subprocess.Popen(
        [sys.executable, "-E", "-s", str(ROOT / "nabu_ink.py"), "--after-update"],
        cwd=str(ROOT),
        stdin=subprocess.DEVNULL,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
        creationflags=getattr(subprocess, "CREATE_NO_WINDOW", 0),
        start_new_session=sys.platform != "win32",
    )


def bootstrap():
    """Run before importing any updatable module. Never touch the original bundle."""
    global store, _lock
    if store is not None or sys.platform not in ("win32", "darwin"):
        return
    try:
        if ROOT != destination().resolve() or not (ROOT / "bundle.json").is_file():
            return
        bundle = json.loads((ROOT / "bundle.json").read_bytes())
        if bundle.get("version") != VERSION:
            return
        from PySide6.QtCore import QLockFile

        local = Store(ROOT)
        _lock = QLockFile(str(local.folder / "desktop.lock"))
        _lock.setStaleLockTime(0)
        if not _lock.tryLock(0):
            return
        # Read the state again once this instance is the only writer.
        local = Store(ROOT)
        package = local.choose()
        local.clean()
        store = local
    except Exception:  # noqa: BLE001 - isolate package and cache errors from the desktop
        # A missing, read-only or corrupt cache cannot disable the installed application.
        return
    if package:
        sys.path.insert(0, str(package))
        try:
            runpy.run_module("nabu_ink", run_name="__main__", alter_sys=True)
        except SystemExit as exc:
            if exc.code in (0, None) or not store.state.get("trial"):
                raise
        except Exception:
            if not store.state.get("trial"):
                raise
        # If startup failed before confirmation, do not retry the same build.
        if store.state.get("trial"):
            store.failed(store.state["trial"])
            relaunch()
        raise SystemExit(0)
