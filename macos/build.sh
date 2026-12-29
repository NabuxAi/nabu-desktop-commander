#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
# The same build input selects the Swift UI and the Go verifier. Never
# import a trust key from the download, the network, or runtime preferences.
update_mode=NABU_MANUAL_UPDATES
if [[ -n "${OTA_PUBLIC_KEY:-}" ]]; then
  # Canonical base64 encoding of a 32-byte Ed25519 public key.
  if ! [[ "$OTA_PUBLIC_KEY" =~ ^[A-Za-z0-9+/]{42}[AEIMQUYcgkosw048]=$ ]]; then
    echo "Invalid OTA_PUBLIC_KEY. Use the project's base64 release public key." >&2
    exit 1
  fi
  update_mode=NABU_PINNED_UPDATES
elif [[ "${SIGN_IDENTITY:--}" != "-" ]]; then
  echo "A distribution build requires OTA_PUBLIC_KEY." >&2
  exit 1
else
  echo "Manual updates only. This local build has no pinned release public key."
fi
# The stable publisher builds and probes both Mac architectures on Apple Silicon.
case "${NABU_MAC_ARCH:-$(uname -m)}" in
  amd64|x86_64) arch=amd64; cpu=x86_64 ;;
  arm64) arch=arm64; cpu=arm64 ;;
  *) echo "Unsupported Mac architecture." >&2; exit 1 ;;
esac
out="${1:-$PWD/dist}"
mkdir -p "$out"
out=$(cd "$out" && pwd)
mkdir -p "$out"
app="$out/Nabu Desktop Commander.app"
mkdir -p "$app/Contents/MacOS"
(cd ../src && GOOS=darwin GOARCH="$arch" CGO_ENABLED=0 go build -trimpath -ldflags "-X main.version=${NABU_RELEASE_VERSION:-0.6.11} -X main.updatePublicKey=${OTA_PUBLIC_KEY:-}" -o "$app/Contents/MacOS/nabu-commander" .)
cp Info.plist "$app/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleShortVersionString ${NABU_RELEASE_VERSION:-0.6.11}" "$app/Contents/Info.plist"
plutil -lint "$app/Contents/Info.plist"
xcrun swiftc -D "$update_mode" -swift-version 5 -parse-as-library -O -target "$cpu-apple-macos13.0" PermissionRoutes.swift NabuCommander.swift MacClick.swift DocumentInput.swift DesktopControls.swift BackgroundFiles.swift BackgroundTasks.swift -o "$app/Contents/MacOS/NabuCommander"
# Pilot overlay helper, inside the bundle.
xcrun swiftc -swift-version 5 -parse-as-library -O -target "$cpu-apple-macos13.0" NabuPilotHUD.swift -o "$app/Contents/MacOS/nabu-pilot-hud"
mkdir -p "$app/Contents/Resources"
# Keep the local console independent of cloud and update credentials.
(cd ../src && GOOS=darwin GOARCH="$arch" CGO_ENABLED=0 go build -buildvcs=false -trimpath -o "$app/Contents/MacOS/nabu-assist" ./cmd/nabu-assist)
xcrun swiftc -module-name NabuReview -swift-version 5 -O -target "$cpu-apple-macos13.0" -parse-as-library NabuReview.swift MacClick.swift DocumentInput.swift -o "$app/Contents/MacOS/NabuReview"
install -m 755 Nabu-Offline.command "$app/Contents/Resources/Nabu-Offline.command"
for resource in agent_session.py Disconnect-Nabu.ps1 setup_chrome.py; do
  install -m 644 "$resource" "$app/Contents/Resources/$resource"
done
tmp=$(mktemp -d)
trap 'rm -r "$tmp"' EXIT
qlmanage -t -s 1024 -o "$tmp" ../assets/commander-icon.svg >/dev/null 2>&1
png="$tmp/commander-icon.svg.png"
test -f "$png"
mkdir "$tmp/Commander.iconset"
for size in 16 32 128 256 512; do
  sips -z "$size" "$size" "$png" --out "$tmp/Commander.iconset/icon_${size}x${size}.png" >/dev/null
  double=$((size*2))
  sips -z "$double" "$double" "$png" --out "$tmp/Commander.iconset/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil -c icns "$tmp/Commander.iconset" -o "$app/Contents/Resources/Commander.icns"
identity="${SIGN_IDENTITY:--}"
if [ "$identity" = "-" ]; then
  codesign --force --sign - "$app/Contents/MacOS/nabu-commander"
  codesign --force --sign - "$app/Contents/MacOS/nabu-pilot-hud"
  codesign --force --sign - --identifier com.nabuxai.commander.mac.offline "$app/Contents/MacOS/nabu-assist"
  codesign --force --sign - --identifier com.nabuxai.commander.mac.review "$app/Contents/MacOS/NabuReview"
  codesign --force --sign - "$app"
else
  case "$identity" in
    "Developer ID Application:"*) ;;
    *) echo "Use a Developer ID Application signing identity for distribution." >&2; exit 1 ;;
  esac
  # Harden both nested executables before sealing the app.
  codesign --force --options runtime --timestamp --sign "$identity" "$app/Contents/MacOS/nabu-commander"
  codesign --force --options runtime --timestamp --sign "$identity" "$app/Contents/MacOS/nabu-pilot-hud"
  codesign --force --options runtime --timestamp --sign "$identity" --identifier com.nabuxai.commander.mac.offline "$app/Contents/MacOS/nabu-assist"
  codesign --force --options runtime --timestamp --sign "$identity" --identifier com.nabuxai.commander.mac.review "$app/Contents/MacOS/NabuReview"
  codesign --force --options runtime --timestamp --entitlements Entitlements.plist --sign "$identity" "$app"
fi
# A signed copy beside the bundle, for an agent binary that runs outside it.
cp "$app/Contents/MacOS/nabu-pilot-hud" "$out/nabu-pilot-hud"
codesign --verify --deep --strict "$app"
echo "Built: $app"
