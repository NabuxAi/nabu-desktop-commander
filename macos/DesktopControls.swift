// Local, attended display controls. The stream and mouse gestures exist only
// in the GUI process. No IPC, command-line input or grants for other clients.
import AppKit
import ApplicationServices
import Combine
import CoreImage
import ScreenCaptureKit
import SwiftUI

struct DesktopControlButton: View {
    @ObservedObject var controls: DesktopControls
    var body: some View {
        Button {
            if controls.active { controls.stop() } else { controls.requestStart() }
        } label: {
            Label(controls.active ? "Stop local control" : "Local control…",
                  systemImage: controls.active ? "stop.circle.fill" : "cursorarrow.click.2")
                .foregroundStyle(controls.active ? Color.red : Color.primary)
        }.help("Use a local preview across apps until you stop. No remote access.")
    }
}

private final class ControlPanel: NSPanel {
    // Leave keyboard focus in the document being operated.
    override var canBecomeKey: Bool { false }
    override var canBecomeMain: Bool { false }
}

private final class DesktopPreview: NSImageView {
    var gesture: ((CGPoint) -> Void)?
    private var pressed = false
    override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }
    override func mouseDown(with event: NSEvent) { pressed = image != nil }
    override func mouseUp(with event: NSEvent) {
        defer { pressed = false }
        guard pressed, let image = image, image.size.width > 0, image.size.height > 0 else { return }
        let scale = min(bounds.width / image.size.width, bounds.height / image.size.height)
        let box = CGRect(x: bounds.midX - image.size.width * scale / 2,
                         y: bounds.midY - image.size.height * scale / 2,
                         width: image.size.width * scale, height: image.size.height * scale)
        let point = convert(event.locationInWindow, from: nil)
        guard box.contains(point) else { return }
        let y = (point.y - box.minY) / box.height
        gesture?(CGPoint(x: (point.x - box.minX) / box.width, y: isFlipped ? y : 1-y))
    }
}

private final class DesktopFrames: NSObject, SCStreamOutput, SCStreamDelegate {
    // Avoid queueing display images when the main thread is busy.
    private let slot = DispatchSemaphore(value: 1)
    let context = CIContext(options: [.cacheIntermediates: false])
    var picture: ((SCStream, CGImage) -> Void)?
    var ended: ((SCStream) -> Void)?
    func stream(_ stream: SCStream, didStopWithError error: Error) {
        DispatchQueue.main.async { [weak self] in self?.ended?(stream) }
    }
    func stream(_ stream: SCStream, didOutputSampleBuffer sampleBuffer: CMSampleBuffer,
                of type: SCStreamOutputType) {
        guard type == .screen, sampleBuffer.isValid, let buffer = sampleBuffer.imageBuffer,
              slot.wait(timeout: .now()) == .success else { return }
        let input = CIImage(cvPixelBuffer: buffer)
        guard let frame = context.createCGImage(input, from: input.extent) else { slot.signal(); return }
        DispatchQueue.main.async { [weak self, slot] in
            defer { slot.signal() }
            self?.picture?(stream, frame)
        }
    }
}

@MainActor final class DesktopControls: NSObject, ObservableObject, NSWindowDelegate {
    @Published private(set) var active = false
    private var panel: ControlPanel?
    private let preview = DesktopPreview()
    private let status = NSTextField(labelWithString: "")
    private let screens = NSPopUpButton()
    private let mode = NSSegmentedControl(labels: ["Move", "Click"], trackingMode: .selectOne, target: nil, action: nil)
    private var displays: [CGDirectDisplayID] = []
    private var stream: SCStream?
    private var receiver: DesktopFrames?
    private var generation = 0
    private var displayRect = CGRect.zero
    private var previewPID: pid_t?
    private var previewWindow: Int?
    private var previewBounds: CGRect?
    private func frontWindow(_ pid: pid_t?) -> (Int, CGRect)? {
        guard let pid, let windows = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements],
                                                        kCGNullWindowID) as? [[String: Any]],
              let top = windows.first(where: { ($0[kCGWindowLayer as String] as? Int) == 0 }),
              top[kCGWindowOwnerPID as String] as? pid_t == pid,
              let number = top[kCGWindowNumber as String] as? Int,
              let coordinates = top[kCGWindowBounds as String] as? [String: Any],
              let frame = CGRect(dictionaryRepresentation: coordinates as CFDictionary)
        else { return nil }
        return (number, frame)
    }

    private var queuedStart: Task<Void, Never>?

    override init() {
        super.init()
        let workspace = NSWorkspace.shared.notificationCenter
        for name in [NSWorkspace.sessionDidResignActiveNotification, NSWorkspace.willSleepNotification,
                     NSWorkspace.screensDidSleepNotification] {
            workspace.addObserver(self, selector: #selector(endSession), name: name, object: nil)
        }
        for name in [NSApplication.didHideNotification, NSApplication.willTerminateNotification,
                     NSApplication.didChangeScreenParametersNotification] {
            NotificationCenter.default.addObserver(self, selector: #selector(endSession), name: name, object: nil)
        }
        DistributedNotificationCenter.default().addObserver(self, selector: #selector(endSession),
            name: Notification.Name("com.apple.screenIsLocked"), object: nil)
    }

    func requestStart() {
        guard !active else { return }
        let prompt = NSAlert()
        guard CGPreflightScreenCaptureAccess(), AXIsProcessTrusted() else {
            prompt.messageText = "Review your Mac permissions"
            prompt.informativeText = "Enable screen recording and mouse control for this installed copy under Permissions, then reopen Nabu."
            prompt.runModal()
            return
        }
        prompt.messageText = "Start local control on this Mac?"
        prompt.informativeText = """
        Move or click in the foreground window. Paste text reads your Mac clipboard only when you press it and replaces the current selection in an editable document. Your keyboard stays with that app. This session stays on your Mac.

        There is no countdown. Stop or close the panel to end. Locking the Mac, switching users, changing displays or quitting also ends the session.

        کنترل محلی تا زمان توقف فعال می‌ماند. برای پایان، Stop را بزنید.
        """
        prompt.addButton(withTitle: "Cancel").keyEquivalent = "\r"
        prompt.addButton(withTitle: "Start local control")
        NSApp.activate(ignoringOtherApps: true)
        guard prompt.runModal() == .alertSecondButtonReturn, !active else { return }

        screens.removeAllItems()
        displays.removeAll()
        for screen in NSScreen.screens {
            guard let id = screen.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? NSNumber else { continue }
            displays.append(id.uint32Value)
            screens.addItem(withTitle: "\(displays.count) · \(screen.localizedName)")
        }
        guard !displays.isEmpty else { return }
        screens.selectItem(at: displays.firstIndex(of: CGMainDisplayID()) ?? 0)
        screens.target = self
        screens.action = #selector(changeDisplay)
        mode.selectedSegment = 1
        let stopButton = NSButton(title: "Stop", target: self, action: #selector(endSession))
        stopButton.bezelStyle = .rounded
        stopButton.bezelColor = .systemRed
        stopButton.keyEquivalent = "\u{1b}"
        let panel = ControlPanel(contentRect: NSRect(x: 0, y: 0, width: 520, height: 390),
            styleMask: [.titled, .closable, .nonactivatingPanel, .utilityWindow, .resizable],
            backing: .buffered, defer: false)
        panel.title = "Nabu  •  Starting local control…"
        panel.isReleasedWhenClosed = false
        panel.hidesOnDeactivate = false
        panel.level = .floating
        panel.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary]
        panel.contentMinSize = NSSize(width: 478, height: 242)
        panel.delegate = self
        preview.imageScaling = .scaleProportionallyUpOrDown
        preview.imageAlignment = .alignCenter
        preview.gesture = { [weak self] point in self?.handle(point) }
        preview.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        preview.setContentCompressionResistancePriority(.defaultLow, for: .vertical)
        status.lineBreakMode = .byTruncatingTail
        status.font = .systemFont(ofSize: 12, weight: .medium)
        status.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        let paste = NSButton(title: "Paste text", target: self, action: #selector(pasteText))
        paste.bezelStyle = .rounded
        paste.toolTip = "Insert plain text from this Mac at the document selection, including multiple lines."
        let toolbar = NSStackView(views: [screens, mode, paste, stopButton])
        toolbar.orientation = .horizontal
        toolbar.spacing = 10
        screens.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        screens.setContentHuggingPriority(.defaultLow, for: .horizontal)
        let body = NSView()
        panel.contentView = body
        for view in [toolbar, preview, status] as [NSView] {
            view.translatesAutoresizingMaskIntoConstraints = false
            body.addSubview(view)
            view.leadingAnchor.constraint(equalTo: body.leadingAnchor, constant: 12).isActive = true
            view.trailingAnchor.constraint(equalTo: body.trailingAnchor, constant: -12).isActive = true
        }
        NSLayoutConstraint.activate([
            toolbar.topAnchor.constraint(equalTo: body.topAnchor, constant: 10),
            preview.topAnchor.constraint(equalTo: toolbar.bottomAnchor, constant: 8),
            preview.bottomAnchor.constraint(equalTo: status.topAnchor, constant: -8),
            status.bottomAnchor.constraint(equalTo: body.bottomAnchor, constant: -10)
        ])
        if let frame = NSScreen.main?.visibleFrame {
            panel.setFrameTopLeftPoint(NSPoint(x: frame.maxX-panel.frame.width-20, y: frame.maxY-16))
        }
        self.panel = panel
        active = true
        panel.orderFrontRegardless()
        changeDisplay()
    }

    private func detachStream() {
        generation += 1
        queuedStart?.cancel()
        queuedStart = nil
        preview.image = nil
        previewPID = nil
        previewWindow = nil
        previewBounds = nil
        receiver = nil
        if let old = stream { old.stopCapture { _ in } }
        stream = nil
    }

    @objc private func changeDisplay() {
        detachStream()
        guard active, displays.indices.contains(screens.indexOfSelectedItem) else { stop(); return }
        let id = displays[screens.indexOfSelectedItem]
        let ticket = generation
        status.stringValue = "Preparing local preview…"
        queuedStart = Task { [weak self] in
            do {
                let content = try await SCShareableContent.excludingDesktopWindows(false, onScreenWindowsOnly: true)
                guard let self, self.active, self.generation == ticket else { return }
                guard let display = content.displays.first(where: { $0.displayID == id }),
                      let own = content.applications.first(where: { $0.processID == getpid() }) else {
                    self.stop(); return
                }
                let filter = SCContentFilter(display: display, excludingApplications: [own], exceptingWindows: [])
                let config = SCStreamConfiguration()
                self.displayRect = CGDisplayBounds(id)
                let factor = min(1.0, 1100 / max(self.displayRect.width, self.displayRect.height))
                config.width = max(1, Int(self.displayRect.width * factor))
                config.height = max(1, Int(self.displayRect.height * factor))
                config.minimumFrameInterval = CMTime(value: 1, timescale: 6)
                config.queueDepth = 3
                config.capturesAudio = false
                config.showsCursor = true
                let sink = DesktopFrames()
                let capture = SCStream(filter: filter, configuration: config, delegate: sink)
                self.receiver = sink
                self.stream = capture
                sink.ended = { [weak self] s in if self?.stream === s { self?.stop() } }
                sink.picture = { [weak self] s, image in
                    guard let self, self.active, self.generation == ticket, self.stream === s else { return }
                    if self.preview.image == nil {
                        self.panel?.title = "Nabu  •  Local control active"
                    }
                    let front = NSWorkspace.shared.frontmostApplication
                    if self.preview.image == nil || self.previewPID != front?.processIdentifier {
                        self.status.stringValue = front?.processIdentifier == getpid()
                            ? "Switch to another app, then use the preview."
                            : "Local only  •  \(front?.localizedName ?? "Select an app")  •  Keyboard stays in the app"
                    }
                    self.previewPID = front?.processIdentifier
                    let window = self.frontWindow(self.previewPID)
                    self.previewWindow = window?.0
                    self.previewBounds = window?.1
                    self.preview.image = NSImage(cgImage: image, size: NSSize(width: CGFloat(image.width), height: CGFloat(image.height)))
                }
                try capture.addStreamOutput(sink, type: .screen,
                    sampleHandlerQueue: DispatchQueue(label: "com.nabuxai.commander.local-preview"))
                try await capture.startCapture()
                if self.generation != ticket { try? await capture.stopCapture() }
            } catch {
                guard let self, self.generation == ticket else { return }
                self.stop()
                let alert = NSAlert(error: error)
                alert.runModal()
            }
        }
    }

    private func handle(_ normalized: CGPoint) {
        guard active, panel?.isVisible == true, preview.image != nil,
              AXIsProcessTrusted(), CGPreflightScreenCaptureAccess() else { stop(); return }
        let point = CGPoint(x: displayRect.minX + normalized.x * (displayRect.width - 1),
                            y: displayRect.minY + normalized.y * (displayRect.height - 1))
        guard let front = NSWorkspace.shared.frontmostApplication, front.activationPolicy == .regular,
              front.processIdentifier == previewPID, front.processIdentifier != getpid(),
              let bundle = front.bundleIdentifier,
              !["com.apple.systempreferences", "com.apple.Passwords", "com.apple.keychainaccess",
                "com.apple.SecurityAgent", "com.apple.loginwindow"].contains(bundle),
              let (number, frame) = frontWindow(front.processIdentifier),
              number == previewWindow, frame == previewBounds,
              frame.insetBy(dx: 2, dy: 2).contains(point) else {
            status.stringValue = "Choose an uncovered point in the front window."
            return
        }
        if mode.selectedSegment == 0 {
            status.stringValue = CGWarpMouseCursorPosition(point) == .success ? "Pointer moved" : "Pointer unavailable"
        } else {
            let sent = MacClick.send(at: point, pid: front.processIdentifier, window: number) {
                self.active && self.panel?.isVisible == true && CGPreflightScreenCaptureAccess() &&
                    self.frontWindow(front.processIdentifier)?.1 == frame
            }
            status.stringValue = sent ? "Click sent to \(front.localizedName ?? "the front app")" : "Window or pointer changed. Click cancelled."
        }
    }

    @objc private func pasteText() {
        guard active, panel?.isVisible == true, preview.image != nil,
              AXIsProcessTrusted(), CGPreflightScreenCaptureAccess() else { stop(); return }
        guard let pid = previewPID, pid != getpid(),
              let window = previewWindow, let bounds = previewBounds,
              let visible = frontWindow(pid), visible.0 == window, visible.1 == bounds,
              let selection = DocumentSelection.focused(pid) else {
            status.stringValue = "Focus an editable document first. You can also use ⌘V in the editor."
            return
        }
        let ticket = generation
        let clipboard = NSPasteboard.general
        let revision = clipboard.changeCount
        guard let text = clipboard.string(forType: .string), !text.isEmpty else {
            status.stringValue = "Copy some text first."
            return
        }
        let sent = selection.insert(text) {
            guard self.active, self.panel?.isVisible == true, self.generation == ticket,
                  self.previewPID == pid, self.previewWindow == window,
                  self.previewBounds == bounds, clipboard.changeCount == revision,
                  CGPreflightScreenCaptureAccess(), AXIsProcessTrusted(),
                  NSWorkspace.shared.frontmostApplication?.processIdentifier == pid,
                  let current = self.frontWindow(pid) else { return false }
            return current.0 == window && current.1 == bounds
        }
        status.stringValue = sent ? "Text sent to the editor." : "Check the selection and clipboard, or use ⌘V in the editor."
    }

    @objc private func endSession() { stop() }
    func windowWillClose(_ notification: Notification) { stop() }
    func stop() {
        guard active else { return }
        active = false
        detachStream()
        preview.gesture = nil
        for view in [screens, mode, preview, status] as [NSView] { view.removeFromSuperview() }
        panel?.delegate = nil
        panel?.orderOut(nil)
        panel = nil
        displays.removeAll()
    }
}
