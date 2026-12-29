#!/bin/bash
# Build a stand-alone Mac app for the signed-in user, without a login item.
set -euo pipefail
umask 077
export PATH="/opt/homebrew/bin:/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
export GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GOENV=off
unset GOFLAGS GOOS GOARCH
fail() { printf '%s\n' "$1" >&2; exit 1; }
[[ "$(uname -s)" = Darwin && "$(id -u)" != 0 ]] || fail "Use a normal macOS account."
cd -P "$(dirname "$0")"
if [[ ! -f src/cmd/nabu-assist/offline.go ]]; then
  cd -P "$HOME/Nabu-Offline" || fail "Extract the full Nabu Offline package first."
fi
[[ -f src/cmd/nabu-assist/offline.go && -f macos/NabuReview.swift && -f macos/MacClick.swift && -f macos/DocumentInput.swift ]] || fail "Nabu Offline source files missing."
apps="$HOME/Applications"
work="$HOME/NabuWorkspace"
for dir in "$apps" "$work"; do
  [[ ! -L "$dir" ]] || fail "Use real directories for Applications and NabuWorkspace."
  mkdir -p "$dir"
  [[ -O "$dir" ]] || fail "Folder not owned by this user."
done
[[ "$(/usr/bin/stat -f %Lp "$work")" = 700 ]] || fail "NabuWorkspace must be private (0700). Existing files were left alone."
name="Nabu Offline.app"
dest="$apps/$name"
bundle="com.nabuxai.commander.offline"
if [[ -e "$dest" || -L "$dest" ]]; then
  [[ ! -L "$dest" && -d "$dest" && -O "$dest" && -x "$dest/Contents/MacOS/NabuOffline" ]] || fail "Existing destination left untouched."
  [[ "$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$dest/Contents/Info.plist")" = "$bundle" ]] || fail "Different app found. Nothing replaced."
  /usr/bin/codesign --verify --deep --strict "$dest"
  printf 'Already installed: %s\n' "$dest"
  exec /usr/bin/open "$dest"
fi
command -v go >/dev/null || fail "Install Go 1.25 or newer first."
/usr/bin/xcrun --find swiftc >/dev/null || fail "Xcode Command Line Tools are required."
stage="$(mktemp -d "$apps/.nabu-offline.XXXXXXXX")"
trap '[[ -n "$stage" && "$stage" = "$apps"/.nabu-offline.* ]] && /bin/rm -rf -- "$stage"' EXIT
app="$stage/$name"
bin="$app/Contents/MacOS"
res="$app/Contents/Resources"
mkdir -p "$bin" "$res"
echo "Building Nabu Offline for this Mac…"
cat > "$stage/Launcher.swift" <<'SWIFT'
import Foundation
let script = Bundle.main.bundleURL.appendingPathComponent("Contents/Resources/Nabu-Offline.command")
let terminal = Process()
terminal.executableURL = URL(fileURLWithPath: "/usr/bin/open")
terminal.arguments = ["-b", "com.apple.Terminal", script.path]
try terminal.run()
terminal.waitUntilExit()
exit(terminal.terminationStatus)
SWIFT
cat > "$res/Nabu-Offline.command" <<'START'
#!/bin/bash
set -eu
umask 077
cd -P "$(dirname "$0")/../MacOS"
exec ./nabu-assist --offline
START
chmod 700 "$res/Nabu-Offline.command"
cat > "$app/Contents/Info.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>com.nabuxai.commander.offline</string>
<key>CFBundleName</key><string>Nabu Offline</string>
<key>CFBundleDisplayName</key><string>Nabu Offline</string>
<key>CFBundleExecutable</key><string>NabuOffline</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleVersion</key><string>1</string>
<key>CFBundleShortVersionString</key><string>1.0</string>
<key>LSMinimumSystemVersion</key><string>13.0</string>
</dict></plist>
PLIST
target="$(uname -m)-apple-macos13.0"
go build -C src -buildvcs=false -trimpath -o "$bin/nabu-assist" ./cmd/nabu-assist
/usr/bin/xcrun swiftc -swift-version 5 -O -target "$target" -parse-as-library macos/NabuReview.swift macos/MacClick.swift macos/DocumentInput.swift -o "$bin/NabuReview"
/usr/bin/xcrun swiftc -swift-version 5 -O -target "$target" "$stage/Launcher.swift" -o "$bin/NabuOffline"
if [[ -f assets/commander-icon.svg ]] && /usr/bin/qlmanage -t -s 1024 -o "$stage" assets/commander-icon.svg >/dev/null 2>&1 && [[ -s "$stage/commander-icon.svg.png" ]]; then
  mkdir "$stage/Commander.iconset"
  for size in 16 32 128 256 512; do
    for factor in 1 2; do
      pixels=$((size * factor))
      suffix=""
      if [[ "$factor" = 2 ]]; then suffix="@2x"; fi
      /usr/bin/sips -z "$pixels" "$pixels" "$stage/commander-icon.svg.png" --out "$stage/Commander.iconset/icon_${size}x${size}${suffix}.png" >/dev/null
    done
  done
  /usr/bin/iconutil -c icns "$stage/Commander.iconset" -o "$res/Commander.icns"
  /usr/libexec/PlistBuddy -c "Add :CFBundleIconFile string Commander.icns" "$app/Contents/Info.plist"
fi
/usr/bin/plutil -lint "$app/Contents/Info.plist"
/usr/bin/codesign --force --sign - --identifier com.nabuxai.commander.offline.core "$bin/nabu-assist"
/usr/bin/codesign --force --sign - --identifier com.nabuxai.commander.offline.review "$bin/NabuReview"
/usr/bin/codesign --force --sign - "$app"
/usr/bin/codesign --verify --deep --strict "$app"
"$bin/nabu-assist" --doctor
[[ ! -e "$dest" && ! -L "$dest" ]] || fail "Destination changed. Installation stopped."
/bin/mv -n "$app" "$dest"
[[ ! -e "$app" ]] || fail "Installation stopped. Destination already in use."
/usr/bin/codesign --verify --deep --strict "$dest"
printf 'Installed: %s\n' "$dest"
/usr/bin/open "$dest"
