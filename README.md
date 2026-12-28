# Nabu Commander

Manage enrolled computers and Linux servers from a browser. Run a private gateway on your own machine, or pair a foreground agent with [Nabu Commander Cloud](https://link.nabuxai.com/connect). Each agent enforces the permissions configured on that device.

[Quick start](#quick-start) · [Linux servers](docs/linux.md) · [Desktop downloads](#desktop-downloads) · [Operator guide](docs/operator-guide.md) · [Signed updates](docs/SIGNED_UPDATES.md) · [MIT license](LICENSE)

<div dir="rtl">

**شروع سریع فارسی** — برای اجرای محلی روی لینوکس یا مک در پوشهٔ پروژه دستور `sh ./run.sh` را اجرا کنید. برای اتصال مستقیم سرور به حساب نابو از `sh ./run.sh connect --no-browser` استفاده کنید. هر دو روش بدون نصب اپ گرافیکی کار می‌کنند. [راهنمای فارسی](readme.me)

</div>

![Nabu Commander with local and cloud terminal commands](docs/commander-web.png)

## Quick start

Use a regular user account. The source launcher requires Go 1.25 or later, a POSIX shell and this source tree. It builds the executable in `bin/` and stays in the foreground. It installs no login items or system services.

### Private dashboard

From the repository root on Linux or macOS, run the following command.

```sh
sh ./run.sh
```

Leave it running. Open a **second private terminal** in the same folder under the same account and read the sign-in token.

```sh
sh ./run.sh local --show-token
```

Open [the dashboard](http://127.0.0.1:8787/) and paste the token into **Administrator token**. The dashboard starts empty. Choose **Enroll a new device**, name the device, review the permissions and save `agent.json` on the agent machine. The [product page](http://127.0.0.1:8787/landing) includes English and Persian instructions.

To run the gateway on a remote Linux server, use the two commands above on that server. On your own computer, replace `user@server` with your SSH destination and keep this tunnel open.

```sh
ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:8787:127.0.0.1:8787 user@server
```

Use the same dashboard URL locally. The HTTP listener remains on the server’s loopback interface. Keep port 8787 off the public internet.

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

In the second terminal run `./nabu-linux/nabu local --show-token`. For direct cloud pairing run `./nabu-linux/nabu connect --no-browser`. The launcher selects amd64 or arm64 automatically.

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

For an existing private deployment, configure `NABULINK_ADMIN_TOKEN` with a strong independent token and run `sh ./run.sh gateway --listen 127.0.0.1:8787 --state ./data/state.json`. On Windows use the same `gateway` arguments with the executable. Private mode serves the administrator dashboard at `/`. With `NABU_CLOUD_MCP_MODE=public`, the product page is at `/` and NabuAuth sign-in at `/connect`. Route the embedded assets under `/web/` through your proxy. Keep administrator APIs private.

| Task | Guide |
| --- | --- |
| Hosted login, private APIs, MCP, file transfer and Windows monitors | [Operator guide](docs/operator-guide.md) |
| Approved SSH checks and deployments | [SSH tasks](docs/ssh-tasks.md) |
| Isolated browser sessions and Chrome extension | [Browser Commander](docs/BROWSER_COMMANDER.md) · [Chrome](chrome/README.md) |
| Pilot, Ink and local models | [Pilot setup](ink/README.md) · [Computer use](docs/COMPUTER_USE.md) |
| Native desktop apps | [macOS](macos/README.md) · [Windows](docs/WINDOWS_ACCESS.md) |
| Mobile previews and the drawing board | [Mobile](docs/MOBILE_COMMANDER.md) · [Android](android/README.md) · [iOS](ios/README.md) |

## Desktop downloads

The default Go source version is `0.6.0`, the Mac app build defaults to `0.6.5`, and Pilot source is `0.7.0-beta.20`. These numbers identify different components. The archived downloads below predate the terminal launcher, server pairing and redesigned dashboard. Use this source revision for those features.

| Choose one | Windows | macOS |
| --- | --- | --- |
| **Pilot 0.7.0-beta.19** · desktop panel with Commander included | [Download x64](https://github.com/NabuxAi/nabu-desktop-commander/raw/5d03888458e3cbaa060038ad138815fd13d97ad1ea17532f9e6456a9b1e04f36/downloads/Nabu-Pilot-Windows-0.7.0-beta.19.zip) | [Download Apple Silicon and Intel](https://github.com/NabuxAi/nabu-desktop-commander/raw/5d03888458e3cbaa060038ad138815fd13d97ad1ea17532f9e6456a9b1e04f36/downloads/Nabu-Pilot-Mac-0.7.0-beta.19.zip) |
| **Commander 0.6.0** · standalone agent for enrolled devices | [Download x64 and ARM64](https://github.com/NabuxAi/nabu-desktop-commander/raw/5d03888458e3cbaa060038ad138815fd13d97ad1ea17532f9e6456a9b1e04f36/downloads/Nabu-Commander-Windows-0.6.0.zip) | [Download Apple Silicon and Intel](https://github.com/NabuxAi/nabu-desktop-commander/raw/5d03888458e3cbaa060038ad138815fd13d97ad1ea17532f9e6456a9b1e04f36/downloads/Nabu-Commander-Mac-0.6.0.zip) |

[SHA-256 checksums](https://github.com/NabuxAi/nabu-desktop-commander/blob/5d03888458e3cbaa060038ad138815fd13d97ad1ea17532f9e6456a9b1e04f36/downloads/SHA256SUMS) · [Installation instructions and build details](https://github.com/NabuxAi/nabu-desktop-commander/tree/5d03888458e3cbaa060038ad138815fd13d97ad1ea17532f9e6456a9b1e04f36/downloads)

These cross-compiled previews are unsigned by a publisher and have not been tested on physical Windows or Mac devices. They are for manual installation. Verify the checksum and extract the entire ZIP.

## Updates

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
