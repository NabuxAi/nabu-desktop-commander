#!/bin/bash
# Local preview only. Leave existing applications, enrollment and startup untouched.
set -euo pipefail
cd "$(dirname "$0")"
export PATH="/opt/homebrew/bin:/usr/local/go/bin:/usr/local/bin:$PATH"
export PYTHONDONTWRITEBYTECODE=1
umask 077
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
(cd ink && "$python" -m unittest test_cloud_readiness test_pilot_updates test_session_access test_persian_commands test_chrome_link)

echo "Building the Mac app and verifying the local signature..."
SIGN_IDENTITY=- NABU_RELEASE_VERSION=0.6.1 OTA_PUBLIC_KEY= /bin/bash macos/build.sh "$out"
app="$out/Nabu Desktop Commander.app"
codesign --verify --strict --deep "$app"

echo "Building the complete Pilot installer..."
"$python" scripts/package-pilot-base.py --mac --out "$out"
(cd "$out" && shasum -a 256 Nabu-Pilot-Mac-*.zip > SHA256SUMS && shasum -a 256 -c SHA256SUMS)
echo "The local preview is ready. No login item or device permissions were changed."
open "$out"
if /usr/bin/osascript -e 'display dialog "Open the local Nabu Desktop Commander preview? If another version is already running, quit that app first. Existing agents will not be stopped." buttons {"Keep files only", "Open preview"} default button "Keep files only"' | grep -q 'Open preview'; then
    open "$app"
fi
