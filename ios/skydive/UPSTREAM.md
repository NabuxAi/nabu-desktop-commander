# Where this folder comes from

This is a reduced copy of an open-source project: only the part that lets an iPhone app see the screen and send touches on the same iPhone. It does not talk to any AI provider. Nothing in this folder has been compiled or run by us yet.

## Origin

| | |
|---|---|
| Repository | https://github.com/JuanQuenga/skydive-ios |
| Commit | `10456012c84261a648005dc594c07bde4c5a5370` (18 December 2026, build 76) |
| Copied on | 23 December 2026 |
| Licence | Apache-2.0, see [LICENSE](LICENSE) and [NOTICE](NOTICE) |
| Files | 73 of 152: 66 unchanged, 7 modified |

This folder stays under Apache-2.0. The rest of the repository is MIT.

## Chain of origin

| Project | Commit | Licence | Here |
|---|---|---|---|
| [cell-use](https://github.com/Raynan00/cell-use) | `61871a1df2ffe9850c13b599318b6c4e4292daee`, as credited in the upstream README | Apache-2.0, Copyright 2026 Raynan Wuyep and cell-use contributors | the Swift packages, patches and scripts, by way of skydive-ios |
| [DeviceHub iOS](https://github.com/JaviSoto/device-hub-ios) | `1fcdfb0a6799b62f05625d0cbb359bec57256b94` | MIT, [Licenses/DeviceHub-MIT.txt](Licenses/DeviceHub-MIT.txt) | not copied. `Scripts/bootstrap.py` fetches it at build time and checks the hashes in `dependencies.json`. `Patches/` holds changes to its source. |
| [idevice](https://github.com/jkcoxson/idevice) | `a64b8867815b3da17b5c927531bdba877e8456ef`, set by `BuildSupport/bootstrap_idevice.py` in DeviceHub at the commit above | MIT, Copyright 2026 Jackson Coxson | not copied. That DeviceHub script fetches it at build time, applies DeviceHub's own patch and checks the hash of the result. `Scripts/build-native-pairing.sh` then patches it again in the build folder. |

## Removed

| Path | Why |
|---|---|
| `Examples/CellUseDemo/**` (all 38 files: `AccountUsage, AgentRunnerPanel, AppLink, AudioHealth, BrowserLogin, ContinuedWork, GlideAccount, GlideAgent, GlideCommands, GlideDiagnostics, GlideHome, GlideLive, GlidePanel, GlideReconnect, MicrophoneCheck, OnDeviceAgentRun, PhoneProbeApp, PhoneSetup, ProbeModel, ProbeTargetControl, ReplyInbox, ReplyPipeline, SequencePanel, SessionActivity, SkydiveBloom, SkydiveGlass, SkydiveRenderer, StartSkydiveIntent, TargetPicker` `.swift`; `SkydiveAudio.h/.m`, `SkydiveBridge.h`, `Waveform.h`; `SkydiveHero.png`; `App.xcassets/**`; `en.lproj/**`) | the unofficial ChatGPT/OpenAI client, its login, audio, account and UI code, artwork and names. Dropped as a whole directory, also the files that are provider-independent, so no part of the client can slip in. |
| `Examples/SharedBrand/**` (8), `Examples/SkydiveActivity/SkydiveWidget.swift`, `Docs/Brand/skydive.webp` | brand artwork, names, the client's Live Activity |
| `Config/Activity.plist`, `Config/Info.plist`, `Config/Local.xcconfig.example`, `Config/Project.xcconfig`, `project.yml` | demo app configuration, usage strings that mention OpenAI, the WebRTC dependency, demo targets |
| `Patches/quick-launch.rs`, `Scripts/enable-quick-launch.py`, `Scripts/test-launch-worker.sh`, `Tests/LaunchWorker/worker.rs` | launcher with three hard-coded bundle ids and an FFI named after the client. There is no replacement in this repository yet. |
| `Scripts/build-macos.sh`, `Scripts/package-unsigned.py`, `Scripts/configure-background-identifier.py`, `Scripts/verify-release.py`, `Scripts/bench-responsiveness.sh`, `Scripts/test-audio.sh`, `Scripts/test-diagnostics.sh`, `Scripts/test-glass.sh`, `Scripts/test-glide.sh`, `Scripts/test-live.sh`, `Scripts/test-login.sh`, `Scripts/test-reconnect.sh`, `Scripts/test-renderer.sh` | build, package or test the demo app and the client |
| `Docs/demo.md`, `Docs/releasing.md`, `README.md`, `CHANGELOG.md`, `CONTRIBUTING.md` | describe the demo app, the client and upstream's release process |
| `.github/**`, `.gitattributes`, `.gitignore` | have no effect in a subfolder; the ignore rules that matter are in the root `.gitignore` |

The removed documents and build files, at the copied commit:
[README](https://github.com/JuanQuenga/skydive-ios/blob/10456012c84261a648005dc594c07bde4c5a5370/README.md),
[changelog](https://github.com/JuanQuenga/skydive-ios/blob/10456012c84261a648005dc594c07bde4c5a5370/CHANGELOG.md),
[contributing](https://github.com/JuanQuenga/skydive-ios/blob/10456012c84261a648005dc594c07bde4c5a5370/CONTRIBUTING.md),
[demo steps](https://github.com/JuanQuenga/skydive-ios/blob/10456012c84261a648005dc594c07bde4c5a5370/Docs/demo.md),
[release guide](https://github.com/JuanQuenga/skydive-ios/blob/10456012c84261a648005dc594c07bde4c5a5370/Docs/releasing.md),
[project.yml](https://github.com/JuanQuenga/skydive-ios/blob/10456012c84261a648005dc594c07bde4c5a5370/project.yml),
[Config](https://github.com/JuanQuenga/skydive-ios/tree/10456012c84261a648005dc594c07bde4c5a5370/Config),
[build-macos.sh](https://github.com/JuanQuenga/skydive-ios/blob/10456012c84261a648005dc594c07bde4c5a5370/Scripts/build-macos.sh),
[configure-background-identifier.py](https://github.com/JuanQuenga/skydive-ios/blob/10456012c84261a648005dc594c07bde4c5a5370/Scripts/configure-background-identifier.py).

Two removed files held knowledge that a build here still needs:

- `Scripts/build-macos.sh` ran the native steps in this order: check for Xcode 27, `Scripts/test-bootstrap.py`, `Scripts/bootstrap.py`, then the script that is now `Scripts/build-native-pairing.sh`, with `RUSTUP_TOOLCHAIN=1.95.0` and the Rust targets `aarch64-apple-ios` and `aarch64-apple-ios-sim`.
- `project.yml` was the only place that defined the `DeviceHubLive` static library (sources in `.build/devicehub/Sources/DeviceHubLive`). That target used `DeviceHubFFI.xcframework` and the DeviceHubKit products without linking them; the app target linked them. An app that uses `CellUseRuntime` has to define both itself.

## Modified

Each modified file says so near its top.

| Id | File | Before | After |
|---|---|---|---|
| M1 | `Templates/EmbeddedTunnel/Info.plist` | `CFBundleDisplayName` is "Skydive Connection" | "Nabu Commander Connection" |
| M2 | `Scripts/build-glide-pairing.sh` | output folder `glide-pairing`; runs `Scripts/enable-quick-launch.py` before the build | renamed `Scripts/build-native-pairing.sh`; output folder `native-pairing`; that line removed, because the launcher is not here |
| M3 | `Scripts/test-linux.sh` | parses `Examples/CellUseDemo/*.swift` | line removed |
| M4 | `Docs/README.md`, `Docs/faq.md`, `Docs/setup.md`, `Docs/runtime-integration.md` | links and instructions that need removed files | text that points to this file. `runtime-integration.md` names the two native build steps that exist here. |

`THIRD_PARTY_NOTICES.md` is unchanged. Its section "Skydive iOS client", about WebRTC and the artwork, describes parts that were removed. `Docs/setup.md` and `Docs/faq.md` still describe upstream's demo app, which is not here.

`Docs/runtime-integration.md` still promises a 120-second session budget. That is not true for the framework built here: `Scripts/build-native-pairing.sh` removes this deadline from the native code, as it did upstream. An app must end the session itself.

## Not included

- The ChatGPT/OpenAI client: no sign-in, no account code, no private endpoints.
- WebRTC (`stasel/WebRTC` 159.0.0), which only that client used.
- Upstream's artwork and product names. The Apache licence gives no right to them.

## How to re-vendor

```sh
git clone https://github.com/JuanQuenga/skydive-ios.git
git -C skydive-ios checkout 10456012c84261a648005dc594c07bde4c5a5370
scripts/vendor-skydive.sh skydive-ios
```

The script holds the pinned commit, the list of files and the modifications. It runs nothing from the clone. For a newer commit, read the upstream changes first, then update the script and this file together.

Do not edit files in this folder by hand. Put the change into the script, so that a new copy keeps it. This file is the exception: it is written by hand.

## Verification

`UPSTREAM.sha256` holds the upstream SHA-256 of every kept file. Modified files are marked and also have the hash of the version in this folder. To check the folder:

```sh
cd ios/skydive && sha256sum --check UPSTREAM.sha256
```

`TestVendoredSkydiveClean` in `src/repo_health_test.go` checks the same hashes, and that no removed file and no name of the client has come back.
