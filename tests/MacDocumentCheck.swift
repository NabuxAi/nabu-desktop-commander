// Interactive macOS integration test. This test only edits the two new,
// private fixture URLs it creates. Never pass it a user's document.
import AppKit
import ApplicationServices

@main enum MacDocumentCheck {
    static func fail(_ problem: String) -> Never {
        FileHandle.standardError.write(Data((problem + "\n").utf8))
        exit(1)
    }

    static func value(_ item: AXUIElement, _ key: String) -> CFTypeRef? {
        var raw: CFTypeRef?
        guard AXUIElementCopyAttributeValue(item, key as CFString, &raw) == .success else { return nil }
        return raw
    }

    static func main() throws {
        guard AXIsProcessTrusted() else { fail("Accessibility not granted for interactive testing.") }
        let temp = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: temp, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        let original = "Nabu fixture text"
        let insertion = String(repeating: "سلام از نابو 👋\n", count: 120)
        for ext in ["txt", "rtf"] {
            let url = temp.appendingPathComponent("Nabu document test." + ext)
            if ext == "rtf" {
                let rich = NSAttributedString(string: original)
                let data = try rich.data(from: NSRange(location: 0, length: rich.length),
                                         documentAttributes: [.documentType: NSAttributedString.DocumentType.rtf])
                try data.write(to: url, options: .withoutOverwriting)
            } else {
                try Data(original.utf8).write(to: url, options: .withoutOverwriting)
            }
            let open = Process()
            open.executableURL = URL(fileURLWithPath: "/usr/bin/open")
            open.arguments = ["-b", "com.apple.TextEdit", url.path]
            try open.run()
            open.waitUntilExit()
            guard open.terminationStatus == 0 else { fail("Cannot open the temporary document.") }
            Thread.sleep(forTimeInterval: 1.5)
            guard let editor = NSWorkspace.shared.frontmostApplication,
                  editor.bundleIdentifier == "com.apple.TextEdit" else { fail("TextEdit lost focus.") }
            let pid = editor.processIdentifier
            let process = AXUIElementCreateApplication(pid)
            guard let win = value(process, "AXFocusedWindow"),
                  let field = value(process, "AXFocusedUIElement") else { fail("No text editor.") }
            let window = win as! AXUIElement
            let area = field as! AXUIElement
            func fixture() -> Bool {
                guard NSWorkspace.shared.frontmostApplication?.processIdentifier == pid,
                      let current = value(process, "AXFocusedWindow"), CFEqual(current, window),
                      let focused = value(process, "AXFocusedUIElement"), CFEqual(focused, area),
                      value(area, "AXRole") as? String == "AXTextArea",
                      let path = value(window, "AXDocument") as? String,
                      URL(string: path)?.resolvingSymlinksInPath() == url.resolvingSymlinksInPath() else { return false }
                return true
            }
            func exact(_ text: String) -> Bool { fixture() && value(area, "AXValue") as? String == text }
            guard exact(original), let first = DocumentSelection.focused(pid),
                  !first.insert(insertion, whileValid: { false }) else { fail("Unexpected initial state.") }
            var range = CFRange(location: 5, length: 7)
            guard exact(original), let selection = AXValueCreate(.cfRange, &range),
                  AXUIElementSetAttributeValue(area, "AXSelectedTextRange" as CFString, selection) == .success,
                  !first.insert(insertion, whileValid: { exact(original) }),
                  let second = DocumentSelection.focused(pid),
                  second.insert(insertion, whileValid: { exact(original) }) else {
                fail("Selection or editor capability check failed for " + ext)
            }
            let expected = "Nabu " + insertion + " text"
            for _ in 0..<20 {
                if exact(expected) { break }
                Thread.sleep(forTimeInterval: 0.1)
            }
            guard exact(expected) else { fail("Unexpected inserted content for " + ext) }
            print("PASS", ext, insertion.utf8.count, "bytes, 120 lines, surrounding text unchanged, stale and revoked writes rejected")
        }
    }
}
