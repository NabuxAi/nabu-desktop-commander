# Nabu Commander

Manage enrolled computers and Linux servers from a browser. Run a private gateway on your own machine, or pair a foreground agent with [Nabu Commander Cloud](https://link.nabuxai.com/connect). Each agent enforces the permissions configured on that device.

[Studio and Blender MCP](docs/STUDIO.md) · [Quiz reels](docs/QUIZ_REELS.md) · [Mac Assist](docs/MAC_ASSIST.md) · [Quick start](#quick-start) · [Linux servers](docs/linux.md) · [Desktop downloads](#desktop-downloads) · [Operator guide](docs/operator-guide.md) · [Signed updates](docs/SIGNED_UPDATES.md) · [MIT license](LICENSE)

**Mobile 0.7.0 beta 6** · [Android 8+ test APK](https://raw.githubusercontent.com/NabuxAi/nabu-desktop-commander/63b3278d007e198233dcb30922ab3712afc9065ed8f0004cff414fced9015343/downloads/mobile-v0.7.0-beta.6/Nabu-Android-0.7.0-beta.6.apk) · [Android Studio](https://raw.githubusercontent.com/NabuxAi/nabu-desktop-commander/63b3278d007e198233dcb30922ab3712afc9065ed8f0004cff414fced9015343/downloads/mobile-v0.7.0-beta.6/Nabu-Android-Studio-0.7.0-beta.6.zip) · [AAB](https://raw.githubusercontent.com/NabuxAi/nabu-desktop-commander/63b3278d007e198233dcb30922ab3712afc9065ed8f0004cff414fced9015343/downloads/mobile-v0.7.0-beta.6/Nabu-Android-0.7.0-beta.6.aab) · [iPhone & iPad 16+ Xcode project](https://raw.githubusercontent.com/NabuxAi/nabu-desktop-commander/63b3278d007e198233dcb30922ab3712afc9065ed8f0004cff414fced9015343/downloads/mobile-v0.7.0-beta.6/Nabu-iOS-Xcode-0.7.0-beta.6.zip) · [Setup and checksums](https://github.com/NabuxAi/nabu-desktop-commander/releases/tag/mobile-v0.7.0-beta.6)

**Store publishing** · Run `bash Publish-Mobile.command check` on the publisher's computer. [Build and validate a Google Play bundle, upload to App Store Connect or restore missing GitHub assets](docs/MOBILE_PUBLISHING.md) independently of GitHub Actions. Mac 0.6.13 adds [local session settings](macos/README.md#local-commands-for-one-connection) for system checks.

The Android APK uses the same test signing key as betas 3 through 5. Open **Tools → Quick sketch** to draw and save a PNG without WebView. [Get the mobile downloads](https://link.nabuxai.com/#platforms) or [open Pilot in the browser](https://link.nabuxai.com/?view=pilot). On a Mac with Xcode and an iPhone simulator, run [Test-iPhone.command](ios/Test-iPhone.command) after extracting the iOS project. Installation on a phone requires Apple signing. Neither package has been tested on physical devices.

<div dir="rtl">

**شروع سریع فارسی** — برای اجرای محلی روی لینوکس یا مک در پوشهٔ پروژه دستور `sh ./run.sh` را اجرا کنید. برای اتصال مستقیم سرور به حساب نابو از `sh ./run.sh connect --no-browser` استفاده کنید. هر دو روش بدون نصب اپ گرافیکی کار می‌کنند. [راهنمای فارسی](readme.me)

</div>

![Nabu Commander with local and cloud terminal commands](docs/commander-web.png)

## Quick start

Use a regular user account. The source launcher requires Go 1.25 or later, a POSIX shell and this source tree. It builds the executable in `bin/` and stays in the foreground. It installs no login items or system services.

### Studio and Blender in the 0.6.11 source preview

On Mac, open **Connection → Studio · MCP**. Use **Test now**, **Test on lock**, **Create .blend sample** or **List peer tools** without a cloud account. A linked offline profile now has **Reconnect**. An empty SSH alias skips SSH and deployment. **Connect without extras** starts a basic connection.

For local tests without installing an app, run these commands from the repository. The Blender example requires Blender at its standard Mac or Linux location.

```sh
sh run.sh studio-check notes
sh run.sh studio-check blender
```

Studio supports stdio and Streamable HTTP. Cloud actions require the matching gateway version, an account and device grant, a live local session and the Studio tools in the chat connector. [Configuration and end-to-end tests](docs/STUDIO.md)

### Local control on Mac

In the Mac app, select **Local control…** and start a session on the device. Pick a display and use the floating preview to move or click in the active window. Select **Paste text** to insert multiline plain text at the caret or replace a selection. Nabu checks the active editor instead of the file extension. The panel has no timer or network input. [Session controls and limits](macos/README.md#local-control)

If **Quit & Reopen** stalls after a permission change, use [Restart-Nabu.command](Restart-Nabu.command) for the copy in `/Applications`. [Check permissions after restarting](macos/README.md#restart-after-a-permission-change)

### Mac offline console

Run `bash Nabu-Offline.command` for locally confirmed diagnostics, a screen preview and input in editable documents. It requires macOS 13+, Go 1.25+ and Xcode Command Line Tools. No AI account or network connection is needed. [Controls](docs/MAC_ASSIST.md#offline-console)

### Private dashboard

From the repository root on Linux or macOS, run the following command.

```sh
sh ./run.sh
```

Leave it running and **use the URL printed in the terminal**. Commander tries port `8787` on `127.0.0.1` and automatically picks another free loopback port if needed. To require one specific port, start with `sh ./run.sh local --port 8877` instead. An explicit port stays fixed and startup fails if it is busy.

Open a second private terminal on the same host, under the same user, and run the displayed token command. From the source folder, use this equivalent command.

```sh
sh ./run.sh local --show-token
```

For a remote Linux server, run the printed SSH command on your own computer. Replace `user@server` with your SSH destination and keep the tunnel open. Leave the HTTP port private.

Open the printed URL and paste the token into **Administrator token**. Choose **Enroll a new device**, name it, review its permissions and save `agent.json` on the agent machine. The same host and port serve English and Persian instructions at `/landing`.

### Run the enrolled agent

Put the downloaded configuration in a private location. Check its `server` value before connecting. A loopback URL points to the agent’s own machine. To connect another host, use a tunnel on that host or a gateway with trusted HTTPS.

```sh
chmod 600 ./agent.json
sh ./run.sh agent --config ./agent.json
```

Wait for **Online**. If fixed diagnostics are enabled, select **System**, **Disks** or **Processes** in Command center and check the result and exit code in History. Stop either process with Ctrl+C. Use **Revoke** to disable future access for a private enrollment.

### Pair a server with Nabu Cloud

Run this instead of starting a private gateway if you want the server to appear in your Nabu account.

```sh
sh ./run.sh connect --no-browser
```

Open the private verification link on your phone or laptop within ten minutes. Confirm the account and machine name. The agent starts after confirmation and reuses a separate server profile on subsequent runs. A fresh profile permits the three fixed system checks. It grants no general shell, desktop navigation or file access. Use `verify --no-browser` to pair and exit.

### Portable binary

To package both Linux architectures together on a build machine, run `sh scripts/package-linux.sh`. Copy `bin/Nabu-Linux.tar.gz` to the server. The archive contains the dashboard and both native executables. It has no publisher signature.

```sh
tar -xzf Nabu-Linux.tar.gz
./nabu-linux/nabu
```

Inside `nabu-linux/`, `./nabu` selects amd64 or arm64 and uses the same automatic port selection. Follow the printed URL and SSH instructions. Run `./nabu local --show-token` in a second private terminal in that folder. For cloud pairing use `./nabu connect --no-browser` instead.

A trusted executable built from this revision runs without Go or a desktop. To build a Linux amd64 binary on a development machine, use the following command. For ARM64, change `GOARCH` to `arm64`.

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -C src -trimpath -o ../nabu-commander .
```

Transfer the executable to the matching host and run `chmod +x ./nabu-commander`. Start it with `./nabu-commander local` and read the token with `./nabu-commander local --show-token` in another terminal. Use `./nabu-commander connect --no-browser` for cloud pairing. See the [Linux guide](docs/linux.md) for configuration paths, custom ports, health checks and recovery.

## Permissions and data

- Use only devices you own or have permission to administer. Keep the admin token, device profile, pairing URL, gateway state and job output private. An agent needs its own device token.
- The private enrollment screen offers fixed diagnostics and a separate desktop navigation checkbox. Diagnostics use the `nabu-check` alias and accept only `system`, `disks` or `processes`. General execution and file access require additional local configuration. An executable allowlist is not an OS sandbox.
- On macOS, choose a project folder and enable the Finder option for the connection. Use `folder .` or `پوشه . را باز کن` to open it. This temporary permission ends on disconnect and grants no file transfer. For standalone navigation use `desktop_folder_root`.
- A device’s last heartbeat determines its online state and reported actions. Check the agent version and actual job result. A queued request only confirms receipt by the gateway.
- Advanced cloud features remain subject to [separate authorization and device acceptance tests](https://github.com/NabuxAi/nabu-desktop-commander/issues/20). A source build does not change the hosted plugin’s permissions.

## Gateway

For an existing private deployment, configure `NABULINK_ADMIN_TOKEN` with a strong independent token and run `sh ./run.sh gateway --listen 127.0.0.1:8787 --state ./data/state.json`. On Windows use the same `gateway` arguments with the executable. Private mode serves the administrator dashboard at `/`. With `NABU_CLOUD_MCP_MODE=public`, the product page is at `/` and NabuAuth sign-in at `/connect`. Forward both UI routes with their query strings intact. Public assets use `/?asset=…` and the Pilot board uses `/?view=pilot`. Keep administrator APIs private.

| Task | Guide |
| --- | --- |
| Hosted login, private APIs, MCP, file transfer and Windows monitors | [Operator guide](docs/operator-guide.md) |
| Approved SSH checks and deployments | [SSH tasks](docs/ssh-tasks.md) |
| Isolated browser sessions and Chrome extension | [Browser Commander](docs/BROWSER_COMMANDER.md) · [Chrome](chrome/README.md) |
| Pilot, Ink and local models | [Pilot setup](ink/README.md) · [Computer use](docs/COMPUTER_USE.md) |
| Native desktop apps | [macOS](macos/README.md) · [Windows](docs/WINDOWS_ACCESS.md) |
| Mobile previews and the drawing board | [Mobile](docs/MOBILE_COMMANDER.md) · [Android](android/README.md) · [iOS](ios/README.md) |

## Mac Assist

[Open the setup guide](https://link.nabuxai.com/?view=mac) or read [the local instructions](docs/MAC_ASSIST.md). Run `bash Assist-Mac.command --doctor` on your Mac to check prerequisites. For Codex CLI use `bash Assist-Mac.command --codex`. ChatGPT requires a separately configured private MCP tunnel. Each still image, document-window input, fixed diagnostic and workspace document request needs local review. Stop the active session with Control+C.

## Background work on Mac

[Download Commander 0.6.10 for Mac](https://github.com/NabuxAi/nabu-desktop-commander/releases/tag/mac-v0.6.10). In **Background Tasks**, choose files to check locally or enter the PID of a running Terminal process to prevent idle sleep until it exits. You can close the window and lock the screen. Keep the app open in the menu bar. After quitting and relaunching, choose **Resume** to reuse completed file checks. **Start lock test** verifies progress on a temporary file. See the [Mac guide](macos/README.md#background-tasks) for storage, reports and sleep behavior.

## Desktop downloads

The default Go source version is `0.6.0`, the Mac app build defaults to `0.6.13`, and Pilot source is `0.7.0-beta.20`. These numbers identify different components. The archived downloads below predate the terminal launcher, server pairing and redesigned dashboard. Use this source revision for those features.

| Choose one | Windows | macOS |
| --- | --- | --- |
| **Pilot 0.7.0-beta.19** · desktop panel with Commander included | [Download x64](https://github.com/NabuxAi/nabu-desktop-commander/raw/5d03888458e3cbaa060038ad138815fd13d97ad1ea17532f9e6456a9b1e04f36/downloads/Nabu-Pilot-Windows-0.7.0-beta.19.zip) | [Download Apple Silicon and Intel](https://github.com/NabuxAi/nabu-desktop-commander/raw/5d03888458e3cbaa060038ad138815fd13d97ad1ea17532f9e6456a9b1e04f36/downloads/Nabu-Pilot-Mac-0.7.0-beta.19.zip) |
| **Commander 0.6.0** · standalone agent for enrolled devices | [Download x64 and ARM64](https://github.com/NabuxAi/nabu-desktop-commander/raw/5d03888458e3cbaa060038ad138815fd13d97ad1ea17532f9e6456a9b1e04f36/downloads/Nabu-Commander-Windows-0.6.0.zip) | [Download Apple Silicon and Intel](https://github.com/NabuxAi/nabu-desktop-commander/raw/5d03888458e3cbaa060038ad138815fd13d97ad1ea17532f9e6456a9b1e04f36/downloads/Nabu-Commander-Mac-0.6.0.zip) |

[SHA-256 checksums](https://github.com/NabuxAi/nabu-desktop-commander/blob/5d03888458e3cbaa060038ad138815fd13d97ad1ea17532f9e6456a9b1e04f36/downloads/SHA256SUMS) · [Installation instructions and build details](https://github.com/NabuxAi/nabu-desktop-commander/tree/5d03888458e3cbaa060038ad138815fd13d97ad1ea17532f9e6456a9b1e04f36/downloads)

These cross-compiled previews are unsigned by a publisher and have not been tested on physical Windows or Mac devices. They are for manual installation. Verify the checksum and extract the entire ZIP.

## Updates

### Upgrade a local Mac build

For a compatible, locally built, ad-hoc signed app you own (0.6.11 or earlier), run this from the new source folder without `sudo`.

```sh
bash Upgrade-Auto-Mac.command
```

The 0.6.13 source upgrade keeps your profiles and existing verification key. If the app has no key, **Use local publisher** creates or reuses a signing key in your Mac login Keychain. Review the destination and choose **Upgrade and enable updates**. Check **Settings → Software updates** after relaunch.

While Commander is running, it checks for signed updates every hour and installs while idle. A local key accepts only updates signed with that same key. Unsigned GitHub previews require manual installation. Use `bash Upgrade-Mac.command` to upgrade without enrolling. **Developer ID installations must wait for a verified release from the same publisher.** See [Mac prerequisites and recovery](macos/README.md#upgrade-a-local-mac-app).

### Check the command-line build

```sh
sh ./run.sh version
sh ./run.sh update --status
```

The second command checks the local executable, platform and pinned release key offline. An ordinary source build uses manual updates. A signed client can run `update --json` to check the stable channel. A `no_manifest` result means GitHub returned 404 for the signed manifest. Keep the current installation until the publisher releases a compatible signed version. Pilot has its own update channel. [Release verification and recovery](docs/SIGNED_UPDATES.md)

## Development and tests

```sh
go test -C src -race ./...
go vet -C src ./...
node --test tests/connected-accounts.mjs
node scripts/test-browser-dashboard.cjs
python3 -m unittest discover -s tests
bash scripts/check-release-candidate.sh
```

The candidate script compiles Linux, macOS and Windows for amd64 and arm64 and tests the signer with temporary credentials. The native Mac app requires Xcode on macOS. For the Linux browser test, install Python Playwright and Chrome, or set `CHROMIUM` to the Chromium executable.

```sh
sh ./run.sh version
python3 tests/local_dashboard_browser.py bin/nabu-commander
python3 tests/connected_accounts_browser.py
```

The gateway embeds its own [Space Grotesk](src/web/Space-Grotesk-OFL.txt) and [Vazirmatn](src/web/Vazirmatn-OFL.txt) fonts under the SIL Open Font License.

## Local code context

See [context commands](docs/context-cli.md) for bounded project search, Go declarations, Codex routing, log previews and read-only MCP.
