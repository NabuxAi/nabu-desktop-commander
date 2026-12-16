#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
out="${1:-$PWD/dist}"
mkdir -p "$out"
app="$out/Nabu Desktop Commander.app"
mkdir -p "$app/Contents/MacOS"
cp Info.plist "$app/Contents/Info.plist"
plutil -lint "$app/Contents/Info.plist"
xcrun swiftc -swift-version 5 -parse-as-library -O -target "$(uname -m)-apple-macos13.0" NabuCommander.swift -o "$app/Contents/MacOS/NabuCommander"
# Pilot overlay helper: inside the bundle, and beside it for a bare agent binary.
xcrun swiftc -swift-version 5 -parse-as-library -O -target "$(uname -m)-apple-macos13.0" NabuPilotHUD.swift -o "$app/Contents/MacOS/nabu-pilot-hud"
cp "$app/Contents/MacOS/nabu-pilot-hud" "$out/nabu-pilot-hud"
mkdir -p "$app/Contents/Resources"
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
  codesign --force --sign - "$app"
else
  case "$identity" in
    "Developer ID Application:"*) ;;
    *) echo "Use a Developer ID Application signing identity for distribution." >&2; exit 1 ;;
  esac
  codesign --force --options runtime --timestamp --entitlements Entitlements.plist --sign "$identity" "$app"
fi
codesign --verify --strict "$app"
echo "Built: $app"
