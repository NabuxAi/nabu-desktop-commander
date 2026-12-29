// Interactive integration check. Build with macos/MacClick.swift on macOS.
// Opens a new TextEdit fixture and verifies the effect of exactly one click.
import AppKit
import ApplicationServices

@main
enum MacClickCheck {
    static func fail(_ message: String) -> Never {
        FileHandle.standardError.write(Data((message + "\n").utf8))
        exit(1)
    }

    static func attribute(_ element: AXUIElement, _ name: String) -> CFTypeRef? {
        var value: CFTypeRef?
        guard AXUIElementCopyAttributeValue(element, name as CFString, &value) == .success else { return nil }
        return value
    }

    static func selectedRange(_ field: AXUIElement) -> CFRange? {
        guard let raw = attribute(field, "AXSelectedTextRange"),
              CFGetTypeID(raw) == AXValueGetTypeID() else { return nil }
        var range = CFRange()
        return AXValueGetValue(raw as! AXValue, .cfRange, &range) ? range : nil
    }

    static func main() throws {
        guard AXIsProcessTrusted(), CGPreflightScreenCaptureAccess() else {
            fail("This check requires Accessibility and screen access on the Mac.")
        }
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        let url = folder.appendingPathComponent("Nabu click check.txt")
        let sample = String(repeating: "Nabu click check 0123456789\n", count: 40)
        try sample.write(to: url, atomically: true, encoding: .utf8)
        let open = Process()
        open.executableURL = URL(fileURLWithPath: "/usr/bin/open")
        open.arguments = ["-b", "com.apple.TextEdit", url.path]
        try open.run()
        open.waitUntilExit()
        guard open.terminationStatus == 0 else { fail("Cannot open the TextEdit fixture.") }
        Thread.sleep(forTimeInterval: 2)
        guard let app = NSWorkspace.shared.frontmostApplication,
              app.bundleIdentifier == "com.apple.TextEdit" else { fail("TextEdit is not in front.") }
        let pid = app.processIdentifier
        let process = AXUIElementCreateApplication(pid)
        guard let windowRef = attribute(process, "AXFocusedWindow"),
              let fieldRef = attribute(process, "AXFocusedUIElement") else { fail("No focused window.") }
        let window = windowRef as! AXUIElement
        let field = fieldRef as! AXUIElement
        func target() -> Int? {
            guard let document = attribute(window, "AXDocument") as? String,
                  URL(string: document)?.resolvingSymlinksInPath() == url.resolvingSymlinksInPath(),
                  attribute(field, "AXRole") as? String == "AXTextArea",
                  attribute(field, "AXValue") as? String == sample,
                  let windows = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements],
                                                           kCGNullWindowID) as? [[String: Any]],
                  let top = windows.first(where: { ($0[kCGWindowLayer as String] as? Int) == 0 }),
                  top[kCGWindowOwnerPID as String] as? pid_t == pid else { return nil }
            return top[kCGWindowNumber as String] as? Int
        }
        guard let number = target(), let initial = selectedRange(field),
              initial.location == 0, initial.length == 0,
              let position = attribute(field, "AXPosition"), let size = attribute(field, "AXSize")
        else { fail("Click check requires the unmodified test file in front.") }
        var origin = CGPoint.zero
        var extent = CGSize.zero
        guard AXValueGetValue(position as! AXValue, .cgPoint, &origin),
              AXValueGetValue(size as! AXValue, .cgSize, &extent) else { fail("Missing bounds.") }
        let rect = CGRect(origin: origin, size: extent).intersection(CGDisplayBounds(CGMainDisplayID()))
        guard rect.width > 120, rect.height > 140 else { fail("Use the main display for TextEdit.") }
        let point = CGPoint(x: rect.minX + 104, y: rect.minY + 130)
        func unchanged() -> Bool {
            var element: AXUIElement?
            return target() == number &&
                AXUIElementCopyElementAtPosition(AXUIElementCreateSystemWide(), Float(point.x),
                                                  Float(point.y), &element) == .success &&
                element.map { CFEqual($0, field) } == true
        }
        if MacClick.send(at: point, pid: pid, window: number, stillValid: { false }) {
            fail("A revoked click must never be sent.")
        }
        guard MacClick.send(at: point, pid: pid, window: number, stillValid: unchanged) else {
            fail("Click cancelled. Check that the test window is unobscured.")
        }
        for _ in 0..<30 {
            Thread.sleep(forTimeInterval: 0.1)
            guard target() == number else { fail("Target or text changed.") }
            if let range = selectedRange(field), range.location > 0,
               range.location < sample.utf16.count, range.length == 0 {
                print("PASS · TextEdit caret 0 → \(range.location) · text unchanged")
                return
            }
        }
        fail("Click sent but the caret did not move.")
    }
}
