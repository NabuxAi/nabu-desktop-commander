# Nabu Commander for iOS and iPadOS

**0.7.0 beta 3 · iOS 16+ · Xcode source** 

Open the Pilot board from the first section of the app. Draw on the blank board or select an image, dictate Persian text with the keyboard microphone and confirm it with the drawing button. The board is bundled locally. The system share sheet is the only export path. Dictation availability depends on the keyboard and OS.

On a Mac with Xcode and XcodeGen, in this directory run

```sh
xcodegen generate
xcodebuild -project NabuMobileCommander.xcodeproj -scheme NabuMobileCommander -sdk iphonesimulator -configuration Debug CODE_SIGNING_ALLOWED=NO build
open NabuMobileCommander.xcodeproj
```

For a physical device select your own signing team and registered bundle ID in Xcode. The source package contains no signing assets or IPA. Do not install a developer pairing profile for this app.

To connect, use **Link via NabuAuth** and approve the device in the browser. Return to the app and allow foreground requests. Review each request. Shortcut names must match the local list. The companion disconnects in the background. Keep the app foregrounded while accepting a request. Photo annotation stays within the board. Other applications are not covered by the canvas. No system-wide gesture simulation is implemented.

To update the HTML from the repository, run `python3 scripts/sync-pilot.py` from repository root and regenerate the project.
