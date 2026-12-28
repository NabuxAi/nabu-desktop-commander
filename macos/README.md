# Native macOS companion (source preview)
Requires macOS 13+, Xcode command-line tools, and Go 1.25 or later. The connection view checks the hosted Nabu gateway. Build with `bash macos/build.sh`, then open the app bundle in macos/dist. For distribution use a stable Developer ID identity and notarize the bundle; default ad-hoc signing is local testing only. The bundle identifier is com.nabuxai.commander.mac.

The SwiftUI app offers Setup, Connection, Settings, and a menu-bar item. Enable desktop or voice setup to see the relevant permission rows. Each row uses Apple's permission status APIs; Continue requires the selected permissions and a user-selected project folder. Screen Recording and Accessibility status can require quitting and reopening after changes. The workspace selection is only a preview selection, not a sandbox or agent-policy update; it is not persisted. Login item registration is optional and may require system approval.

This is a permissions and connection companion, not an implemented screen streaming, input injection, or voice recording engine. It does not grant itself permissions or modify TCC. The hosted connection uses NabuAuth. The device must be linked before the agent starts a session. Full Disk Access, global keyboard monitoring and blanket Apple Events access are not requested. No background recording or input control.


## Build from a source archive

With macOS 13 or later, Xcode command line tools, Go 1.25+ and Python 3.10–3.13 installed, open `Build-Mac.command` in the extracted repository root. The script runs Go and offline Python checks and builds the Swift app and the complete Pilot package in a new Downloads folder. It checks local code signatures and writes SHA256SUMS for the ZIP. The preview is signed locally for development only. This does not produce a notarized release.

The builder leaves existing windows, login agents and permissions alone. After dragging the app into Applications, click **Open installed copy**. It checks the copy against the local build and opens it separately. Check for 0.6.2 in the sidebar. An older gateway can leave diagnostic status unknown.

## 0.6.2 local Mac setup

Local builds without a release verification key show **Manual updates only** and skip background update checks. For a preview, build the newer source and drag the app to Applications. For automatic updates, first install a build with the project's pinned release public key. Updates require a newer signed stable release with an OTA manifest. A source ZIP or a prerelease alone cannot update a running app.

Maintainers can export the project's trusted base64 Ed25519 public key as `OTA_PUBLIC_KEY` in the build environment. The builder passes it to the Go verifier and enables the corresponding Swift controls. Leave it unset for a manual preview. Never supply a private key or a signing seed to the Mac builder.

Run `Build-Mac.command` from the extracted source. It runs the connection and packaging checks and creates a disk image in Downloads alongside the Pilot ZIP. The image uses the illustrated installer when dmgbuild and Pillow are available. An offline build uses the macOS disk image utility. Drag Nabu Desktop Commander onto Applications and launch the installed copy. The disk image does not change any login items.

- **Connection** shows the matching agent, PID and executable path. Finish any active requests, then choose **Disconnect previous session**. The controller rechecks the selected device profile, user, executable and process start time. For a matching user login agent it unloads only the running job. For a matching foreground agent it sends an interrupt. It prefers PowerShell 7 when present and otherwise uses native macOS commands. It does not remove the login configuration. A login agent can return at the next sign-in. If the source is ambiguous the disconnect button remains unavailable.
- After the previous heartbeat expires, choose **Start connection here** to reuse the same local enrollment. The previous agent's permissions are unchanged. Optional SSH remains a separately reviewed feature.
- **Permissions** shows the installed app as a draggable file. For Screen Recording and Accessibility, reveal it in Finder and add it to the appropriate list. For Microphone, request access and accept the native prompt. If access was denied, use the switch in System Settings. Applications such as Pilot may prompt independently.
- **Connection → Set up Chrome Pilot** takes the complete Pilot ZIP produced on this Mac, with SHA256SUMS beside it. The checksum detects package damage and does not authenticate the publisher. Use only a trusted local build. First installation requires an internet connection. The helper checks the native message handshake in an isolated temporary home and verifies the single extension origin. In Chrome, open `chrome://extensions`, enable Developer mode and choose **Load unpacked** for the highlighted Chrome folder, or reload the existing extension if it is installed from that same directory. Review **Verify** in Chrome when a new device needs linking. The helper does not share any tabs or approve a device on your behalf.
