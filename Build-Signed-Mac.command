#!/bin/bash
# Explicit publisher route. An ordinary installation never creates a key.
set -euo pipefail
cd "$(dirname "$0")"
umask 077
[[ "$(uname -s)" == Darwin ]] || { echo "Run on the publisher's Mac."; exit 1; }
[[ "$(id -u)" != 0 ]] || { echo "Run as your login user."; exit 1; }
/usr/bin/osascript -e 'display dialog "Build an OTA-signed copy on this Mac? This creates or reuses a signing key in your login Keychain. Keep using this Mac for subsequent signed builds. No GitHub upload or change to an existing release key. If you already use a different signing key, cancel." with title "Nabu Commander • Publisher build" buttons {"Cancel", "Build and sign"} default button "Build and sign" cancel button "Cancel"' >/dev/null || exit 0
exec /bin/bash ./Build-Mac.command --owner-sign
