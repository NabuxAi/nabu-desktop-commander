# Sourced by the release owner's local Mac builder after all tests pass.
# Do not inherit production signing secrets from CI or invoke a network
# operation unless the owner has configured Apple notarization explicitly.
prepare_owner_build() {
    unset OTA_SIGNING_SEED
    if [[ -n "${NOTARY_PROFILE:-}" || "${SIGN_IDENTITY:--}" != "-" ]]; then
        [[ "${SIGN_IDENTITY:-}" = "Developer ID Application:"* && -n "${NOTARY_PROFILE:-}" ]] ||
            fail "Supply both your Developer ID Application identity and saved notary profile."
        /usr/bin/security find-identity -v -p codesigning | grep -F -- "$SIGN_IDENTITY" >/dev/null ||
            fail "The configured Developer ID Application certificate is unavailable."
        identity="$SIGN_IDENTITY"
    fi
    tools=$(mktemp -d)
    trap 'rm -rf -- "$tools"' EXIT
    signer="$tools/nabu-owner-signer"
    xcrun swiftc -swift-version 5 -target "$(uname -m)-apple-macos13.0" macos/OwnerSigner.swift -o "$signer"
    /usr/bin/codesign --force --sign - "$signer"
    pin=$("$signer" prepare) || fail "Cannot prepare the owner key. No preview fallback."
    [[ -n "$pin" ]] || fail "No public key returned."
    export OTA_PUBLIC_KEY="$pin"
    echo "Release verification key ready. No private key was exported."
}

sign_owner_archive() {
    local arch staging package
    case "$(uname -m)" in
        arm64) arch=arm64 ;;
        x86_64) arch=amd64 ;;
        *) fail "Unsupported Mac CPU." ;;
    esac
    staging="$tools/signed"
    mkdir "$staging"
    if [[ "$identity" != "-" ]]; then
        /usr/bin/ditto -c -k --keepParent "$app" "$tools/submission.zip"
        xcrun notarytool submit "$tools/submission.zip" --keychain-profile "$NOTARY_PROFILE" \
            --wait --output-format json >"$tools/notary.json"
        [[ "$(/usr/bin/plutil -extract status raw -o - "$tools/notary.json")" == Accepted ]] ||
            fail "Apple did not accept the application. No signed update was produced."
        xcrun stapler staple "$app"
        xcrun stapler validate "$app"
        /usr/sbin/spctl --assess --type execute "$app"
    else
        echo "Local Mac build. No Apple Developer ID or notarization. Do not distribute publicly."
    fi
    /usr/bin/codesign --verify --strict --deep "$app"
    package="$staging/nabu-commander-darwin-$arch.zip"
    /usr/bin/ditto -c -k --keepParent "$app" "$package"
    "$signer" sign "$version" "$arch" "$staging"
    "$app/Contents/MacOS/nabu-commander" update --verify-local "$staging"
    /usr/bin/ditto -x -k "$package" "$tools/unpacked"
    /usr/bin/codesign --verify --strict --deep "$tools/unpacked/Nabu Desktop Commander.app"
    [[ "$("$tools/unpacked/Nabu Desktop Commander.app/Contents/MacOS/nabu-commander" version)" == "$version" ]] ||
        fail "Packaged app version mismatch."
    [[ ! -e "$out/Signed-Mac" && ! -L "$out/Signed-Mac" ]] || fail "Unexpected output folder."
    mv "$staging" "$out/Signed-Mac"
    echo "OTA signature and extracted Mac app validated in $out/Signed-Mac"
    echo "No update was published. Automatic downloads require a newer GitHub release signed by the same owner."
}
