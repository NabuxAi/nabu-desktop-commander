#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
arch=$(uname -m); [[ $arch == arm64 ]] || arch=amd64
base="$HOME/Library/Application Support/NabuCommander"
label=com.nabuxai.desktop-commander
plist="$HOME/Library/LaunchAgents/$label.plist"
config=$(/usr/bin/osascript -e 'POSIX path of (choose file with prompt "Select your enrolled Nabu Commander agent.json")')
/usr/bin/osascript -e 'display dialog "Nabu Desktop Commander will run at login under your user account. Only install for a gateway you trust. You can stop or uninstall it locally." buttons {"Cancel", "Install"} default button "Install" cancel button "Cancel"'
mkdir -p "$base" "$HOME/Library/LaunchAgents"; chmod 700 "$base"
install -m 700 "../bin/nabu-commander-darwin-$arch" "$base/nabu-commander"
install -m 600 "$config" "$base/agent.json"
launchctl bootout "gui/$(id -u)/$label" 2>/dev/null || true
/usr/libexec/PlistBuddy -c Clear "$plist" 2>/dev/null || true
rm -f "$plist"
/usr/libexec/PlistBuddy -c "Add :Label string $label" "$plist"
/usr/libexec/PlistBuddy -c 'Add :ProgramArguments array' "$plist"
/usr/libexec/PlistBuddy -c "Add :ProgramArguments:0 string $base/nabu-commander" "$plist"
/usr/libexec/PlistBuddy -c 'Add :ProgramArguments:1 string agent' "$plist"
/usr/libexec/PlistBuddy -c 'Add :ProgramArguments:2 string --config' "$plist"
/usr/libexec/PlistBuddy -c "Add :ProgramArguments:3 string $base/agent.json" "$plist"
/usr/libexec/PlistBuddy -c 'Add :RunAtLoad bool true' "$plist"
# Do not restart forever after authorization is revoked. A new login starts the agent again.
/usr/libexec/PlistBuddy -c "Add :StandardOutPath string $base/agent.log" "$plist"
/usr/libexec/PlistBuddy -c "Add :StandardErrorPath string $base/agent.log" "$plist"
chmod 600 "$plist"
launchctl bootstrap "gui/$(id -u)" "$plist"
/usr/bin/osascript -e 'display notification "Agent installed. Use uninstall-macos.command to disconnect and remove startup." with title "Nabu Desktop Commander"'
