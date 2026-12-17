# Android Commander continuation checklist

Use this file as the durable handoff for subsequent development runs. Inspect current main and PR #11 (or its successor) before editing; update this checklist with actual commit and test evidence. Never treat a source commit as a deployed feature.

## Current source (PR #11)
- [x] Kotlin companion, API 26+, compile/target 35; local NabuAuth browser pairing and independent device credentials.
- [x] Foreground activity polling, authenticated HTTPS, server heartbeat and queue.
- [x] Approved Tasker command aliases; explicit confirmation on unlocked phone, no arbitrary remote arguments.
- [x] Native battery/charging and media volume up/down/mute/unmute, per-request local confirmation and result readback.
- [x] Workspace input and OAuth-scoped Android MCP tools; account ownership, explicit grants, quota and allowlist checks.
- [x] Up to 10 local account profiles in Android UI, separate enrollment preferences and idle-only switching. Each profile independently verified in browser. Source only; retest.
- [x] Debug APK build workflow in repository.
- [ ] Verify current Go test -race and vet after latest commits; earlier baseline passed.
- [ ] Clean rebuild latest Android APK and lint using Gradle 8.9 and Java 17; inspect actual signed debug APK and test on emulator/phone. A previous debug APK was found on Mac but its exact source revision was not confirmed.
- [ ] Tasker physical-device command handoff smoke test and authenticated, correlated task completion reporting (no fake success).
- [ ] User-started foreground service with persistent notification, explicit stop, no boot autorun, no remote execution while locked or without local approval; account switch must stop previous service. Test Android version-specific service restrictions.
- [ ] Scoped file access via Storage Access Framework; explicit user selection and review of any transfer. No broad storage or sensitive data collection.
- [ ] AutoInput integration through user-authored allowlisted Tasker tasks. Test simple permitted UI actions only. No password/OTP capture, hidden control, permission bypass or unattended cross-app accessibility execution.
- [ ] Screen sharing via Android MediaProjection, explicit OS consent per session, visible notification and stop. Respect secure windows and avoid collecting sensitive content. Verify transport and account isolation.
- [ ] Separate distribution signing and signed update metadata, APK signature continuity, user-confirmed Android OTA installation; no silent installs or bypass.
- [ ] Review PR, merge after checks, deploy gateway, test end-to-end on enrolled Android device. No production release until validated.

## Known blockers
GitHub Actions job failed before starting: account locked due to billing issue (run 50031892569). Do not alter billing. Local Mac has SDK 35, Java 17 at /opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home, and verified Gradle 8.9 distribution at /tmp/nabu-gradle.p1UQvf/gradle-8.9/bin/gradle (temporary path, rediscover if missing). Worktree /tmp/nabu-android-qa.kaZ6Xy/repo is temporary. Earlier Gradle daemon logs showed failures; inspect latest output rather than assuming success. Device status and Tasker compatibility require actual phone tests. Release key provisioning and production deployment not verified.

## Handoff rules
Record last verified revision, tests run and outputs, files changed, next highest-priority action, unresolved blockers. Keep changes compatible with main and Nabu Pilot. Do not claim tests or releases that were not verified. Only user-authorized, transparent local actions; never broaden access silently.
