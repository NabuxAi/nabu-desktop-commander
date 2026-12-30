# Nabu Commander for iPhone and iPad

Build 706 · 0.7.0 beta 6 · iOS and iPadOS 16+

Open **NabuMobileCommander.xcodeproj** on a Mac with Xcode. The shared scheme, app icon, Swift sources and Pilot board are included. Select an installed simulator and press Command–R. For a real phone, choose your team in Signing & Capabilities, use a bundle identifier registered to your team and select the phone as the run destination. See [Apple device setup](https://developer.apple.com/documentation/xcode/running-your-app-on-simulated-or-physical-devices).

To run a launch check, double-click **Test-iPhone.command** on a Mac with Xcode, Python 3 and an iPhone simulator already configured. It builds the included project for a temporary iPhone, checks the bundled Pilot board, starts the app and captures a screenshot under Downloads. It removes only the simulator it creates. It does not upload a build or need a publisher account.

## Account and requests

Use **Link via NabuAuth** and verify the device in the browser. Returning to the app checks the account. If needed tap **Check connection**, then **Allow foreground requests**. Connected means the gateway accepted a heartbeat. You can check the phone's status from your workspace. Incoming requests require a local decision. Only exact Shortcut names saved in the app are advertised. File sharing requires a system picker and another confirmation. Entering the background disconnects this session. Re-enable foreground requests on return.

Pilot works on a blank board or a selected image. Use keyboard dictation for Persian text. Export through the system share sheet.

## Signing and TestFlight

For a new build number and App Store review, follow the [mobile publishing guide](../docs/MOBILE_PUBLISHING.md#app-store-connect) in the full repository.

Use [Xcode 26+ with the iOS 26 SDK or newer](https://developer.apple.com/support/upcoming-requirements/requirement-20260428a/). Sign in to the publisher account in Xcode, check the registered bundle ID and ensure an app record exists before upload. The default is `com.nabuxai.commander.ios`. If the record uses a different ID, set `NABU_IOS_BUNDLE_ID` in your shell. The launcher asks for your ten-character Apple Team ID. Set `NABU_APPLE_TEAM_ID` locally to supply it without a prompt. Keep signing identities in Xcode. Never paste private keys or account passwords into the repository.

| Command from this directory | Action |
| --- | --- |
| `bash Publish-TestFlight.command --simulator` | Compile the simulator target without signing |
| `bash Publish-TestFlight.command --archive` | Sign, validate and open a local archive without uploading |
| `bash Publish-TestFlight.command --upload` | Sign and upload the build to App Store Connect |

Double-clicking **Publish-TestFlight.command** runs the upload path. The launcher validates the archived app's signature, bundle ID and team first. It does not change the build number. If 706 already exists for version 0.7.0, increment the build number in Xcode and project.yml before another upload. Uploading a build does not assign testers or publish to the App Store. Check processing and any required information in [App Store Connect](https://appstoreconnect.apple.com/apps). See [Apple upload requirements](https://developer.apple.com/help/app-store-connect/manage-builds/upload-builds/).

For development, `project.yml` remains available to regenerate the project with XcodeGen. Run `python3 scripts/sync-pilot.py` at the repository root to refresh the board.
