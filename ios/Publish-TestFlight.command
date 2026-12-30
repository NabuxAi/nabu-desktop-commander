#!/bin/bash
# Uses only the account already configured in Xcode. No keys or passwords in this project.
set -euo pipefail
umask 077
cd "$(dirname "$0")"
[[ "$(uname -s)" == Darwin ]] || { echo "Use a Mac with Xcode."; exit 1; }
mode="${1:---upload}"
case "$mode" in --upload|--archive|--simulator) ;; *) echo "Use --simulator, --archive or --upload"; exit 2;; esac
name=NabuMobileCommander
project="$PWD/$name.xcodeproj"
[[ -f "$project/project.pbxproj" ]] || { echo "Extract the complete project before starting."; exit 1; }
xcrun --find xcodebuild >/dev/null
xcode_version=$(xcodebuild -version)
echo "$xcode_version"
args=(-project "$project" -scheme "$name")
if [[ "$mode" == --simulator ]]; then
    exec xcodebuild "${args[@]}" -configuration Debug -destination 'generic/platform=iOS Simulator' CODE_SIGNING_ALLOWED=NO build
fi
if [[ "$mode" == --upload ]]; then
    sdk=$(xcrun --sdk iphoneos --show-sdk-version)
    if ! [[ "$xcode_version" =~ ^Xcode[[:space:]]+([0-9]+) ]] || (( BASH_REMATCH[1] < 26 )); then
        echo "App Store uploads require Xcode 26 or newer."
        exit 1
    fi
    if ! [[ "$sdk" =~ ^([0-9]+) ]] || (( BASH_REMATCH[1] < 26 )); then
        echo "App Store uploads require the iOS 26 SDK or newer."
        exit 1
    fi
fi
build="${NABU_IOS_BUILD_NUMBER:-}"
if [[ -n "$build" ]]; then
    [[ "$build" =~ ^[1-9][0-9]{2,3}$ ]] && (( build > 706 )) || { echo "Choose an unused build between 707 and 9999."; exit 1; }
    args+=("CURRENT_PROJECT_VERSION=$build")
fi
team="${NABU_APPLE_TEAM_ID:-}"
if [[ -z "$team" ]]; then
    echo "Enter your 10-character Apple Developer Team ID, not your password."
    read -r team
fi
[[ "$team" =~ ^[A-Z0-9]{10}$ ]] || { echo "Invalid Team ID."; exit 1; }
bundle="${NABU_IOS_BUNDLE_ID:-com.nabuxai.commander.ios}"
[[ "$bundle" =~ ^[a-zA-Z0-9-]+(\.[a-zA-Z0-9-]+)+$ ]] || { echo "Invalid bundle ID."; exit 1; }
mkdir -p "$HOME/Downloads"
out=$(mktemp -d "$HOME/Downloads/Nabu-iOS.XXXXXXXX")
archive="$out/$name.xcarchive"
echo "Signing $bundle using Team $team. Build folder $out"
xcodebuild "${args[@]}" -configuration Release -destination 'generic/platform=iOS' \
    -archivePath "$archive" -allowProvisioningUpdates CODE_SIGN_STYLE=Automatic \
    DEVELOPMENT_TEAM="$team" PRODUCT_BUNDLE_IDENTIFIER="$bundle" archive
app="$archive/Products/Applications/$name.app"
/usr/bin/codesign --verify --deep --strict "$app"
[[ "$(/usr/bin/plutil -extract CFBundleIdentifier raw -o - "$app/Info.plist")" == "$bundle" ]]
if [[ -n "$build" ]]; then
    [[ "$(/usr/bin/plutil -extract CFBundleVersion raw -o - "$app/Info.plist")" == "$build" ]] || { echo "Archive build number differs."; exit 1; }
    [[ "$(/usr/bin/plutil -extract CFBundleShortVersionString raw -o - "$app/Info.plist")" == "0.7.0" ]] || { echo "Archive marketing version differs."; exit 1; }
fi
/usr/bin/codesign -dvv "$app" 2>&1 | grep -Fx "TeamIdentifier=$team" >/dev/null
if [[ "$mode" == --archive ]]; then
    echo "Signed archive verified. Nothing was uploaded."
    open "$archive"
    exit 0
fi
cat > "$out/ExportOptions.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>method</key><string>app-store-connect</string>
<key>destination</key><string>upload</string>
<key>teamID</key><string>$team</string>
<key>signingStyle</key><string>automatic</string>
<key>manageAppVersionAndBuildNumber</key><false/>
<key>uploadSymbols</key><true/>
</dict></plist>
PLIST
/usr/bin/plutil -lint "$out/ExportOptions.plist"
xcodebuild -exportArchive -archivePath "$archive" -exportOptionsPlist "$out/ExportOptions.plist" \
    -exportPath "$out/Export" -allowProvisioningUpdates
echo "Upload command completed. Check App Store Connect for processing, export compliance and tester availability."
open 'https://appstoreconnect.apple.com/apps'
