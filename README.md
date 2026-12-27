# Nabu Desktop Commander 0.6.0 · Pilot 0.7.0-beta.19

MIT-licensed self-hosted development connector for explicitly enrolled machines. Go 1.25+. Use a dedicated non-admin account and only authorized devices. No hidden installation, elevation or OS permission bypass.

## Desktop downloads

| Choose one | Windows | macOS |
| --- | --- | --- |
| **Pilot 0.7.0-beta.19** · desktop panel with Commander included | [Download x64](https://github.com/NabuxAi/nabu-desktop-commander/raw/5d03888458e3cbaa060038ad138815fd13d97ad1ea17532f9e6456a9b1e04f36/downloads/Nabu-Pilot-Windows-0.7.0-beta.19.zip) | [Download Apple Silicon and Intel](https://github.com/NabuxAi/nabu-desktop-commander/raw/5d03888458e3cbaa060038ad138815fd13d97ad1ea17532f9e6456a9b1e04f36/downloads/Nabu-Pilot-Mac-0.7.0-beta.19.zip) |
| **Commander 0.6.0** · standalone agent for enrolled devices | [Download x64 and ARM64](https://github.com/NabuxAi/nabu-desktop-commander/raw/5d03888458e3cbaa060038ad138815fd13d97ad1ea17532f9e6456a9b1e04f36/downloads/Nabu-Commander-Windows-0.6.0.zip) | [Download Apple Silicon and Intel](https://github.com/NabuxAi/nabu-desktop-commander/raw/5d03888458e3cbaa060038ad138815fd13d97ad1ea17532f9e6456a9b1e04f36/downloads/Nabu-Commander-Mac-0.6.0.zip) |

[SHA-256 checksums](https://github.com/NabuxAi/nabu-desktop-commander/blob/5d03888458e3cbaa060038ad138815fd13d97ad1ea17532f9e6456a9b1e04f36/downloads/SHA256SUMS) · [Installation instructions and build details](https://github.com/NabuxAi/nabu-desktop-commander/tree/5d03888458e3cbaa060038ad138815fd13d97ad1ea17532f9e6456a9b1e04f36/downloads)

These cross-compiled previews are unsigned by a publisher and have not been tested on physical Windows or Mac devices. They are for manual installation. Verify the checksum and extract the entire ZIP.

For the **Pilot panel**, quit any earlier instance and run `Pilot/Install-Windows.cmd` or `Pilot/Install-Mac.command` with Python 3.12 or uv and an internet connection. The public ZIP omits the private Windows Access site, bundled uv and optional offline models. Instructions for `Upgrade-Windows.cmd` apply only to bundles that include a Runtime folder.

For **Commander alone**, use `installers/install-windows.ps1` or `installers/install-macos.command` with your enrolled agent profile. The installer requests confirmation for startup at login.

## [Super Full Access in Pilot beta 19](ink/README.md)

Open Cloud on Mac or Windows to select the available controls for one reviewed session. A private Windows build also has a separate Windows Access preset for files, display, input, apps, audio and standby. Verify the device's advertised actions after connecting. This requires the new full installer and matching gateway.

## SSH tasks

[Set up SSH checks and deployments](docs/ssh-tasks.md) from the Commander CLI, Mac Connection view or Pilot Cloud panel. Cloud tasks require a dedicated NabuAuth permission, gateway grant, local session and on-device approval. The public gateway feature is disabled by default.

## Automatic updates and device checks

New desktop pairings enable a fixed set of checks. The heartbeat reports the actual local `allow_exec` value as `exec_enabled`. A diagnostic profile uses `execution_policy` set to `diagnostics` and the single allowed executable alias `nabu-check`. It does not accept shell text, extra arguments, working directories or terminal access. Set `allow_exec` to false locally to disable execution in a standalone agent. Existing profiles keep their own policy. The Pilot connection screen has its own checks toggle for the reviewed session.

With matching gateway and agent versions, look for `diagnostic` in the linked device's actions. Use `desktop_action` with operation `diagnostic` and one of these exact paths. Requests expire after one minute.

| Path | Windows via built-in PowerShell | macOS |
| --- | --- | --- |
| `system` | OS version, boot time and memory | Uptime and load |
| `disks` | Per-disk operations, throughput and queue length | Root volume capacity |
| `processes` | Top 12 processes by I/O operation rate | Process names, PID, CPU and memory |

Windows process counters include network and other I/O. A busy process alone does not establish which physical drive it accessed. Monitor control has a separate local permission.

Signed standalone Windows and Mac agents check the stable channel shortly after startup and hourly thereafter. A failed check retries after 15 minutes. The agent waits until the previous job has finished and its result is settled before applying an update. Set `auto_update` to false in the local profile to opt out. The native Mac app waits until it is in the background with no active connector and has its own Settings switch. The signed release manifest, expiration, platform, version, file digest and executable probe are checked before replacement. A failed post-install probe restores the previous binary. Unsigned development builds without a pinned key skip background checks.

Pilot uses a [separate compatible application channel](ink/README.md) for installed desktop bundles. Updating the gateway, installing the first OTA-capable desktop build and publishing an authorized release are separate operations. A merge alone does not upgrade existing devices.

## Turn off both Windows monitors

Use **Monitor brightness → Turn off both monitors** in Pilot, run `nabu-commander.exe display_off both`, or build the offline shortcut from `src` with `go build -ldflags="-H windowsgui" -o Nabu-Monitors-Off.exe ./cmd/monitors-off` on Windows. Move the mouse or press a key to wake the displays. The PC stays running and its power plan and brightness levels are unchanged. Windows may apply an existing lock policy.

The command checks for exactly two active Windows display paths, including cloned targets. It sends one Windows monitor standby request. No DDC/CI, shell access, screen capture or simulated input is needed. Windows reports one power state for the session. A successful result requires `active_targets=2`, `sent=true` and `session_off=true`. This does not measure the physical backlights. An error after dispatch can mean that the state could not be confirmed. Do not automatically repeat an uncertain command.

For cloud use, update the gateway and agent. Enable **Allow remote standby of both monitors this session** locally or set `allow_remote_display_off` in the Windows agent configuration. This independent permission defaults to off. Check that both tool discovery and the selected Windows device advertise `display_off`. Send `desktop_action` with the device ID, operation `display_off` and path `both`. Read the returned request ID with `request_result` and check the exit code and JSON in stdout. Requests expire after 20 seconds and cannot carry over into a new session.

## Windows monitor brightness

Open **Monitor brightness** from the Pilot indicator menu or the Cloud panel. Use a slider or enter a percentage, then choose **Apply**. Select the checkbox for linked adjustments, or click **Both to 0%** to set both panels to their hardware minimum. Monitor 1 is the leftmost display in the Windows desktop layout. Vertically stacked displays are ordered from top to bottom. Mirrored panels sharing a single logical screen use the driver’s physical order.

The bundled Windows agent reads and writes monitor brightness through DDC/CI, without changing gamma or switching off display power. Enable DDC/CI on each supported monitor. Zero means the device minimum, which may still emit light. Each result includes a percentage, raw hardware level and verification flag when available. A failed operation can still have changed one display. Check each result before retrying.

Local use needs no cloud connection. In PowerShell, the built-in commands are:

```powershell
.\nabu-commander.exe brightness status
.\nabu-commander.exe brightness both 0
.\nabu-commander.exe brightness 1 25
.\nabu-commander.exe brightness 2 60
```

For remote control, enable **Allow remote brightness changes during this session** before connecting the Windows panel. A standalone agent can instead opt in with `allow_remote_brightness` in its local configuration. The default is off. This setting grants no shell, keyboard, screenshot or file access.

A matching gateway and Windows agent must both be updated. Check that `device_status` advertises `brightness` before using `desktop_action` with `operation` set to `brightness` and `path` set to `status`, `both 0`, `1 25` or `2 60`. Write levels must be whole percentages from 0 to 100. Read `request_result` with the returned ID. The JSON array in `result.stdout` carries a separate `verified` flag for each target. If a pair cannot be identified, a paired write is refused. Queued brightness requests expire after one minute.

## [Nabu Pilot for Windows · 0.7.0-beta.6](ink/README.md)

Run Upgrade-Windows.cmd from the extracted Windows x64 package. Local review can allow Nabu Commander Cloud to open the installed Pilot through the existing open_app operation. After the enrolled agent restarts, check that its app list contains Nabu Pilot. A cloud launch leaves the microphone off. Click the indicator to listen.

## [Nabu Pilot for Windows · 0.7.0-beta.5](ink/README.md)

Run Listen-Windows.cmd after extracting the Windows package to start a single microphone session. The short ready sound follows the first valid microphone input. Right-click the indicator to turn off the sound.

## [Nabu Pilot for Mac and Windows · 0.7.0-beta.4](ink/README.md)

The compact voice indicator sits at the top center of the display. Click to listen or stop. Right-click to choose a language, open settings, or show the full panel. English is the default. The voice menu supports 14 languages, including right-to-left Persian with the bundled Vazirmatn font. The initial setup uses the network to fetch local speech models.

## Nabu Ink and Pilot 0.7.0-beta.3

[Linux desktop](ink/README.md) · [Android](android/README.md) · [iOS and iPadOS](ios/README.md) · [Web board](src/pilot_mobile.html)

The public gateway serves the product page at `/`, account linking at `/connect` and the responsive Pilot board at `/pilot`. Desktop and private gateways keep the local dashboard at the root. At the official Nabu origin, the board can target authorized online devices after account sign-in and user confirmation. Outside that origin the board stays local and links to the separate Nabu workspace. An image is never included in a draw command. Voice input on mobile may use the platform's network service.

The Android and iOS boards are local image annotation surfaces. A native mobile companion receives only supported actions with device approval. The Android app includes separate user-authorized screen sharing and touch controls. The iOS app uses approved Shortcuts and foreground requests. The source package requires Xcode signing for a phone. Use `python3 scripts/sync-pilot.py --check` to verify both native resources match the web source.

For Linux x86-64, use an X11 desktop and run `sh Install-Linux.sh` from the extracted package. A source checkout uses `sh Start-Linux.sh` in ink. Use the visible panel or the tray menu where supported. Global shortcuts are disabled on Linux.

The shared panel for Windows and macOS stays in the notification area or menu bar. It includes on-device model search, explicit cloud pairing and session-scoped navigation. Use the Install launchers in the beta bundle.

[Run Nabu Ink](ink/README.md) to draw over the desktop using a pen, typed commands or on-device Persian speech. From the ink folder run Start-Mac.command or Start-Windows.cmd. Choose GUI-Owl or a compatible custom model for local guidance and supervised input. Speech options include TinyASR, Whisper and Vosk. Microphone use is opt-in and time limited. The optional cloud drawing action requires a compatible gateway, agent opt-in and an active local sharing session.

## Gateway

Set `NABULINK_ADMIN_TOKEN` to a random value generated by `nabu-commander token`. Start `nabu-commander gateway --listen 127.0.0.1:8787 --state ./data/state.json`. The dashboard is served at http://127.0.0.1:8787. On a public host use a trusted HTTPS reverse proxy on the same host with upstream timeout >= 40s. Never expose the plaintext listener publicly. Enroll each device in the dashboard and save the returned credentials as a private `agent.json` on that device. Configure the HTTPS server URL and local workspace/file roots. Command execution and editing are opt-in. The admin token must never be stored on an agent.

## Desktop installation

Extract the full binary bundle. On macOS run `installers/install-macos.command` from Finder or Terminal. On Windows open a regular PowerShell session and run `installers/install-windows.ps1` according to your organization's script execution policy. The graphical file chooser accepts the enrollment JSON, and a local confirmation discloses the startup behavior. Installation is per-user and uses launchd LaunchAgents on macOS and Task Scheduler on Windows, starting at login, not before login. Use matching uninstall scripts to stop and remove startup. Configuration/logs remain for inspection. These scripts have not been runtime-tested on Windows/macOS and are not signed MSI/PKG installers. Agent reconnects while running; do not use an automatic restart loop after revocation. Linux: run the matching binary `agent --config /path/to/agent.json` or configure a restricted user service manually.

## Hosted workspace

Sign in at `https://link.nabuxai.com/` with NabuAuth to see your devices, connection status and recent requests. Enroll a new device from the panel, or enter the one-time pairing code issued by the gateway administrator for an existing device. The agent connects over outbound HTTPS and returns the result to the panel.

The public reverse proxy routes the landing page, `/auth/nabu/`, `/v1/workspace/`, `/v1/agent/`, and `/health`. The raw administrator routes are private. Configure the confidential OAuth client `nabu-desktop-commander` at NabuAuth with the redirect URI `https://link.nabuxai.com/auth/nabu/callback` and scopes `openid profile`. Provide its secret using `NABUAUTH_CLIENT_SECRET` or `NABUAUTH_CLIENT_SECRET_FILE`. On the managed deployment the secret is read from `/state/nabuauth-client-secret`. `NABUAUTH_ALLOWED_SUBJECTS` is an optional extra sign-in allowlist. Account ownership and device capabilities are checked independently of this allowlist.

`POST /v1/devices/{id}/pairing` on the private administrator API issues a one-hour, single-use code for an unclaimed device. The public workspace supports website, search, folder and approved app actions. The private operator console can also send the terminal and file operations enabled in the device configuration.

## Desktop commands

In Command center, select an online device and send an instruction such as `جستجو کن دیجی‌کالا`, `باز کن https://example.com`, `پوشه Projects را باز کن`, or `برنامه Chrome را باز کن`. Use the device's own settings to enable desktop navigation.

For a device running in a signed-in desktop session, set `"allow_desktop_navigation": true` in its private agent configuration and restart the agent. Website and search actions open in the default browser. Folder actions use the existing `file_root`. For an app, set a local alias and absolute path in `desktop_apps`, such as `"Chrome": "/Applications/Google Chrome.app"` on macOS. An empty app list disables app launching. Desktop actions use the device's OS open operation without granting terminal execution.

## File transfer and editing

Dashboard or admin REST API: `POST /v1/jobs` with `device_id`, `operation: download`, `path` relative to configured `file_root`, `timeout_seconds: 60`. Read `GET /v1/jobs/{id}` for `result.data_base64` and `result.sha256`. To replace an existing regular file, submit operation `edit` with `data_base64`, `expected_sha256` from the current download and the same path. Maximum file size is 512 KiB. Local `allow_file_write: true` is required. Stale SHA-256 is rejected. Symlinks are resolved within the configured root; this is not a security sandbox or a guarantee against hostile local filesystem races. No directory upload or arbitrary new-file creation. Results and queued data may contain sensitive file content: protect and retain state appropriately.

## MCP and NabuDev integration

Cloud MCP (`POST /mcp` without a static token): anonymous `initialize` and `tools/list` return schemas only, and every `tools/call` needs a NabuAuth access token checked by introspection, bound to the resource `https://link.nabuxai.com/mcp`, plus an explicit subject-to-device grant in `NABU_MCP_SUBJECT_GRANTS`. Mute on macOS also needs the `commander:control` scope. This needs the NabuAuth side (NabuAuth PR #33) deployed together with the gateway; see `docs/cloud-mcp-rollout.md`.

Remote read-only MCP preview: set an independent random `NABU_MCP_READ_TOKEN`, different from the administrator token. `POST /mcp` via the HTTPS gateway accepts JSON-RPC initialize, ping, tools/list and tools/call (`device_status`). JSON responses, stateless, no SSE, no browser Origins. Advertises MCP protocol 2025-03-26; interoperability with external clients not verified. Example curl:

```sh
curl https://your-gateway.example/mcp -H "Authorization: Bearer $NABU_MCP_READ_TOKEN" -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"device_status","arguments":{}}}'
```

NabuDev can discover device health through this endpoint. Its actual connection and scoped write authorization are not implemented. The existing local stdio MCP adapter supports explicit enrollment and local job policies: `nabu-commander mcp --server https://your-gateway.example --yolo --device DEVICE_ID`. It uses the admin token and is suitable only for trusted operators. Host approval policies remain independent. No unapproved elevation, device enrollment or screen permissions. Existing REST queue supports command execution (noninteractive), list/read and file download/edit. Executable allowlists and cwd restrictions are not OS sandboxes. Revocation stops new jobs, not already running processes. Do not replay unknown jobs blindly.

## Pilot (preview): local model tiers and desktop control

There are two separate Pilot features in this repository. The queued "Nabu Pilot" plans (`allow_pilot`, `POST /v1/pilot/tasks`, see `docs/COMPUTER_USE.md`) run a fixed list of steps sent from the dashboard or MCP. The `pilot` subcommand described here is a local loop in which a vision model looks at the screen and chooses each step itself; it is enabled separately with `allow_desktop_control` and cannot be started remotely.

`nabu-commander pilot tier` probes RAM and GPU memory and prints the model tier for this machine: `nano` (2B), `small` (4B), `base` (8B), `large` (32B), or `online` (the NabuGate alias `nabu-vision`) when no local model fits. The memory thresholds in `src/pilot_tier.go` are initial estimates, not measurements. Only NVIDIA cards and Apple unified memory are detected.

`nabu-commander pilot run --config agent.json --task "open the browser and go to example.com"` runs the loop on this machine: screenshot, one action from the model, validation, execution, log. It is a local command only; there is no remote job for it. It refuses to act unless the local `agent.json` has `"allow_desktop_control": true`. `--dry-run` asks for the first action and prints it without executing. `--max-steps` (default 25) bounds a run and Ctrl+C stops it. `shell` actions go through the same `allow_exec` and `allowed_executables` policy as queued jobs.

Local tiers run GUI-Owl 1.5 (MIT, built on Qwen3-VL) as published, so the pilot speaks that model's own dialect: its published `computer_use` prompt goes out, the last two screenshots and answers are replayed as the reference runner does, and each tool call is converted into the Nabu action format before validation. The log therefore holds Nabu-format actions whichever model produced them. `--local-dialect guiowl-observe` uses the same tool calls but asks the model to start every answer with one sentence on what it sees (Observation, then Action, then the tool call); this is the format the Nabu Pilot fine-tune is trained in, the observation is printed as `seen:` and logged, and only the Action line is replayed as history. `--local-dialect nabu` is for a model that answers in the Nabu JSON format directly; NabuGate is always asked in that format. Example server: `llama-server -m GUI-Owl-1.5-2B-Instruct.Q4_K_M.gguf --mmproj GUI-Owl-1.5-2B-Instruct.mmproj-Q8_0.gguf --port 8080 -c 8192 --cache-ram 0` (about 1.6 GB of files). Keep `--cache-ram 0`: with the default prompt cache the server grew past 6 GB during a 30-request run and was killed for lack of memory; with it disabled it still reached about 3.3 GB after 12 requests, so watch memory on 8 GB machines.

The local model is expected at `--local` (default `http://127.0.0.1:8080`, any OpenAI-compatible server such as llama.cpp `llama-server`). After three consecutive failed steps, or when the local model repeats one action three times, the rest of the task goes to NabuGate (`--gate`, key from `NABUGATE_API_KEY`). In online mode screenshots of the screen are sent to NabuGate and its upstream provider; use `--online=false` to keep everything on the machine.

On macOS the run shows an overlay: a small pill at the top of the primary display with Pilo, the Nabu Pilot mascot (`assets/pilo-mascot.svg`), the current step in plain words (English or Persian, by system language or `NABU_HUD_LANG`), the model tier and a Stop button, plus a marker where the pilot is about to click or drag. Stop, or Escape pressed twice (needs Accessibility), cancels the run. The overlay hides before every screenshot so the model never sees it, and gets out of the way when the click target is under it. It is a separate helper, `nabu-pilot-hud`, built by `bash macos/build.sh` into the app bundle and beside it; the agent looks for it next to its own binary, in `/Applications/Nabu Desktop Commander.app`, or at `NABU_PILOT_HUD` / `--hud PATH`, and runs without an overlay when it is absent or with `--hud off`. `nabu-pilot-hud --demo` shows it without an agent. There is no overlay on Windows or Linux yet.

Every step is appended to `steps.jsonl` with its screenshot under `screens/` in the `--log` directory (owner-only). This is the audit trail and, after review, the fine-tuning data. Screenshots can contain private content.

Status: Linux/X11 (needs `xdotool` and ImageMagick `import`) is runtime-tested against a virtual display. macOS (`screencapture`, `osascript`; needs Screen Recording and Accessibility for the app that launches the agent) was run on macOS 27.2 on Apple Silicon with a second display attached: `TestMacDesktop` covers screenshot, click, double click, drag, scroll, `type` (Unicode key events, so Latin and Persian text work under any keyboard layout), named keys, modifier shortcuts and `open_app`, with the overlay on. On macOS right click, `open_url` and the Escape-twice stop are not runtime-tested. Windows (PowerShell; no Windows-key combinations) compiles and its command construction is unit-tested, but it has not been run on Windows; `TestWindowsDesktop` is ready for that. Both desktop tests run only with `NABU_DESKTOP_TEST=1`. Primary display only. Wayland-only sessions are not supported. No fine-tuned weights are shipped: the tier names `nabu-pilot-2b` and so on are placeholders, and the server's own model answers under that name.

Real-model baseline so far (opt-in tests `TestLinuxRealModel` and `TestLinuxModelEval`): GUI-Owl-1.5-2B Q4_K_M on llama.cpp, CPU only, on a virtual Linux desktop with one small test form. Of seven form tasks it solved six (click a button, type and save, tick a checkbox, pick from a dropdown; two of them given in Persian, one typing Persian text) and failed one (scroll a list to a row and select it). It reported completion itself on only two of the six: on the others it kept repeating the last click until the repeat guard stopped the run. Roughly 40 to 65 seconds per step on two CPU cores. This is a baseline on a synthetic form, not a benchmark: no real applications, and no macOS or Windows run with a real model yet (`TestMacRealModel` is ready and fences the model into a test dialog).

Training data: `nabu-commander pilot export --in DIR --out train.jsonl` turns logged runs into supervised examples, one per step, with the context laid out exactly as the Pilot sends it. Only runs whose `meta.json` says `"solved": true` are exported unless `--all` is given. `training/` holds a generator for checked synthetic form runs, a LoRA script for GUI-Owl 1.5 and the steps around them; see `training/README.md`. The data path is tested on CPU; no fine-tuning run has been done yet.

## Release automation

The CI workflow tests the agent on three operating systems. Protected stable version tags trigger the signed six-platform release workflow. Pilot application updates use their own prerelease tags and preserve the stable release channel.

## Status and remaining work

Implemented: existing gateway/agent, reconnect, local stdio MCP, dashboard, binary download and guarded existing-file replacement, read-only HTTP MCP, user-login installer scripts and tag-triggered GitHub Release workflow. Not implemented: native tray/menu bar, interactive PTY/ConPTY terminal, remote screen viewing/control (the local `pilot run` preview above is opt-in and not remotely triggerable), signed Windows installers, NabuAuth OIDC integration (issuer/client details not available), direct NabuDev job orchestration. No live deployment or security audit. Only Linux runtime tests executed here. Do not deploy broadly before review and native platform tests.

## Build

`cd src && go test -race ./... && go vet ./... && go build .`


## Stable OTA release requirements

The common updater supports macOS, Windows and Linux, each for amd64 and arm64. Run the installed `nabu-commander update` to check availability, or `nabu-commander update --download` to stage a verified package in the current user's cache. macOS Settings also exposes these operations. Download does not replace a running agent, move credentials or grant OS permissions. Use the explicit `nabu-commander update --install` action to stage and install a signed release (Windows and Linux binaries; macOS application bundle). The short-lived installer verifies the package again, preserves the previous version, probes the replacement, and restores the original if the probe fails. Stop separately running agents before installation. macOS Settings includes Install update; reopen the app after installation. Unattended scheduling and service restart are not enabled.

Release prerequisites:
- Provision a protected release environment with `OTA_SIGNING_SEED` (base64 Ed25519 seed) and repository variable `OTA_PUBLIC_KEY` (base64 Ed25519 public key); keep the private seed out of source and build artifacts.
- Require approval on the release environment and protect version tags. The workflow embeds the public key, builds all six artifacts and signs the versioned manifest only after builds succeed.
- Run the test matrix and native smoke tests before creating a stable tag. Existing binaries without the pinned public key need a one-time manual upgrade. The macOS release also needs Developer ID signing/notarization before broad distribution; Windows signing should be configured separately.
- Signed metadata expires after 90 days; refresh it through a controlled release process. A failed signature, hash, expiry, or downgrade check must never install an update.

Account switching changes the active cloud workspace, not the local agent's owner. Additional accounts must complete NabuAuth login independently. Up to ten valid accounts can be retained in the server-side browser session. If the identity provider does not honor the account selector prompt, account addition needs an identity-provider change. Expired sessions need reauthentication. The Mac application includes a native local profile picker with up to ten separate enrollment files. Each profile must be verified independently in the browser. The app stops its previous foreground agent before switching; it refuses switching while a legacy login-agent configuration exists. User-entered profile labels are not authenticated identity claims.
