# Nabu Browser Commander — experimental v0.1

The existing outbound device transport carries typed browser jobs. Chrome DevTools MCP runs locally under the desktop agent, using a dedicated isolated headless Chrome process (not the user's normal browser/profile). No exposed CDP port, remote shell, arbitrary JS, file upload or caller-selected executable. macOS, Windows and Linux desktop agents use the same Go module.

## Local setup (opt-in)

Install Chrome Stable, Node.js LTS and a reviewed, pinned version of chrome-devtools-mcp. Locate the MCP package JavaScript bin entry using its package.json (not the CLI shim). Set the following fields in the locally protected agent configuration and restart the agent:

    "allow_browser": true,
    "browser_entry": "/absolute/path/to/package/bin-entry.js",
    "browser_allowed_hosts": ["example.org", "omanlindo.com"]

Windows requires a Windows absolute path with escaped backslashes. Linux requires DISPLAY and zenity for local confirmation. Never expose a remote browser debugging port. Every action displays the full request and needs a local confirmation. The agent validates explicit navigation and v0.2 also configures the upstream network URL restrictions for redirects and subresources. Use only trusted test sites and OS/network isolation for sensitive environments. Agent configuration and npm package must be writable only by the local administrator. Do not use this version for credentials or private sessions. Text commands and result text can be persisted in Gateway job history.

## Gateway

Advanced mode requires the existing OAuth commander:control scope, explicit device grant and allow_browser:true in that subject's grant. Public mode additionally requires NABU_PUBLIC_BROWSER_ENABLED=true at the Gateway; the authenticated owner, online advertised capability, quota, short queue expiry, device-side opt-in and per-call local approval still apply. This feature is disabled by default. Standard request_result (advanced) or browser_result (public) returns job status. Screenshot bytes use the existing SHA256-checked 512 KiB temporary attachment store, expire after ten minutes, and require a signed-in workspace session. Screenshots larger than the cap fail rather than silently truncate.

## Example workflow

Call browser_action with device_id and action tabs. Then new_tab with an approved URL; use the returned page ID and snapshot UIDs to click/fill. Available actions: tabs, new_tab, navigate, close_tab, snapshot, click, fill, screenshot, console, network, performance (reload and auto-stop trace), qa (snapshot, console, network, Lighthouse snapshot), stop. QA is a one-shot collection, not a scheduled monitor or automated pass/fail policy. Tab IDs are scoped to the isolated browser process on the selected device. After errors/restart the process may reset; list tabs again. Do not submit secret text. Stop when finished.

## Verification

Run go test ./..., go vet ./..., go build ./... in src. The existing three-platform CI exercises validation, dispatch and result mapping; real Chrome installation/handshake, per-OS approval dialogs, device switching and live website QA must additionally be tested on staging before enabling public mode. No production configuration is changed by this PR.

## v0.2 preview

Pin chrome-devtools-mcp 1.17.0 (reviewed upstream release); Chrome 150+ is required for experimental WebMCP discovery and Chrome 149+ for URL restrictions. The generated local config contains exact HTTP(S) hostname patterns with default ports; upstream documents enforcement for redirects and subresources. DNS rebinding, browser background traffic and OS egress isolation still require staging validation and host firewall policy. Never treat the URL restriction as a complete network sandbox. WebMCP is discovery-only; arbitrary website tool execution is not exposed. Lighthouse snapshot includes Agentic Browsing where supported by the page and installed Lighthouse.

The signed-in cloud dashboard provides device and page selection, tab commands, approved JPEG preview refresh, diagnostics and a session-memory recorder of successful navigation/audit operations. Replay requires local approval for each action, uses the selected page ID (not stable selectors), and is not a full interaction recorder. No automatic continuous screen capture is implemented. The session closes after five idle minutes; screenshot bytes expire separately after ten minutes. Browser module remains opt-in and disabled by default.

Real test: set NABU_BROWSER_LIVE_ENTRY to the absolute pinned MCP JS entry and run go test -run TestBrowserLiveMCP -v in src on a network-enabled machine with Chrome. Test skips without the variable. Staging must verify real Chrome, network denial, screenshot, account switching, local approvals and all desktop platforms before production rollout.
