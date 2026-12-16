#!/bin/bash
set -eu
label=com.nabuxai.desktop-commander
launchctl bootout "gui/$(id -u)/$label" 2>/dev/null || true
rm -f "$HOME/Library/LaunchAgents/$label.plist"
/usr/bin/osascript -e 'display dialog "Nabu Commander stopped. Startup removed. Configuration and logs were retained in Library/Application Support/NabuCommander." buttons {"OK"}'
