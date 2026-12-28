"""Install the locally built Pilot package and register its single Chrome origin."""
import hashlib
import json
import os
from pathlib import Path
import platform
import posixpath
import re
import stat
import struct
import subprocess
import sys
import tempfile
import zipfile

VERSION = "0.7.0-beta.20"
ZIP_NAME = "Nabu-Pilot-Mac-" + VERSION + ".zip"
EXTENSION = "lielllmijckbcdpdgmmpblchcfifddkg"
ORIGIN = "chrome-extension://" + EXTENSION + "/"
HOST = "com.nabuxai.pilot"
INSTALL = Path.home() / "Library/Application Support/NabuPilot" / VERSION
MANIFEST = Path.home() / "Library/Application Support/Google/Chrome/NativeMessagingHosts" / (HOST + ".json")
RUNTIME = "90b82b903e12b4fb11bafb2f739cf9e227b68638a860826249a63f9acb7e1694"
FROZEN = ('start.py', 'bridge.py', 'cloud_panel.py', 'session_access.py', 'find_models.py', 'setup_panel.py', 'install_panel.py', 'requirements.txt', 'speech-requirements.txt', 'desktop_locale.py', 'languages.json', 'models.py', 'voice.py', 'pilot_modes.py', 'tiny_windows.py', 'tiny-packs.json', 'panel_art.py', 'pilot_access.py', 'catalog.json', 'pilot_updates.py', 'update_ui.py', 'chrome_link.py', 'media_inbox.py', 'offline_shortcuts.py', 'launch_settings.py', 'windows_checks.py', 'windows_access.py')
PINNED = {
    "chrome_link.py": "3f2a77484f9d09acf1f535754caa3d455ac05fe523b78ad918d01ec8432fd7e7",
    "Install-Mac.command": "71c974c70dbce97983b31a5b4bc43bb1585a0df7e2fcca3bd93003c9eed549cb",
    "install_panel.py": "2cbfc554c515f823556396815f7af33d7523c22de8c95a7551873e6ab175dd40",
    "Chrome/manifest.json": "1ebbc3ce83b0a92f60f16b23f0aa4de577027dd88c1c85c29273a999fd1668a1",
    "Chrome/page.js": "fe405efc703d35c0c316d1e935d3a9be94aefd0b597ead6caa5fdf8d21d4f871",
    "Chrome/popup.html": "d6dc3d208ee4b5f139b9a5b106eb4cb08cb0bb2fae492f6a89f8bda7d32fa8e2",
    "Chrome/popup.js": "8eb862b2a029626173fcb812ae2547d07aa27ddd6dcf7dd09fde980e0265a310",
    "Chrome/tabs.js": "2446ca512ba8efcbb96263c25646f3d143b6aadb2276f5c3c3317242666706cc",
    "Chrome/worker.js": "81a36e688c645da43ec860cffa8a2fe44f22cb85990f3c9cb2c891443a9dc946"
}


class SetupError(Exception):
    pass


def digest(path):
    h = hashlib.sha256()
    with path.open("rb") as source:
        for part in iter(lambda: source.read(1024 * 1024), b""):
            h.update(part)
    return h.hexdigest()


def validate_archive(path):
    if path.name != ZIP_NAME or path.is_symlink() or not path.is_file():
        raise SetupError("Choose the complete " + ZIP_NAME + " file.")
    sums = path.with_name("SHA256SUMS")
    if not sums.is_file() or sums.is_symlink() or sums.stat().st_size > 4096:
        raise SetupError("Keep SHA256SUMS beside the original Pilot ZIP.")
    expected = [line.split()[0] for line in sums.read_text().splitlines()
                if re.fullmatch(r"[0-9a-f]{64}\s+\*?" + re.escape(ZIP_NAME), line)]
    if expected != [digest(path)]:
        raise SetupError("Pilot checksum mismatch. Rebuild from your local source.")
    with zipfile.ZipFile(path) as z:
        names = set()
        total = 0
        for info in z.infolist():
            name = info.filename
            total += info.file_size
            if (not name.startswith("Pilot/") or "\\" in name or posixpath.normpath(name) != name
                    or stat.S_ISLNK(info.external_attr >> 16) or name.casefold() in names
                    or total > 512 * 1024 * 1024):
                raise SetupError("Unexpected package layout.")
            names.add(name.casefold())
        runtime = hashlib.sha256(b"".join(hashlib.sha256(z.read("Pilot/" + f).replace(b"\r\n", b"\n")).digest()
                                          for f in FROZEN)).hexdigest()
        if runtime != RUNTIME:
            raise SetupError("This Pilot runtime does not match the preview.")
        for filename, sha in PINNED.items():
            if hashlib.sha256(z.read("Pilot/" + filename)).hexdigest() != sha:
                raise SetupError("Unexpected installer or extension files.")


def validate_installed(base, binary):
    if base.is_symlink() or base.resolve() != base or (base / "bundle.json").is_symlink():
        raise SetupError("Invalid Pilot installation path.")
    doc = json.loads((base / "bundle.json").read_text())
    if doc["version"] != VERSION:
        raise SetupError("Select the matching Pilot version.")
    for name in [*PINNED, binary]:
        path = base / name
        if (path.is_symlink() or path.resolve() != path or not path.is_file()
                or digest(path) != doc["files"][name] or (name in PINNED and digest(path) != PINNED[name])):
            raise SetupError("Pilot files differ from the verified build. No bridge was registered.")
    if not os.access(base / binary, os.X_OK):
        raise SetupError("The installed Chrome host is not executable.")


def check_host(binary):
    # Use a fresh HOME. Never attach to a real browser session or inspect its tabs.
    with tempfile.TemporaryDirectory() as home:
        frames = b""
        for obj in ({"hello": 1}, {"stop": True}):
            payload = json.dumps(obj).encode()
            frames += struct.pack("<I", len(payload)) + payload
        result = subprocess.run([str(binary), ORIGIN], input=frames, capture_output=True,
                                env=dict(os.environ, HOME=str(Path(home).resolve())), timeout=12)
        reply = result.stdout
        if (result.returncode or len(reply) < 4 or struct.unpack("<I", reply[:4])[0] != len(reply)-4
                or json.loads(reply[4:]) != {"ready": True}):
            raise SetupError("The local Chrome host did not respond. Registration cancelled.")


def setup(path):
    validate_archive(path)
    binary = "bin/nabuchrome-" + ("arm64" if platform.machine().lower() in ("arm64", "aarch64") else "amd64")
    if not INSTALL.exists():
        with tempfile.TemporaryDirectory() as tmp:
            with zipfile.ZipFile(path) as archive:
                archive.extractall(tmp)
            pilot = Path(tmp) / "Pilot"
            env = dict(os.environ, PATH="/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin",
                       PYTHONNOUSERSITE="1")
            result = subprocess.run(["/bin/bash", str(pilot / "Install-Mac.command")],
                                    cwd=pilot, env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            if result.returncode:
                raise SetupError("Pilot installation failed. Run Install-Mac.command in the extracted Pilot folder for details.")
    validate_installed(INSTALL, binary)
    check_host(INSTALL / binary)
    register = "import sys; sys.path.insert(0,sys.argv[1]); import chrome_link; chrome_link.register(True)"
    subprocess.run([str(INSTALL / ".venv/bin/python"), "-I", "-B", "-c", register, str(INSTALL)],
                   cwd=INSTALL, timeout=40, capture_output=True, check=True)
    data = json.loads(MANIFEST.read_text())
    if (data.get("name") != HOST or data.get("path") != str(INSTALL / binary)
            or data.get("allowed_origins") != [ORIGIN] or data.get("type") != "stdio"):
        raise SetupError("Check the Chrome host registration in Pilot.")
    subprocess.run(["/usr/bin/open", "-R", str(INSTALL / "Chrome")], check=True, capture_output=True)
    return "Local host verified. Select the highlighted Chrome folder in Load unpacked. Then open the Nabu extension and connect the current tab."


if __name__ == "__main__":
    try:
        if sys.platform != "darwin" or os.getuid() == 0:
            raise SetupError("Run as the signed-in Mac user.")
        print(json.dumps({"ready": "yes", "message": setup(Path(sys.argv[1]))}))
    except SetupError as err:
        print(json.dumps({"ready": "no", "message": str(err)}))
    except Exception:
        print(json.dumps({"ready": "no", "message": "Could not verify the Pilot installer or Chrome host. Check the ZIP and the installed version."}))
