// A foreground review window for a single local MCP call. No network or persistent grants.
import AppKit
import ApplicationServices
import Foundation

func finish(_ fields: [String: Any]) -> Never {
    if let data = try? JSONSerialization.data(withJSONObject: fields) {
        FileHandle.standardOutput.write(data)
    }
    exit(0)
}

func deny(_ reason: String) -> Never { finish(["ok": false, "problem": reason]) }

let offline = Array(CommandLine.arguments.dropFirst()) == ["--offline"]
let request: [String: Any] = {
    let bytes = FileHandle.standardInput.readDataToEndOfFile()
    guard bytes.count < 2_000_000,
          let body = try? JSONSerialization.jsonObject(with: bytes) as? [String: Any] else {
        deny("Invalid review request.")
    }
    return body
}()

func value(_ key: String) -> String { request[key] as? String ?? "" }

let app = NSApplication.shared
let trusted = AXIsProcessTrusted()
let canSee = CGPreflightScreenCaptureAccess()
let allowedApps: Set<String> = [
    "com.apple.TextEdit", "com.apple.iWork.Pages", "com.apple.iWork.Keynote",
    "com.apple.iWork.Numbers", "com.apple.Preview", "com.apple.Notes", "com.apple.freeform"
]

func review(_ title: String, _ detail: String, _ button: String, preview: NSImage? = nil) {
    let prompt = NSAlert()
    prompt.messageText = title
    prompt.informativeText = offline ? "Nabu Offline • Only on this Mac. Nothing is sent to an assistant. Expires in 25 seconds." : "Nabu Mac Assist • One request only. Deny if unexpected or if private details are visible. The request expires in 25 seconds."
    let reject = prompt.addButton(withTitle: "Deny")
    reject.keyEquivalent = "\r"
    prompt.addButton(withTitle: button)
    if let image = preview {
        let view = NSImageView(frame: NSRect(x: 0, y: 0, width: 580, height: 350))
        view.imageScaling = .scaleProportionallyUpOrDown
        view.image = image
        prompt.accessoryView = view
    } else {
        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 490, height: detail.count > 160 ? 300 : 95))
        scroll.hasVerticalScroller = true
        scroll.borderType = .bezelBorder
        let text = NSTextView(frame: NSRect(origin: .zero, size: scroll.contentSize))
        text.isEditable = false
        text.isSelectable = true
        text.isRichText = false
        text.isVerticallyResizable = true
        text.autoresizingMask = [.width]
        text.textContainer?.widthTracksTextView = true
        text.font = .monospacedSystemFont(ofSize: 13, weight: .regular)
        text.string = detail
        scroll.documentView = text
        prompt.accessoryView = scroll
    }
    let timer = Timer(timeInterval: 25, repeats: false) { _ in NSApplication.shared.abortModal() }
    RunLoop.main.add(timer, forMode: .modalPanel)
    app.unhide(nil)
    app.activate(ignoringOtherApps: true)
    let answer = prompt.runModal()
    timer.invalidate()
    prompt.window.orderOut(nil)
    app.hide(nil)
    guard answer == .alertSecondButtonReturn else { deny("Declined or expired on Mac.") }
}

func scaledPreview(_ input: NSImage) -> NSImage {
    let factor = min(1, 1440 / max(input.size.width, input.size.height))
    let size = NSSize(width: floor(input.size.width * factor), height: floor(input.size.height * factor))
    // AppKit needs a 32-bit drawing surface. A packed 24-bit RGB image can
    // be allocated but cannot back a bitmap graphics context on newer Macs.
    guard let bitmap = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: Int(size.width),
            pixelsHigh: Int(size.height), bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true,
            isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0),
          let drawing = NSGraphicsContext(bitmapImageRep: bitmap) else { deny("Screen preview failed.") }
    NSGraphicsContext.saveGraphicsState()
    NSGraphicsContext.current = drawing
    let bounds = NSRect(origin: .zero, size: size)
    NSColor.white.setFill()
    bounds.fill()
    input.draw(in: bounds)
    drawing.cgContext.flush()
    NSGraphicsContext.restoreGraphicsState()
    let scaled = NSImage(size: size)
    scaled.addRepresentation(bitmap)
    return scaled
}

func primaryImage() -> NSImage {
    let scratch = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
    do {
        try FileManager.default.createDirectory(at: scratch, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: scratch) }
        let file = scratch.appendingPathComponent("frame.png")
        let capture = Process()
        capture.executableURL = URL(fileURLWithPath: "/usr/sbin/screencapture")
        capture.arguments = ["-x", "-m", "-t", "png", file.path]
        capture.standardOutput = FileHandle.nullDevice
        try capture.run()
        capture.waitUntilExit()
        guard capture.terminationStatus == 0, let input = NSImage(contentsOf: file),
              input.size.width > 0, input.size.height > 0 else { deny("No screen image.") }
        return scaledPreview(input)
    } catch { deny("Cannot capture the main display. Check Screen Recording permission.") }
}

// Bind an input review to the process, window, geometry and primary display
// observed during capture. Never redirect input to whatever happens to be active.
struct Target {
    let pid: pid_t
    let bundle: String
    let window: Int
    let bounds: CGRect
    let screen: CGRect
    var id: String { "\(pid)|\(bundle)|\(window)|\(bounds)|\(screen)" }
}

func currentTarget() -> Target? {
    guard trusted, canSee,
          let front = NSWorkspace.shared.frontmostApplication,
          let bundle = front.bundleIdentifier,
          allowedApps.contains(bundle) || (offline && (DocumentSelection.documentWindow(front.processIdentifier)
              || DocumentSelection.focused(front.processIdentifier) != nil)),
          let windows = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID)
            as? [[String: Any]],
          let window = windows.first(where: { ($0[kCGWindowLayer as String] as? Int) == 0 }),
          window[kCGWindowOwnerPID as String] as? pid_t == front.processIdentifier,
          let number = window[kCGWindowNumber as String] as? Int,
          let coords = window[kCGWindowBounds as String] as? [String: Any],
          let rect = CGRect(dictionaryRepresentation: coords as CFDictionary) else { return nil }
    return Target(pid: front.processIdentifier, bundle: bundle, window: number,
                  bounds: rect, screen: CGDisplayBounds(CGMainDisplayID()))
}

func editableField(_ pid: pid_t) -> Bool {
    let application = AXUIElementCreateApplication(pid)
    var control: CFTypeRef?
    guard AXUIElementCopyAttributeValue(application, kAXFocusedUIElementAttribute as CFString, &control) == .success,
          let item = control, CFGetTypeID(item) == AXUIElementGetTypeID() else { return false }
    let field = item as! AXUIElement
    var role: CFTypeRef?
    return AXUIElementCopyAttributeValue(field, kAXRoleAttribute as CFString, &role) == .success &&
           role as? String == (kAXTextAreaRole as String)
}

func postInput() {
    guard let target = currentTarget(), target.id == value("target") else {
        deny("Focus or window changed. Take a new frame in a supported document app.")
    }
    let action = value("action")
    let localEditor = offline && (action == "type" || action == "paste")
        ? DocumentSelection.focused(target.pid) : nil
    var clipboardRevision: Int?
    var pointer: CGPoint?
    let lines = request["lines"] as? Int ?? 0
    let keys: [String: CGKeyCode] = ["left": 123, "right": 124, "up": 126, "down": 125, "space": 49, "backspace": 51]
    let text = value("text")
    var details = "Application  \(target.bundle)\nAction  \(action)"
    switch action {
    case "move", "click", "scroll":
        guard let x = request["x"] as? Int, let y = request["y"] as? Int,
              (0...1000).contains(x), (0...1000).contains(y),
              action != "scroll" || ((-10...10).contains(lines) && lines != 0) else { deny("Invalid point or scroll.") }
        let p = CGPoint(x: CGFloat(x) * (target.screen.width - 1) / 1000,
                        y: CGFloat(y) * (target.screen.height - 1) / 1000)
        guard target.bounds.insetBy(dx: 2, dy: 2).contains(p) else { deny("Outside the approved document window.") }
        pointer = p
        details += "\nDisplay point  (\(Int(p.x)), \(Int(p.y)))"
        if action == "scroll" { details += "\nScroll lines  \(lines)" }
    case "paste":
        guard offline, localEditor != nil, text.isEmpty else {
            deny("Focus an editable document. If the app does not expose its selection, use ⌘V there.")
        }
        clipboardRevision = NSPasteboard.general.changeCount
        details += "\nPaste plain text from this Mac at the current selection. Clipboard text stays on this Mac."
    case "type":
        guard !text.isEmpty, (localEditor != nil || text.utf8.count <= 256), text.replacingOccurrences(of: "\u{200c}", with: "").rangeOfCharacter(from: .controlCharacters) == nil else { deny("Invalid text.") }
        details += "\nExact text  \(text.debugDescription)"
    case "key":
        guard keys[value("key")] != nil else { deny("Unsupported key.") }
        details += "\nKey  \(value("key"))"
    default: deny("Unsupported action.")
    }
    // New local editors use their text-selection API. Never deliver raw
    // keyboard events to a newly supported app.
    if !allowedApps.contains(target.bundle) {
        guard offline, action != "key",
              (action != "type" && action != "paste") || localEditor != nil else {
            deny("Choose an editable document selection.")
        }
        if pointer != nil && !DocumentSelection.documentWindow(target.pid) {
            deny("For pointer control in this window, use the local display panel.")
        }
    }
    review("Allow one input event?", details, "Allow once")
    RunLoop.main.run(until: Date().addingTimeInterval(0.35))
    guard currentTarget()?.id == target.id, AXIsProcessTrusted(), CGPreflightScreenCaptureAccess(),
          CGEventSource.flagsState(.combinedSessionState).intersection([.maskShift, .maskControl, .maskAlternate, .maskCommand]).isEmpty
    else { deny("Window or permission changed. No input sent.") }
    if let selection = localEditor {
        let replacement: String
        if let revision = clipboardRevision {
            let board = NSPasteboard.general
            guard board.changeCount == revision, let plain = board.string(forType: .string) else {
                deny("Clipboard changed or contains no plain text.")
            }
            replacement = plain
        } else {
            replacement = text
        }
        guard selection.insert(replacement, whileValid: {
            currentTarget()?.id == target.id && AXIsProcessTrusted() && CGPreflightScreenCaptureAccess()
                && (clipboardRevision.map { NSPasteboard.general.changeCount == $0 } ?? true)
        }) else { deny("The editor, selection or clipboard changed, or the editor refused the text.") }
    } else if let p = pointer {
        guard allowedApps.contains(target.bundle) || (offline && DocumentSelection.documentWindow(target.pid))
        else { deny("The document window changed.") }
        var element: AXUIElement?
        var pid: pid_t = 0
        guard AXUIElementCopyElementAtPosition(AXUIElementCreateSystemWide(), Float(p.x), Float(p.y), &element) == .success,
              let item = element, AXUIElementGetPid(item, &pid) == .success, pid == target.pid,
              let move = CGEvent(mouseEventSource: nil, mouseType: .mouseMoved, mouseCursorPosition: p, mouseButton: .left)
        else { deny("The target is covered or not accessible.") }
        if action == "click" {
            guard MacClick.send(at: p, pid: target.pid, window: target.window, stillValid: {
                currentTarget()?.id == target.id && CGPreflightScreenCaptureAccess()
            }) else { deny("The pointer or target changed. Click cancelled.") }
        } else if action == "scroll" {
            guard let scroll = CGEvent(scrollWheelEvent2Source: nil, units: .line, wheelCount: 1,
                                       wheel1: Int32(-lines), wheel2: 0, wheel3: 0) else { deny("Scroll unavailable.") }
            scroll.location = p
            scroll.postToPid(pid)
        } else {
            guard CGWarpMouseCursorPosition(p) == .success else { deny("Pointer unavailable.") }
            move.postToPid(pid)
        }
    } else {
        guard editableField(target.pid) else { deny("Focus an editable document text area first.") }
        let code = keys[value("key")] ?? 0
        guard let down = CGEvent(keyboardEventSource: nil, virtualKey: code, keyDown: true),
              let up = CGEvent(keyboardEventSource: nil, virtualKey: code, keyDown: false) else { deny("Keyboard unavailable.") }
        if action == "type" {
            let units = Array(text.utf16)
            units.withUnsafeBufferPointer { chars in
                if let start = chars.baseAddress {
                    down.keyboardSetUnicodeString(stringLength: chars.count, unicodeString: start)
                    up.keyboardSetUnicodeString(stringLength: chars.count, unicodeString: start)
                }
            }
        }
        down.postToPid(target.pid)
        up.postToPid(target.pid)
    }
    finish(["ok": true])
}

@main
enum ReviewMain {
    static func main() {
        // OS permission prompts are offered only by the user-run local launcher.
        if CommandLine.arguments == [CommandLine.arguments[0], "--permissions"] {
            if !CGPreflightScreenCaptureAccess() { _ = CGRequestScreenCaptureAccess() }
            if !AXIsProcessTrusted() {
                let options = [kAXTrustedCheckOptionPrompt.takeUnretainedValue() as String: true] as CFDictionary
                _ = AXIsProcessTrustedWithOptions(options)
            }
            exit(0)
        }
        app.setActivationPolicy(.accessory)
        switch value("kind") {
        case "status":
            finish(["ok": true, "screen": canSee, "input": trusted])
        case "review":
            review(offline ? "Run this check locally on your Mac?" : value("title"), value("detail"), "Approve once")
            finish(["ok": true])
        case "edit":
            let detail = ["Replace this passage", value("old").debugDescription, "With", value("new").debugDescription,
                          "Original", value("before"), "Proposed document", value("after")].joined(separator: "\n\n")
            review("Save changes to " + value("title") + "?", detail, "Save once")
            finish(["ok": true])
        case "screen":
            guard canSee else { deny("Screen access is off. Check Screen Recording in System Settings.") }
            review("Preview one screen capture?", offline ? "The preview stays on this Mac. Hide anything sensitive first." : "Hide anything sensitive first. You can review the image before it is sent.", "Preview")
            RunLoop.main.run(until: Date().addingTimeInterval(0.4))
            let target = currentTarget()?.id ?? ""
            let image = primaryImage()
            guard let bitmap = image.representations.first as? NSBitmapImageRep,
                  let jpeg = bitmap.representation(using: .jpeg, properties: [.compressionFactor: 0.74]),
                  jpeg.count <= 2 * 1024 * 1024 else { deny("Screen image is too large.") }
            let eligible = currentTarget()?.id == target ? target : ""
            review(offline ? "Use this preview locally on your Mac?" : "Share this image with the assistant?", "", offline ? "Use locally" : "Share once", preview: image)
            finish(["ok": true, "target": eligible, "jpeg": jpeg.base64EncodedString()])
        case "input": postInput()
        default: deny("Unknown review type.")
        }
    }
}
