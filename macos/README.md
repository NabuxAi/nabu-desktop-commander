# Native macOS companion (source preview)
Requires macOS 13+, Xcode command-line tools, and Go 1.25 or later. The connection view checks the hosted Nabu gateway. Build with `bash macos/build.sh`, then open the app bundle in macos/dist. For distribution use a stable Developer ID identity and notarize the bundle; default ad-hoc signing is local testing only. The bundle identifier is com.nabuxai.commander.mac.

The SwiftUI app offers Setup, Connection, Settings, and a menu-bar item. Enable desktop or voice setup to see the relevant permission rows. Each row uses Apple's permission status APIs; Continue requires the selected permissions and a user-selected project folder. Screen Recording and Accessibility status can require quitting and reopening after changes. The workspace selection is only a preview selection, not a sandbox or agent-policy update; it is not persisted. Login item registration is optional and may require system approval.

This is a permissions and connection companion, not an implemented screen streaming, input injection, or voice recording engine. It does not grant itself permissions or modify TCC. The hosted connection uses NabuAuth. The device must be linked before the agent starts a session. Full Disk Access, global keyboard monitoring and blanket Apple Events access are not requested. No background recording or input control.


## Build from a source archive

With macOS 13 or later, Xcode command line tools, Go 1.25+ and Python 3.10–3.13 installed, open `Build-Mac.command` in the extracted repository root. The script runs Go and offline Python checks and builds the Swift app and the complete Pilot package in a new Downloads folder. It checks local code signatures and writes SHA256SUMS for the ZIP. The preview is signed locally for development only. This does not produce a notarized release.

The builder does not modify installed apps, the login agent or device permissions. Check the connection in the preview. To use the updated Pilot panel, quit any old Pilot after saving work, extract the new Pilot ZIP and run `Pilot/Install-Mac.command`. If another agent is connected, finish its pending requests before changing sessions. An old gateway can leave the system check status unknown. Deploy the gateway from the reviewed source to enable that status.
