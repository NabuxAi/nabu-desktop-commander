import Foundation

// Exercises the same plan and routes as Commander, without opening Settings
// or requesting any permissions on the build machine.
@main
enum MacPermissionTests {
    static func main() throws {
        func version(_ major: Int, _ minor: Int = 0) -> OperatingSystemVersion {
            OperatingSystemVersion(majorVersion: major, minorVersion: minor, patchVersion: 0)
        }
        for bad in ["", " ", "a/b", "-x", "host\n", "host cmd", String(repeating: "a", count: 64)] {
            precondition(ConnectionOptions.sshArguments(true, bad, true).isEmpty)
        }
        precondition(ConnectionOptions.sshArguments(true, "mac.lan", true) == ["--ssh-host","mac.lan","--ssh-deploy"])
        precondition(ConnectionOptions.sshArguments(false, "mac.lan", true).isEmpty)
        precondition(ConnectionOptions.resume(linked: true, online: false, managed: false, released: false))
        precondition(!ConnectionOptions.resume(linked: true, online: false, managed: true, released: false))
        precondition(!ConnectionOptions.resume(linked: false, online: false, managed: false, released: false))
        for bad in ["http://example.com/mcp", "https://test:secret@localhost", "https://example.com/?key=x"] {
            precondition(ConnectionOptions.studioSelection(blender: true, peer: bad) == nil)
        }
        precondition(ConnectionOptions.studioSelection(blender: true, peer: "http://127.0.0.1:8888/mcp") != nil)
        var updates = MacUpdateSchedule()
        let now = Date()
        func pick(_ seconds: Double = 0, enabled: Bool = true, busy: Bool = false, idle: Bool = false) -> MacUpdateSchedule.Action {
            updates.action(at: now.addingTimeInterval(seconds), enabled: enabled, busy: busy, idle: idle)
        }
        precondition(pick() == .check)
        precondition(pick(enabled: false) == .wait && pick(busy: true) == .wait)
        updates.finish(at: now, available: true, retry: false)
        precondition(pick() == .wait && pick(idle: true) == .install)
        precondition(pick(enabled: false, idle: true) == .wait && pick(busy: true, idle: true) == .wait)
        precondition(pick(3600) == .check)
        updates.finish(at: now, available: false, retry: false)
        precondition(pick(3599, idle: true) == .wait && pick(3600) == .check)
        updates.finish(at: now, available: false, retry: true)
        precondition(pick(899) == .wait && pick(900) == .check)
        let control = Access.accessibility
        for os in [version(13), version(26), version(27), version(27, 2)] {
            precondition(control.paneName(on: os) == "Accessibility")
        }
        for os in [version(27, 3), version(27, 10), version(28)] {
            precondition(control.paneName(on: os) == "System & App Protection Override")
        }
        precondition(Access.screen.paneName(on: version(13)) == "Screen Recording")
        precondition(Access.screen.paneName(on: version(27, 3)) == "Screen & System Audio Recording")
        precondition(Access.microphone.paneName(on: version(27, 3)) == "Microphone")
        // Foundation on Linux can leave URL.query empty for an opaque
        // scheme. Check the complete route as well as its parsed anchor.
        for (access, anchor) in [(control, "Privacy_Accessibility"),
                                 (Access.screen, "Privacy_ScreenCapture"),
                                 (Access.microphone, "Privacy_Microphone")] {
            guard let route = access.settingsURL else { preconditionFailure("Missing Settings route") }
            precondition(route.absoluteString == "x-apple.systempreferences:com.apple.preference.security?" + anchor)
            precondition(URLComponents(url: route, resolvingAgainstBaseURL: false)?.query == anchor)
        }

        var fresh = PermissionSetup()
        let order: [Access] = [.microphone, .accessibility, .screen]
        precondition(fresh.required == Access.allCases)
        precondition(fresh.next(installed: false, foreground: true, microphoneUndecided: true) == nil)
        precondition(fresh.next(installed: true, foreground: false, microphoneUndecided: true) == nil)
        precondition(fresh.reviewed.isEmpty)
        precondition(fresh.next(installed: true, foreground: true, microphoneUndecided: false) == .accessibility)
        fresh.finish()
        precondition(fresh.next(installed: true, foreground: true, microphoneUndecided: true) == nil)

        // All 8 grant combinations crossed with all 8 prior selection combinations.
        // Relaunch between requests. A previously offered prompt must never repeat.
        for grants in 0..<8 {
            for skips in 0..<8 {
                var plan = PermissionSetup()
                var state: [Access: Bool] = [:]
                for (index, access) in order.enumerated() {
                    if (skips & (1 << index)) != 0 { plan.include(access, false, granted: false) }
                    state[access] = (grants & (1 << index)) != 0
                }
                plan.observe(grants: state)
                for (index, access) in order.enumerated() {
                    let required = state[access] == true || (skips & (1 << index)) == 0
                    precondition(plan.required.contains(access) == required)
                    if state[access] == true {
                        plan.include(access, false, granted: true)
                        precondition(plan.required.contains(access))
                    }
                }
                let expected = order.filter { state[$0] != true && plan.required.contains($0) }
                for access in expected {
                    precondition(plan.next(installed: true, foreground: true, microphoneUndecided: true) == access)
                    let saved = try JSONEncoder().encode(plan)
                    plan = try JSONDecoder().decode(PermissionSetup.self, from: saved)
                }
                precondition(plan.next(installed: true, foreground: true, microphoneUndecided: true) == nil)
                plan.observe(grants: [.microphone: false, .screen: false, .accessibility: false])
                precondition(plan.next(installed: true, foreground: true, microphoneUndecided: false) == nil)
            }
        }
        print("Permission routing, foreground launch, resume and all 64 combinations passed.")
    }
}
