# Nabu Browser Commander — experimental v0.1

The existing outbound device transport carries typed browser jobs. Chrome DevTools MCP runs locally under the desktop agent, using a dedicated isolated headless Chrome process (not the user's normal browser/profile). No exposed CDP port, remote shell, arbitrary JS, file upload or caller-selected executable. macOS, Windows and Linux desktop agents use the same Go module.

## Local setup (opt-in)

Install Chrome Stable, Node.js LTS and a reviewed, pinned version of chrome-devtools-mcp. Locate the MCP package JavaScript bin entry using its package.json (not the CLI shim). Set the following fields in the locally protected agent configuration and restart the agent:

    "allow_browser": true,
    "browser_entry": "/absolute/path/to/package/bin-entry.js",
    "browser_allowed_hosts": ["example.org", "omanlindo.com"]

Windows requires a Windows absolute path with escaped backslashes. Linux requires DISPLAY and zenity for local confirmation. Never expose a remote browser debugging port. Every action displays the full request and needs a local confirmation. The agent validates explicit navigation and v0.2 also configures the upstream network URL restrictions for redirects and subresources. Use only trusted test sites and OS/network isolation for sensitive environments. Agent configuration and npm package must be writable only by the local administrator. Do not use this version for credentials or private sessions. Text commands and result text can be persisted in Gateway job history.

### Select Chrome or Chromium locally

For a trusted Chrome or Chromium installation outside the MCP default location, set `NABU_BROWSER_CHROME_BIN` to the absolute path of its executable. The Linux release check also searches for `google-chrome`, `google-chrome-stable`, and `chromium` when that variable is unset. The checked executable is passed to the isolated MCP session as a single argument.

```sh
export NABU_BROWSER_CHROME_BIN=/usr/bin/chromium
bash scripts/browser-check.sh
```

The same variable applies when starting an opted-in agent. A missing or non-executable override disables browser capability. A server with no graphical session can run the isolated test, but normal device requests still require the local approval dialog.

If page listing succeeds and navigation returns `ERR_PROXY_CONNECTION_FAILED`, the selected browser has launched. Check whether the required proxy can operate under the browser's exact DNS policy. The gate must run on an authorized network compatible with those restrictions. Keep the browser sandbox, DNS pins, URL allowlist, and certificate checks enabled.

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

## v0.3 preview
- Fix malformed v0.2 hostname regex. Public DNS preflight rejects non-public addresses; this is not DNS pinning or OS egress enforcement.
- Live preview streams at most 15 JPEG frames over 20 seconds after a local consent dialog. Workspace polls the latest frame; viewer lease expires in five seconds and Stop preview revokes it. Frames remain only in bounded gateway memory and are never stored in job history. Only the owning workspace can view them. This is low-rate preview, not WebRTC or continuous desktop streaming.
- Mobile viewport 390×844, desktop viewport 1280×720, visual desktop coordinate click (experimental; verify DPI/viewport before use), visible-text assertions and up to 12 typed scenario steps. Each scenario requires one local approval listing all steps. Step success indicates tool execution, not a complete accessibility or quality verdict.
- Recorder includes approved element actions; no recorded form values. Replay prompts for text and requires approval. UIDs may change; not a full DOM event recorder.
- QA metadata export and operator CLI bridge to NabuCRM's verified /api/os/v1/projects/{project}/tasks API. Run scripts/browser-crm-report.py report.json --business ID --project ID to preview; --submit requires NABU_CRM_OS_TOKEN with business-scoped write access. No automatic retries, live task creation or shared server token. Confirm task IDs before retrying.
- Staging release gate: full Go CI, Chrome 150+, live frame authorization/expiry/stop, screenshots, mobile viewport and network deny tests, real desktop approval, CRM integration and OS egress firewall verification. Production remains disabled.


## v0.4 development checkpoint (not released)

- Semantic workflow targets: `locator: {"role":"button","name":"Continue"}` is resolved on a fresh accessibility snapshot. Exact role and accessible name must match exactly once. UID-only operations still work, but the workflow recorder skips them because UIDs are not stable. Workflow version 2 records semantic selectors, fixed browser keys and stable UUIDs for the workflow and steps, not fill/assertion values. JSON export/import preserves IDs, rejects duplicate IDs/unknown fields/unsafe actions and never automatically runs the imported workflow. Replay uses the currently selected isolated tab and prompts again for text.
- Typed keyboard actions accept only the fixed navigation/editing key allowlist; no arbitrary shortcuts, shell commands, JavaScript or file actions. Coordinate clicks are permitted in the dashboard only from a fresh, matching 1280×720 still screenshot (15 seconds). This is **not** live interactive streaming.
- Batch QA accepts up to five locally allowlisted URLs without credentials/query/fragment and optional visible-text assertions. Each site runs navigation, desktop and mobile snapshots/assertions, console and network diagnostics, then resets the desktop viewport. Each site needs local approval. A failed scenario closes the isolated browser session, so batch execution stops; export lists only actually executed terminal checks. These are diagnostic checks, not an automated Lighthouse/accessibility verdict.
- Chrome-level DNS defense: resolve every exact allowlisted hostname, reject mixed public/private records, and pass exact IP mappings and a default DNS-deny rule to Chrome. IPv4 preferred; IPv6 supported. This is browser-level defense in depth, not OS firewall enforcement, and can cause DNS/CDN fail-closed issues. Test redirects, subresources, direct literals, alternate Chrome paths, WebRTC and DNS rebinding on each OS before relying on it. Chrome may still use other networking paths.
- CRM report CLI now accepts batch metadata, rejects nonterminal/duplicate requests, and submits one review task only after explicit `--submit`. Website hostnames, paths, text, screenshots and tokens are not included in task descriptions. No automatic retry, no user-supplied destination URL, no credential redirects. Fake-transport contract tests do not constitute a successful live CRM submission.

### Local and CI release gate

Run `bash scripts/browser-check.sh` from a trusted checkout on a network-enabled test device with Go 1.25+, supported Node.js, Python 3 and Chrome 150+. The script resolves the package entry from the installed pinned manifest, checks actual Go/Chrome versions, requires an explicit PASS for `TestBrowserLiveMCP`, runs full Go tests/vet/build and executes dashboard and CRM contract tests. The Chrome test additionally checks the declared tool schema and live snapshot, mobile/desktop, visible-text assertion, safe key input and JPEG. It is intentionally not a green smoke test when Go or Chrome is missing.

As of 2026-12-18, GitHub's [Browser MCP run](https://github.com/NabuxAi/nabu-desktop-commander/actions/runs/50164028082) reports that the job never started because the account is locked due to billing. The Windows remote command was not executed because the device's PowerShell permission-check process did not respond; macOS was offline. Fix billing or provision an authorized isolated runner; do not weaken command checks. Do not merge/deploy on the strength of syntax or contract tests only.

### Remaining release blockers (not implemented or proven)

1. WebRTC: authenticated, per-owner/device/page short-lived signaling; relay-only ICE via ephemeral TURN credentials, no direct candidates or peer IP disclosure; explicit local approval, viewer lease, visible stop, bounded frame/input rates, and end-to-end teardown tests. Prefer a reviewed WebRTC implementation and private TURN deployment rather than relabeling the current JPEG polling endpoint. Do not reuse the target page's own JavaScript to implement capture or signaling.
2. OS egress isolation: isolate the dedicated Chrome/MCP process tree from the desktop agent and normal user browser. Default-deny outbound policy installed by the local administrator, with precise allowlisted public endpoints, no access to private/loopback services or cloud metadata, no unrestricted UDP or direct DNS. Configure a dedicated namespace/container on Linux and platform-supported isolated test VM or process-level policy on macOS/Windows. Agent control traffic must remain separate. Test an actual denied connection from the target process before advertising an isolation capability. No host firewall rules were installed by this PR.
3. Actual device approvals, Chrome package handshake on all requested platforms, independent multi-site QA and live NabuCRM test business/project with authorized write access. Never use personal browser profiles or production credentials for staging. Keep public browser mode disabled until all release gates pass.
