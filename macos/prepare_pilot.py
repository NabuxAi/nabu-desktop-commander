"""Stage the optional Mac Pilot ZIP and exercise its host before offering it."""
import os
from pathlib import Path
import platform
import subprocess
import sys
import tempfile
import zipfile

import setup_chrome as chrome

ROOT = Path(__file__).resolve().parents[1]


def run_checks():
    # Bound this integration test even if a broken native pipe never closes.
    subprocess.run([sys.executable, "-E", "-s", "-B", "tests/test_mac_connection.py", "ChromeProtocol"],
                   cwd=ROOT, check=True, timeout=30)
    subprocess.run([sys.executable, "-E", "-s", "-B", "-m", "unittest", "test_chrome_link"],
                   cwd=ROOT / "ink", check=True, timeout=60)


def smoke_test(package, work):
    # Only execute the matching host built here, outside any live Chrome profile.
    chrome.validate_archive(package)
    arch = {"arm64": "arm64", "aarch64": "arm64", "x86_64": "amd64", "amd64": "amd64"}[platform.machine().lower()]
    with zipfile.ZipFile(package) as bundle:
        if bundle.testzip() is not None:
            raise ValueError("Pilot package failed its CRC check.")
        for name in ("chrome_link.py", "bin/nabuchrome-" + arch):
            bundle.extract("Pilot/" + name, work)
    base = work / "Pilot"
    host = base / "bin" / ("nabuchrome-" + arch)
    host.chmod(0o700)
    python = base / ".venv/bin/python"
    python.parent.mkdir(parents=True)
    python.symlink_to(sys.executable)
    chrome.check_host(host)


def prepare(output):
    output = output.resolve(strict=True)
    target = output / "Pilot"
    if target.exists() or target.is_symlink():
        raise FileExistsError("Choose a new build folder.")
    run_checks()
    with tempfile.TemporaryDirectory(dir=output, prefix=".pilot-") as tmp:
        work = Path(tmp)
        stage = work / "verified"
        stage.mkdir()
        subprocess.run([sys.executable, "-E", "-s", "-B", str(ROOT / "scripts/package-pilot-base.py"),
                        "--mac", "--out", str(stage)], cwd=ROOT, check=True, timeout=900)
        package = stage / chrome.ZIP_NAME
        (stage / "SHA256SUMS").write_text(chrome.digest(package) + "  " + package.name + "\n", encoding="ascii")
        smoke_test(package, work)
        stage.rename(target)


if __name__ == "__main__":
    if sys.platform != "darwin" or len(sys.argv) != 2:
        raise SystemExit("Run through the Mac builder.")
    prepare(Path(sys.argv[1]))
    print("Pilot ZIP and packaged native host verified.")
