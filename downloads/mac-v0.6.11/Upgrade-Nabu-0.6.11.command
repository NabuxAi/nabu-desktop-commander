#!/bin/bash
# Nabu Commander 0.6.11, reviewed source revision 7b3534157874c41c0264c4c2115a1505a8923d3987da7683450ca621e329ffde
# This upgrade builds on the Mac and asks before replacing the installed app.
set -euo pipefail
umask 077
[[ "$(uname -s)" == Darwin && "$(id -u)" != 0 ]] || { echo "Run as the signed-in Mac user."; exit 1; }
target="/Applications/Nabu Desktop Commander.app"
[[ -d "$target" && ! -L "$target" ]] || { echo "Commander was not found in /Applications."; exit 1; }
name="Nabu-Commander-0.6.11-source.tar.gz"
digest="88cbca9991c9ed22ec9689ff62bc6fb41ed154dece80c765e1afa8072d22a8d9"
mkdir -p "$HOME/Downloads"
work=$(mktemp -d "$HOME/Downloads/Nabu-Upgrade-0.6.11.XXXXXXXX")
echo "Source folder  $work"
archive="$(cd -P "$(dirname "$0")" && pwd)/$name"
if [[ ! -f "$archive" ]]; then
    archive="$work/$name"
    /usr/bin/curl --proto '=https' --proto-redir '=https' -fLSs --retry 2 --max-time 180 \
        "https://raw.githubusercontent.com/NabuxAi/nabu-desktop-commander/fc0bacdb258c24eb90f50b09aabcda2b0c45286ef9bf6302b3d65fa49d0706b2/downloads/mac-v0.6.11/$name" -o "$archive"
fi
actual=$(/usr/bin/shasum -a 256 "$archive" | /usr/bin/awk '{print $1}')
[[ "$actual" == "$digest" ]] || { echo "Source checksum failed. No app was changed."; exit 1; }
/usr/bin/tar -xzf "$archive" -C "$work"
cd "$work/Commander"
exec /bin/bash ./Upgrade-Mac.command
