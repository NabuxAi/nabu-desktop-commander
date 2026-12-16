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
codesign --force --sign "${SIGN_IDENTITY:--}" "$app"
codesign --verify --strict "$app"
echo "Built: $app"
