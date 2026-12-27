# Pilot 0.7.0-beta.14

Install the full Windows x64 or macOS package. The runtime and desktop agent changed. A beta 11 application patch cannot deliver these changes. Quit any older Pilot, extract the package and start Upgrade-Windows.cmd or Install-Mac.command. The initial setup can require internet access for Python and dependencies.

## Hands-free use

1. Open Permissions from the main panel, the indicator menu or the tray. Select a bundled TinyASR language. Choose a local music folder when needed. Approve microphone access in the operating system.
2. Enable **YOLO+ · Hands-free until Stop**. Optionally select **Listen whenever Pilot opens**, then **Save & listen**. A visible listening indicator stays on. Nearby voices can give commands. This setting remembers your choice for later sessions.
3. Try “Nabu, dim screen”, “Nabu, mute”, “Nabu, volume 40” or “Nabu, list songs”. Use “Nabu, option two” for one of up to five matches. Say “Nabu, stop listening” to stop the microphone and cancel opening automatically. To turn the preference off, choose Stop in Permissions.
4. Local speech, dimming, music playback and volume commands need no Cloud connection after setup. Update checks and optional online features can still contact their services. Display dimming uses a click-through overlay, limited to 20–100%. Playback supports files in the local music folder. The separate ten-minute control remains available on the indicator. Neither mode grants terminal or remote input access.

در «مجوزها» فارسی را انتخاب کن و حالت بدون دست را فعال کن. «نابو نور کمتر»، «نابو قطع صدا»، «نابو کاهش صدا»، «نابو فهرست آهنگ‌ها» و «نابو گزینه دو» را امتحان کن. اگر گفتار خطا داشت، توقف را با Esc یا دکمهٔ توقف انجام بده.

## Network scope

The server, agent and local Pilot must all support the media operation. Deploy the matching reviewed gateway and refresh the connected app tool schema before trying to use this feature from ChatGPT. The current public app may expose only navigation. An existing online agent is never replaced silently. Change sessions locally and use **Permissions → Manage cloud permissions → Media** on a linked device. Confirm the new grant for that panel session. Disconnect the panel to revoke. The user's named app, folder, drawing and navigation grants are independent.

The new desktop_action operation is media. Require media in both the schema and the current device's desktop_actions. Paths accepted are dim, bright, reset, brightness 20..100, mute, unmute, volume 0..80, pause, resume, stop_music and play TITLE. Titles are limited to 80 characters and cannot include URLs or filesystem separators. Only a single unambiguous local match plays automatically. The acknowledgement reports acceptance by the local panel, not proof of audible playback. This does not change exec_enabled, grant a microphone to remote clients or expose a raw command endpoint.

## Browser builds and validation

Run python scripts/package-browsers.py dist to produce the three unpacked ZIPs. Chrome retains its existing key. Pilot provides a button to open the installed Chrome folder. Firefox and Safari offer separate keyboard-accessible tab controls without native messaging. See chrome/portable/README.md for temporary installation.

Run python -m unittest from ink with the UI dependencies, go test -race ./... from src and node chrome/test.mjs. The upgrade workflow uses a disposable beta 15 fixture built from the same checkout. It checks installation, startup and rollback. It does not publish an update.
