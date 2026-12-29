import AppKit
import ApplicationServices

/// Send one left click to the approved, unobscured window. Never retry a
/// dispatched click: a second down event can turn it into a double-click.
enum MacClick {
    static func send(at point: CGPoint, pid: pid_t, window: Int,
                     stillValid: () -> Bool) -> Bool {
        func matches() -> Bool {
            guard stillValid(), AXIsProcessTrusted(),
                  NSWorkspace.shared.frontmostApplication?.processIdentifier == pid,
                  CGEventSource.flagsState(.combinedSessionState).intersection(
                    [.maskShift, .maskControl, .maskAlternate, .maskCommand]).isEmpty,
                  !CGEventSource.buttonState(.combinedSessionState, button: .left),
                  !CGEventSource.buttonState(.combinedSessionState, button: .right) else { return false }
            var hit: AXUIElement?
            var owner: pid_t = 0
            guard AXUIElementCopyElementAtPosition(AXUIElementCreateSystemWide(),
                        Float(point.x), Float(point.y), &hit) == .success,
                  let element = hit, AXUIElementGetPid(element, &owner) == .success,
                  owner == pid, let windows = CGWindowListCopyWindowInfo(
                    [.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]]
            else { return false }
            let top = windows.first { info in
                guard (info[kCGWindowLayer as String] as? Int) == 0,
                      let coordinates = info[kCGWindowBounds as String] as? [String: Any],
                      let bounds = CGRect(dictionaryRepresentation: coordinates as CFDictionary)
                else { return false }
                return bounds.contains(point)
            }
            return top?[kCGWindowNumber as String] as? Int == window &&
                top?[kCGWindowOwnerPID as String] as? pid_t == pid
        }
        guard matches(),
              let move = CGEvent(mouseEventSource: nil, mouseType: .mouseMoved, mouseCursorPosition: point, mouseButton: .left),
              let down = CGEvent(mouseEventSource: nil, mouseType: .leftMouseDown, mouseCursorPosition: point, mouseButton: .left),
              let up = CGEvent(mouseEventSource: nil, mouseType: .leftMouseUp, mouseCursorPosition: point, mouseButton: .left),
              CGWarpMouseCursorPosition(point) == .success else { return false }
        down.setIntegerValueField(.mouseEventClickState, value: 1)
        up.setIntegerValueField(.mouseEventClickState, value: 1)
        move.post(tap: .cghidEventTap)
        Thread.sleep(forTimeInterval: 0.045)
        guard matches(), let now = CGEvent(source: nil)?.location,
              hypot(now.x-point.x, now.y-point.y) < 3 else { return false }
        down.post(tap: .cghidEventTap)
        Thread.sleep(forTimeInterval: 0.045)
        up.post(tap: .cghidEventTap)
        return true
    }
}
