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
- [ ] Tasker physical-device command handoff smoke test and authenticated, correlated task completion reporting (no fake success).
- [x] User-started foreground service source with persistent notification, explicit stop, no boot autorun, no remote execution while locked or without local approval; profile switching disabled until session stops. Graceful disconnect endpoint and auth tests. Compile/lint passed at c47d58b; phone runtime and version-specific service restrictions still unverified.
- [x] Scoped local file picker and explicitly confirmed Android share sheet using Storage Access Framework; compile/lint passed at c47d58b. No broad storage permission or upload to Commander.
- [ ] Phone runtime test for file picker and share sheet; implement separately reviewed, authorized remote file transfer if required.
- [ ] AutoInput integration through user-authored allowlisted Tasker tasks. Test simple permitted UI actions only. No password/OTP capture, hidden control, permission bypass or unattended cross-app accessibility execution.
- [ ] Screen sharing via Android MediaProjection, explicit OS consent per session, visible notification and stop. Respect secure windows and avoid collecting sensitive content. Verify transport and account isolation.
- [ ] Separate distribution signing and signed update metadata, APK signature continuity, user-confirmed Android OTA installation; no silent installs or bypass.
- [ ] Review PR, merge after checks, deploy gateway, test end-to-end on enrolled Android device. No production release until validated.

## Latest verification (c47d58b)
- Local Java 17 / SDK 35 / Gradle 8.9 offline assembleDebug and lintDebug passed, despite a transient Kotlin daemon startup error.
- Go test -race ./... and go vet ./... passed, including graceful disconnect authorization test.
- APK Signature Scheme v2 verified, 856926 bytes, SHA-256 92259dd96e439b74f4fbef308dba2faf1fc19ad1f015ee5b6ca2d9671d0d6fa9. Copied to Mac Downloads/Nabu-Android-Commander-0.1.0-c47d58b-debug.apk.
- ADB device list empty; no runtime verification, merge, deployment or production release in this iteration. New commits remain in PR #11.

## Known blockers
GitHub Actions job failed before starting: account locked due to billing issue (run 50031892569). Do not alter billing. Local Mac has SDK 35, Java 17 at /opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home, and verified Gradle 8.9 distribution at /tmp/nabu-gradle.p1UQvf/gradle-8.9/bin/gradle (temporary path, rediscover if missing). Worktree /tmp/nabu-android-qa.kaZ6Xy/repo is temporary. Latest local build and lint succeeded despite earlier daemon warnings; use offline Gradle where possible. Device status and Tasker compatibility require actual phone tests. Release key provisioning and production deployment not verified.

## Next concrete step
Implement a scoped AutoInput integration through user-authored Tasker profiles, then a correlated result protocol; keep per-action local approval and do not claim task completion from dispatch. Separately design consent-bound MediaProjection transport and signed APK OTA. Verify foreground service and document picker on an actual Android device when available.

## Handoff rules
Record last verified revision, tests run and outputs, files changed, next highest-priority action, unresolved blockers. Keep changes compatible with main and Nabu Pilot. Do not claim tests or releases that were not verified. Only user-authorized, transparent local actions; never broaden access silently.
