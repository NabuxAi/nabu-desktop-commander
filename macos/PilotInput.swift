import Foundation
import CoreGraphics
import ApplicationServices

func fail(_ message: String) -> Never {
    FileHandle.standardError.write(Data((message + "\n").utf8))
    exit(1)
}

let args = Array(CommandLine.arguments.dropFirst())
guard AXIsProcessTrusted() else {
    fail("Enable Accessibility for the local Nabu Pilot input helper in System Settings; no permission bypass.")
}
guard let action = args.first else { fail("Missing action") }
switch action {
case "click":
    guard args.count == 3, let x = Double(args[1]), let y = Double(args[2]), x.isFinite, y.isFinite else {
        fail("Expected click x y")
    }
    let point = CGPoint(x: x, y: y)
    guard CGDisplayBounds(CGMainDisplayID()).contains(point) else { fail("Point outside main display") }
    guard let down = CGEvent(mouseEventSource: nil, mouseType: .leftMouseDown, mouseCursorPosition: point, mouseButton: .left),
          let up = CGEvent(mouseEventSource: nil, mouseType: .leftMouseUp, mouseCursorPosition: point, mouseButton: .left) else {
        fail("Could not create mouse events")
    }
    down.post(tap: .cghidEventTap)
    up.post(tap: .cghidEventTap)
case "type":
    guard args.count == 2, !args[1].isEmpty, args[1].utf8.count <= 512,
          !args[1].unicodeScalars.contains(where: { CharacterSet.controlCharacters.contains($0) }) else {
        fail("Expected bounded single-line text")
    }
    for character in args[1] {
        let units = Array(String(character).utf16)
        guard units.count <= 20,
              let down = CGEvent(keyboardEventSource: nil, virtualKey: 0, keyDown: true),
              let up = CGEvent(keyboardEventSource: nil, virtualKey: 0, keyDown: false) else { fail("Could not create keyboard event") }
        units.withUnsafeBufferPointer { buffer in
            down.keyboardSetUnicodeString(stringLength: buffer.count, unicodeString: buffer.baseAddress)
            up.keyboardSetUnicodeString(stringLength: buffer.count, unicodeString: buffer.baseAddress)
        }
        down.post(tap: .cghidEventTap)
        up.post(tap: .cghidEventTap)
    }
default:
    fail("Unsupported input action")
}
print("Input events posted; application outcome not verified.")
