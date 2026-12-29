// Standalone local installer helper. The build controller has verified both
// copies before asking the user to quit the exact running installation.
import AppKit
import Foundation

func stop(_ message: String) -> Never {
    FileHandle.standardError.write(Data((message + "\n").utf8))
    exit(1)
}

let args = CommandLine.arguments
guard args.count >= 3 else { stop("Missing application path.") }
let identifier = "com.nabuxai.commander.mac"
let target = URL(fileURLWithPath: args[2], isDirectory: true).standardizedFileURL
let executable = target.appendingPathComponent("Contents/MacOS/NabuCommander")

func current() -> NSRunningApplication? {
    let apps = NSRunningApplication.runningApplications(withBundleIdentifier: identifier)
        .filter { !$0.isTerminated }
    guard !apps.isEmpty else { return nil }
    guard apps.count == 1, let app = apps.first,
          app.bundleURL?.standardizedFileURL.path == target.path,
          app.executableURL?.standardizedFileURL.path == executable.path else {
        stop("A different copy is open. Quit it before upgrading this copy.")
    }
    return app
}

func waitUntil(_ condition: () -> Bool) -> Bool {
    let deadline = Date().addingTimeInterval(15)
    while Date() < deadline {
        if condition() { return true }
        RunLoop.current.run(until: Date().addingTimeInterval(0.2))
    }
    return false
}

switch args[1] {
case "review":
    guard args.count == 5 || (args.count == 6 && args.last == "auto") else { stop("Missing version information.") }
    let before = current()
    let application = NSApplication.shared
    application.setActivationPolicy(.accessory)
    application.activate(ignoringOtherApps: true)
    let dialog = NSAlert()
    dialog.messageText = "Upgrade Commander from \(args[3]) to \(args[4])?"
    dialog.informativeText = """
    \(target.path)

    This build is signed locally. Only proceed if you reviewed and trust its source.
    Finish active requests before continuing. Commander will quit, keep a backup, and reopen with the same profiles and release key settings.
    """
    if args.count == 6 {
        dialog.informativeText = """
        \(target.path)

        This local build keeps your profiles and a backup. It enables hourly checks for newer updates signed by your trusted publisher. Nabu installs them while idle. Turn off automatic updates in Settings at any time. Finish active work before continuing.
        """
    }
    dialog.addButton(withTitle: "Cancel")
    dialog.addButton(withTitle: args.count == 6 ? "Upgrade and enable updates" : "Upgrade and reopen")
    guard dialog.runModal() == .alertSecondButtonReturn else { exit(2) }
    if let running = current() {
        guard let original = before, running.processIdentifier == original.processIdentifier,
              !original.isTerminated, original.terminate(),
              waitUntil({ original.isTerminated && current() == nil }) else {
            stop("Commander could not quit normally. Close it and try again.")
        }
    }
case "idle":
    guard current() == nil else { stop("Commander is still running.") }
case "launch":
    guard current() == nil else { stop("Another Commander session opened during installation.") }
    do {
        var config: [NSWorkspace.LaunchConfigurationKey: Any] = [:]
        if args.count == 4 && args.last == "auto" { config[.arguments] = ["--enable-signed-updates"] }
        let launched = try NSWorkspace.shared.launchApplication(at: target, options: [], configuration: config)
        guard waitUntil({
            !launched.isTerminated && launched.isFinishedLaunching &&
                current()?.processIdentifier == launched.processIdentifier
        }) else { stop("Could not confirm the installed Commander window.") }
    } catch { stop(error.localizedDescription) }
default:
    stop("Unknown upgrade operation.")
}
