#!/bin/bash
# Local preview only. Leave existing applications, enrollment and startup untouched.
set -euo pipefail
cd "$(dirname "$0")"
export PATH="/opt/homebrew/bin:/usr/local/go/bin:/usr/local/bin:$PATH"
export PYTHONDONTWRITEBYTECODE=1
umask 077
unset OTA_SIGNING_SEED
fail() { printf '%s\n' "$1" >&2; exit 1; }

[[ "$(uname -s)" == Darwin ]] || fail "Run this preview builder on a Mac."
command -v go >/dev/null && go version | grep -q 'go version go' ||
    fail "Install Go 1.25 or later from https://go.dev/dl/ and retry."
xcrun --find swiftc >/dev/null || fail "Install the Xcode command line tools and retry."
python=""
for candidate in python3.12 python3.13 python3.11 python3.10 python3; do
    if command -v "$candidate" >/dev/null && "$candidate" -c 'import sys; sys.exit(not (3, 10) <= sys.version_info[:2] <= (3, 13))'; then
        python="$candidate"
        break
    fi
done
[[ -n "$python" ]] || fail "Install Python 3.12 from https://www.python.org/downloads/macos/ and retry."

mkdir -p "$HOME/Downloads"
out=$(mktemp -d "$HOME/Downloads/Nabu-Mac.XXXXXXXX")
printf 'Local build folder  %s\n' "$out"
echo "Testing the agent and connection state..."
checks="$out/agent-checks.log"
if ! (cd src && go test -count=1 ./... && go vet ./...) >"$checks" 2>&1; then
    if ! grep -A 4 -E '^--- FAIL:|^panic:|^# ' "$checks"; then
        tail -n 16 "$checks"
    fi
    fail "Agent checks failed. No app was installed. Full log  $checks"
fi
echo "Agent tests and go vet passed."
"$python" tests/test_mac_connection.py
"$python" tests/test_mac_update_mode.py
"$python" tests/test_owner_build.py
(cd ink && "$python" -m unittest test_cloud_readiness test_pilot_updates test_session_access test_persian_commands test_chrome_link)

version=0.6.3
identity=-
if [[ "${1:-}" == "--owner-sign" ]]; then
    source macos/owner-build.sh
    prepare_owner_build
fi
echo "Building the Mac app and verifying the local signature..."
SIGN_IDENTITY="$identity" NABU_RELEASE_VERSION="$version" /bin/bash macos/build.sh "$out"
app="$out/Nabu Desktop Commander.app"
codesign --verify --strict --deep "$app"

if [[ "${1:-}" == "--owner-sign" ]]; then
    sign_owner_archive
fi
echo "Building the complete Pilot installer..."
"$python" scripts/package-pilot-base.py --mac --out "$out"
(cd "$out" && shasum -a 256 Nabu-Pilot-Mac-*.zip > SHA256SUMS && shasum -a 256 -c SHA256SUMS)
echo "Building the drag-to-Applications installer…"
/bin/bash macos/make-local-dmg.sh "$app" "$out/Nabu-Commander-0.6.3.dmg" "$python"
echo "Drag Nabu Desktop Commander to Applications, then open the installed app."
echo "For the Chrome bridge, select the Pilot ZIP in $out from Connection → Set up Chrome Pilot."
open "$out/Nabu-Commander-0.6.3.dmg"
choice=$(/usr/bin/osascript -e 'button returned of (display dialog "1. Drag Nabu Desktop Commander onto Applications in the disk image.\n2. After copying, click Open installed copy.\n3. Under Connection, identify the previous agent before disconnecting it.\n4. Follow the steps in Permissions." with title "Install Nabu Desktop Commander" buttons {"Later", "Open installed copy"} default button "Open installed copy")') || exit 0
if [[ "$choice" = "Open installed copy" ]]; then
    installed="/Applications/Nabu Desktop Commander.app"
    if [[ -d "$installed" && ! -L "$installed" ]] &&
       /usr/bin/codesign --verify --strict --deep "$installed" &&
       /usr/bin/cmp -s "$app/Contents/MacOS/NabuCommander" "$installed/Contents/MacOS/NabuCommander" &&
       /usr/bin/cmp -s "$app/Contents/_CodeSignature/CodeResources" "$installed/Contents/_CodeSignature/CodeResources"; then
        # Target this exact copy when Launch Services already knows an older window.
        /usr/bin/open -n "$installed"
    else
        /usr/bin/osascript -e 'display dialog "The new copy was not found in Applications. Finish dragging it there, then open Nabu Desktop Commander 0.6.3 from Applications." buttons {"OK"} default button "OK"'
    fi
fi
