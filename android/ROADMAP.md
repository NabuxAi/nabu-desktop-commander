# Android Commander continuation checklist

Use this file as the durable handoff for subsequent development runs. Inspect current main and PR #11 (or its successor) before editing; update this checklist with actual commit and test evidence. Never treat a source commit as a deployed feature.

## Current source (PR #11)
- [x] Kotlin companion, API 26+, compile/target 35; local NabuAuth browser pairing and independent device credentials.
- [x] Foreground activity polling, authenticated HTTPS, server heartbeat and queue.
- [x] Approved Tasker command aliases; explicit confirmation on unlocked phone, no arbitrary remote arguments.
- [x] Native battery/charging and media volume up/down/mute/unmute, per-request local confirmation and result readback.
- [x] Workspace input and OAuth-scoped Android MCP tools; account ownership, explicit grants, quota and allowlist checks.
- [x] Up to 10 local account profiles in Android UI, separate enrollment preferences and idle-only switching. Each profile independently verified in browser. Compiled and linted at revision 06593da; runtime account switching still requires phone test.
- [x] Debug APK build workflow in repository.
- [x] Go test -race ./... and go vet ./... passed at revision 06593da on connected Mac.
- [x] Latest Android assembleDebug and lintDebug succeeded at revision 06593da using Java 17, SDK 35 and Gradle 8.9 (offline incremental rebuild). APK v2 debug signature verified, 847851 bytes, SHA-256 c7bfb5e43b91f4e1fc16e284d8875c52fc568f3ee2b3d278c8ad3ace7e294a0e. Copied to Mac Downloads/Nabu-Android-Commander-0.1.0-06593da-debug.apk.
- [ ] Clean rebuild for release and actual emulator/phone runtime smoke test (ADB currently lists no connected device).
- [x] Optional ack_ Tasker command protocol: one-time local nonce, matching request ID, fixed status, deadline, explicit self-reported result. Server classification tests pass. Physical-device callback and sender compatibility still unverified.
- [ ] Tasker physical-device command handoff and callback test; no independent task outcome verification yet.
- [x] User-started foreground service source with persistent notification, explicit stop, no boot autorun, no remote execution while locked or without local approval; profile switching disabled until session stops. Graceful disconnect endpoint and auth tests. Compile/lint passed at c47d58b; phone runtime and version-specific service restrictions still unverified.
- [x] Scoped local file picker and explicitly confirmed Android share sheet using Storage Access Framework; compile/lint passed at c47d58b. No broad storage permission or upload to Commander.
- [x] Owner-workspace-only selected-document transfer source; 128 KiB maximum, SHA-256, ten-minute memory-only payload, explicit phone approval. Server tests cover checksum, expiry and owner isolation. No remote arbitrary paths or MCP file access.
- [x] PC-to-phone selected-file inbox source with owner/device isolation, 128 KiB limit, 10-minute in-memory expiry, SHA-256, explicit Android document picker and acknowledgement; isolated Go regression test passed.
- [ ] Full integrated build and phone runtime tests of both file directions.
- [x] Documented AutoInput recipes via user-authored allowlisted Tasker tasks and callback protocol.
- [ ] Physical AutoInput integration test and validated importable task templates. Test simple permitted UI actions only. No password/OTP capture, hidden control, permission bypass or unattended cross-app accessibility execution.
- [x] One-shot MediaProjection source with OS consent, visible notification/stop, local JPEG preview and explicit save, no automatic upload.
- [x] Locally initiated MediaProjection live preview source: 60-second session, approximately 1 JPEG/s, 720px maximum dimension, visible stop notification, owner-only viewer, no recording/audio or remote start. Isolated Go relay regression test passed.
- [ ] Integrated Android build/lint and physical-device consent, rotation, lock, disconnect and live-preview delivery tests; high-FPS WebRTC is not implemented.
- [x] Android OTA source: pinned P-256 manifest, expiry, fixed repository HTTPS, bounded APK, SHA-256 and exact installed certificate/package/version check; explicit OS installer. Offline metadata signing utility tested with ephemeral key and tampered data rejected.
- [ ] Provision separate production APK and OTA metadata keys, signed assets, physical update/installer test; debug build has no trusted metadata key and fails closed.
- [ ] Review PR, merge after checks, deploy gateway, test end-to-end on enrolled Android device. No production release until validated.

## Latest verification (c47d58b)
- Local Java 17 / SDK 35 / Gradle 8.9 offline assembleDebug and lintDebug passed, despite a transient Kotlin daemon startup error.
- Go test -race ./... and go vet ./... passed, including graceful disconnect authorization test.
- APK Signature Scheme v2 verified, 856926 bytes, SHA-256 92259dd96e439b74f4fbef308dba2faf1fc19ad1f015ee5b6ca2d9671d0d6fa9. Copied to Mac Downloads/Nabu-Android-Commander-0.1.0-c47d58b-debug.apk.
- ADB device list empty; no runtime verification, merge, deployment or production release in this iteration. New commits remain in PR #11.

## Known blockers
GitHub Actions job failed before starting: account locked due to billing issue (run 50031892569). Do not alter billing. Local Mac has SDK 35, Java 17 at /opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home, and verified Gradle 8.9 distribution at /tmp/nabu-gradle.p1UQvf/gradle-8.9/bin/gradle (temporary path, rediscover if missing). Worktree /tmp/nabu-android-qa.kaZ6Xy/repo is temporary. Latest local build and lint succeeded despite earlier daemon warnings; use offline Gradle where possible. Device status and Tasker compatibility require actual phone tests. Release key provisioning and production deployment not verified.

## Next concrete step
Recover the staged merge on the Mac local integration branch before any reset, then commit it and merge the latest feature branch, preserving both Android modes and iOS/desktop actions. Run full server race/vet tests, Android clean assemble/lint, and actual emulator/phone tests for both file directions, live preview and Tasker/AutoInput callbacks. Provision production signing only through an authorized release process; merge/deploy only after verified checks. Keep per-action approval and truthful results.

## Handoff rules
Record last verified revision, tests run and outputs, files changed, next highest-priority action, unresolved blockers. Keep changes compatible with main and Nabu Pilot. Do not claim tests or releases that were not verified. Only user-authorized, transparent local actions; never broaden access silently.

## Verification at revision 9a433fa
- Server go test -race ./... and go vet ./... passed; dashboard node syntax check passed. Offline OTA manifest signature and tamper rejection passed with ephemeral test key (not production).
- Prior d89c0e6 APK compiled, but lint flagged pre-33 callback receiver registration. Fixed in 9a433fa; latest APK assembled after Kotlin daemon fallback. Final assembleDebug and lintDebug passed; APK Signature Scheme v2 verified. File: Mac Downloads/Nabu-Android-Commander-0.1.0-9a433fa-debug.apk, 878653 bytes, SHA-256 0e827479c2117b310861794aac0c4a3c023d06cf710b9de95e4ba7a8346c9ad3. ADB still lists zero attached devices.
- No Android runtime or release/deploy verification; no live stream, no production OTA key, no independently verified AutoInput action.

## Integration handoff — 2026-12-17
- Main includes PR #10 (9901ec5), which overlaps PR #11. PR #11 was conflicting.
- The Mac worktree /tmp/nabu-android-qa.kaZ6Xy/repo on local branch feat/android-unified-integration contains an uncommitted merge of origin/main into ab26ba0. Eight conflicts were resolved locally. Go race tests and vet passed in that integration worktree; the integrated Android APK and runtime have not been verified. Preserve the local staged changes; do not reset or overwrite the worktree. Check git status, review the combined authorization/dispatch logic, run Android build/lint, and commit the merge before incorporating new remote commits. Both Android modes currently coexist and need runtime validation. iOS and desktop features must remain intact.
- Mac and Windows are currently offline, so the integration branch has not been pushed and the final merge/deploy remains blocked. The Mac previously had only 7.5 GiB free and ADB had no attached devices; existing AVDs were listed but not launched.
- Added android/release_preflight.py and android/test_release_preflight.py to PR #11 (commits 3ae9e65 and 8c62667). After the local merge commit, incorporate these two isolated commits into the integration branch. The preflight checks production package/version, monotonic version code, debug/test-only status, APK signer, signature scheme, P-256 metadata key pin and tag consistency; refuses overwrite. Six local Python unit tests passed using mocked Android SDK command outputs and real OpenSSL with an ephemeral test key. Actual production APK validation and key provisioning are not yet done.
- Remaining: integrated build/lint; actual emulator/phone Tasker and AutoInput; PC-to-phone selected-file transfer; consent-bound live stream; authorized production signing; review and merge/deploy. No live streaming or reverse file transfer was implemented in this iteration.

## Latest work — inbound files and live preview
- Added reverse file inbox (src/android_inbox.go and tests; AndroidInbox.kt; MainActivity and workspace controls), live frame relay (src/android_live.go and tests; LivePreviewService.kt; manifest and workspace viewer), documentation, and idle poll response fix (8060350). New source is committed to feat/android-tasker-companion, not deployed. The phone explicitly initiates file retrieval or screen capture; neither path silently opens files or starts capture remotely.
- Verified actual fetched dashboard JavaScript parses (including viewer hidden-page cleanup). Four exact Go handler/test files copied into an isolated Go harness; content lengths and FNV-1a matched retrieved repository text. GO111MODULE=off go test -race -v ./... passed both TestAndroidInboxOwnershipAndLifecycle and TestAndroidLiveOwnerAndExpiry. Harness used minimal Gateway types and equivalent auth/JSON helper functions, not the full repository; workspace middleware, actual routes, Android runtime, and integration still need tests. No new APK produced.
- Fixed an existing idle-poll incompatibility: write(w,200,nil) sends an empty body, now ConnectionService accepts both empty and JSON null. New inbox/live endpoints return explicit JSON null when idle.
- Mac and Windows were rechecked and both remain offline. The uncommitted conflict resolution on the Mac remains untouched; cannot verify or push it. The container cannot resolve github.com to clone the full repository. Latest full verified APK is still 9a433fa; PR #11 is not merged. Production signing, CI, physical Tasker/AutoInput and deployment remain open.
