# Mac Assist · attended preview

[Setup in English or Persian](https://link.nabuxai.com/?view=mac) · [Official Secure MCP Tunnel guide](https://developers.openai.com/api/docs/guides/secure-mcp-tunnels)

Mac Assist is a private stdio MCP server for one Mac with a person at the keyboard. It works separately from the cloud navigation connector, the local web dashboard and the desktop app. Starting the dashboard, enrolling a device or running `connect` does not grant these tools. The public website distributes source and instructions. It has no screen, input, terminal or file endpoints for Mac Assist.

## Install Nabu Offline

On macOS 13 or newer, open `Install-Nabu-Offline.command` in the extracted folder. Alternatively run `bash Install-Nabu-Offline.command` there. Go 1.25+ and Xcode Command Line Tools are needed for the local build. The installer creates a locally signed app in `~/Applications/Nabu Offline.app` and opens its menu in Terminal. No system administrator password, cloud account or login item is needed. Quit with `q`. Reopen from Applications or Spotlight. The app runs independently of the source folder after installation.

The installer leaves existing apps and workspace files in place. For an upgrade, quit the app and move the old bundle aside in Finder. To uninstall, move only Nabu Offline.app to Trash. Keep your own files in `~/NabuWorkspace`.

## Offline console

Open `Nabu-Offline.command` in the extracted source folder or run `bash Nabu-Offline.command`. The console uses the native reviewer directly. It requires no AI service, account, remote desktop software or network connection. It starts no server and grants no access to other clients. Previously opened cloud agents and other clients run separately. The launcher uses the installed Go toolchain with module downloads disabled.

Choose 1–6 for a fixed local check, 7 for a single preview, 8 to move, 9 to type a line, 10 to click, or 11 to paste multiline plain text from this Mac. Use X and Y between 0 and 1000, with 500 500 at the center of the primary display. After entering the action, switch to the intended document within five seconds. Review the image and action on your Mac. The command result stays in Terminal and images are never printed. Do not enter secrets. Type q to quit. The foreground menu remains open until you quit. Each action still needs a fresh review and expires independently. There is no remote control in this mode.

Local document input checks for a standard document window or writable editor selection. Switch to a file or web document and place the caret before approving. Option 11 reads the clipboard on this Mac only after approval. Use it for long text or multiple lines. The target editor and macOS decide whether the selection is writable. If the editor has no accessible selection, use ⌘V in the editor. Protected fields are excluded. The separate MCP tools below retain their own app, file, text and time limits.

## Start on the Mac

Requires macOS 13+, Xcode Command Line Tools and Go 1.25+. Use a normal user account. Review the source, then run from the extracted package or repository root. The launcher builds a local, ad-hoc signed review helper. This preview has no Apple notarization. No login item or background service is installed.

```sh
bash Assist-Mac.command --doctor
```

The check creates a private `~/NabuWorkspace` when absent. It reports the Mac's screen and Accessibility indicators. To request the standard system permission prompts locally, run `bash Assist-Mac.command --permissions`. To enable images and input, review the relevant app under **System Settings → Privacy & Security → Screen & System Audio Recording** (Screen Recording on some releases) and **Accessibility**. macOS may attribute access to the launching terminal or helper. Only approve the exact trusted process. Restart that process and check again. Never grant Full Disk Access for this workflow. File and diagnostic reviews do not require screen access.

### Local Codex

If Codex CLI is installed, run the following command. It adds the local `nabu-mac` MCP entry if it is missing, then holds a 20-minute session. Keep this terminal open. In a new local Codex session check `/mcp` and request `mac_status`. The cloud Codex workspace cannot see local stdio servers automatically.

```sh
bash Assist-Mac.command --codex
```

For another stdio client run `bash Assist-Mac.command`, then select the printed absolute executable path and the single argument `--stdio`. If you moved the checkout, check the old registration with `codex mcp get nabu-mac`. To remove a registration created by this launcher use `codex mcp remove nabu-mac`.

### ChatGPT via a private OpenAI tunnel

Use this route only if your workspace permits custom MCP servers and has a private tunnel with appropriate access. The [official setup](https://developers.openai.com/api/docs/guides/secure-mcp-tunnels) explains the required tunnel permissions, runtime credential and [tunnel-client](https://github.com/openai/tunnel-client) installation. Configure the credential privately on the Mac for the tunnel client. Keep it out of this repository, browser forms, command history and chat.

Start the review session in one terminal. Run the tunnel client in another terminal from the same directory. Use a directory path without spaces, quotes or shell metacharacters.

```sh
bash Assist-Mac.command --chatgpt
```

Create this profile once, replacing YOUR_TUNNEL_ID with your private tunnel ID.

```sh
tunnel-client init --sample sample_mcp_stdio_local --profile nabu-mac --tunnel-id YOUR_TUNNEL_ID --mcp-command "$PWD/bin/mac-assist/nabu-assist --stdio"
```

```sh
tunnel-client doctor --profile nabu-mac --explain && tunnel-client run --profile nabu-mac
```

In ChatGPT Plugins, add a custom MCP server, choose Tunnel, choose the same private tunnel and complete the required authentication and review. Use a new conversation with this connector. Ask for `mac_status` first. Do not expose a public proxy for the local tool process. The selected client receives approved data and may retain it according to its own settings.

## Try one request at a time

- `mac_status` reports permission indicators and lease time. macOS can still decline an actual operation.
- `mac_screen` asks to capture the primary display, then shows a preview. Only a second confirmation sends the still image. Hide private content first. It returns no eligible input frame if the foreground app is unsupported.
- `mac_input` accepts a single approved action for the same foreground document window. A frame expires within 90 seconds of the capture request, is single use and belongs to the same stdio process. Bring a blank TextEdit document to the front before requesting a frame. Coordinates range from 0 to 1000 on each axis. Supported actions are move, left click, scroll, short single-line text and individual arrow, space or backspace keys. Text entry requires a focused accessibility text area. Dispatch alone does not verify a visible effect. Ask for another image to check it.
- Input is restricted to TextEdit, Pages, Numbers, Keynote, Notes, Preview and Freeform. Individual controls may be inaccessible. The helper checks the front window and target process again after confirmation. It cannot control Terminal, permission dialogs or other applications.
- `mac_terminal` offers six reviewed diagnostics. They run as the local user with fixed arguments and a limited environment. Choose `sw_vers`, `uname` (architecture), `uptime`, `df` (workspace volume), `pwd` or `date`. There is no arbitrary shell command or extra argument field.
- Put a disposable copy of a short text document directly in `~/NabuWorkspace`. `mac_list` previews eligible names, `mac_read` previews text and returns a digest, and `mac_edit` proposes one unique replacement with the previous digest. Review the original and proposed text before saving. The assistant checks for intervening changes and replaces the file atomically with a private copy. This can change permissions and metadata. Keep originals elsewhere and avoid simultaneous edits. The workspace is single-user only. No nested paths, hidden files, symlinks, hard links, executable files, or files larger than 64 KiB. Supported extensions are .txt, .md, .csv, .tsv, .rst and .json.

## Stop

Deny any unexpected prompt. A prompt times out after 25 seconds. Press **Control+C in the Assist terminal** to revoke the local lease for all attached processes. Stop the tunnel client separately with Control+C. `mac_stop` ends that particular MCP process. A new client process still needs the live local host and per-request approvals. Stopping cannot recall previously shared data or undo completed actions. A later session requires launching the local host again.

The Mac-specific review UX, Apple permissions, supported app behavior and live private tunnel need verification on the target Mac. Unit tests use simulated approvals and document fixtures.
