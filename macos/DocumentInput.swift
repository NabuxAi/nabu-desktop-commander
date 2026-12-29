import Foundation

// File paths, app names and extensions do not define editability. Ask the
// focused control whether its selection can be replaced as text.
enum DocumentInput {
    static func allowsEditor(role: String, subrole: String, protected: Bool,
                             settable: Bool, location: Int, length: Int) -> Bool {
        guard !protected, settable, location >= 0, length >= 0,
              subrole != "AXSecureTextField", subrole != "AXSearchField" else { return false }
        return ["AXTextArea", "AXTextField", "AXComboBox", "AXWebArea"].contains(role)
    }

    static func documentURL(_ value: String?) -> Bool {
        guard let value, let url = URL(string: value) else { return false }
        if url.isFileURL { return url.path.hasPrefix("/") && url.path != "/" }
        return ["https", "http"].contains(url.scheme?.lowercased() ?? "") && url.host != nil
    }

    static func supportsApp(_ bundle: String) -> Bool {
        !bundle.isEmpty && ![
            "com.nabuxai.commander.mac", "com.apple.systempreferences",
            "com.apple.Passwords", "com.apple.keychainaccess", "com.apple.SecurityAgent",
            "com.apple.loginwindow", "com.apple.Terminal", "com.googlecode.iterm2",
            "com.apple.ScriptEditor2", "com.apple.Automator"
        ].contains(bundle)
    }
}

#if os(macOS)
import AppKit
import ApplicationServices

// Only retained for the duration of one local action. No document text is
// fetched, no full AXValue is overwritten, and there is no synthetic Return.
struct DocumentSelection {
    private let pid: pid_t
    private let window: AXUIElement
    private let field: AXUIElement
    private let document: String?
    private let range: CFRange

    private static func attribute(_ element: AXUIElement, _ key: String) -> CFTypeRef? {
        var result: CFTypeRef?
        guard AXUIElementCopyAttributeValue(element, key as CFString, &result) == .success else { return nil }
        return result
    }

    private static func context(_ pid: pid_t) -> (AXUIElement, AXUIElement)? {
        guard AXIsProcessTrusted(), let app = NSWorkspace.shared.frontmostApplication,
              app.activationPolicy == .regular, app.processIdentifier == pid,
              let id = app.bundleIdentifier, DocumentInput.supportsApp(id) else { return nil }
        let host = AXUIElementCreateApplication(pid)
        guard let raw = attribute(host, "AXFocusedWindow"),
              CFGetTypeID(raw) == AXUIElementGetTypeID() else { return nil }
        let window = raw as! AXUIElement
        guard attribute(window, "AXRole") as? String == "AXWindow",
              attribute(window, "AXSubrole") as? String == "AXStandardWindow",
              attribute(window, "AXModal") as? Bool != true else { return nil }
        return (host, window)
    }

    static func documentWindow(_ pid: pid_t) -> Bool {
        guard let (_, window) = context(pid) else { return false }
        return DocumentInput.documentURL(attribute(window, "AXDocument") as? String)
    }

    static func focused(_ pid: pid_t) -> DocumentSelection? {
        guard let (host, window) = context(pid),
              let focused = attribute(host, "AXFocusedUIElement"),
              CFGetTypeID(focused) == AXUIElementGetTypeID() else { return nil }
        let field = focused as! AXUIElement
        var owner: pid_t = 0
        var writable = DarwinBoolean(false)
        guard AXUIElementGetPid(field, &owner) == .success, owner == pid,
              let parent = attribute(field, "AXWindow"), CFEqual(window, parent),
              attribute(field, "AXEnabled") as? Bool != false,
              let raw = attribute(field, "AXSelectedTextRange"),
              CFGetTypeID(raw) == AXValueGetTypeID(),
              AXUIElementIsAttributeSettable(field, "AXSelectedText" as CFString, &writable) == .success
        else { return nil }
        var range = CFRange()
        guard AXValueGetValue(raw as! AXValue, .cfRange, &range),
              DocumentInput.allowsEditor(role: attribute(field, "AXRole") as? String ?? "",
                subrole: attribute(field, "AXSubrole") as? String ?? "",
                protected: attribute(field, "AXProtectedContent") as? Bool == true,
                settable: writable.boolValue, location: range.location, length: range.length) else { return nil }
        return DocumentSelection(pid: pid, window: window, field: field,
            document: attribute(window, "AXDocument") as? String, range: range)
    }

    // Recheck the document, field and caret after any review or clipboard read.
    func insert(_ text: String, whileValid: () -> Bool) -> Bool {
        guard !text.isEmpty, !text.utf8.contains(0), whileValid(),
              let current = Self.focused(pid), CFEqual(window, current.window),
              CFEqual(field, current.field), current.document == document,
              current.range.location == range.location, current.range.length == range.length,
              whileValid() else { return false }
        return AXUIElementSetAttributeValue(field, "AXSelectedText" as CFString, text as CFString) == .success
    }
}
#endif
