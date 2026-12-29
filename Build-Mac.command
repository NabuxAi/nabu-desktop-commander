#!/bin/bash
# Only the reviewed --upgrade mode replaces an app. Profiles and login agents stay in place.
set -euo pipefail
cd "$(dirname "$0")"
version=0.6.12
mode="${1:-}"
[[ -n "$mode" ]] || mode=--preview
auto=0
case "$mode" in
    --preview) label="Local preview" ;;
    --upgrade-auto) auto=1; mode=--upgrade; label="Upgrade and enable signed updates" ;;
    --upgrade) label="Upgrade a local build" ;;
    --owner-sign) label="OTA publisher" ;;
    --ci) label="CI verification" ;;
    *) echo "Unknown Mac build mode" >&2; exit 2 ;;
esac
printf '\nNabu Desktop Commander %s | %s\n' "$version" "$label"
printf 'Source  %s\n' "$PWD"
export PATH="/opt/homebrew/bin:/usr/local/go/bin:/usr/local/bin:$PATH"
export PYTHONDONTWRITEBYTECODE=1
umask 077
unset OTA_SIGNING_SEED
fail() { printf '%s\n' "$1" >&2; exit 1; }

[[ "$(uname -s)" == Darwin ]] || fail "Run the Mac builder on macOS."
[[ "$(id -u)" != 0 ]] || fail "Run as the signed-in Mac user."
if [[ "$mode" = --owner-sign ]]; then
    /usr/bin/osascript -e 'display dialog "Build an OTA-signed copy on this Mac? This creates or reuses a dedicated signing key in your login Keychain. Keep using this Mac for subsequent signed builds. Nothing is uploaded to GitHub. If you already use a different signing key, cancel." with title "Nabu Commander '"$version"' • Publisher build" buttons {"Cancel", "Build and sign"} default button "Build and sign" cancel button "Cancel"' >/dev/null || exit 0
fi

tmp_root=$(cd -P "${TMPDIR:-/tmp}" && pwd -P) || fail "Could not open the temporary folder."
[[ -d "$tmp_root" && -w "$tmp_root" ]] || fail "The temporary folder is not writable."
export TMPDIR="$tmp_root"
parent="$HOME/Downloads"
if [[ "$mode" = --ci ]]; then parent="${RUNNER_TEMP:?Missing CI temporary folder}"; fi
mkdir -p "$parent"
out=$(mktemp -d "$parent/Nabu-Mac-$version.XXXXXXXX")
printf 'Build folder  %s\n' "$out"
phase="checking build tools"
pilot_ready=0
tools=""
finish_build() {
    status=$?
    trap - EXIT
    if [[ -n "$tools" && -d "$tools" ]]; then rm -rf -- "$tools"; fi
    if [[ "$status" -ne 0 && "$phase" != "partial" ]]; then
        printf 'Nabu %s | %s | Stopped while %s\nDetails in %s\n' "$version" "$label" "$phase" "$out" >&2
    fi
}
trap finish_build EXIT
printf 'Nabu Desktop Commander %s | %s\nSource  %s\n' "$version" "$label" "$PWD" >"$out/build.log"
exec > >(/usr/bin/tee -a "$out/build.log") 2>&1
command -v go >/dev/null && go version | grep -q 'go version go' ||
    fail "Install Go 1.25 or later from https://go.dev/dl/ and retry."
xcrun --find swiftc >/dev/null || fail "Install the Xcode command line tools and retry."
python=""
# The local upgrade uses only standard library modules and skips Pilot packaging.
max_minor=13
if [[ "$mode" = --upgrade ]]; then max_minor=15; fi
for candidate in python3.12 python3.13 python3.11 python3.10 python3 python3.14 python3.15; do
    if command -v "$candidate" >/dev/null && "$candidate" -c 'import sys; sys.exit(not (3, 10) <= sys.version_info[:2] <= (3, int(sys.argv[1])))' "$max_minor"; then
        python=$(command -v "$candidate")
        break
    fi
done
[[ -n "$python" ]] || fail "Install Python 3.12 from https://www.python.org/downloads/macos/ and retry."
"$python" --version
go version

if [[ "$mode" = --upgrade ]]; then
    unset NABU_MAC_ARCH
    phase="checking the installed app and its signing identity"
    plan=$("$python" -I -B macos/upgrade.py "$version")
    [[ "$plan" =~ ^[0-9a-f]{64}: ]] || fail "Could not verify the installed app."
    # Preserve only the public pin read from this exact installation.
    printf -v OTA_PUBLIC_KEY '%s' "${plan#*:}"
    export OTA_PUBLIC_KEY
    if [[ "$auto" == 1 && -z "$OTA_PUBLIC_KEY" ]]; then
        phase="preparing the local publisher key"
        /usr/bin/osascript -e 'display dialog "This app has no update key. Create or reuse your Nabu publisher key in the login Keychain? Automatic installation will accept only newer packages signed by this Mac publisher. Unsigned GitHub previews will not be installed. The private key stays on this Mac. Cancel to keep the current installation." with title "Nabu automatic updates" buttons {"Cancel", "Use local publisher"} default button "Use local publisher" cancel button "Cancel"' >/dev/null || exit 0
        unset SIGN_IDENTITY NOTARY_PROFILE
        source macos/owner-build.sh
        prepare_owner_build
        [[ -n "$OTA_PUBLIC_KEY" ]] || fail "Unable to confirm the local publisher key."
    fi
fi

phase="testing the Commander agent"
echo "[1/5] $phase"
checks="$out/agent-checks.log"
if ! (cd src && go test -count=1 ./... && go vet ./...) >"$checks" 2>&1; then
    if ! grep -A 4 -E '^--- FAIL:|^panic:|^# ' "$checks"; then
        tail -n 16 "$checks"
    fi
    fail "Agent checks failed. No app was installed. Full log  $checks"
fi
phase="checking accounts, permissions and package validation"
echo "[2/5] $phase"
"$python" tests/test_mac_connection.py Session ChromeSetup
"$python" tests/test_mac_update_mode.py
"$python" tests/test_mac_upgrade.py
"$python" tests/test_mac_permissions.py
"$python" tests/test_mac_preview.py
"$python" tests/test_owner_build.py
(cd ink && "$python" -m unittest test_cloud_readiness test_pilot_updates test_session_access test_persian_commands)

phase="building and verifying Commander"
echo "[3/5] $phase"
identity=-
if [[ "$mode" = --owner-sign ]]; then
    source macos/owner-build.sh
    prepare_owner_build
fi
SIGN_IDENTITY="$identity" NABU_RELEASE_VERSION="$version" /bin/bash macos/build.sh "$out"
app="$out/Nabu Desktop Commander.app"
codesign --verify --strict --deep "$app"
[[ "$("$app/Contents/MacOS/nabu-commander" version)" = "$version" ]] || fail "Agent version mismatch."
[[ "$(/usr/bin/plutil -extract CFBundleShortVersionString raw -o - "$app/Contents/Info.plist")" = "$version" ]] ||
    fail "App version mismatch."

if [[ "$mode" = --upgrade ]]; then
    phase="checking Studio on this Mac"
    "$python" -I -B scripts/test-studio.py "$app/Contents/MacOS/nabu-commander" --skip-blender
    phase="upgrading the installed Commander app"
    echo "[4/5] Verifying this local build and reviewing the upgrade"
    if [[ "$auto" == 1 ]]; then
        "$python" -I -B macos/upgrade.py "$version" --install "$app" --expected "${plan%%:*}" --enable-auto
    else
        "$python" -I -B macos/upgrade.py "$version" --install "$app" --expected "${plan%%:*}"
    fi
    echo "[5/5] Finished. Separate Pilot installations and login agents were left unchanged."
    exit 0
fi

phase="checking the optional Chrome bridge and packaging Pilot"
echo "[4/5] $phase"
if "$python" -E -s -B macos/prepare_pilot.py "$out" >"$out/pilot-checks.log" 2>&1; then
    pilot_ready=1
    echo "Pilot and native messaging passed. Use the ZIP in $out/Pilot."
else
    echo "Pilot details  $out/pilot-checks.log" >&2
    echo "Pilot failed validation. No Pilot installer or signed OTA archive will be offered." >&2
    if [[ "$mode" = --ci || "$identity" != "-" ]]; then
        fail "Release and CI builds require all checks."
    fi
fi

phase="verifying the Mac installer"
echo "[5/5] $phase"
if [[ "$mode" = --owner-sign && "$pilot_ready" = 1 ]]; then
    sign_owner_archive
fi
dmg="$out/Nabu-Commander-$version.dmg"
/bin/bash macos/make-local-dmg.sh "$app" "$dmg" "$python"
if [[ "$mode" = --ci ]]; then
    printf '%s\n' "nabu_mac_output=$out" >> "${GITHUB_OUTPUT:?Missing CI output file}"
    exit 0
fi
if [[ "$pilot_ready" = 1 ]]; then
    notice="Commander and Pilot passed. The Pilot ZIP is in the Pilot subfolder."
else
    notice="Commander only. Chrome Pilot failed its checks. See pilot-checks.log. No signed OTA archive was produced."
fi
printf '%s\n' "$notice"
if [[ -e "/Applications/Nabu Desktop Commander.app" || -e "$HOME/Applications/Nabu Desktop Commander.app" ]]; then
    echo "Existing installation detected. Disk image saved at $dmg."
    echo "For a local app, run Upgrade-Mac.command. For a Developer ID app, use the same publisher's verified release."
    if [[ "$pilot_ready" != 1 ]]; then phase="partial"; exit 2; fi
    exit 0
fi
printf 'Drag Nabu Desktop Commander %s to Applications and open the installed copy.\n' "$version"
phase="opening the verified installer"
open "$dmg"
choice=$(/usr/bin/osascript -e 'button returned of (display dialog "'"$notice"'\n\n1. Drag Nabu Desktop Commander onto Applications in the disk image.\n2. When the copy finishes, click Open installed copy.\n3. Under Connection, identify the previous agent before disconnecting it." with title "Install Nabu '"$version"'" buttons {"Later", "Open installed copy"} default button "Open installed copy")') || choice="Later"
if [[ "$choice" = "Open installed copy" ]]; then
    installed="/Applications/Nabu Desktop Commander.app"
    if [[ -d "$installed" && ! -L "$installed" ]] &&
       /usr/bin/codesign --verify --strict --deep "$installed" &&
       /usr/bin/cmp -s "$app/Contents/MacOS/NabuCommander" "$installed/Contents/MacOS/NabuCommander" &&
       /usr/bin/cmp -s "$app/Contents/_CodeSignature/CodeResources" "$installed/Contents/_CodeSignature/CodeResources"; then
        /usr/bin/open -n "$installed"
    else
        /usr/bin/osascript -e 'display dialog "The new copy was not found in Applications. Finish dragging it there, then open the installed copy." buttons {"OK"} default button "OK"'
    fi
fi
if [[ "$pilot_ready" != 1 ]]; then
    echo "Commander DMG ready. Only the optional Pilot stage failed. See $out/pilot-checks.log" >&2
    phase="partial"
    exit 2
fi
