# Signed Commander updates

For an existing user-owned, locally signed Mac preview, see the [local upgrade guide](../macos/README.md#upgrade-a-local-mac-app). This path can preserve an older client's existing public pin even if it predates `update --status`. Keep Developer ID installations on the verified publisher channel.

## Identify the executable

For a standalone client, run `nabu-commander update --status`. For an installed Mac app, run the executable inside the bundle you actually opened. Change the path below if you use a different Applications folder.

```sh
cli="/Applications/Nabu Desktop Commander.app/Contents/MacOS/nabu-commander"
"$cli" update --status
```

This offline command reports the executable path, version, platform, stable manifest URL and update mode. The path can contain your username. Redact it before sharing diagnostics.

- `manual` means the build has no pinned release key. A normal source build uses this mode. Replace it manually with a trusted release to enable signed updates.
- `pinned` includes `public_key_sha256`, the SHA-256 digest of the raw 32-byte Ed25519 public key. Compare it with the publisher's trusted fingerprint. A local Mac publisher and the public release workflow may use different keys. An existing installation needs a manual upgrade if the trusted publisher changes.

## Automatic installation on Mac

From 0.6.12, the [auto-upgrade launcher](../macos/README.md#enable-automatic-updates-during-upgrade) can enroll a local app with no previous pin using a publisher key in the login Keychain. The private key stays on the Mac. This key is independent of any public release workflow. Only a publisher with the matching key can deliver subsequent automatic upgrades.

With **Install verified updates automatically when idle** enabled, Commander checks about 15 seconds after launch, then hourly while running. Transient errors retry after about 15 minutes. Checking can continue during active sessions. Installation waits for the app to be in the background with no active connector, desktop control session, Studio test, modal dialog, profile change or background job.

The bundled CLI checks `~/Library/Application Support/NabuCommander/Signed-Mac` before the stable GitHub feed. For a local publisher build, use **Open signed update folder**. Copy the new `nabu-commander-darwin-arm64.zip` or `nabu-commander-darwin-amd64.zip` from the publisher's Signed-Mac output, then copy `ota-manifest.json` last. Use **Check for updates** to check immediately. A source ZIP cannot substitute for this pair. The CLI validates the signed manifest, version, expiry, archive size and digest, app signature, platform and embedded publisher pin before replacing the app. It keeps the previous app for recovery.

## Check for a signed update

Run `nabu-commander update --json` or use **Settings → Software updates** on the Mac. A plain check does not download an application archive. Keep stdout separate from stderr when consuming JSON.

| Result | Meaning and next step |
| --- | --- |
| `no_manifest` | The [stable manifest](https://github.com/NabuxAi/nabu-desktop-commander/releases/latest/download/ota-manifest.json) returned HTTP 404. Keep the installed version. Check again after the publisher posts a signed stable release. Changing device permissions cannot supply the missing file. |
| `current` | The signed version is equal to or older than this build. |
| `available` | A newer signed version lists a package for this platform. Use `update --download` to verify and cache it. |
| `downloaded` | The downloaded archive passed its size and digest checks. Stop separately running agents before choosing `update --install`. |
| `installer_started` | The verified installer was launched. Close Commander, inspect the reported install log and check the version again after reopening. |
| `installed` | The idle Mac app applied the update and the replacement executable passed its version probe. |
| `error` | Inspect the message. A missing package, invalid signature, expired manifest or failed checksum stops the update. |

Both `no_manifest` and `error` return a nonzero exit code. The Mac app and supported standalone agents wait an hour after a missing manifest when automatic updates are enabled. Other background failures retry after 15 minutes. Linux uses manual checks.

## Release verification

The [stable release workflow](../.github/workflows/release.yml) uses protected version tags, the public `OTA_PUBLIC_KEY` variable and the protected `OTA_SIGNING_SEED` secret. The two must correspond to the same Ed25519 key. Mac distribution also requires Developer ID signing and Apple notarization. Keep private material in the existing signing environment.

Before publishing, run the following commands using the trusted client built for that exact release version and key. The directory must contain `ota-manifest.json` and the archives named by the manifest.

```sh
./bin/nabu-commander-linux-amd64 update --verify-local ./release
./bin/nabu-commander-linux-amd64 update --verify-release ./release
```

The first command checks the current platform. The second requires exactly six signed targets covering Linux, Windows and macOS on amd64 and arm64. Both verify the signature, expiry, version, file names, sizes and SHA-256 digests offline. A single-platform owner build can pass the first check only.

After publishing, the workflow compares the public stable manifest and all six versioned downloads byte for byte with the verified files. A failure here means publication may already have happened. Inspect the release and its public routes before retrying. Complete acceptance on a machine running an older build with the same trusted key. Verify the new version after relaunch and confirm the previous copy is available for recovery.

## Prepare a stable release on the original publisher Mac

The normal release path uses the protected tag workflow above. If the established release key already lives in the publisher's login Keychain, the original Apple Silicon publisher can instead prepare a full release from a reviewed checkout without hosted runners. This requires macOS 13+, Xcode, Intel translation for the x86_64 executable checks, Go 1.25+, Python 3.10–3.13, the matching Developer ID Application certificate and a stored notarytool profile. Use a clean, trusted checkout and a regular user account.

Set `OTA_PUBLIC_KEY` to the independently verified, established public key. Set `SIGN_IDENTITY` and `NOTARY_PROFILE` to the local identity and saved profile name. Never send a private signing seed or an Apple password to this tool. It requires the matching existing public pin file and private Keychain item. If CI owns a different key, use that signing environment.

```sh
python3 scripts/prepare-stable-mac.py "$HOME/Downloads/Commander-stable"
```

Choose an output folder that does not exist yet. The tool tests the sources, builds Linux and Windows binaries, signs both Mac apps and submits those two apps to Apple. After acceptance it validates the stapled archives, signs one six-platform manifest and verifies every archive with both extracted Mac clients. Only a verified set is moved into the destination. No tag, GitHub release or upload to GitHub is created.

Publish the complete seven-file set together under the matching reviewed `vX.Y.Z` tag in a single stable release. Use only one publishing path per version. Compare the public files with the originals and confirm a real upgrade on an older client using the same key. A one-platform archive from `Build-Signed-Mac.command` does not qualify for this release.
