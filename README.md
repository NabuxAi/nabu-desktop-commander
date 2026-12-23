# Nabu Commander

Let the AI you already use work on your own computers. Claude, ChatGPT, Gemini, Codex, Cursor or any other MCP client connects to one address, sees the computers you linked, and, when you allow it at the computer, looks at the screen and uses the mouse and keyboard.

- Control is off until a person switches it on at that computer. Neither the website nor an AI can do that.
- In the normal mode every session asks at the computer first: who wants it, what for, and for how long.
- A bar stays on the screen during the whole session. Its Stop button, the stop key and Stop in the workspace end it at once. A session never lasts longer than 60 minutes.
- An approved session gives the AI the reach of a person at that keyboard. Use it only on computers you own or may administer. There is no hidden installation and no way around the permissions of the system.

What works on which system, and what was really tested, is in [docs/CAPABILITIES.md](docs/CAPABILITIES.md). In short: control sessions work on Windows; the other systems are in preparation.

MIT licence. One Go program without dependencies: gateway, agent and command line.

## Use it

1. **Link the computer.** Run `nabu-commander connect` on it and confirm in the browser with your Nabu account.
2. **Connect your AI** to `https://link.nabuxai.com/mcp`. The steps for each client are in [docs/connect-your-ai.md](docs/connect-your-ai.md).
3. **Switch control on**, at the computer: `nabu-commander control ask`.
4. **Ask**, in writing or by voice: "On my desktop computer, open the report and make the title bold."

The workspace at `https://link.nabuxai.com/connect` shows your computers, sessions and requests, makes access tokens, and takes a goal by voice or keyboard. How sessions work, with every command and limit: [docs/COMPUTER_USE.md](docs/COMPUTER_USE.md).

**By voice** means one of two things: the voice mode of the AI app you connected, or the microphone in the workspace. The workspace uses the speech recognition of the browser, or NabuGate when the server has a key for it.

## The tools an AI gets

| Tool | For | Needs |
|---|---|---|
| `device_status`, `recent_requests`, `request_result`, `get_profile` | See your computers and what became of a request | sign-in or token |
| `desktop_action` | Open a web page, a search, an approved app or folder | permission to act, and the action allowed on the computer |
| `control_session` | Ask for a session, see its state, stop it | permission to control, and control switched on at the computer |
| `computer` | Screenshot, click, type, keys, scroll, drag in a live session | a live session |
| `computer_task` | Hand over a whole goal; a vision model on the server works step by step | a live session, and a model on the server or the computer |
| `phone` | The same for phones | a phone app that supports it; none does yet |

The last four exist only when the gateway runs with `NABU_CLOUD_CONTROL=1`.

## Test sites and apps on this computer

`nabu-commander local` is a separate MCP server for AI tools that run on the same computer. It opens web pages in its own browser and Android apps in an emulator, without gateway or account, and never touches your own browser, mouse or keyboard. See [docs/LOCAL_TESTING.md](docs/LOCAL_TESTING.md).

## Run your own gateway

Set `NABULINK_ADMIN_TOKEN` to a random value from `nabu-commander token` and start `nabu-commander gateway --listen 127.0.0.1:8787 --state ./data/state.json`. The operator console is then at http://127.0.0.1:8787. On a public host put an HTTPS reverse proxy on the same machine in front of it, never expose the plain listener, and let the proxy wait at least 130 seconds for an answer. [deploy/nginx.conf](deploy/nginx.conf) is the list of routes that may be public; the administrator routes are not among them. [deploy/README.md](deploy/README.md) describes the release of our own server.

Whoever runs a gateway relays every screenshot and every typed text of a session and has to be trusted with them.

**Sign-in.** Register the confidential OAuth client `nabu-desktop-commander` at NabuAuth with the redirect address `https://YOUR-HOST/auth/nabu/callback` and the scopes `openid profile`.

**An existing device.** `POST /v1/devices/{id}/pairing` on the administrator API gives a code that works once within an hour. Its owner enters it in the workspace.

| Variable of the gateway | Effect |
|---|---|
| `NABULINK_ADMIN_TOKEN` | Operator access. Needed. Never store it on a computer that runs the agent. |
| `NABU_CLOUD_MCP_MODE=public` | The MCP interface described here. Without it `/mcp` serves the older private interface with grants, see [docs/cloud-mcp-rollout.md](docs/cloud-mcp-rollout.md). |
| `NABU_CLOUD_CONTROL=1` | Switches the control tools and routes on. Without it they do not exist. |
| `NABU_CONTROL_MAX_MINUTES` | Longest session, 1 to 60. |
| `NABUGATE_API_KEY`, `NABUGATE_URL` | Vision model for `computer_task`, and speech recognition for the workspace. |
| `NABUAUTH_CLIENT_SECRET` or `NABUAUTH_CLIENT_SECRET_FILE` | Secret of the sign-in client. |
| `NABUAUTH_ALLOWED_SUBJECTS` | Only these accounts may sign in. |
| `NABU_MCP_…` | Who may connect and how, see [docs/connect-your-ai.md](docs/connect-your-ai.md#for-whoever-runs-the-server). |

The limits of the free and the paid plan are in [src/control_limits.go](src/control_limits.go).

## The agent on a computer

`nabu-commander connect` writes the configuration and runs the agent. To start it at sign-in, use the scripts in `installers/`: `install-windows.ps1` (Task Scheduler) or `install-macos.command` (LaunchAgent), each with its uninstall script. They install for the current user, are not signed, and have not been tested on every system. On Linux run `nabu-commander agent --config /path/to/agent.json` or write a user service.

Everything beyond status is off until the owner of the computer allows it in the agent configuration ([agent.example.json](agent.example.json)):

- `allow_desktop_navigation` opens web pages, searches, folders below `file_root` and the apps listed in `desktop_apps`, with the open function of the system and without a shell.
- `allow_exec`, `allowed_executables`, `file_root` and `allow_file_write` let the operator of a private gateway run programs and exchange files up to 512 KiB. A replaced file must still have the SHA-256 of the downloaded one. These are rules, not a sandbox.
- `control.mode` is changed only by `nabu-commander control`; a mode written into the file by hand counts as off. While `allow_exec` is on, or the configuration lies where remote file jobs may write, control counts as off.

## More

- [docs/PILOT.md](docs/PILOT.md): the local vision loop `nabu-commander pilot`, its models and its training data.
- [docs/BROWSER_COMMANDER.md](docs/BROWSER_COMMANDER.md): an isolated browser on a linked computer.
- [docs/MOBILE_COMMANDER.md](docs/MOBILE_COMMANDER.md): the Android and iPhone companions.
- `ios/skydive`: the runtime for controlling an iPhone, taken from an open source project. It is not part of any app yet.
- `nabu-commander mcp`: the older MCP server for the operator of a private gateway. It uses the administrator token.

## Build and check

Go 1.25 or newer. `cd src && go build -o ../nabu-commander .` builds the program.

`bash scripts/verify.sh --quick` or `scripts\verify.ps1 -Quick` runs vet, every test, the page checks and the guards. Without `--quick` it also builds for six platforms and runs the browser tests. The tests move no real mouse and show no window; those that do run only when `NABU_DESKTOP_TEST` or `NABU_E2E` is set by hand.

## Updates

The updater supports macOS, Windows and Linux, each for amd64 and arm64. Run the installed `nabu-commander update` to check availability, or `nabu-commander update --download` to stage a verified package in the current user's cache. macOS Settings also exposes these operations. Download does not replace a running agent, move credentials or grant OS permissions. Use the explicit `nabu-commander update --install` action to stage and install a signed release (Windows and Linux binaries; macOS application bundle). The short-lived installer verifies the package again, preserves the previous version, probes the replacement, and restores the original if the probe fails. Stop separately running agents before installation. macOS Settings includes Install update; reopen the app after installation. Unattended scheduling and service restart are not enabled.

Release prerequisites:
- Provision a protected release environment with `OTA_SIGNING_SEED` (base64 Ed25519 seed) and repository variable `OTA_PUBLIC_KEY` (base64 Ed25519 public key); keep the private seed out of source and build artifacts.
- Require approval on the release environment and protect version tags. The workflow embeds the public key, builds all six artifacts and signs the versioned manifest only after builds succeed.
- Run the test matrix and native smoke tests before creating a stable tag. Existing binaries without the pinned public key need a one-time manual upgrade. The macOS release also needs Developer ID signing/notarization before broad distribution; Windows signing should be configured separately.
- Signed metadata expires after 90 days; refresh it through a controlled release process. A failed signature, hash, expiry, or downgrade check must never install an update.

Account switching changes the active cloud workspace, not the local agent's owner. Additional accounts must complete NabuAuth login independently. Up to ten valid accounts can be retained in the server-side browser session. If the identity provider does not honor the account selector prompt, account addition needs an identity-provider change. Expired sessions need reauthentication. The Mac application includes a native local profile picker with up to ten separate enrollment files. Each profile must be verified independently in the browser. The app stops its previous foreground agent before switching; it refuses switching while a legacy login-agent configuration exists. User-entered profile labels are not authenticated identity claims.

Release prerequisites are also checked by `.github/workflows/release.yml`, which builds, signs and publishes on a `v*` tag.

## Licences

Nabu Commander is under the [MIT licence](LICENSE). Parts from other projects keep their own, see [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
