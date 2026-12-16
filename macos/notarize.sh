#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
: "${SIGN_IDENTITY:?Set to the installed Developer ID Application identity}"
: "${NOTARY_PROFILE:?Set to an existing notarytool Keychain profile}"
case "$SIGN_IDENTITY" in "Developer ID Application:"*) ;; *) echo "Invalid distribution identity" >&2; exit 1;; esac
security find-identity -v -p codesigning | grep -F -- "$SIGN_IDENTITY" >/dev/null || { echo "Developer ID signing identity not found" >&2; exit 1; }
out="$(mktemp -d)"
echo "Distribution working directory: $out"
bash build.sh "$out"
app="$out/Nabu Desktop Commander.app"
zip="$out/Nabu-Commander-submission.zip"
ditto -c -k --keepParent "$app" "$zip"
xcrun notarytool submit "$zip" --keychain-profile "$NOTARY_PROFILE" --wait --output-format json > "$out/notary-result.json"
status=$(/usr/bin/plutil -extract status raw -o - "$out/notary-result.json")
if [ "$status" != Accepted ]; then echo "Notarization not accepted; inspect $out/notary-result.json" >&2; exit 1; fi
xcrun stapler staple "$app"
xcrun stapler validate "$app"
spctl --assess --type execute --verbose=4 "$app"
ditto -c -k --keepParent "$app" "$out/Nabu-Commander-notarized.zip"
(cd "$out"; shasum -a 256 Nabu-Commander-notarized.zip > SHA256SUMS)
echo "Verified notarized package: $out/Nabu-Commander-notarized.zip"
