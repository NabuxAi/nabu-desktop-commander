#!/bin/bash
set -euo pipefail
# Finder can launch this file accidentally while the user is looking for the builder.
# Only an explicit, successful choice may change the running agent or its login item.
choice=$(/usr/bin/osascript -e 'button returned of (display dialog "Stop the Nabu Commander agent and remove its login item? Your configuration and logs will stay on this Mac. To build the preview, cancel and open Build-Mac.command in the source folder." with title "Remove Nabu Commander startup" buttons {"Cancel", "Stop and remove"} default button "Cancel" cancel button "Cancel" with icon caution)') || exit 0
[[ "$choice" == "Stop and remove" ]] || exit 0
label=com.nabuxai.desktop-commander
launchctl bootout "gui/$(id -u)/$label" 2>/dev/null || true
rm -f "$HOME/Library/LaunchAgents/$label.plist"
/usr/bin/osascript -e 'display dialog "Nabu Commander stopped. Startup removed. Configuration and logs were retained in Library/Application Support/NabuCommander." buttons {"OK"}'
