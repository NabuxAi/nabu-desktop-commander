#!/bin/bash
# Upgrade a locally built Mac app without creating a key or publishing anything.
set -euo pipefail
cd "$(dirname "$0")"
if [[ ! -f Build-Mac.command || -L Build-Mac.command ]] || ! grep -Fqx 'version=0.6.12' Build-Mac.command; then
    echo "The builder is missing or has a different version. Extract the complete Nabu 0.6.12 ZIP into a new folder." >&2
    exit 1
fi
exec /bin/bash ./Build-Mac.command --upgrade
