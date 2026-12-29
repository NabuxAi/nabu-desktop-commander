"""Create a source-only Mac upgrade plus a plain-text, checksum-bound launcher."""
from pathlib import Path
import argparse
import hashlib
import re
import subprocess
import tarfile

ROOT = Path(__file__).resolve().parents[1]
BASE = "https://github.com/NabuxAi/nabu-desktop-commander/releases/download"


def package(revision, out):
    revision = subprocess.check_output(["git", "rev-parse", "--verify", revision+"^{commit}"], cwd=ROOT, text=True).strip()
    builder = subprocess.check_output(["git", "show", revision+":Build-Mac.command"], cwd=ROOT, text=True)
    version = re.search(r"(?m)^version=(\d+\.\d+\.\d+)$", builder)[1]
    out.mkdir(exist_ok=True, parents=True)
    name = f"Nabu-Commander-{version}-source.tar.gz"
    archive = out / name
    with archive.open("xb") as target:
        subprocess.run(["git", "archive", "--format=tar.gz", "--prefix=Commander/", revision],
                       cwd=ROOT, stdout=target, check=True)
    required = ["Build-Mac.command", "Upgrade-Mac.command", "scripts/test-studio.py", "src/studio_scene.py",
                "macos/NabuCommander.swift", "macos/upgrade.py", "src/go.mod"]
    with tarfile.open(archive) as bundle:
        for member in bundle.getmembers():
            if (not member.name.startswith("Commander/") and member.name != "Commander") or ".." in Path(member.name).parts:
                raise ValueError("Unexpected archive entry")
            if not (member.isfile() or member.isdir()):
                raise ValueError("Source archive must contain files and directories only")
        for path in required:
            if not bundle.getmember("Commander/"+path).isfile():
                raise ValueError("Source file missing")
    digest = hashlib.sha256(archive.read_bytes()).hexdigest()
    launcher = out / f"Upgrade-Nabu-{version}.command"
    with launcher.open("x") as script:
        script.write(f'''#!/bin/bash
# Nabu Commander {version}, reviewed source revision {revision}
# This upgrade builds on the Mac and asks before replacing the installed app.
set -euo pipefail
umask 077
[[ "$(uname -s)" == Darwin && "$(id -u)" != 0 ]] || {{ echo "Run as the signed-in Mac user."; exit 1; }}
target="/Applications/Nabu Desktop Commander.app"
[[ -d "$target" && ! -L "$target" ]] || {{ echo "Commander was not found in /Applications."; exit 1; }}
name="{name}"
digest="{digest}"
mkdir -p "$HOME/Downloads"
work=$(mktemp -d "$HOME/Downloads/Nabu-Upgrade-{version}.XXXXXXXX")
echo "Source folder  $work"
archive="$(cd -P "$(dirname "$0")" && pwd)/$name"
if [[ ! -f "$archive" ]]; then
    archive="$work/$name"
    /usr/bin/curl --proto '=https' --proto-redir '=https' -fLSs --retry 2 --max-time 180 \\
        "{BASE}/mac-v{version}/$name" -o "$archive"
fi
actual=$(/usr/bin/shasum -a 256 "$archive" | /usr/bin/awk '{{print $1}}')
[[ "$actual" == "$digest" ]] || {{ echo "Source checksum failed. No app was changed."; exit 1; }}
/usr/bin/tar -xzf "$archive" -C "$work"
cd "$work/Commander"
exec /bin/bash ./Upgrade-Mac.command
''')
    launcher.chmod(0o755)
    subprocess.run(["bash", "-n", launcher], check=True)
    print(launcher.name, name, revision, digest)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("revision")
    parser.add_argument("directory", type=Path)
    args = parser.parse_args()
    package(args.revision, args.directory)
