# Signed Commander updates

## Identify the executable

For a standalone client, run `nabu-commander update --status`. For an installed Mac app, run the executable inside the bundle you actually opened. Change the path below if you use a different Applications folder.

```sh
cli="/Applications/Nabu Desktop Commander.app/Contents/MacOS/nabu-commander"
"$cli" update --status
```

This offline command reports the executable path, version, platform, stable manifest URL and update mode. The path can contain your username. Redact it before sharing diagnostics.

- `manual` means the build has no pinned release key. A normal source build uses this mode. Replace it manually with a trusted release to enable signed updates.
- `pinned` includes `public_key_sha256`, the SHA-256 digest of the raw 32-byte Ed25519 public key. Compare it with the publisher's trusted fingerprint. A local Mac publisher and the public release workflow may use different keys. An existing installation needs a manual upgrade if the trusted publisher changes.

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
