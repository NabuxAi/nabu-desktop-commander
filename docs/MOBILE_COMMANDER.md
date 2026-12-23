# Nabu Commander mobile and input preview

The same gateway can enroll Android and iOS companions using browser verification
with NabuAuth. The mobile apps use outbound HTTPS only and do not enable any
background listener or automatic execution. Each action is reviewed on the
phone; local allowlists and OS permissions are authoritative. Devices advertise
only their currently available actions in heartbeat data.

## Android

Build with JDK 17, Android SDK 35 and Gradle 8.9:
```sh
cd android
gradle assembleDebug
```
The debug APK is for local testing, not production distribution. The app supports
status, allowlisted app names, HTTP(S) URLs, media volume, and notifications
(with Android permission). For Tasker, install Tasker, enable its **Allow
External Access** preference, and save exact permitted task names in Commander.
A broadcast handoff is not proof that a Tasker task completed.

For tap/swipe/type, enable **Nabu touch control** manually in Android
Accessibility settings. Add the exact package to the app allowlist. A request
contains `package|x,y`, `package|x,y,x2,y2` (coordinates 0–1000 relative to the
visible target window), or `package|text`. After local approval the target app
opens and the action is attempted only if that package is foreground and the
device is unlocked. Password fields are rejected. Review and approve actions
only on a device you own or are authorized to administer. Do not distribute
this remote-control accessibility implementation on Google Play without
confirming compliance with the current accessibility policy.

No unattended remote access, bypass of OS permission prompts, continuous screen capture, shell, microphone/camera access or lock-screen control is implemented in this mobile preview. See the single-frame and file-sharing preview below.

## iOS

Generate the Xcode project with `cd ios && xcodegen generate`; build the scheme
NabuMobileCommander. Configure your Apple development team before installation
on a physical device. Enrollment credentials use a this-device-only Keychain
item. The app supports iOS status, opening HTTP(S) URLs, and running an exact
locally allowlisted Shortcut by Apple’s URL scheme. Each request needs local
approval; accepting a Shortcut launch does not verify its outcome. iOS cannot
provide arbitrary mouse/touch injection into third-party apps through these
public APIs; full screen control and background execution are not implemented.

## MCP

The existing `NABU_MCP_SUBJECT_GRANTS` requires an explicit
`allow_device_commands: true` in the subject's grant, the device ID in its
devices list, the same verified device owner, and the OAuth access scope
`commander:control`. Do not grant unrelated users access. The new tools are
`mobile_action`, `desktop_input` (existing locally approved macOS Pilot),
and `computer_action` (desktop normalized coordinates, keyboard and sound).
Use `device_status` to see actual capabilities and `request_result` to
retrieve actual completion reports. A queued request is not execution.

Examples of tool arguments:
```json
{"device_id":"ANDROID_ID","action":"volume","target":"40"}
{"device_id":"ANDROID_ID","action":"tasker_run","target":"My locally approved task"}
{"device_id":"ANDROID_ID","action":"tap","target":"com.example.app|500,400"}
{"device_id":"IOS_ID","action":"shortcut_run","target":"My approved shortcut"}
{"device_id":"DESKTOP_ID","action":{"action":"click","x":500,"y":400}}
{"device_id":"DESKTOP_ID","action":{"action":"set_mute"},"muted":true}
```

Desktop `allow_remote_input` and `allow_remote_audio` are independent,
default-false local agent config options. Restart the agent after explicitly
enabling them. Each computer action presents a local approval prompt.
macOS uses system permissions and osascript, and Windows its own input
functions. Linux asks with zenity or kdialog. On X11 it needs xdotool. On
Wayland it needs ydotool with its daemon ydotoold running, and wtype on wlroots
compositors for text outside ASCII. Sound needs pactl. Screen observation and
agentic Pilot are separate from this bounded command channel.

The new commands count against the existing free monthly quota. Paid plan
quota extension for this path is not wired yet. Mobile apps are foreground
previews, not signed store releases. They are not included in the desktop OTA
manifest.


## Foreground sessions, speech and file selection

Start the connection explicitly on the phone. While the app is foreground,
it checks for requests repeatedly; every action still requires local approval.
Leaving the app requests an authenticated offline transition; if the network
is unavailable the normal 45-second heartbeat timeout remains the fallback.
A disconnected mobile agent cannot renew its online status merely by polling.

The new `speak` action queues speech through the installed OS text-to-speech
engine. Voice and language availability depends on the phone. This is not a
remote microphone or a conversational voice agent. The `file_info` action
opens the system document picker after approval. The person chooses a file;
only its name, size and type are returned, not contents or a filesystem path.
No broad storage permission is requested.

```json
{"device_id":"PHONE_ID","action":"speak","target":"سلام"}
{"device_id":"PHONE_ID","action":"file_info"}
```

Continuous streaming, remote microphone input and large-file transfer are still not implemented.


## Temporary attachments and Android screenshot preview

`file_share` is available on both phones. The user selects one document with
the system picker and approves sharing again. A maximum of 512 KiB is accepted.
The server verifies the SHA-256 and stores document bytes in bounded temporary
memory for ten minutes; bytes are not included in persisted job history.
Filename, size, hash and request metadata remain in the job history. The linked
account can download through the authenticated workspace URL returned by
`request_result`. Restarting the server discards pending attachments.

`screen_snapshot` is Android-only. It uses a single MediaProjection session
with OS consent, a foreground notification and stop control. It captures one
frame, stops the projection, and displays the exact image for a second approval
before sending. It does not record microphone audio or create a live stream.
On iOS, a user can manually select a saved screenshot using `file_share`;
a ReplayKit broadcast extension is not yet implemented.

The new Mobile CI workflow builds debug APK and unsigned iOS simulator
artifacts. It does not configure production signing, App Store submission or OTA.
