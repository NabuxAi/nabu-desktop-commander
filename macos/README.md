# Native macOS companion (source preview)
Requires macOS 13+, Xcode command-line tools, and Go 1.25 or later. The connection view checks the hosted Nabu gateway. Build with `bash macos/build.sh`, then open the app bundle in macos/dist. For distribution use a stable Developer ID identity and notarize the bundle; default ad-hoc signing is local testing only. The bundle identifier is com.nabuxai.commander.mac.

## Studio and reconnect

A linked, offline device can reconnect with the saved enrollment. If an SSH alias is missing, Commander omits SSH and deployment. Use **Connect without extras** to clear the optional selections. **Studio for this connection** is a separate, temporary grant. The menu bar has a stop control. No setting is inherited by a later session.

**Test on lock** checks the packaged MCP server and its handling of a new note. **Create .blend sample** uses an installed Blender. **Choose stdio…** or the MCP URL field selects one trusted peer. The hosted chat tools require a gateway rollout. [Studio setup and tests](../docs/STUDIO.md)

## Background Tasks

Open **Background Tasks** in the sidebar or the Nabu menu in the menu bar. These jobs run in the Mac app, independently of the selected cloud profile. You can switch pages, close the window or lock your screen with Control–Command–Q. Leave Nabu running in the menu bar. You can use this feature offline, without a separate script or screen and keyboard permissions.

### Check a batch of files

1. Choose **Choose files…**, select the local files and press **Start checking**. Files are read in 1 MiB chunks. Originals stay untouched.
2. The progress bar shows completed files and the part of the current file already processed. **Pause** ends the active read. **Resume** checks the metadata of completed files and restarts any unfinished or modified file from its beginning. A file removed or changed during a read is reported as unavailable. The remaining files still run.
3. Choose **Show report** to reveal the JSON results in Finder. Each entry includes the path and either a byte size and SHA-256 checksum or an error. **Check again** reuses a result when the file identity, timestamps and size match. **Clear results** removes the saved selection and report. Choose a new batch afterward.

Nabu saves paths, metadata, checksums and progress in a private folder at `~/Library/Application Support/NabuCommander/Background`. This folder is shared by the app's local profiles under the same Mac account. The app does not send the batch to the gateway. It skips symbolic links, folders and special files. After quitting, restarting or losing power, relaunch the app and choose **Resume**. The app only opens the selected documents again after you ask.

### Keep a Terminal job running

Start your job in Terminal. In Activity Monitor, find its process ID (PID). Enter the PID in **Terminal task** and click **Keep awake**. Leave that Terminal session open. Nabu watches for the process to exit and then releases its request to prevent idle sleep. **Stop watching** releases the request immediately and leaves the process running. Nabu does not issue shell commands, read output or relaunch processes through this feature.

Active tasks can increase battery use. Closing the lid, choosing Sleep, logging out and shutting down can still interrupt local processing. File checks continue when the Mac wakes if the app is still running. Screen preview, mouse and keyboard control end when the Mac locks.

### Verify progress during a lock

Select **Start lock test**, wait for the first result and press Control–Command–Q. Unlock after at least 15 seconds. The test reads and verifies a temporary 1 MiB file about once a second for 120 checks. Inspect the total and the number of checks while locked. A zero count means a locked interval was not confirmed. The test leaves your saved batch intact. Only counters and status remain in `lock-test.json`. To start this test from Terminal with Nabu closed, use the following command.

```sh
open "/Applications/Nabu Desktop Commander.app" --args --background-lock-test
```

For a repeatable native test of interruption, recovery, file changes, errors, the process watcher and test cancellation, run these commands from the source directory.

```sh
out="$(mktemp -d)" &&
xcrun swiftc -swift-version 5 -parse-as-library macos/BackgroundFiles.swift macos/BackgroundTasks.swift tests/MacBackgroundTests.swift -o "$out/Check" &&
"$out/Check"
```

## Local control

Open **Local control…** in the sidebar or menu bar and choose **Start local control** on the Mac. The installed app needs screen recording and Accessibility access. macOS may request these separately after a local build changes.

- Switch to a regular app using ⌘Tab. The floating preview leaves your keyboard focused in that app. Choose a display, then **Move** or **Click** and pick a point in the preview. Move the panel aside if it covers the target.
- The preview stays on this Mac. Clicks are limited to the unobscured foreground window. Lock screens, protected system interfaces and the Nabu app itself are outside the panel's scope.
- **Stop** or close the panel to end the session. No countdown runs. Locking, sleeping, changing the display setup, switching users, hiding the app or quitting ends it. It never resumes automatically.
- This approval is local to the GUI. It grants no access to a remote assistant, shell, network client or MCP connection. The separate terminal console still requests review for each action.

### Work across documents

1. Copy text, including multiple lines, and switch to the editor with ⌘Tab. Click the insertion point or select the text to replace.
2. Choose **Paste text** on the floating panel. Nabu reads the Mac clipboard for this action only. It sends plain text to the active selection without opening the file or replacing the whole document. The panel does not impose a character count, file size, folder or file extension filter.
3. Switch documents and repeat. A change to the active window, editor, selection or clipboard during the operation cancels the insertion. Nabu leaves saving and undo to the editor.

The editor must expose a writable selection to macOS Accessibility. If it does not, use the editor’s own ⌘V command. Password fields, protected system windows and read-only content are outside the editing feature. The receiving app may have its own limits. This local action never grants a remote client access to documents or clipboard data.

### Restart after a permission change

If macOS cannot finish **Quit & Reopen**, finish active requests and dismiss any open Nabu dialogs. Double-click [Restart-Nabu.command](../Restart-Nabu.command) in the source folder or run `bash Restart-Nabu.command` there. It verifies the app in `/Applications`, asks that copy to quit, and checks that a new process finished launching. A force quit needs separate confirmation. The helper leaves profiles, privacy settings and other apps alone. Start any new control session yourself.

In **Permissions**, click **Check again**. Check **Screen sharing** and **Mouse and keyboard control** separately. A microphone grant is optional for this panel.

An older, locally signed build can leave a permission entry that no longer matches the installed app's signature. If this happens, use **Review → Open settings and Finder** for the affected permission. In System Settings, remove only the stale Nabu entry and add the installed copy from Finder. Confirm your choice on the Mac. On macOS 27.3 the control pane is **System & App Protection Override**. See [Apple's guide to choosing apps and reviewing access](https://support.apple.com/en-us/149699).

### Check a click after a build

With the main display free for TextEdit, use this interactive check from the repository root on a Mac. It opens a new text fixture, checks rejection of a revoked action and sends one real click inside the fixture. It reports success only when the caret moves and the document text remains intact.

```sh
out="$(mktemp -d)" &&
xcrun swiftc -swift-version 5 -parse-as-library macos/MacClick.swift tests/MacClickCheck.swift -o "$out/MacClickCheck" &&
"$out/MacClickCheck"
```

### Check document insertion after a build

Run this interactive test on an unlocked Mac with TextEdit available. It creates two private temporary documents, one plain text and one RTF, and replaces only a known selection with multiline Persian text. It also checks that a revoked operation and a moved selection cannot write. Close the two test windows after inspection.

```sh
out="$(mktemp -d)" &&
xcrun swiftc -swift-version 5 -parse-as-library macos/DocumentInput.swift tests/MacDocumentCheck.swift -o "$out/MacDocumentCheck" &&
"$out/MacDocumentCheck"
```

## Upgrade a local Mac app

If **Software updates** shows HTTP 404, the stable channel has no signed manifest at the expected URL. The app has not compared versions yet. Reinstalling the same version or changing privacy permissions cannot supply the missing file.

**For Developer ID installations**, keep the installed app and use a verified update from the same publisher. The source upgrader refuses to replace a Developer ID app with an ad-hoc build. See [signed updates](../docs/SIGNED_UPDATES.md) for channel checks.

**For a locally built app**, use these steps to move from 0.6.12 or an older compatible build to 0.6.13. You need macOS 13+, Xcode command line tools, Go 1.25+ and Python 3.10–3.15. Use your regular Mac account. The source upgrade checks both slices of an existing universal CLI and builds for this Mac. It runs a two-transport Studio test in a temporary folder before asking to replace the app.

1. Review and extract the [Commander source](https://github.com/NabuxAi/nabu-desktop-commander) in a new directory. Check that the launcher and builder both specify 0.6.13. Only run code you trust.
2. Finish active requests. Keep exactly one copy in `/Applications` or `~/Applications`. Quit any other copies, including a copy running from a disk image.
3. Double-click `Upgrade-Mac.command` or run the following command from the extracted folder.

```sh
bash Upgrade-Mac.command
```

4. Review the displayed version and destination. Choose **Upgrade and reopen** to quit the exact running app normally, retain a backup and launch the new app. Cancel leaves the current installation in place. If macOS refuses to quit, close Commander and retry.
5. Check **0.6.13** in the sidebar. Open **Connection** and verify the installed path, active profile and agent version. Reconnect the app if needed. macOS may ask you to review permissions again after a new local signature.

### Local commands for one connection

In **Connection**, disconnect the existing agent before changing **Local commands for this connection**. Keep **Use saved profile** for the existing policy. **System checks only** limits the local agent to uptime, disk use and process names with CPU and memory use. **Disable execution** turns off these checks and ordinary local command execution. SSH and Studio have separate switches. Reconnect, select **Check connection** and look for **system checks on** or **system checks off**. The override ends on disconnect or if the app exits. It never changes the saved profile.

A client needs the matching diagnostic operation to request these checks. A connector with only web, search, app and folder actions cannot run a terminal or sign a release. Run [mobile publishing](../docs/MOBILE_PUBLISHING.md) locally with the publisher account.

### Enable automatic updates during upgrade

In step 3, run `bash Upgrade-Auto-Mac.command` instead. Run it from the complete source checkout with your existing app in `/Applications`.

- If there is no existing verification key, select **Use local publisher** only if you plan to sign future releases with this Mac's Keychain. The key stays on this Mac. An existing pinned key is preserved.
- Choose **Upgrade and enable updates**. Check **Settings → Software updates → Install verified updates automatically when idle** after relaunch. Turn this off at any time to pause.
- Leave Commander running in the background. It checks after about 15 seconds and every hour thereafter. The app waits for sessions and tasks to finish before an automatic installation. Unsigned source previews still need a manual upgrade. See [signed delivery](../docs/SIGNED_UPDATES.md#automatic-installation-on-mac).

### Recovery

If the original 0.6.12 installer stopped after 30 seconds running `go tool nm`, the installed app has not been replaced. Use the [corrected source installer](https://github.com/NabuxAi/nabu-desktop-commander/releases/tag/mac-v0.6.12-upgrade.1) or pull the latest `main` in the checkout and rerun the same launcher. The corrected reader checks both architectures directly from the Mach-O file. There is no need to delete your app, profile or Keychain entry.

The standard `Upgrade-Mac.command` installer verifies the existing bundle, keeps its public update key or manual mode, and builds from the source you reviewed. It does not access private signing keys or change profiles, login agents, Pilot or permission settings. It checks signatures and the offline CLI status before and after an atomic exchange. A failed launch or probe restores the previous app if the target has stopped and both copies are still identifiable. If recovery cannot proceed safely, quit Commander and review the backup before doing anything else. The terminal and `~/Downloads/Nabu-Mac-0.6.13.*/build.log` record its exact path. In Finder, use **Go → Go to Folder** to reach the hidden backup directory.

The existing app must belong to your user and its Applications directory must be writable. The updater stops on duplicate copies, symbolic links, unknown signing identities, unavailable public key metadata or a version that is already current. Do not use sudo. A local upgrade leaves the public release channel unchanged. Until the publisher supplies a matching signed release, Settings can still show **Waiting for a signed release**.

## Built-in offline console

Choose **Offline console** in the sidebar or menu bar to open the local menu in Terminal. The app includes the console and its review helper. No separate Nabu Offline install, account, or tunnel is required. Use **s** for status, **1–6** for fixed diagnostics, **7** for a preview, **8–10** for pointer movement, one line of text or a click, **11** for multiline clipboard text, and **q** to quit. The menu remains open until you quit. Each action has its own review and expiry. Other clients receive no access. The main window can still check cloud connection status independently.

## First launch and permissions

On the first foreground launch from Applications, Permissions shows three independent rows. **Include in setup** starts checked for all three. macOS confirms each grant separately. A green check reflects the current system status. A grant from System Settings also reselects that row. Unchecking a pending row defers that step and leaves it visible. To revoke a grant, use System Settings.

Commander asks for missing permissions one at a time. The microphone prompt comes first if macOS has no recorded decision. Control comes next. Screen access comes last because macOS may require reopening the app. Return to Commander after each prompt. If macOS still shows a limited grant, keep the limits you chose and skip the pending step if needed. **Finish later** stops the automatic prompts. Use **Review** to return to any row. A relaunch resumes any remaining automatic requests without replaying earlier ones.

- **Mouse and keyboard control** opens Privacy & Security → System & App Protection Override on macOS 27.3 and newer. Earlier systems use Accessibility. Apple's [release notes](https://support.apple.com/en-us/148830) explain the name change. If offered, use [Choose Apps and Ask First](https://support.apple.com/en-us/149699) for the apps you need. Screen viewing and microphone access are separate.
- **Screen sharing** opens Screen & System Audio Recording or Screen Recording. If the app is missing, drag the installed copy from Finder or use the add button.
- **Microphone** uses the native macOS prompt. Review a previous denial under Privacy & Security → Microphone. Pilot may ask separately.

You can open Connection independently. **Continue** checks the selected permissions and a project folder. Choosing a folder alone does not enable remote navigation. In **Connection**, enable **Allow Finder to open this folder and its subfolders for this connection** and start a new connection. Use `folder .` for the chosen directory or `folder Reports` for an existing child. The grant ends on disconnect. It never changes the persistent profile or enables reading and writing files. Check the app path, selected profile, reported agent version and Finder state before sending a request. Login item registration is optional and may require system approval.

Screen preview and document input run locally in the foreground. It does not grant itself permissions or modify TCC. The hosted connection uses NabuAuth. The device must be linked before the agent starts a session. Full Disk Access, global keyboard monitoring and blanket Apple Events access are not requested. No background recording or input control.


## Build from a source archive

With macOS 13 or later, Xcode command line tools, Go 1.25+ and Python 3.10–3.13 installed, open `Build-Mac.command` in the extracted repository root. The script runs Go and offline Python checks and builds the Swift app and the complete Pilot package in a new Downloads folder. It checks local code signatures and writes SHA256SUMS for the ZIP. The preview is signed locally for development only. This does not produce a notarized release.

For a first install, drag the app into Applications and click **Open installed copy**. The builder checks the copy against the local build. If it finds an existing installation, it saves the disk image without opening it. Use the [local upgrade procedure](#upgrade-a-local-mac-app) for subsequent builds. An older gateway can leave diagnostic status unknown.

## 0.6.13 Mac publisher build

Only the release owner should double-click `Start-Nabu-0.6.13.command`. Its first line must say `Nabu Desktop Commander 0.6.13 | OTA publisher`. The earlier `Build-Signed-Mac.command` entry point still works in this directory. The launcher asks before creating or reusing a dedicated Ed25519 key in the login Keychain. It records only the public key in `~/Library/Application Support/NabuCommander/Publisher/mac-ota-public.txt`. Keep this Keychain item for future builds. If a previous public pin exists, a missing or mismatched key stops signing. An existing CI signing key is independent. If the project already uses another signing key, use that established release workflow instead. A locally generated key cannot sign updates for clients pinned to another key.

The local publisher tests the code, binds the public key to the native app and verifies the signed manifest with the packaged Go executable. It checks the extracted app signature and version before moving the ZIP and `ota-manifest.json` into `Signed-Mac` beside the DMG. The owner build targets this Mac's architecture. For a build with both `SIGN_IDENTITY` (Developer ID Application) and `NOTARY_PROFILE` (an existing notarytool Keychain profile) configured, the launcher submits the app to Apple and requires acceptance and staple verification before signing the archive. Without these settings, the app is signed ad hoc for local testing. No private key goes into the ZIP, DMG or repository.

This launcher does not publish to GitHub. Never replace the six-target release manifest with a single-Mac test manifest. The stable updater requires a newer release at the official GitHub location signed by the same key. A keyless build must be replaced manually once. For the first installation, drag the app to Applications and select **Open installed copy**.

## If a build stops

The first lines of `build.log` identify the source directory, version and build mode. A new directory is used for every run. The builder resolves macOS temporary directory aliases before testing. It never disables Chrome's private directory checks.

The core build requires the Go and connection checks, package validation, the application signature and matching executable and app versions. A separate Pilot stage tests the native protocol, rebuilds the ZIP and checks the packaged host in a temporary home. It registers no browser and opens no tabs. A failure in that stage withholds the Pilot ZIP and the signed OTA archive. A local build may still offer the verified Commander DMG. The terminal reports incomplete status with exit code 2 and records details in `pilot-checks.log`. Distribution builds and CI stop on any such failure.

## Local preview and updates

Local builds without a release verification key show **Manual updates only** and skip background update checks. For a preview, build the newer source and drag the app to Applications. For automatic updates, first install a build with the project's pinned release public key. Updates require a newer signed stable release with an OTA manifest. A source ZIP or a prerelease alone cannot update a running app.

Maintainers can export the project's trusted base64 Ed25519 public key as `OTA_PUBLIC_KEY` in the build environment. The builder passes it to the Go verifier and enables the corresponding Swift controls. Leave it unset for a manual preview. Never supply a private key or a signing seed to the Mac builder.

Run `Build-Mac.command` from the extracted source. It runs the connection and packaging checks and creates a disk image under `Downloads/Nabu-Mac-0.6.13.*`. The verified Pilot ZIP and checksum are in the adjacent `Pilot` subfolder. The image uses the illustrated installer when dmgbuild and Pillow are available. An offline build uses the macOS disk image utility. Use the disk image for a first installation. It leaves login items unchanged.

- **Connection** shows the matching agent, PID and executable path. Finish any active requests, then choose **Disconnect previous session**. The controller rechecks the selected device profile, user, executable and process start time. For a matching user login agent it unloads only the running job. For a matching foreground agent it sends an interrupt. It prefers PowerShell 7 when present and otherwise uses native macOS commands. It does not remove the login configuration. A login agent can return at the next sign-in. If the source is ambiguous the disconnect button remains unavailable.
- After the previous heartbeat expires, choose **Start connection here** to reuse the same local enrollment. The previous agent's permissions are unchanged. Optional SSH remains a separately reviewed feature.
- **Permissions** displays the running app’s path. **Open settings and Finder** shows the installed copy alongside the relevant pane. **Check again** reads the status directly from macOS.
- **Connection → Set up Chrome Pilot** takes the complete Pilot ZIP produced on this Mac, with SHA256SUMS beside it. The checksum detects package damage and does not authenticate the publisher. Use only a trusted local build. First installation requires an internet connection. The helper checks the native message handshake in an isolated temporary home and verifies the single extension origin. In Chrome, open `chrome://extensions`, enable Developer mode and choose **Load unpacked** for the highlighted Chrome folder, or reload the existing extension if it is installed from that same directory. Review **Verify** in Chrome when a new device needs linking. The helper does not share any tabs or approve a device on your behalf.
