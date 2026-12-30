#!/bin/bash
# Exercise the exact project distributed to users using a temporary iPhone simulator.
set -euo pipefail
umask 077
cd "$(dirname "$0")"
[[ "$(uname -s)" == Darwin ]] || { echo "Use a Mac with Xcode and an iOS simulator runtime."; exit 1; }
name=NabuMobileCommander
dest="${NABU_SIMULATOR_OUTPUT:-}"
if [[ -z "$dest" ]]; then
    mkdir -p "$HOME/Downloads"
    dest=$(mktemp -d "$HOME/Downloads/Nabu-Simulator.XXXXXXXX")
else
    mkdir -p "$dest"
fi
echo "Build and screenshot folder $dest"
pair=$(xcrun simctl list devices available --json | python3 -c '
import json,re,sys
choices = []
for runtime, devices in json.load(sys.stdin)["devices"].items():
    match = re.fullmatch(r"com\.apple\.CoreSimulator\.SimRuntime\.iOS-(\d+(?:-\d+)*)",runtime)
    if not match:
        continue
    version = tuple(map(int,match[1].split("-")))
    for device in devices:
        kind = device.get("deviceTypeIdentifier","")
        if version[0] >= 16 and device.get("isAvailable") and kind.startswith("com.apple.CoreSimulator.SimDeviceType.iPhone-"):
            choices.append((version,runtime,kind))
if not choices:
    sys.exit("Install an iOS 16+ simulator runtime in Xcode and create an iPhone simulator.")
print(*max(choices)[1:])
')
read -r runtime model <<<"$pair"
id=$(xcrun simctl create "Nabu QA $$" "$model" "$runtime")
[[ "$id" =~ ^[A-Fa-f0-9-]{36}$ ]] || exit 1
cleanup() {
    xcrun simctl shutdown "$id" >/dev/null 2>&1 || true
    xcrun simctl delete "$id"
}
trap cleanup EXIT
xcrun simctl boot "$id"
xcodebuild -project "$name.xcodeproj" -scheme "$name" -configuration Debug \
    -destination "platform=iOS Simulator,id=$id" -derivedDataPath "$dest" build
app="$dest/Build/Products/Debug-iphonesimulator/$name.app"
cmp "$app/pilot.html" pilot.html
xcrun simctl bootstatus "$id" -b
xcrun simctl install "$id" "$app"
bundle=com.nabuxai.commander.ios
launch=$(xcrun simctl launch "$id" "$bundle")
pid=${launch##* }
[[ "$pid" =~ ^[0-9]+$ ]] || { echo "Launch failed"; exit 1; }
sleep 5
xcrun simctl spawn "$id" launchctl list | awk -v pid="$pid" -v app="$bundle" \
    '$1==pid && index($0,app){running=1} END{exit !running}'
xcrun simctl io "$id" screenshot "$dest/Nabu-iPhone.png"
test -s "$dest/Nabu-iPhone.png"
echo "Nabu launched on $runtime. Screenshot saved to $dest/Nabu-iPhone.png"
