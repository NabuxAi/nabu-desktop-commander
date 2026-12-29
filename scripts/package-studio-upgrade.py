"""Create a source-only Mac upgrade plus a plain-text, checksum-bound launcher."""
from pathlib import Path
import argparse
import hashlib
import re
import subprocess
import tarfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]
BASE = "https://github.com/NabuxAi/nabu-desktop-commander/releases/download"


def package(revision, out, auto=False):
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
    entry = "Upgrade-Auto-Mac.command" if auto else "Upgrade-Mac.command"
    if auto:
        required += [entry, "macos/OwnerSigner.swift", "src/mac_signed_updates.go"]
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
    launcher = out / (entry if auto else f"Upgrade-Nabu-{version}.command")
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
    if [[ "{int(auto)}" = 1 ]]; then echo "Extract the complete ZIP and keep the launcher with its source archive."; exit 1; fi
    archive="$work/$name"
    /usr/bin/curl --proto '=https' --proto-redir '=https' -fLSs --retry 2 --max-time 180 \\
        "{BASE}/mac-v{version}/$name" -o "$archive"
fi
if [[ "$archive" != "$work/$name" ]]; then
    [[ ! -L "$archive" ]] || exit 1
    /bin/cp "$archive" "$work/$name"
    archive="$work/$name"
fi
actual=$(/usr/bin/shasum -a 256 "$archive" | /usr/bin/awk '{{print $1}}')
[[ "$actual" == "$digest" ]] || {{ echo "Source checksum failed. No app was changed."; exit 1; }}
/usr/bin/tar -xzf "$archive" -C "$work"
cd "$work/Commander"
exec /bin/bash ./{entry}
''')
    launcher.chmod(0o755)
    subprocess.run(["bash", "-n", launcher], check=True)
    if auto:
        folder = f"Nabu-Mac-{version}"
        output = out / (folder + ".zip")
        with zipfile.ZipFile(output, "x", compression=zipfile.ZIP_DEFLATED) as package_zip:
            package_zip.write(launcher, folder + "/" + launcher.name)
            package_zip.write(archive, folder + "/" + archive.name, compress_type=zipfile.ZIP_STORED)
            package_zip.writestr(folder + "/START-FA.txt", f"""ارتقای نابو کامندر به نسخهٔ {version} برای مک
این بسته از سورس روی مک شما ساخته می‌شود. اپ محلی قبلی باید در Applications باشد.
پیش‌نیازها شامل macOS 13 یا جدیدتر، ابزارهای خط فرمان Xcode، نسخهٔ Go 1.25 یا بالاتر و Python 3.10 تا 3.15 است.
۱. کل ZIP را باز کنید و فایل‌های داخل پوشه را کنار هم نگه دارید. کارهای باز نابو را تمام کنید.
۲. فایل {entry} را اجرا کنید. از sudo استفاده نکنید.
۳. اگر برنامه از قبل کلید به‌روزرسانی ندارد، برای اعتماد به کلید محلی مک Use local publisher را انتخاب کنید.
۴. مسیر نصب را بررسی کنید و Upgrade and enable updates را بزنید.
۵. پس از باز شدن دوباره، نسخه و تیک Install verified updates automatically when idle را در Settings بررسی کنید.
تا وقتی برنامه باز باشد، هر ساعت نسخهٔ جدید را بررسی می‌کند. نصب پس از پایان نشست‌ها و رفتن به پس‌زمینه انجام می‌شود.
کلید محلی فقط بسته‌های امضاشده با همان کلید را می‌پذیرد. آرشیو سورس گیت‌هاب خودکار نصب نمی‌شود.
برای نصب بستهٔ محلی امضاشده، فایل ota-manifest.json و ZIP امضاشدهٔ مربوط به پردازنده را در پوشهٔ Open signed update folder بگذارید.
لاگ و نشانی نسخهٔ پشتیبان در فایل build.log در پوشهٔ ساخت داخل Downloads ذخیره می‌شوند.
""")
        (out / "SHA256SUMS").write_text(hashlib.sha256(output.read_bytes()).hexdigest() + "  " + output.name + "\n")
    print(launcher.name, name, revision, digest)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("revision")
    parser.add_argument("directory", type=Path)
    parser.add_argument("--auto", action="store_true", help="Package the signed auto-update enrollment launcher with its source")
    args = parser.parse_args()
    package(args.revision, args.directory, args.auto)
