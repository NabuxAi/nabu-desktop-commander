#!/bin/bash
# Run an attended session on this Mac. No launch agent, listening port or cloud grant.
set -euo pipefail
umask 077
cd -P "$(dirname "$0")"
export PATH="/opt/homebrew/bin:/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
fail() { printf '%s\n' "$1" >&2; exit 1; }
mode=${1:---start}
case "$mode" in
  --offline|--start|--doctor|--permissions|--codex|--chatgpt) ;;
  *) fail "Use --offline, --start, --doctor, --permissions, --codex or --chatgpt." ;;
esac
[[ "$(uname -s)" = Darwin && "$(id -u)" != 0 ]] || fail "Run as the signed-in user on macOS 13 or later."
command -v go >/dev/null || fail "Install Go 1.25+ first."
xcrun --find swiftc >/dev/null || fail "Install the Xcode command line tools first."
out="$PWD/bin/mac-assist"
workspace="$HOME/NabuWorkspace"
[[ ! -L "$PWD/bin" && ! -L "$out" && ! -L "$workspace" ]] || fail "Use real directories without symbolic links."
mkdir -p "$workspace" "$out"
[[ -O "$workspace" && -O "$out" ]] || fail "Use directories owned by your account."
[[ "$(/usr/bin/stat -f %Lp "$workspace")" == 700 ]] || fail "Choose a private NabuWorkspace with mode 0700."
review="$out/NabuReview"
server="$out/nabu-assist"
[[ ! -L "$review" && ! -L "$server" ]] || fail "Unexpected output link."
# Build the exact reviewed sources. An old or prepopulated binary is never trusted.
build=$(mktemp -d "$out/.build.XXXXXXXX")
trap 'rm -rf -- "$build"' EXIT
xcrun swiftc -module-name NabuReview -swift-version 5 -O -target "$(uname -m)-apple-macos13.0" -parse-as-library macos/NabuReview.swift macos/MacClick.swift macos/DocumentInput.swift -o "$build/NabuReview"
/usr/bin/codesign --force --sign - --identifier com.nabuxai.commander.review "$build/NabuReview"
/usr/bin/codesign --verify --strict "$build/NabuReview"
go build -C src -trimpath -o "$build/nabu-assist" ./cmd/nabu-assist
if ! cmp -s "$build/NabuReview" "$review"; then mv "$build/NabuReview" "$review"; fi
if ! cmp -s "$build/nabu-assist" "$server"; then mv "$build/nabu-assist" "$server"; fi
rm -rf -- "$build"
trap - EXIT
if [[ "$mode" == --offline ]]; then exec "$server" --offline; fi
if [[ "$mode" == --permissions ]]; then "$review" --permissions; fi
"$server" --doctor
[[ "$mode" != --doctor && "$mode" != --permissions ]] || exit 0
printf '\nPrivate MCP command\n%q --stdio\n\n' "$server"
if [[ "$mode" == --codex ]]; then
    command -v codex >/dev/null || fail "Install the Codex CLI or use the printed stdio command in a local MCP client."
    if codex mcp get nabu-mac >/dev/null 2>&1; then
        echo "Keeping existing nabu-mac registration. Verify its path with codex mcp get nabu-mac."
    else
        codex mcp add nabu-mac -- "$server" --stdio
    fi
    echo "Keep this window open and start a new local Codex session."
elif [[ "$mode" == --chatgpt ]]; then
    command -v tunnel-client >/dev/null || echo "Install the official OpenAI tunnel-client before starting the second terminal. See https://link.nabuxai.com/?view=mac"
    echo "In another terminal, use the private tunnel profile for this exact command."
    echo "tunnel-client doctor --profile nabu-mac --explain && tunnel-client run --profile nabu-mac"
fi
echo "Review every prompt on this Mac. A screen image is sent only after you approve its preview."
exec "$server" --start
