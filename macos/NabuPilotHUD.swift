// Nabu Pilot HUD: the on-screen overlay that shows what `nabu-commander pilot
// run` is doing. It reads one JSON object per line on stdin (see hudMsg in
// src/pilot_hud.go) and writes "ok" after applying each one, and "stop" when
// the user presses Stop or Escape twice. It exits when stdin closes.
//
// Run with --demo to see the mascot go through its states without an agent.

import AppKit
import SwiftUI

struct HUDMessage: Decodable {
    var state: String
    var kind: String?
    var detail: String?
    var tier: String?
    var step: Int?
    var max: Int?
    var x: Double?
    var y: Double?
    var x2: Double?
    var y2: Double?
    var seconds_left: Int?
}

enum Brand {
    static let mint = Color(red: 0.525, green: 0.937, blue: 0.816)
    static let ink = Color(red: 0.063, green: 0.090, blue: 0.133)
    static let slate = Color(red: 0.153, green: 0.208, blue: 0.290)
    static let sky = Color(red: 0.549, green: 0.749, blue: 1.0)
    static let warn = Color(red: 1.0, green: 0.62, blue: 0.45)

    static func accent(state: String, tier: String) -> Color {
        if state == "error" || state == "stopped" { return warn }
        return tier == "online" ? sky : mint
    }
}

let persian: Bool = {
    if let forced = ProcessInfo.processInfo.environment["NABU_HUD_LANG"] { return forced.hasPrefix("fa") }
    return (Locale.preferredLanguages.first ?? "en").hasPrefix("fa")
}()

func title(state: String, kind: String) -> String {
    let key = state == "act" ? kind : state
    let en = ["think": "Thinking", "move": "Moving the pointer", "click": "Clicking", "drag": "Dragging", "scroll": "Scrolling", "type": "Typing",
              "key": "Pressing keys", "open_app": "Opening app", "open_url": "Opening link", "shell": "Running command",
              "wait": "Waiting", "done": "Done", "ask": "Needs you", "error": "That did not work", "stopped": "Stopped",
              "control": "AI is controlling this computer"]
    let fa = ["think": "در حال فکر کردن", "move": "حرکت نشانگر", "click": "کلیک", "drag": "کشیدن", "scroll": "اسکرول", "type": "تایپ",
              "key": "فشردن کلید", "open_app": "باز کردن برنامه", "open_url": "باز کردن لینک", "shell": "اجرای دستور",
              "wait": "صبر", "done": "تمام شد", "ask": "به تو نیاز دارم", "error": "نشد", "stopped": "متوقف شد",
              "control": "هوش مصنوعی در حال کنترل این رایانه است"]
    return (persian ? fa[key] : en[key]) ?? key
}

// Rounded up, so it never says 0:00 while the control session is still running.
func countdown(_ left: TimeInterval) -> String {
    let seconds = Int(Swift.max(0, left.rounded(.up)))
    let clock = String(format: "%d:%02d", seconds / 60, seconds % 60)
    guard persian else { return clock }
    let digits = Array("۰۱۲۳۴۵۶۷۸۹")
    return String(clock.map { c -> Character in
        guard let n = Int(String(c)) else { return c }
        return digits[n]
    })
}

final class HUDModel: ObservableObject {
    @Published var state = "think"
    @Published var kind = ""
    @Published var detail = ""
    @Published var tier = ""
    @Published var step = 0
    @Published var max = 0
    @Published var look = CGSize.zero
    @Published var target: CGPoint?
    @Published var target2: CGPoint?
    @Published var stamp = Date()
    @Published var until: Date?
    var onStop: () -> Void = {}
}

// Pilo, the Nabu Pilot mascot: a monitor-headed pilot with a headset. Drawn in
// code on a 100 x 100 grid so it stays sharp at any size and can change
// expression with the pilot's state. assets/pilo-mascot.svg is the same
// drawing at rest.
enum PiloArt {
    static func draw(_ ctx: inout GraphicsContext, size: CGSize, t: Double, state: String, kind: String, look: CGSize, accent: Color) {
        let u = min(size.width, size.height) / 100
        let acting = state == "act"
        let typing = acting && (kind == "type" || kind == "key")
        let bob = sin(t * (acting ? 6.0 : 2.2)) * (acting ? 1.0 : 1.6) * u
        ctx.translateBy(x: (size.width - 100 * u) / 2, y: (size.height - 100 * u) / 2 + bob)
        func p(_ x: Double, _ y: Double) -> CGPoint { CGPoint(x: x * u, y: y * u) }
        func r(_ x: Double, _ y: Double, _ w: Double, _ h: Double) -> CGRect { CGRect(x: x * u, y: y * u, width: w * u, height: h * u) }
        func line(_ a: CGPoint, _ b: CGPoint, _ w: Double) {
            var path = Path()
            path.move(to: a)
            path.addLine(to: b)
            ctx.stroke(path, with: .color(accent), style: StrokeStyle(lineWidth: w * u, lineCap: .round))
        }
        func curve(_ a: CGPoint, _ b: CGPoint, _ c: CGPoint, _ w: Double) {
            var path = Path()
            path.move(to: a)
            path.addQuadCurve(to: b, control: c)
            ctx.stroke(path, with: .color(accent), style: StrokeStyle(lineWidth: w * u, lineCap: .round))
        }

        // Antenna: the dot pulses while thinking.
        line(p(50, 24), p(50, 12), 3.5)
        let pulse = state == "think" ? 0.5 + 0.5 * sin(t * 7) : 0
        let dot = 4.5 + 1.6 * pulse
        if pulse > 0 {
            ctx.fill(Path(ellipseIn: r(50 - dot - 3.5, 9 - dot - 3.5, dot * 2 + 7, dot * 2 + 7)), with: .color(accent.opacity(0.28 * pulse)))
        }
        ctx.fill(Path(ellipseIn: r(50 - dot, 9 - dot, dot * 2, dot * 2)), with: .color(accent))

        // Headset cups, head, microphone boom.
        ctx.fill(Path(roundedRect: r(6, 40, 10, 24), cornerRadius: 4 * u), with: .color(accent))
        ctx.fill(Path(roundedRect: r(84, 40, 10, 24), cornerRadius: 4 * u), with: .color(accent))
        let head = Path(roundedRect: r(13, 22, 74, 62), cornerRadius: 21 * u, style: .continuous)
        ctx.fill(head, with: .linearGradient(Gradient(colors: [Brand.slate, Brand.ink]), startPoint: p(13, 22), endPoint: p(87, 84)))
        ctx.stroke(head, with: .color(accent), lineWidth: 4.5 * u)
        curve(p(11, 62), p(33, 76), p(12, 78), 3)
        ctx.fill(Path(ellipseIn: r(31, 73, 6, 6)), with: .color(accent))

        // Eyes follow what the pilot is working on.
        var dx = look.width * 4.5
        var dy = look.height * 3.5
        if state == "think" { dx = sin(t * 3.2) * 5; dy = -1.5 }
        if typing { dx = sin(t * 9) * 2.5; dy = 3 }
        let blink = t.truncatingRemainder(dividingBy: 3.6) < 0.13
        for (cx, side) in [(36.0, 1.0), (64.0, -1.0)] {
            let ex = cx + dx
            let ey = 49 + dy
            switch state {
            case "done":
                curve(p(ex - 6.5, ey + 2), p(ex + 6.5, ey + 2), p(ex, ey - 9), 4)
            case "error", "stopped":
                line(p(ex - 6, ey + 3 * side), p(ex + 6, ey - 3 * side), 4)
            default:
                let h = blink ? 2.0 : (acting ? 17.0 : 15.0)
                ctx.fill(Path(roundedRect: r(ex - 4.5, ey - h / 2, 9, h), cornerRadius: min(4.5, h / 2) * u), with: .color(accent))
            }
        }

        // Mouth.
        let mx = 50 + dx * 0.4
        switch state {
        case "done":
            curve(p(mx - 9, 66), p(mx + 9, 66), p(mx, 77), 3.2)
        case "error", "stopped":
            curve(p(mx - 6, 70), p(mx + 6, 70), p(mx, 64), 3.2)
        case "think":
            line(p(mx - 4, 68), p(mx + 4, 68), 3.2)
        default:
            if typing {
                let open = 2.5 + 2.5 * abs(sin(t * 9))
                ctx.fill(Path(ellipseIn: r(mx - 3.5, 68 - open / 2, 7, open)), with: .color(accent))
            } else {
                curve(p(mx - 6, 67), p(mx + 6, 67), p(mx, 73), 3.2)
            }
        }
    }
}

struct Pilo: View {
    var state: String
    var kind: String
    var look: CGSize
    var accent: Color
    var body: some View {
        TimelineView(.animation(minimumInterval: 1.0 / 30.0)) { timeline in
            Canvas { ctx, size in
                PiloArt.draw(&ctx, size: size, t: timeline.date.timeIntervalSinceReferenceDate, state: state, kind: kind, look: look, accent: accent)
            }
        }
    }
}

struct PillView: View {
    @ObservedObject var model: HUDModel
    var body: some View {
        let accent = Brand.accent(state: model.state, tier: model.tier)
        HStack(spacing: 12) {
            Pilo(state: model.state, kind: model.kind, look: model.look, accent: accent).frame(width: 54, height: 54)
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 8) {
                    Text(title(state: model.state, kind: model.kind))
                        .font(.system(size: 15, weight: .semibold, design: .rounded)).foregroundColor(.white)
                    if model.max > 0 {
                        Text("\(model.step)/\(model.max)")
                            .font(.system(size: 11, weight: .medium, design: .monospaced)).foregroundColor(.white.opacity(0.45))
                    }
                    if let until = model.until {
                        TimelineView(.periodic(from: Date(), by: 1)) { timeline in
                            Text(countdown(until.timeIntervalSince(timeline.date)))
                                .font(.system(size: 13, weight: .medium, design: .monospaced)).foregroundColor(accent)
                        }
                    }
                }
                if !model.detail.isEmpty {
                    Text(model.detail).font(.system(size: 12.5)).foregroundColor(.white.opacity(0.72))
                        .lineLimit(1).truncationMode(.tail)
                }
            }
            Spacer(minLength: 8)
            if !model.tier.isEmpty {
                Text(model.tier == "online" ? "NabuGate" : model.tier)
                    .font(.system(size: 10.5, weight: .semibold, design: .rounded)).foregroundColor(accent)
                    .padding(.horizontal, 8).padding(.vertical, 4)
                    .background(Capsule().fill(accent.opacity(0.16)))
            }
            Button(action: model.onStop) {
                Image(systemName: "stop.fill").font(.system(size: 11, weight: .bold)).foregroundColor(.white.opacity(0.85))
                    .frame(width: 28, height: 28).background(Circle().fill(Color.white.opacity(0.12)))
            }
            .buttonStyle(.plain).help("Stop (press Escape twice)")
        }
        .padding(.leading, 10).padding(.trailing, 14)
        .frame(width: HUDController.pillSize.width, height: HUDController.pillSize.height)
        .background(RoundedRectangle(cornerRadius: 24, style: .continuous).fill(Brand.ink.opacity(0.94)))
        .overlay(RoundedRectangle(cornerRadius: 24, style: .continuous).strokeBorder(accent.opacity(0.55), lineWidth: 1))
        .shadow(color: .black.opacity(0.35), radius: 12, y: 5)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .environment(\.layoutDirection, persian ? .rightToLeft : .leftToRight)
    }
}

// The annotation layer covers the primary display and marks where the pilot
// is about to click, drag or scroll. It never takes mouse events.
struct AnnotationView: View {
    @ObservedObject var model: HUDModel
    var body: some View {
        TimelineView(.animation(minimumInterval: 1.0 / 30.0)) { timeline in
            Canvas { ctx, _ in
                guard model.state == "act", let p = model.target else { return }
                let accent = Brand.accent(state: model.state, tier: model.tier)
                let age = timeline.date.timeIntervalSince(model.stamp)
                if let q = model.target2 {
                    var path = Path()
                    path.move(to: p)
                    path.addLine(to: q)
                    ctx.stroke(path, with: .color(accent.opacity(0.85)), style: StrokeStyle(lineWidth: 3, lineCap: .round, dash: [8, 7]))
                    ctx.fill(Path(ellipseIn: CGRect(x: q.x - 6, y: q.y - 6, width: 12, height: 12)), with: .color(accent))
                }
                let k = age.truncatingRemainder(dividingBy: 0.9) / 0.9
                let radius = 9 + 28 * k
                // A dark edge under the ring keeps it readable on light windows.
                let ring = Path(ellipseIn: CGRect(x: p.x - radius, y: p.y - radius, width: radius * 2, height: radius * 2))
                ctx.stroke(ring, with: .color(Brand.ink.opacity(0.55 * (1 - k))), lineWidth: 6)
                ctx.stroke(ring, with: .color(accent.opacity(1 - k * 0.7)), lineWidth: 3)
                ctx.fill(Path(ellipseIn: CGRect(x: p.x - 6, y: p.y - 6, width: 12, height: 12)), with: .color(accent))
                ctx.stroke(Path(ellipseIn: CGRect(x: p.x - 6, y: p.y - 6, width: 12, height: 12)), with: .color(Brand.ink), lineWidth: 1.5)
            }
        }
        .allowsHitTesting(false)
    }
}

final class HUDPanel: NSPanel {
    override var canBecomeKey: Bool { false }
    override var canBecomeMain: Bool { false }
}

final class HUDController: NSObject, NSApplicationDelegate {
    static let pillSize = CGSize(width: 480, height: 70)
    static let margin: CGFloat = 20

    let model = HUDModel()
    var pill: NSPanel!
    var overlay: NSWindow!
    var screenFrame = CGRect.zero
    var lastEscape = Date.distantPast
    let demo = CommandLine.arguments.contains("--demo")

    func applicationDidFinishLaunching(_ notification: Notification) {
        // The primary display: the one the agent captures and clicks on.
        guard let screen = NSScreen.screens.first else { exit(1) }
        screenFrame = screen.frame

        overlay = NSWindow(contentRect: screen.frame, styleMask: .borderless, backing: .buffered, defer: false)
        configure(overlay)
        overlay.ignoresMouseEvents = true
        overlay.contentView = NSHostingView(rootView: AnnotationView(model: model))

        let size = CGSize(width: Self.pillSize.width + 2 * Self.margin, height: Self.pillSize.height + 2 * Self.margin)
        pill = HUDPanel(contentRect: CGRect(origin: pillOrigin(top: true, on: screen), size: size), styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: false)
        configure(pill)
        pill.isMovableByWindowBackground = true
        pill.contentView = NSHostingView(rootView: PillView(model: model))

        model.onStop = { [weak self] in self?.stop() }
        // Needs Accessibility; without it only the Stop button works.
        NSEvent.addGlobalMonitorForEvents(matching: .keyDown) { [weak self] event in
            if event.keyCode == 53 { self?.escape() }
        }
        setVisible(false)
        overlay.orderFrontRegardless()
        pill.orderFrontRegardless()
        if demo {
            runDemo()
        } else {
            Thread.detachNewThread { [weak self] in self?.readLoop() }
        }
    }

    func pillOrigin(top: Bool, on screen: NSScreen) -> CGPoint {
        let width = Self.pillSize.width + 2 * Self.margin, height = Self.pillSize.height + 2 * Self.margin
        return CGPoint(x: screen.frame.midX - width / 2, y: top ? screen.visibleFrame.maxY - height + 8 : screen.visibleFrame.minY - 8)
    }

    func configure(_ window: NSWindow) {
        window.isOpaque = false
        window.backgroundColor = .clear
        window.hasShadow = false
        window.level = .statusBar
        window.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .stationary, .ignoresCycle]
        window.isReleasedWhenClosed = false
    }

    func setVisible(_ visible: Bool) {
        overlay.alphaValue = visible ? 1 : 0
        pill.alphaValue = visible ? 1 : 0
        pill.ignoresMouseEvents = !visible
    }

    func reply(_ word: String) {
        FileHandle.standardOutput.write((word + "\n").data(using: .utf8)!)
    }

    func readLoop() {
        while let line = readLine(strippingNewline: true) {
            guard let data = line.data(using: .utf8), let message = try? JSONDecoder().decode(HUDMessage.self, from: data) else {
                reply("ok")
                continue
            }
            DispatchQueue.main.async { self.apply(message) }
        }
        DispatchQueue.main.async { NSApp.terminate(nil) }
    }

    // Screen point (top-left origin) for a 0-1000 coordinate pair.
    func point(_ x: Double?, _ y: Double?) -> CGPoint? {
        guard let x = x, let y = y else { return nil }
        return CGPoint(x: x / 1000 * (screenFrame.width - 1), y: y / 1000 * (screenFrame.height - 1))
    }

    // The visible pill in the same top-left coordinates.
    var pillRect: CGRect {
        let f = pill.frame.insetBy(dx: Self.margin, dy: Self.margin)
        return CGRect(x: f.minX - screenFrame.minX, y: screenFrame.maxY - f.maxY, width: f.width, height: f.height)
    }

    func apply(_ m: HUDMessage) {
        if m.state == "hide" {
            setVisible(false)
            // Let the window server take the windows off the screen before the
            // agent captures it.
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.09) { self.reply("ok") }
            return
        }
        model.state = m.state
        model.kind = m.kind ?? ""
        model.detail = m.detail ?? ""
        if let tier = m.tier { model.tier = tier }
        if let step = m.step { model.step = step }
        if let max = m.max { model.max = max }
        model.target = point(m.x, m.y)
        model.target2 = point(m.x2, m.y2)
        model.stamp = Date()
        model.until = m.seconds_left.map { Date().addingTimeInterval(Double($0)) }
        let rect = pillRect
        if let p = model.target {
            let clamp = { (v: CGFloat) -> CGFloat in Swift.max(-1, Swift.min(1, v)) }
            model.look = CGSize(width: clamp((p.x - rect.midX) / 320), height: clamp((p.y - rect.midY) / 320))
        } else {
            model.look = .zero
        }
        // Never sit on top of the thing being clicked.
        let danger = rect.insetBy(dx: -14, dy: -14)
        var covered = [model.target, model.target2].contains { candidate in candidate.map { danger.contains($0) } ?? false }
        // The bar of a control session has to stay visible, so it moves away.
        if covered, m.state == "control", let screen = NSScreen.screens.first {
            pill.setFrameOrigin(pillOrigin(top: rect.midY > screenFrame.height / 2, on: screen))
            covered = false
        }
        overlay.alphaValue = 1
        pill.alphaValue = covered ? 0 : 1
        pill.ignoresMouseEvents = covered
        if !demo { reply("ok") }
    }

    func escape() {
        let now = Date()
        if now.timeIntervalSince(lastEscape) < 0.6 { stop() }
        lastEscape = now
    }

    func stop() {
        model.state = "stopped"
        model.kind = ""
        model.detail = ""
        model.target = nil
        model.target2 = nil
        model.until = nil
        if demo { NSApp.terminate(nil) } else { reply("stop") }
    }

    func runDemo() {
        let steps: [(Double, HUDMessage)] = [
            (0.0, HUDMessage(state: "think", detail: "Open the browser and search for Muscat weather", tier: "nano", step: 1, max: 25)),
            (2.0, HUDMessage(state: "act", kind: "open_app", detail: "Safari", tier: "nano", step: 1, max: 25)),
            (3.5, HUDMessage(state: "act", kind: "click", tier: "nano", step: 2, max: 25, x: 420, y: 520)),
            (5.5, HUDMessage(state: "act", kind: "type", detail: "هوای مسقط", tier: "nano", step: 3, max: 25)),
            (7.5, HUDMessage(state: "act", kind: "drag", tier: "nano", step: 4, max: 25, x: 300, y: 600, x2: 640, y2: 720)),
            (9.5, HUDMessage(state: "error", detail: "the page did not load", tier: "nano", step: 5, max: 25)),
            (11.0, HUDMessage(state: "think", detail: "Open the browser and search for Muscat weather", tier: "online", step: 6, max: 25)),
            (13.0, HUDMessage(state: "done", detail: "28 °C and sunny in Muscat", tier: "online", step: 7, max: 25)),
            (15.0, HUDMessage(state: "control", detail: "Office assistant · click", tier: "", step: 0, max: 0, seconds_left: 125)),
        ]
        for (delay, message) in steps {
            DispatchQueue.main.asyncAfter(deadline: .now() + delay) { self.apply(message) }
        }
        DispatchQueue.main.asyncAfter(deadline: .now() + 19) { NSApp.terminate(nil) }
    }
}

@main
enum NabuPilotHUD {
    static func main() {
        let app = NSApplication.shared
        let controller = HUDController()
        app.delegate = controller
        app.setActivationPolicy(.accessory)
        app.run()
    }
}
