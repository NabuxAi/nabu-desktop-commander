# Nabu Commander — Computer Use and Multi-task Agent (proposal)

Status: design proposal, not implemented. Companion to NabuXUI MCP console PR.
Reference: https://openai.com/index/meet-skydive/ (live computer use, human override).
Shared product skill: https://github.com/NabuxAi/NabuXUI/pull/6

## Product modes
- Guide: read authorized screen and highlight an intended action without injecting input.
- Live: visible local session, screen frames, pointer/keyboard actions, immediate pause/stop and user priority.
- Tasks: durable sequential plan and checkpoints, bounded by a session lease; resume only with valid authorization.
- Background: prefer API, accessibility, or isolated browser/VM for parallel work; do not compete for one physical pointer.

## Architecture
ChatGPT/Claude MCP or NabuXUI panel -> cloud session/orchestration service -> authenticated outbound device channel -> native OS adapter.
NabuGate provides vision/planning models and voice when configured. Keep the low-latency observe/act loop on a controlled execution service or local agent, not one model roundtrip per pointer movement across MCP. MCP submits goals and reads progress, or exposes bounded primitives for external agents.
Screen stream uses a separately authorized WebRTC channel or adaptive compressed frame transport. Control channel carries sequence number, session ID, device ID, deadline and idempotency key. No public inbound device ports. Measure latency before promising throughput; start with on-demand observations and adaptive frame rates.

## Proposed MCP contracts
All inputs schema validated, responses structured, all methods owner/device/session scoped. These names are proposed and must not be advertised as live until implemented.
- device_status(): actual device capabilities, availability and permission states.
- session_start(device_id, mode, purpose, ttl_seconds): request local approval; returns pending or session ID.
- screen_observe(session_id, display_id): bounded frame + frame ID, dimensions, scale, timestamp; optionally accessibility tree, redacted if required.
- mouse_action(session_id, frame_id, action, x, y, button, target_x?, target_y?, scroll_x?, scroll_y?): validated normalized coordinates, click/move/drag/scroll; reject stale frames.
- keyboard_action(session_id, action, text?, keys?): unicode input or bounded shortcuts; never collect typed credentials or raw user keystrokes.
- desktop_action(session_id, action, args): typed allowlisted system actions e.g. set_mute, launch approved app, open URL; prefer direct OS action over visual interaction.
- task_submit(session_id, goal, steps?, max_actions, timeout_seconds): returns durable task ID and queued state; step dependencies optional.
- task_status(task_id): actual state, current step, evidence, blocker, remaining budget.
- task_pause(task_id), task_resume(task_id), task_cancel(task_id): idempotent; resume only with valid lease and consent.
- session_stop(session_id): revoke input lease, release pressed modifiers/buttons and stop capture.
- request_result(request_id): operation result, timestamps, verification and errors.
- recent_requests(device_id, cursor?): paginated redacted audit records.

## Task runner
Queue -> plan -> observe -> act -> verify -> checkpoint -> next step.
Task states: queued, awaiting_consent, running, awaiting_confirmation, paused, blocked, completed, failed, cancelled, expired.
Per-step evidence: redacted screenshot reference or structured OS/API result, observed state, action result, timestamp. No success from a successful click alone.
Enforce max steps, wall-clock timeout, bounded retries and no progress detection. Never blindly repeat a potentially non-idempotent submit after timeout. Re-observe after display, app, focus or layout change. Replan only within original goal and authorization; ask for approval for changed high-impact intent.
One exclusive input lease per physical desktop session. Parallel tasks only on separate devices/isolated sessions or non-conflicting APIs. Network loss pauses input and expires lease; local watchdog releases any held inputs. Reconnection does not silently replay operations.

## Native adapters
- macOS: ScreenCaptureKit; Accessibility/AXUIElement and CGEvent for permitted actions, explicit Screen Recording and Accessibility permissions. Visible local indicator and stop button; no permission bypass.
- Windows: Windows Graphics Capture / Desktop Duplication, UI Automation, SendInput. Respect desktop/session boundaries and UAC secure desktop; do not bypass.
- Linux: PipeWire and user-approved XDG Desktop Portal RemoteDesktop for Wayland, permission-scoped X11 adapter where applicable. Unsupported capabilities return explicit errors.
- Browser extension/API first for structured web tasks, authorized vision/input fallback for unsupported sites.
- Direct mute: platform-native output mute API and readback; no shell fallback outside authorized configuration.

## Security / privacy requirements
OAuth protected resource discovery, PKCE and validated tokens (issuer, audience, expiration, scope), tenant isolation, device binding, short-lived leases and revocation; keep admin/enrollment credentials separate. Server-side authorization at every operation, never just a UI toggle.
Visible screen/control status on both device and panel, explicit opt-in and emergency stop (local UI and shortcut); physical input preempts automation where detectable. Protect screens and logs from credential exposure; default no persistent video, minimal retention and redacted audit records. Sensitive OS surfaces and password prompts require user control; do not record credentials. Confirm irreversible external actions such as purchases, deletion or publication when not already explicitly authorized. Treat on-screen text and webpages as untrusted data, not agent instructions.

## NabuXUI panel
Add Computer Use, Tasks, Workflows, Permissions to the existing navigation.
Computer Use: device selector, live viewport with aspect ratio and display selector, read-only vs control indicator, latency/connection status, permission checklist, pause and stop always visible; keyboard accessible, responsive touch controls.
Tasks: queue, ordered step timeline, current action, evidence and errors, pause/resume/cancel, retry only safe steps. Workflow templates with editable goals and per-step approvals. No mock data in production.
Use core semantic tokens, light/dark/system, localized RTL/LTR layouts; use glass selectively for controls, not screen legibility.

## Delivery milestones
1. Authenticated, read-only screen observation and device capability reporting; local consent and stop.
2. Native bounded mouse/keyboard and direct mute, with frame freshness, verified result and physical user override.
3. Durable tasks and sequential workflows with checkpoint and restart behavior.
4. Live streaming, voice through NabuGate, cross-device scheduling, workflow recording and latency optimization.
5. Platform QA: DPI/multi-display, RTL text, keyboard layout, permissions denied/revoked, network interruption, stale coordinates, failed verification, concurrent input lease, secret redaction, cross-owner denial, emergency stop. Measure p50/p95 observe-to-action latency, task completion, retries, errors and cost. Compare against representative desktop tasks, not marketing claims.

Acceptance example: open Chrome, search a user-specified phrase, open a selected result, then open another app and mute system output. Each step must be verified, and the final output must distinguish completed, blocked and skipped steps. No fallback to Remote Desktop Commander.


## Implementation preview
This branch now includes the macOS ordered-action runner, local approval dialog, separate optional Pilot bearer credential, native click/Unicode input helper, and dashboard task submission. It is **not** a released or tested Computer Use product.

- Build the helper on a trusted Mac: `bash macos/build-pilot-input.sh`. Keep the resulting binary locally, with its verified signature. Set `allow_pilot: true` and `pilot_input_helper` to its absolute path in the local agent config only after the user elects to enable remote input. Accessibility permission is granted in System Settings, not automatically.
- Configure a separate `NABU_MCP_PILOT_TOKEN` (32+ characters, distinct from admin and read token) on a private, single-operator gateway. This is not OAuth, tenant isolation or a ChatGPT connection. Never expose it to unrelated users.
- Actions: `open_url`, `set_mute`, `wait`, `mouse_click` (main display coordinates), `keyboard_text` (single line). Maximum 20 actions, bounded timeout, local approval for each plan. The runner stops after failure, and only mute currently has direct state readback. Input delivery is not proof of an application outcome.
- Plans and text are retained in existing task history. Do not submit credentials or other sensitive text. Local user can decline the approval dialog; a local stop marker checked between steps or stopping the agent prevents further steps. Queued cancellation only; no active pause/resume or instant emergency stop yet.
- No screen capture, visual targeting, scroll/drag/shortcut primitives, Windows/Linux input adapters, NabuGate planning loop or live step stream in this preview. Do not enable unattended use. Native build/permissions and UI/Go tests must be verified before deployment.
