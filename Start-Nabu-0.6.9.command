#!/bin/bash
# Compatibility entry point for older publisher instructions.
set -euo pipefail
cd "$(dirname "$0")"
if [[ ! -f Build-Mac.command || -L Build-Mac.command ]] || ! grep -Fqx 'version=0.6.10' Build-Mac.command; then
    echo "The builder is missing or has a different version. Extract the complete Nabu 0.6.10 ZIP into a new folder." >&2
    exit 1
fi
echo "This legacy publisher entry uses version 0.6.10. For an installed app, use Upgrade-Mac.command." >&2
exec /bin/bash ./Build-Mac.command --owner-sign
