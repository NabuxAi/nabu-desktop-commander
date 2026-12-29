import Foundation

// Keep the identifier and the Settings anchor stable when Apple renames a pane.
// Commander is a general-purpose app, without an assistive technology entitlement.
enum Access: String, CaseIterable, Identifiable, Codable {
    case screen, accessibility, microphone

    var id: String { rawValue }

    var icon: String {
        switch self {
        case .screen: return "display"
        case .accessibility: return "hand.point.up.left"
        case .microphone: return "mic"
        }
    }

    var title: String {
        switch self {
        case .screen: return "Screen sharing"
        case .accessibility: return "Mouse and keyboard control"
        case .microphone: return "Microphone"
        }
    }

    var settingsPane: String {
        switch self {
        case .screen: return "Privacy_ScreenCapture"
        case .accessibility: return "Privacy_Accessibility"
        case .microphone: return "Privacy_Microphone"
        }
    }

    var settingsURL: URL? {
        URL(string: "x-apple.systempreferences:com.apple.preference.security?" + settingsPane)
    }

    // Apple documents this change under macOS 27.3 at support.apple.com/148830.
    func paneName(on os: OperatingSystemVersion) -> String {
        switch self {
        case .screen:
            return os.majorVersion >= 14 ? "Screen & System Audio Recording" : "Screen Recording"
        case .accessibility:
            if os.majorVersion > 27 || (os.majorVersion == 27 && os.minorVersion >= 3) {
                return "System & App Protection Override"
            }
            return "Accessibility"
        case .microphone:
            return "Microphone"
        }
    }

    var settingsPath: String {
        "Privacy & Security → " + paneName(on: ProcessInfo.processInfo.operatingSystemVersion)
    }

    var instructions: String {
        switch self {
        case .screen:
            return "For screen viewing, find Nabu Desktop Commander under Screen Recording or Screen & System Audio Recording. If missing, drag this app from Finder or use +. Mouse and keyboard control is separate."
        case .accessibility:
            return "Look for Nabu Desktop Commander. If it is missing, request access from this copy. If macOS offers Choose Apps, select only the apps you need and use Ask First. Full control can expose all your data."
        case .microphone:
            return "Respond to the microphone prompt. If you previously denied access, review Nabu Desktop Commander in Microphone settings. Pilot can ask separately."
        }
    }

    func status(granted: Bool) -> String {
        if self == .accessibility {
            return granted ? "Control access detected. Individual apps may still ask." : "Control access unconfirmed. Keep any app limits you chose."
        }
        return granted ? "Granted" : "Permission needed"
    }
}

// Persist only onboarding choices and which prompts have been offered.
// Authorization always comes from the operating system on this launch.
struct PermissionSetup: Codable, Equatable {
    private(set) var deferred: Set<Access> = []
    private(set) var reviewed: Set<Access> = []

    var required: [Access] { Access.allCases.filter { !deferred.contains($0) } }

    mutating func observe(grants: [Access: Bool]) {
        for access in Access.allCases where grants[access] == true {
            deferred.remove(access)
            reviewed.insert(access)
        }
    }

    mutating func include(_ access: Access, _ value: Bool, granted: Bool) {
        if granted || value {
            deferred.remove(access)
        } else {
            deferred.insert(access)
            reviewed.insert(access)
        }
    }

    mutating func finish() {
        reviewed = Set(Access.allCases)
    }

    // Only one OS prompt at a time. Screen access may require relaunching,
    // so ask for it last. Remember each offer before showing the prompt.
    mutating func next(installed: Bool, foreground: Bool, microphoneUndecided: Bool) -> Access? {
        guard installed, foreground else { return nil }
        if !microphoneUndecided { reviewed.insert(.microphone) }
        for access in [Access.microphone, .accessibility, .screen] {
            if !reviewed.contains(access) && !deferred.contains(access) {
                reviewed.insert(access)
                return access
            }
        }
        return nil
    }
}

// Connection can proceed when an optional grant is incomplete.
enum ConnectionOptions {
    static func sshArguments(_ enabled: Bool, _ alias: String, _ deploy: Bool) -> [String] {
        guard enabled, alias.range(of: #"^[A-Za-z0-9][A-Za-z0-9_.-]{0,62}\z"#,
                                    options: .regularExpression) != nil else { return [] }
        return ["--ssh-host", alias] + (deploy ? ["--ssh-deploy"] : [])
    }

    static func resume(linked: Bool, online: Bool, managed: Bool, released: Bool) -> Bool {
        linked && !online && (!managed || released)
    }

    static func studioSelection(blender: Bool, peer: String, program: URL? = nil) -> Data? {
        var grants = ["checks", "notes"]
        if blender { grants.append("blender") }
        if let program {
            guard peer.isEmpty, program.isFileURL, program.path.hasPrefix("/"), program.path.utf8.count <= 2048,
                  !program.path.contains(where: { $0.isNewline }) else { return nil }
            grants.append("peer")
        } else if !peer.isEmpty {
            guard peer.utf8.count <= 2048, !peer.contains(where: { $0.isWhitespace }),
                  let url = URLComponents(string: peer), let host = url.host, !host.isEmpty,
                  url.user == nil, url.password == nil, url.query == nil, url.fragment == nil,
                  url.scheme == "https" || (url.scheme == "http" && ["127.0.0.1", "localhost", "[::1]", "::1"].contains(host))
            else { return nil }
            grants.append("peer")
        }
        return try? JSONEncoder().encode(["allow": grants.joined(separator: ","), "peer": program?.path ?? peer])
    }
}

// A metadata check never mutates the app. Installation always rechecks the
// publisher and can start only when the user and all sessions are idle.
struct MacUpdateSchedule {
    enum Action { case wait, check, install }
    private(set) var due = Date.distantPast
    private(set) var pending = false

    func action(at now: Date, enabled: Bool, busy: Bool, idle: Bool) -> Action {
        guard enabled && !busy else { return .wait }
        if pending && idle { return .install }
        return now >= due ? .check : .wait
    }

    mutating func finish(at now: Date, available: Bool, retry: Bool) {
        pending = available && !retry
        due = now.addingTimeInterval(retry ? 900 : 3600)
    }
}
