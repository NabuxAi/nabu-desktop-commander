#!/usr/bin/env bash
# Copies the phone-control runtime of skydive-ios into ios/skydive.
#
#   scripts/vendor-skydive.sh PATH_TO_CLONE
#
# PATH_TO_CLONE is a git clone of UPSTREAM_URL with the pinned commit checked out.
# Nothing from the clone is executed, and its git configuration cannot change the
# result: the commit is first fetched into an empty scratch repository, where git
# computes the hash of every object again.
#
# The result depends only on the pinned commit and on this file. Change vendored
# files here, in KEEP or in modifications(), never by hand in ios/skydive.
# ios/skydive/UPSTREAM.md explains the choices; it is written by hand and this
# script leaves it alone.
set -euo pipefail
export LC_ALL=C
umask 022

UPSTREAM_URL=https://github.com/JuanQuenga/skydive-ios.git
PIN=10456012c84261a648005dc594c07bde4c5a5370

# Every upstream file that is copied. Anything not named here stays out.
KEEP=(
  Docs/README.md
  Docs/api.md
  Docs/connection.md
  Docs/embedded-tunnel.md
  Docs/faq.md
  Docs/runtime-integration.md
  Docs/setup.md
  Examples/EmbeddedTunnelHost/App/TunnelHostApp.swift
  Examples/EmbeddedTunnelHost/project.yml
  LICENSE
  Licenses/DeviceHub-MIT.txt
  NOTICE
  Package.swift
  Patches/devicehub-cargo-lock.patch
  Patches/devicehub-media-diagnostics.patch
  Patches/png-input-loop.rs
  Runtime/Package.swift
  Runtime/Sources/CellUseRuntime/CellUseConnection.swift
  Runtime/Sources/CellUseRuntime/CellUseRuntime.swift
  Runtime/Sources/CellUseRuntime/ConnectionDiagnostics.swift
  Runtime/Sources/PhoneProbeCore/AvailabilityObserver.swift
  Runtime/Sources/PhoneProbeCore/CalculatorOCR.swift
  Runtime/Sources/PhoneProbeCore/CalculatorScreen.swift
  Runtime/Sources/PhoneProbeCore/ConnectionRoute.swift
  Runtime/Sources/PhoneProbeCore/ExtendedAgentProgress.swift
  Runtime/Sources/PhoneProbeCore/ExtendedCaptureProgress.swift
  Runtime/Sources/PhoneProbeCore/ProbeEvidence.swift
  Runtime/Sources/PhoneProbeCore/ProbeTargetGeometry.swift
  Runtime/Sources/PhoneProbeCore/ScreenMatch.swift
  Runtime/Sources/PhoneProbeCore/SelectedSequenceGate.swift
  Runtime/Sources/PhoneProbeCore/SelectedTapGate.swift
  Runtime/Sources/PhoneProbeRouting/RoutedNativeClient.swift
  Runtime/Sources/PhoneProbeRouting/VPNRouteCheck.swift
  Runtime/Tests/CellUseRuntimeTests/CellUseRuntimeTests.swift
  Runtime/Tests/PhoneProbeCoreTests/AvailabilityObserverTests.swift
  Runtime/Tests/PhoneProbeCoreTests/CalculatorScreenTests.swift
  Runtime/Tests/PhoneProbeCoreTests/ConnectionRouteTests.swift
  Runtime/Tests/PhoneProbeCoreTests/ExtendedAgentProgressTests.swift
  Runtime/Tests/PhoneProbeCoreTests/ExtendedCaptureProgressTests.swift
  Runtime/Tests/PhoneProbeCoreTests/ProbeEvidenceTests.swift
  Runtime/Tests/PhoneProbeCoreTests/ProbeTargetGeometryTests.swift
  Runtime/Tests/PhoneProbeCoreTests/ScreenMatchAppleTests.swift
  Runtime/Tests/PhoneProbeCoreTests/ScreenMatchTests.swift
  Runtime/Tests/PhoneProbeCoreTests/SelectedSequenceGateTests.swift
  Runtime/Tests/PhoneProbeCoreTests/SelectedTapGateTests.swift
  Runtime/Tests/PhoneProbeCoreTests/TransportSequenceTests.swift
  Runtime/Tests/PhoneProbeRoutingTests/MediaFailureProbeTests.swift
  Runtime/Tests/PhoneProbeRoutingTests/RoutedNativeClientTests.swift
  Scripts/bootstrap.py
  Scripts/build-embedded-tunnel.sh
  Scripts/build-glide-pairing.sh
  Scripts/generate-probe-patch.py
  Scripts/test-bootstrap.py
  Scripts/test-linux.sh
  Scripts/verify-embedded-tunnel.py
  Sources/CellUse/PhoneActionRunner.swift
  Sources/CellUse/PhoneAgent.swift
  Sources/CellUse/PhoneConnectionSetup.swift
  Sources/CellUse/PhoneInputDelivery.swift
  Sources/CellUseTunnel/CellUsePacketTunnelProvider.swift
  Sources/CellUseTunnel/CellUseTunnelController.swift
  Sources/CellUseTunnel/LocalPacketRoute.swift
  Sources/CellUseTunnel/TunnelConfiguration.swift
  THIRD_PARTY_NOTICES.md
  Templates/EmbeddedTunnel/Host.entitlements
  Templates/EmbeddedTunnel/Info.plist
  Templates/EmbeddedTunnel/PacketTunnelProvider.swift
  Templates/EmbeddedTunnel/Tunnel.entitlements
  Tests/CellUseTests/PhoneActionRunnerTests.swift
  Tests/CellUseTests/PhoneConnectionSetupTests.swift
  Tests/CellUseTests/PhoneInputTests.swift
  Tests/CellUseTunnelTests/LocalPacketRouteTests.swift
  dependencies.json
)

# Id in UPSTREAM.md, upstream path, path in ios/skydive. The changes themselves
# are in modifications() and must touch exactly these files.
MODIFIED=(
  "M1 Templates/EmbeddedTunnel/Info.plist Templates/EmbeddedTunnel/Info.plist"
  "M2 Scripts/build-glide-pairing.sh Scripts/build-native-pairing.sh"
  "M3 Scripts/test-linux.sh Scripts/test-linux.sh"
  "M4 Docs/README.md Docs/README.md"
  "M4 Docs/faq.md Docs/faq.md"
  "M4 Docs/runtime-integration.md Docs/runtime-integration.md"
  "M4 Docs/setup.md Docs/setup.md"
)

modifications() {
  cat <<'PATCH'
diff --git a/Docs/README.md b/Docs/README.md
--- a/Docs/README.md
+++ b/Docs/README.md
@@ -1,3 +1,5 @@
+<!-- Modified by NabuxAI, 2026: links to files that are not in this copy now point to UPSTREAM.md. -->
+
 # cell-use documentation

 cell-use is an open-source Swift SDK for on-device iPhone automation. It provides
@@ -7,7 +9,7 @@ tunnel that developers can embed in their own apps.
 ## Start here

 - [iPhone demo setup](setup.md): signing, Developer Mode, pairing and connection.
-- [Run the demos](demo.md): swipe in Settings, type in Notes and use Calculator.
+- Run the demos: not in this copy, see [UPSTREAM.md](../UPSTREAM.md).
 - [Frequently asked questions](faq.md): architecture, models and app packaging.

 ## Build with cell-use
@@ -23,9 +25,7 @@ tunnel that developers can embed in their own apps.

 ## Project

-- [Source and overview](../README.md)
-- [Changelog](../CHANGELOG.md)
-- [Contributing](../CONTRIBUTING.md)
-- [Release guide](releasing.md)
+- Source and overview, changelog, contributing and release guide: not in this
+  copy, linked from [UPSTREAM.md](../UPSTREAM.md).
 - [GitHub releases](https://github.com/Raynan00/cell-use/releases)
 - [License](../LICENSE) and [dependency notices](../THIRD_PARTY_NOTICES.md)
diff --git a/Docs/faq.md b/Docs/faq.md
--- a/Docs/faq.md
+++ b/Docs/faq.md
@@ -1,3 +1,5 @@
+<!-- Modified by NabuxAI, 2026: the link to the demo steps now points to UPSTREAM.md. -->
+
 # cell-use FAQ

 ## What is cell-use?
@@ -95,7 +97,8 @@ uses Developer Mode, saved pairing and prepared developer services. See

 ## What should I try first?

-The [scripted demos](demo.md) cover a Settings swipe, typing into a Notes draft
+The scripted demos (not in this copy, see [UPSTREAM.md](../UPSTREAM.md)) cover a
+Settings swipe, typing into a Notes draft
 and two Calculator taps that change `0` to `7` and then `77`. They show the action
 loop before you connect a model.

diff --git a/Docs/runtime-integration.md b/Docs/runtime-integration.md
--- a/Docs/runtime-integration.md
+++ b/Docs/runtime-integration.md
@@ -1,3 +1,5 @@
+<!-- Modified by NabuxAI, 2026: references to the demo app build now point to UPSTREAM.md. -->
+
 # iPhone runtime integration

 `CellUse` provides the agent API and execution loop. `CellUseRuntime` connects
@@ -17,13 +19,14 @@ native framework used by this adapter target iOS 27. See

 The root Swift package provides `CellUse`, the portable agent API and runner.
 The `Runtime` package provides `CellUseRuntime`, the Apple session adapter.
-After cloning this repository, run `bash Scripts/build-macos.sh` on macOS with
-Xcode 27. This bootstraps the pinned native dependencies and generates the
-`CellUseDemo.xcodeproj` reference app. See [setup](setup.md).
+On macOS with Xcode 27, `python3 Scripts/bootstrap.py` fetches the pinned native
+dependencies and `bash Scripts/build-native-pairing.sh` builds the native
+framework. The reference app and its build script are not in this copy, see
+[UPSTREAM.md](../UPSTREAM.md). See also [setup](setup.md).

 For your own iOS host, add the `Runtime` directory as a local Swift package and
-select its `CellUseRuntime` product. The reference `project.yml` also shows the
-required DeviceHubLive, private-media and native-framework targets. Use this source build for native iPhone control.
+select its `CellUseRuntime` product. The reference `project.yml` (not in this copy,
+see [UPSTREAM.md](../UPSTREAM.md)) also shows the required DeviceHubLive, private-media and native-framework targets. Use this source build for native iPhone control.

 ## What your app manages

diff --git a/Docs/setup.md b/Docs/setup.md
--- a/Docs/setup.md
+++ b/Docs/setup.md
@@ -1,3 +1,5 @@
+<!-- Modified by NabuxAI, 2026: references to demo app files now point to UPSTREAM.md. -->
+
 # Set up the iPhone demo

 This page covers the released demo with an external tunnel and free-account
@@ -55,21 +57,17 @@ account. Follow its signing and device-trust prompts. Never share signing or
 pairing credentials in a GitHub issue.

 If signing changes the bundle identifier, the continued-processing task wildcard
-must match the **final signed identifier**. The helper below edits a copy of the
-unsigned archive's Info.plist before you sign it:
-
-```sh
-python3 Scripts/configure-background-identifier.py --help
-```
+must match the **final signed identifier**. Upstream has a helper that edits a copy
+of the unsigned archive's Info.plist before you sign it. The helper is not in this
+copy, see [UPSTREAM.md](../UPSTREAM.md).

 Choose the final identifier in your signing tool, use that same identifier with
 the helper, then sign the resulting archive. A mismatched wildcard prevents the
 extended test from registering. Normal tests and the report expose this separately.
 No personalized archive or Apple identifier is distributed with the release.

-If building on Mac instead, copy `Config/Local.xcconfig.example` to
-`Config/Local.xcconfig`, set your bundle identifier/team, run the build script,
-and open `CellUseDemo.xcodeproj` to sign and run. Ensure the permitted background
+Building the demo on a Mac needs its project, configuration and build script. They
+are not in this copy, see [UPSTREAM.md](../UPSTREAM.md). Ensure the permitted background
 task identifier in Info.plist matches your chosen bundle identifier plus `.probe.*`.

 ## Prepare developer services
@@ -95,7 +93,8 @@ Complete device preparation before starting a native session.
 The demo uses bundle ID `com.raynan.celluse`. Pair it after installation.

 Disconnect USB and stop any desktop control sessions before evaluating the
-on-device execution claim. Keep the phone unlocked. Follow [the demo steps](demo.md).
+on-device execution claim. Keep the phone unlocked. The demo steps are not in this copy,
+see [UPSTREAM.md](../UPSTREAM.md).

 ## Diagnose setup separately from actions

diff --git a/Scripts/build-glide-pairing.sh b/Scripts/build-native-pairing.sh
similarity index 98%
rename from Scripts/build-glide-pairing.sh
rename to Scripts/build-native-pairing.sh
--- a/Scripts/build-glide-pairing.sh
+++ b/Scripts/build-native-pairing.sh
@@ -1,10 +1,11 @@
 #!/bin/bash
+# Modified by NabuxAI, 2026: file and output folder renamed, app launcher step removed.
 # Work on a private build copy. Keep DeviceHub's pinned checkout and verification intact.
 set -euo pipefail
 project_root="$(cd "$(dirname "$0")/.." && pwd)"
 cd "$project_root/.build/devicehub"
 python3 BuildSupport/bootstrap_idevice.py
-out="$PWD/../glide-pairing"
+out="$PWD/../native-pairing"
 mkdir -p "$out"/{Rust,Vendor}
 cp -R Scripts BuildSupport "$out/"
 rsync -a --exclude=.git Vendor/idevice/ "$out/Vendor/idevice/"
@@ -97,6 +98,5 @@ p=Path('Scripts/build-protocol-xcframework.sh')
 s=p.read_text().replace('python3 "$REPOSITORY_ROOT/BuildSupport/bootstrap_idevice.py"','')
 p.write_text(s)
 PY
-python3 ../../Scripts/enable-quick-launch.py
 bash Scripts/build-protocol-xcframework.sh
 rsync -a Rust/Artifacts/DeviceHubFFI.xcframework/ ../devicehub/Rust/Artifacts/DeviceHubFFI.xcframework/
diff --git a/Scripts/test-linux.sh b/Scripts/test-linux.sh
--- a/Scripts/test-linux.sh
+++ b/Scripts/test-linux.sh
@@ -1,4 +1,5 @@
 #!/usr/bin/env bash
+# Modified by NabuxAI, 2026: syntax check of the demo app removed, the demo is not in this copy.
 set -euo pipefail
 cd "$(dirname "$0")/.."
 ROOT="$PWD"
@@ -7,7 +8,6 @@ if [[ -f "$HOME/.local/share/swiftly/env.sh" ]]; then source "$HOME/.local/share
 mkdir -p .build/validation
 swift test --scratch-path "$HOME/.cache/cell-use-sdk-build" 2>&1 | tee .build/validation/swift-tests.log
 swift test --package-path Runtime --scratch-path "$HOME/.cache/cell-use-native-core-build" 2>&1 | tee .build/validation/runtime-tests.log
-swiftc -frontend -parse Examples/CellUseDemo/*.swift

 # NTFS mounts may not preserve POSIX mode bits. Upstream's integrity check
 # includes those bits, so materialize its dependency on the Linux filesystem.
diff --git a/Templates/EmbeddedTunnel/Info.plist b/Templates/EmbeddedTunnel/Info.plist
--- a/Templates/EmbeddedTunnel/Info.plist
+++ b/Templates/EmbeddedTunnel/Info.plist
@@ -1,4 +1,5 @@
 <?xml version="1.0" encoding="UTF-8"?>
+<!-- Modified by NabuxAI, 2026: display name of the connection. -->
 <!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
 <plist version="1.0"><dict>
   <key>CFBundleIdentifier</key><string>$(PRODUCT_BUNDLE_IDENTIFIER)</string>
@@ -6,7 +7,7 @@
   <key>CFBundleName</key><string>$(PRODUCT_NAME)</string>
   <key>CFBundlePackageType</key><string>XPC!</string>
   <key>CFBundleInfoDictionaryVersion</key><string>6.0</string>
-  <key>CFBundleDisplayName</key><string>Skydive Connection</string>
+  <key>CFBundleDisplayName</key><string>Nabu Commander Connection</string>
   <key>CFBundleShortVersionString</key><string>0.30.0</string>
   <key>CFBundleVersion</key><string>76</string>
   <key>NSExtension</key><dict>
PATCH
}

die() {
  echo "vendor-skydive: $*" >&2
  exit 1
}

# git without the system and user configuration, on the scratch repository only.
scratch_git() {
  GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null git --git-dir="$work/repo.git" "$@"
}

# Reads paths, prints "<sha256>  <path>" lines sorted by path.
sha256_of_paths() {
  if command -v sha256sum >/dev/null; then
    tr '\n' '\0' | xargs -0 sha256sum
  else
    tr '\n' '\0' | xargs -0 shasum -a 256
  fi | sed 's/^\([0-9a-f]*\) [ *]/\1  /' | sort -k 2
}

check_sha256_file() {
  if command -v sha256sum >/dev/null; then
    sha256sum --check "$1"
  else
    shasum -a 256 --check "$1"
  fi
}

write_manifest() {
  local entry id from to
  cat <<TEXT
# SHA-256 of the files copied from
# $UPSTREAM_URL
# at commit $PIN.
# Written by scripts/vendor-skydive.sh. Check in this folder with:
#   sha256sum --check UPSTREAM.sha256
#
# Unmodified files. The hash is the upstream hash.
TEXT
  cat "$work/unmodified"
  cat <<'TEXT'
#
# Modified files. The "# upstream" line has the change id from UPSTREAM.md with the
# upstream hash and path, the line below it has the hash and path in this folder.
TEXT
  for entry in "${MODIFIED[@]}"; do
    read -r id from to <<<"$entry"
    awk -v id="$id" -v path="$from" '$2 == path { print "# upstream " id " " $0 }' "$work/upstream.sha256"
    awk -v path="$to" '$2 == path' "$work/vendored.sha256"
  done
}

main() {
  [ $# -eq 1 ] || die "usage: scripts/vendor-skydive.sh PATH_TO_CLONE"
  [ -d "$1" ] || die "no such folder: $1"
  # A git hook or an outer git command may have set GIT_DIR and friends.
  unset $(git rev-parse --local-env-vars)

  local clone root dest stage head
  clone="$(cd "$1" && pwd)"
  root="$(cd "$(dirname "$0")/.." && pwd)"
  dest="$root/ios/skydive"

  head="$(git -C "$clone" rev-parse HEAD)" || die "not a git clone: $clone"
  [ "$head" = "$PIN" ] || die "the clone is at $head, expected $PIN"

  work="$(mktemp -d)"
  trap 'rm -rf "$work"' EXIT
  stage="$work/stage"
  mkdir "$stage"

  git init --quiet --bare --object-format=sha1 "$work/repo.git"
  git --git-dir="$work/repo.git" -c gc.auto=0 -c maintenance.auto=false \
    fetch --quiet --no-tags --depth=1 "$clone" HEAD
  [ "$(scratch_git rev-parse FETCH_HEAD)" = "$PIN" ] || die "fetched a commit other than $PIN"

  scratch_git --literal-pathspecs archive --format=tar "$PIN" -- "${KEEP[@]}" | tar -xf - -C "$stage"

  # Compare git blob ids, computed without line-ending conversion, with the commit.
  # Only plain non-executable files are accepted: no links, no submodules.
  scratch_git ls-tree -r "$PIN" -- "${KEEP[@]}" |
    awk '$1 == "100644" && $2 == "blob" { print $3, $4 }' | sort >"$work/expected"
  (cd "$stage" && find . -type f) | sed 's|^\./||' | sort >"$work/paths"
  (cd "$stage" && scratch_git hash-object --no-filters --stdin-paths) <"$work/paths" |
    paste -d ' ' - "$work/paths" | sort >"$work/actual"
  [ "$(wc -l <"$work/expected")" -eq "${#KEEP[@]}" ] || die "a file in KEEP is not a plain file"
  cmp -s "$work/expected" "$work/actual" || die "the extracted files differ from the commit"

  (cd "$stage" && sha256_of_paths) <"$work/paths" >"$work/upstream.sha256"
  modifications >"$work/modifications.patch"
  (cd "$stage" && GIT_CEILING_DIRECTORIES="$work" GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null \
    git apply "$work/modifications.patch")
  (cd "$stage" && find . -type f) | sed 's|^\./||' | (cd "$stage" && sha256_of_paths) >"$work/vendored.sha256"

  sort "$work/upstream.sha256" >"$work/upstream.sorted"
  sort "$work/vendored.sha256" >"$work/vendored.sorted"
  comm -12 "$work/upstream.sorted" "$work/vendored.sorted" | sort -k 2 >"$work/unmodified"
  [ "$(($(wc -l <"$work/unmodified") + ${#MODIFIED[@]}))" -eq "${#KEEP[@]}" ] ||
    die "modifications() does not touch exactly the files in MODIFIED"
  write_manifest >"$stage/UPSTREAM.sha256"

  mkdir -p "$dest"
  if [ -f "$dest/UPSTREAM.sha256" ]; then
    (cd "$dest" && check_sha256_file UPSTREAM.sha256) >/dev/null 2>&1 ||
      die "ios/skydive was changed by hand. Move the change into this script and restore the folder with git."
    sed -e '/^#/d' -e 's/^[0-9a-f]*  //' "$dest/UPSTREAM.sha256" |
      while IFS= read -r path; do rm -f -- "$dest/$path"; done
  fi
  cp -R "$stage/." "$dest/"
  echo "ios/skydive: ${#KEEP[@]} files from $PIN, ${#MODIFIED[@]} of them modified."
}

main "$@"
