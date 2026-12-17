# Nabu Android Commander — Tasker preview

Native Kotlin companion for Android 8+. Uses existing Commander device registration, NabuAuth browser verification, authenticated HTTPS polling, and the device's local Tasker command allowlist. No root, ADB, accessibility service, screen recording, SMS, contact, microphone or location permission in this build.

## Build
Install JDK 17, Android SDK platform 35 and Gradle 8.9. Run `gradle -p android :app:assembleDebug` from repository root. Debug APK is for development only. The project is not yet Play Store approved and has no production APK signing configuration.

## First connection
1. Install Tasker and Commander. In Tasker create a Command event profile with an exact command such as `nabu_open_browser` and attach a harmless task (e.g. show a Flash message). Do not use wildcard handlers for remote commands.
2. Grant Commander the Tasker command permission on the phone; allow the integration in Tasker as required. Enter `open_browser` in approved aliases.
3. Tap Link account in browser and verify the intended NabuAuth account. Return to Commander and tap Connect. Allow connection notifications. The explicitly started service stays connected with a persistent notification; open Commander to approve each request.
4. In the workspace select the Android device, type `tasker open_browser`, then approve the specific request on the phone. The returned status means handed off to Tasker, not independently verified task completion.

MCP control needs the existing explicit subject-to-device grant, the `commander:control` OAuth scope and `allow_android:true` in the grant. The device must belong to the authenticated subject. The tool is `android_tasker_run` with `device_id` and `task`. Existing read-only grants do not gain control. Free quota is enforced; subscription-aware MCP submission is not yet implemented.

The connection service can receive a pending request while the Activity is not visible. It cannot execute it: the user must open Commander, unlock the phone and approve within 45 seconds. Disconnect from the app or notification. The authenticated graceful-disconnect endpoint clears presence; if unreachable, the gateway's 45-second heartbeat expiry is the fallback. It does not execute commands on a locked phone or expose arbitrary remote Tasker arguments. Requests expire after two minutes and approval after 45 seconds. Tasker may move another app to the foreground; in that case a result can remain unknown, and must not be automatically retried. Account profiles have separate enrollment credentials and can only switch while idle. AutoInput, MediaProjection, result callbacks, signed APK releases and OTA remain future work. Android 15 dataSync foreground service time limits apply; there is no automatic boot or silent restart. Android's restrictions on background activity starts and distribution policy require separate validation.

References: https://tasker.joaoapps.com/commandsystem.html and https://developer.android.com/guide/components/activities/secure-bal

## Native phone actions (optional, no Tasker required)
Enable the battery and media controls checkbox. The native action list includes battery_status, media_volume_up, media_volume_down, media_mute and media_unmute. Each request requires local approval on the unlocked phone. In the panel type android battery_status, or call MCP android_action with device_id and action. Results report battery/charging or actual media volume and mute state; ringer and alarms are not changed. Tasker callbacks still do not independently verify task completion. The integration requests visibility only for the Tasker package; the explicit package query must be tested against the installed Tasker version.

## Scoped local files
Choose a single document using Android's system picker. The app displays the document name and size, then can open the system share sheet after an explicit local confirmation. No broad storage permission, directory scanning, background upload, or remote file transfer is implemented. Selected documents are not persisted and are cleared on profile change.
