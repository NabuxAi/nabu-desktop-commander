#!/bin/bash
# A distinct Finder entry point so multiple extracted archives cannot be confused.
set -euo pipefail
cd "$(dirname "$0")"
if [[ ! -f Build-Mac.command || -L Build-Mac.command ]] || ! grep -Fqx 'version=0.6.11' Build-Mac.command; then
    echo "The builder is missing or has a different version. Extract the complete Nabu 0.6.11 ZIP into a new folder." >&2
    exit 1
fi
exec /bin/bash ./Build-Mac.command --owner-sign
