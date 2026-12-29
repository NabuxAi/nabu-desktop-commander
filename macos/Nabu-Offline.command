#!/bin/bash
# Installed as a resource of Nabu Desktop Commander.
set -euo pipefail
umask 077
export PATH=/usr/bin:/bin:/usr/sbin:/sbin
cd -P "$(dirname "$0")/../MacOS"
workspace="$HOME/NabuWorkspace"
if [[ ! -e "$workspace" && ! -L "$workspace" ]]; then
    mkdir -m 700 "$workspace"
fi
if [[ -L "$workspace" || ! -d "$workspace" || ! -O "$workspace" || "$(stat -f %Lp "$workspace")" != 700 ]]; then
    echo "NabuWorkspace must be a private, user-owned directory (0700)." >&2
    exit 1
fi
exec ./nabu-assist --offline
