import SwiftUI
import AppKit
import ApplicationServices
import CoreGraphics
import AVFoundation
import ServiceManagement

enum Access: String, CaseIterable, Identifiable {
    case screen = "Screen Recording"
    case accessibility = "Accessibility"
    case microphone = "Microphone"
    var id: String { rawValue }
    var icon: String {
        switch self { case .screen: return "display"; case .accessibility: return "hand.point.up.left"; case .microphone: return "mic" }
    }
    var detail: String {
        switch self {
        case .screen: return "Required for future visible screen-sharing sessions."
        case .accessibility: return "Required for future authorized mouse and keyboard control."
        case .microphone: return "Required for the optional Persian voice assistant."
        }
    }
    var settingsPane: String {
        switch self {
        case .screen: return "Privacy_ScreenCapture"
        case .accessibility: return "Privacy_Accessibility"
        case .microphone: return "Privacy_Microphone"
        }
    }
}

// Read only the local policy fields. Never display credentials or infer
// cloud authorization from a local configuration file.
private struct CloudPermissionSnapshot: Decodable {
    var cloud_advanced_opt_ins: [String]?
    var allow_exec: Bool?
    var execution_policy: String?
    var allowed_executables: [String]?
    var workspace_root: String?
    var allow_remote_input: Bool?
    var allow_remote_screenshot: Bool?
    var file_root: String?
    var allow_file_write: Bool?
    var allow_remote_audio: Bool?

    func status(_ capability: String) -> String {
        let known = Set(["terminal", "input", "screenshot", "files", "audio"])
        let optIns = Set(cloud_advanced_opt_ins ?? [])
        guard optIns.isSubset(of: known), optIns.contains(capability) else { return "Not opted in" }
        func nonempty(_ value: String?) -> Bool {
            !(value ?? "").trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        }
        let configured: Bool
        switch capability {
        case "terminal":
            let executables = allowed_executables ?? []
            configured = allow_exec == true && execution_policy == nil && nonempty(workspace_root) && !executables.isEmpty && executables.allSatisfy { nonempty($0) }
        case "input": configured = allow_remote_input == true
        case "screenshot": configured = allow_remote_screenshot == true
        case "files": configured = nonempty(file_root)
        case "audio": configured = allow_remote_audio == true
        default: configured = false
        }
        guard configured else { return "Local prerequisite missing" }
        if capability == "files" {
            return allow_file_write == true ? "Local write flag set" : "Local read only"
        }
        return "Locally configured"
    }
}

struct CommanderProfile: Codable, Identifiable {
    let id: String
    let name: String
}

@MainActor final class SetupModel: ObservableObject {
    @Published var profiles: [CommanderProfile] = [CommanderProfile(id:"default",name:"Default account")]
    @Published var activeProfile = "default"
    @Published var newProfileName = ""
    @Published var profileBusy = false
    @Published var sshEnabled = false
    @Published var sshAlias = ""
    @Published var sshDeploy = false
    @Published var connectorActive = false
    private var healthGeneration = 0
    private var checkedEnrollment = false
    init() {
        if let data = UserDefaults.standard.data(forKey:"commander.profiles"),
           let saved = try? JSONDecoder().decode([CommanderProfile].self,from:data), !saved.isEmpty {
            profiles = saved
        }
        let chosen = UserDefaults.standard.string(forKey:"commander.activeProfile") ?? "default"
        if profiles.contains(where:{$0.id == chosen}) { activeProfile = chosen }
        Task { @MainActor [weak self] in
            try? await Task.sleep(nanoseconds: 15_000_000_000)
            while !Task.isCancelled, self != nil {
                self?.automaticUpdateIfIdle()
                try? await Task.sleep(nanoseconds: 60_000_000_000)
            }
        }
    }
    private func persistProfiles() {
        if let data = try? JSONEncoder().encode(profiles) { UserDefaults.standard.set(data,forKey:"commander.profiles") }
        UserDefaults.standard.set(activeProfile,forKey:"commander.activeProfile")
    }
    private var legacyService: URL {
        FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Library/LaunchAgents/com.nabuxai.nabucommander.central-agent.plist")
    }
    private var standaloneInstalled: Bool {
        let plist = FileManager.default.homeDirectoryForCurrentUser
            .appendingPathComponent("Library/LaunchAgents/com.nabuxai.desktop-commander.plist")
        return FileManager.default.fileExists(atPath: plist.path)
    }
    private func profileConfig(_ id: String) -> URL {
        let base = FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Library/Application Support/NabuCommander")
        let central = (id == "default" ? base : base.appendingPathComponent("profiles").appendingPathComponent(id)).appendingPathComponent("agent-central.json")
        // Read the standalone installer's enrollment only for the default
        // profile, never as a substitute for a selected named account.
        if id == "default", standaloneInstalled, !FileManager.default.fileExists(atPath: central.path) {
            return base.appendingPathComponent("agent.json")
        }
        return central
    }
    func addProfile() {
        let name = newProfileName.trimmingCharacters(in:.whitespacesAndNewlines)
        guard !name.isEmpty, name.count <= 60, profiles.count < 10 else { return }
        profiles.append(CommanderProfile(id:UUID().uuidString.lowercased(),name:name))
        newProfileName = ""
        persistProfiles()
        message = "Profile created. Select it and verify the correct NabuAuth account in the browser."
    }
    func selectProfile(_ id: String) async {
        guard id != activeProfile, profiles.contains(where:{$0.id == id}), !profileBusy, !updateBusy else {return}
        guard !standaloneInstalled, !FileManager.default.fileExists(atPath:legacyService.path) else {
            message = "A login agent is configured. Disconnect it locally before switching accounts."
            return
        }
        profileBusy = true
        defer { profileBusy = false }
        stopConnector()
        for _ in 0..<50 {
            if connector?.isRunning != true { break }
            try? await Task.sleep(nanoseconds:100_000_000)
        }
        guard connector?.isRunning != true else { message = "Previous agent is still stopping; account was not changed."; return }
        activeProfile = id
        refreshCloudPermissions()
        persistProfiles()
        healthGeneration += 1
        deviceOnline = false
        deviceStatus = "Not connected"
        message = "Account profile selected. Connect explicitly to start this profile."
        await checkGateway()
    }
    @Published private(set) var cloudPermissionStatus: [String:String] = [:]
    func refreshCloudPermissions() {
        let keys = ["terminal", "input", "screenshot", "files", "audio"]
        cloudPermissionStatus = Dictionary(uniqueKeysWithValues: keys.map { ($0, "Not configured") })
        guard let data = try? Data(contentsOf: profileConfig(activeProfile)),
              let snapshot = try? JSONDecoder().decode(CloudPermissionSnapshot.self, from: data) else { return }
        cloudPermissionStatus = Dictionary(uniqueKeysWithValues: keys.map { ($0, snapshot.status($0)) })
    }
    @Published var permissions: [Access: Bool] = [:]
    @Published var workspace: URL?
    @Published var voiceEnabled = false
    @Published var desktopEnabled = false
    @Published var gatewayStatus = "Not checked"
    @Published var deviceStatus = "Not connected"
    @Published var deviceOnline = false
    @Published var updateStatus = "Not checked"
    @Published var updateBusy = false
    @Published var automaticUpdates = (UserDefaults.standard.object(forKey: "commander.autoUpdate") as? Bool) ?? true {
        didSet { UserDefaults.standard.set(automaticUpdates, forKey: "commander.autoUpdate") }
    }
    private var nextAutomaticCheck = Date.distantPast
    private func automaticUpdateIfIdle() {
        guard automaticUpdates, Date() >= nextAutomaticCheck, !updateBusy, !profileBusy,
              connector?.isRunning != true, NSApp.modalWindow == nil, !NSApp.isActive else { return }
        nextAutomaticCheck = Date().addingTimeInterval(3600)
        checkUpdate(automatic: true)
    }
    private func reopenVerifiedApp() {
        let config = NSWorkspace.OpenConfiguration()
        config.createsNewApplicationInstance = true
        config.activates = false
        NSWorkspace.shared.openApplication(at: Bundle.main.bundleURL, configuration: config) { [weak self] app, error in
            Task { @MainActor in
                if app != nil {
                    NSApplication.shared.terminate(nil)
                } else {
                    self?.updateBusy = false
                    self?.updateStatus = error?.localizedDescription ?? "Update installed. Reopen Commander."
                }
            }
        }
    }
    @Published var loginStatus = "Not configured"
    @Published var message = ""
    @Published var page = "Overview"
    var required: [Access] {
        (desktopEnabled ? [.screen, .accessibility] : []) + (voiceEnabled ? [.microphone] : [])
    }
    var ready: Bool { required.allSatisfy { permissions[$0] == true } && workspace != nil }
    func refresh() {
        refreshCloudPermissions()
        permissions = [.screen: CGPreflightScreenCaptureAccess(),
                       .accessibility: AXIsProcessTrusted(),
                       .microphone: AVCaptureDevice.authorizationStatus(for: .audio) == .authorized]
        loginStatus = String(describing: SMAppService.mainApp.status)
    }
    func settings(_ access: Access) {
        if let url = URL(string: "x-apple.systempreferences:com.apple.preference.security?" + access.settingsPane) {
            NSWorkspace.shared.open(url)
        }
    }
    func request(_ access: Access) {
        switch access {
        case .screen:
            if !CGPreflightScreenCaptureAccess() { _ = CGRequestScreenCaptureAccess() }
            if !CGPreflightScreenCaptureAccess() { settings(access) }
        case .accessibility:
            let options = [kAXTrustedCheckOptionPrompt.takeUnretainedValue() as String: true] as CFDictionary
            if !AXIsProcessTrustedWithOptions(options) { settings(access) }
        case .microphone:
            if AVCaptureDevice.authorizationStatus(for: .audio) == .notDetermined {
                AVCaptureDevice.requestAccess(for: .audio) { _ in Task { @MainActor in self.refresh() } }
            } else if AVCaptureDevice.authorizationStatus(for: .audio) != .authorized { settings(access) }
        }
        refresh()
    }
    func chooseWorkspace() {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.allowsMultipleSelection = false
        panel.message = "Choose only the project folder you want Commander to use."
        if panel.runModal() == .OK { workspace = panel.url }
    }
    func checkGateway() async {
        healthGeneration += 1
        checkedEnrollment = false
        let generation = healthGeneration
        let profile = activeProfile
        if !deviceOnline {
            gatewayStatus = "Checking…"
            deviceStatus = "Checking device…"
        }
        var reachedGateway = false
        do {
            var req = URLRequest(url: URL(string:"https://link.nabuxai.com/health")!)
            req.timeoutInterval = 5
            let (data, response) = try await URLSession.shared.data(for:req)
            guard generation == healthGeneration else { return }
            let json = try JSONSerialization.jsonObject(with:data) as? [String:String]
            gatewayStatus = (response as? HTTPURLResponse)?.statusCode == 200 && json?["status"] == "ok" ? "Cloud gateway online" : "Unexpected response"
            guard gatewayStatus == "Cloud gateway online" else {
                deviceOnline = false
                deviceStatus = "Not connected"
                return
            }
            reachedGateway = true
            let config = profileConfig(profile)
            if !FileManager.default.fileExists(atPath: config.path) {
                deviceOnline = false
                deviceStatus = "Not linked"
                checkedEnrollment = true
                return
            }
            guard (try? config.resourceValues(forKeys: [.isSymbolicLinkKey]))?.isSymbolicLink == false,
                  let local = try? Data(contentsOf: config),
                  let credentials = try? JSONSerialization.jsonObject(with: local) as? [String: Any],
                  let id = credentials["device_id"] as? String, !id.isEmpty,
                  let token = credentials["token"] as? String, !token.isEmpty else {
                deviceOnline = false
                deviceStatus = "Could not read local enrollment"; return
            }
            guard credentials["server"] as? String == "https://link.nabuxai.com" else {
                deviceOnline = false
                deviceStatus = "This profile uses another gateway"
                return
            }
            var status = URLRequest(url: URL(string: "https://link.nabuxai.com/v1/agent/link-status")!)
            status.httpMethod = "POST"
            status.timeoutInterval = 5
            status.setValue(id, forHTTPHeaderField: "X-Device-ID")
            status.setValue("Bearer " + token, forHTTPHeaderField: "Authorization")
            let (body, reply) = try await URLSession.shared.data(for: status)
            guard generation == healthGeneration else { return }
            guard (reply as? HTTPURLResponse)?.statusCode == 200,
                  let state = try JSONSerialization.jsonObject(with: body) as? [String: Bool],
                  let linked = state["linked"], let online = state["online"] else {
                deviceOnline = false
                deviceStatus = "Could not verify device"; return
            }
            checkedEnrollment = true
            deviceOnline = linked && online
            if deviceOnline {
                deviceStatus = connector?.isRunning == true ? "Connected" : "Connected via another agent"
                if let checks = state["diagnostic"] {
                    deviceStatus += checks ? " · system checks on" : " · system checks off"
                }
            } else {
                deviceStatus = linked ? "Linked · offline" : "Not linked"
            }
        } catch {
            guard generation == healthGeneration else { return }
            if !reachedGateway { gatewayStatus = "Cloud gateway unavailable" }
            deviceOnline = false
            deviceStatus = "Not connected"
        }
    }
    func openInk() {
        let panel = NSOpenPanel()
        panel.title = "Select Start-Mac.command in your Nabu Ink folder"
        panel.message = "Open only your trusted Nabu Ink launcher. First use installs Python packages in that folder. Use the microphone button to start offline Persian recognition."
        panel.prompt = "Open launcher"
        panel.allowsMultipleSelection = false
        panel.canChooseDirectories = false
        guard panel.runModal() == .OK, let url = panel.url else { return }
        if url.lastPathComponent != "Start-Mac.command" || !NSWorkspace.shared.open(url) {
            let alert = NSAlert()
            alert.messageText = "Could not open Nabu Ink"
            alert.informativeText = "Choose Start-Mac.command inside the extracted Nabu Ink folder."
            alert.runModal()
        }
    }
    func checkUpdate(download: Bool = false, install: Bool = false, automatic: Bool = false) {
        guard !updateBusy, let executable = Bundle.main.url(forAuxiliaryExecutable: "nabu-commander") else { return }
        if install {
            let alert = NSAlert()
            alert.messageText = "Install verified update?"
            alert.informativeText = "Commander will quit after staging the signed package. Stop any separately running agent first. Reopen the app after installation."
            alert.addButton(withTitle:"Install and quit")
            alert.addButton(withTitle:"Cancel")
            guard alert.runModal() == .alertFirstButtonReturn else { return }
        }
        updateBusy = true
        updateStatus = download ? "Downloading verified package…" : "Checking for updates…"
        let process = Process()
        process.executableURL = executable
        process.arguments = automatic ? ["update", "--apply-app"] : install ? ["update","--install"] : download ? ["update", "--download"] : ["update"]
        let pipe = Pipe()
        process.standardOutput = pipe
        process.standardError = pipe
        process.terminationHandler = { [weak self] finished in
            let data = pipe.fileHandleForReading.readDataToEndOfFile()
            let output = String(data: data, encoding: .utf8)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            let success = finished.terminationStatus == 0
            Task { @MainActor in
                if automatic && success && output.components(separatedBy: .newlines).contains(where: { $0.hasPrefix("Installed ") }) {
                    self?.reopenVerifiedApp()
                    return
                }
                if automatic && !success { self?.nextAutomaticCheck = Date().addingTimeInterval(900) }
                self?.updateBusy = false
                self?.updateStatus = output.isEmpty ? (success ? "Update check complete" : "Update unavailable") : output
                if success && install && output.contains("Verified installer started") {
                    self?.stopConnector()
                    NSApplication.shared.terminate(nil)
                } else if success && download {
                    if let root = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first {
                        NSWorkspace.shared.open(root.appendingPathComponent("NabuCommander/updates"))
                    }
                }
            }
        }
        do { try process.run() } catch {
            updateBusy = false
            updateStatus = error.localizedDescription
        }
    }
    func setLogin(_ enabled: Bool) {
        do {
            if enabled { try SMAppService.mainApp.register() } else { try SMAppService.mainApp.unregister() }
            message = "Login item updated. macOS may require approval in System Settings."
        } catch { message = error.localizedDescription }
        refresh()
    }
    private var connector: Process?
    func openDashboard() {
        guard !profileBusy else { return }
        guard !updateBusy else { message = "An update check is in progress."; return }
        if connector?.isRunning == true {
            NSWorkspace.shared.open(URL(string:"https://link.nabuxai.com/")!)
            return
        }
        profileBusy = true
        Task { @MainActor in
            defer { profileBusy = false }
            let expected = healthGeneration + 1
            await checkGateway()
            guard expected == healthGeneration, !Task.isCancelled, !updateBusy else { return }
            guard checkedEnrollment else {
                message = "Could not check the previous connection. Try again before starting an agent."
                return
            }
            openCheckedDashboard()
        }
    }
    private func openCheckedDashboard() {
        if connector?.isRunning == true || deviceOnline || (activeProfile == "default" && standaloneInstalled) {
            if connector?.isRunning != true {
                message = deviceOnline
                    ? "An external agent manages this connection. Review changes in the active agent."
                    : "The standalone login agent is offline. Start it locally and check the connection again."
            }
            NSWorkspace.shared.open(URL(string:"https://link.nabuxai.com/")!)
            return
        }
        let process = Process()
        process.executableURL = Bundle.main.url(forAuxiliaryExecutable: "nabu-commander")
        let legacy = activeProfile == "default" && FileManager.default.fileExists(atPath:legacyService.path)
        var args = [legacy ? "verify" : "connect", "--profile", activeProfile]
        if sshEnabled {
            guard !legacy else { message = "Disconnect the legacy agent before starting an SSH session."; return }
            guard sshAlias.range(of: #"^[A-Za-z0-9][A-Za-z0-9_.-]{0,62}\z"#, options: .regularExpression) != nil else {
                message = "Enter one trusted OpenSSH alias on this Mac."
                return
            }
            args += ["--ssh-host", sshAlias]
            if sshDeploy { args.append("--ssh-deploy") }
        }
        process.arguments = args
        process.terminationHandler = { [weak self] finished in
            Task { @MainActor in
                guard let self = self, self.connector === finished else { return }
                self.clearSSH()
                self.connectorActive = false
                if finished.terminationStatus != 0 && finished.terminationReason == .exit {
                    self.message = "The local agent exited. Check your connection and local settings."
                }
            }
        }
        do {
            try process.run()
            connector = process
            connectorActive = true
        } catch { message = error.localizedDescription }
    }
    private func clearSSH() {
        sshEnabled = false
        sshDeploy = false
        sshAlias = ""
    }
    func stopConnector() {
        clearSSH()
        if connector?.isRunning == true { connector?.interrupt() }
        healthGeneration += 1
        deviceOnline = false
        deviceStatus = "Not connected"
    }
}

private let auroraViolet = Color(red:0.67,green:0.46,blue:1)
private let auroraCyan = Color(red:0,green:0.85,blue:1)
private let auroraMint = Color(red:0.25,green:0.93,blue:0.75)

private struct AuroraGlass: ViewModifier {
    var tint: Color = auroraViolet
    func body(content: Content) -> some View {
        content.padding(16)
            .background(LinearGradient(colors:[tint.opacity(0.23),Color.white.opacity(0.035)],startPoint:.topLeading,endPoint:.bottomTrailing),in:RoundedRectangle(cornerRadius:18))
            .overlay(RoundedRectangle(cornerRadius:18).strokeBorder(tint.opacity(0.36),lineWidth:1))
            .shadow(color:.black.opacity(0.17),radius:12,y:6)
    }
}
private struct AuroraButton: ButtonStyle {
    @Environment(\.isEnabled) private var enabled
    @Environment(\.accessibilityReduceMotion) private var reduced
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.font(.system(size:15,weight:.semibold))
            .padding(.vertical,13).padding(.horizontal,25)
            .frame(maxWidth:.infinity)
            .background(LinearGradient(colors:[auroraViolet,Color(red:0.30,green:0.27,blue:0.91),auroraCyan],startPoint:.bottomLeading,endPoint:.topTrailing),in:RoundedRectangle(cornerRadius:17))
            .overlay(RoundedRectangle(cornerRadius:17).strokeBorder(.white.opacity(0.55),lineWidth:1))
            .shadow(color:auroraViolet.opacity(0.52),radius:14,y:5)
            .opacity(enabled ? 1 : 0.45)
            .scaleEffect(configuration.isPressed && !reduced ? 0.97 : 1)
            .animation(reduced ? nil : .spring(response:0.24,dampingFraction:0.75),value:configuration.isPressed)
    }
}
private struct AuroraStar: Shape {
    func path(in rect: CGRect) -> Path {
        let x = rect.midX, y = rect.midY, w = rect.width / 2, h = rect.height / 2
        var p = Path()
        p.move(to: CGPoint(x:x,y:y-h))
        p.addQuadCurve(to:CGPoint(x:x+w,y:y),control:CGPoint(x:x+w*0.21,y:y-h*0.21))
        p.addQuadCurve(to:CGPoint(x:x,y:y+h),control:CGPoint(x:x+w*0.21,y:y+h*0.21))
        p.addQuadCurve(to:CGPoint(x:x-w,y:y),control:CGPoint(x:x-w*0.21,y:y+h*0.21))
        p.addQuadCurve(to:CGPoint(x:x,y:y-h),control:CGPoint(x:x-w*0.21,y:y-h*0.21))
        p.closeSubpath()
        return p
    }
}
private struct AuroraMark: View {
    var body: some View {
        AuroraStar()
            .fill(LinearGradient(colors:[.white,auroraCyan,auroraViolet,Color.purple],startPoint:.topLeading,endPoint:.bottomTrailing))
            .overlay(AuroraStar().stroke(LinearGradient(colors:[.white,.white.opacity(0.1),auroraCyan.opacity(0.9)],startPoint:.topLeading,endPoint:.bottomTrailing),lineWidth:1.5))
            .overlay(AuroraStar().fill(.white.opacity(0.16)).scaleEffect(0.65).rotationEffect(.degrees(12)))
            .shadow(color:auroraViolet.opacity(0.8),radius:9)
    }
}
private struct AuroraDevice: View {
    var online: Bool
    @Environment(\.accessibilityReduceMotion) private var reduced
    private let orbit = LinearGradient(colors:[auroraCyan,auroraViolet,.white.opacity(0.75)],startPoint:.leading,endPoint:.trailing)
    private var hardware: some View {
        VStack(spacing:0) {
            ZStack {
                RoundedRectangle(cornerRadius:10).fill(Color(red:0.04,green:0.035,blue:0.12))
                ZStack {
                    RoundedRectangle(cornerRadius:6).fill(LinearGradient(colors:[Color(red:0.03,green:0.13,blue:0.36),Color(red:0.22,green:0.06,blue:0.52),Color(red:0.09,green:0.07,blue:0.26)],startPoint:.topLeading,endPoint:.bottomTrailing))
                    Ellipse().fill(auroraCyan.opacity(0.63)).frame(width:156,height:42).blur(radius:22).rotationEffect(.degrees(-23)).offset(x:-37,y:-34)
                    Ellipse().fill(auroraViolet.opacity(0.83)).frame(width:180,height:55).blur(radius:23).rotationEffect(.degrees(-21)).offset(x:43,y:35)
                    AuroraMark().frame(width:64,height:64)
                    VStack { RoundedRectangle(cornerRadius:3).fill(.black.opacity(0.8)).frame(width:42,height:7); Spacer() }
                }.clipShape(RoundedRectangle(cornerRadius:6)).padding(6)
            }.frame(width:232,height:142)
                .overlay(RoundedRectangle(cornerRadius:10).strokeBorder(LinearGradient(colors:[.white.opacity(0.95),auroraViolet,auroraCyan],startPoint:.topLeading,endPoint:.bottomTrailing),lineWidth:2))
            ZStack {
                RoundedRectangle(cornerRadius:5).fill(LinearGradient(colors:[.white,Color(red:0.56,green:0.50,blue:0.76),auroraCyan.opacity(0.8)],startPoint:.top,endPoint:.bottom))
                VStack(spacing:1.5) {
                    ForEach(0..<4) { _ in
                        HStack(spacing:2) {
                            ForEach(0..<12) { _ in RoundedRectangle(cornerRadius:1).fill(Color(red:0.10,green:0.08,blue:0.22)).frame(width:13,height:3) }
                        }
                    }
                    RoundedRectangle(cornerRadius:2).strokeBorder(.white.opacity(0.5),lineWidth:0.7).frame(width:65,height:8)
                }.padding(2)
            }.frame(width:282,height:31).rotation3DEffect(.degrees(34),axis:(x:1,y:0,z:0),anchor:.top,perspective:0.35)
        }.rotation3DEffect(.degrees(-10),axis:(x:0,y:1,z:0))
            .shadow(color:auroraViolet.opacity(0.6),radius:19,y:9)
    }
    private func scene(at t: Double) -> some View {
        let bob = reduced ? 0.0 : sin(t * .pi / 3) * 6
        let light = reduced ? 0.8 : 0.72 + 0.20 * sin(t * .pi / 2)
        return ZStack {
            Ellipse().fill(auroraViolet.opacity(0.35)).frame(width:320,height:76).blur(radius:26).offset(y:52)
            ForEach(0..<3) { i in
                Ellipse().stroke(orbit,lineWidth:i == 0 ? 2.4 : 0.7)
                    .frame(width:CGFloat(310+i*28),height:CGFloat(64+i*16)).opacity(i == 0 ? light : 0.28).offset(y:59)
            }
            hardware.offset(y:CGFloat(bob - 10))
            Ellipse().trim(from:0.02,to:0.49).stroke(orbit,style:StrokeStyle(lineWidth:2.5,lineCap:.round))
                .frame(width:338,height:80).offset(y:59).shadow(color:auroraCyan.opacity(0.9),radius:5)
            if online {
                Circle().fill(auroraCyan).frame(width:6,height:6)
                    .shadow(color:auroraCyan,radius:6).offset(x:CGFloat(cos(reduced ? 0 : t * 0.8) * 169),y:59 + CGFloat(sin(reduced ? 0 : t * 0.8) * 40))
            }
        }
    }
    var body: some View {
        Group {
            if reduced { scene(at:0) }
            else { TimelineView(.animation(minimumInterval:1.0/30.0)) { context in scene(at:context.date.timeIntervalSinceReferenceDate) } }
        }.frame(height:205).frame(maxWidth:.infinity).accessibilityHidden(true)
    }
}
struct MainView: View {
    @ObservedObject var model: SetupModel
    @Environment(\.scenePhase) private var phase
    @Environment(\.accessibilityReduceMotion) private var reduced
    private let mint = auroraMint
    private let links = [("Overview","square.grid.2x2"),("Connection","desktopcomputer"),("AI Control","sparkles"),("Requests","terminal"),("Setup","checkmark.shield"),("Accounts","person.crop.circle"),("Settings","gearshape")]
    var body: some View {
        HStack(spacing:0) {
            VStack(alignment:.leading,spacing:12) {
                HStack(spacing:10) {
                    AuroraMark().frame(width:38,height:38)
                    VStack(alignment:.leading,spacing:2) {
                        Text("Nabu").font(.system(size:25,weight:.bold))
                        Text("Desktop Commander").font(.system(size:11)).foregroundStyle(.white.opacity(0.68))
                    }
                }.padding(.bottom,24)
                ForEach(links,id:\.0) { item in
                    Button { withAnimation(reduced ? nil : .easeInOut(duration:0.18)) { model.page=item.0 } } label: {
                        HStack(spacing:12) {
                            Image(systemName:item.1).font(.system(size:17)).frame(width:23)
                            Text(item.0 == "Setup" ? "Permissions" : item.0).font(.system(size:14,weight:model.page == item.0 ? .semibold : .regular))
                            Spacer(minLength:0)
                        }.padding(12)
                            .background(model.page==item.0 ? auroraViolet.opacity(0.35) : .clear,in:RoundedRectangle(cornerRadius:12))
                            .overlay(RoundedRectangle(cornerRadius:12).strokeBorder(model.page==item.0 ? Color.white.opacity(0.25) : .clear,lineWidth:1))
                    }.buttonStyle(.plain)
                }
                Spacer()
                Label(model.deviceOnline ? "Device connected" : "Device not connected",systemImage:"circle.fill").font(.caption).foregroundStyle(model.deviceOnline ? mint : .white.opacity(0.6))
            }.padding(19).frame(width:220).background(Color.white.opacity(0.055))
            ScrollView {
                VStack(alignment:.leading,spacing:17) {
                    switch model.page {
                    case "Overview": overview
                    case "Setup": setup
                    case "Connection","Accounts": connection
                    case "AI Control": portal("AI Control","Open the authorized cloud workspace to select a device and send supported commands.","sparkles")
                    case "Requests": portal("Requests","Open the cloud workspace to inspect real request history and results.","terminal")
                    default: settings
                    }
                    if !model.message.isEmpty { Text(model.message).font(.caption).foregroundStyle(.secondary).textSelection(.enabled) }
                }.padding(26).frame(maxWidth:820,alignment:.leading).frame(maxWidth:.infinity,alignment:.center)
            }
        }.frame(minWidth:850,minHeight:640)
        .background {
            ZStack {
                Color(red:0.075,green:0.045,blue:0.18)
                LinearGradient(colors:[auroraViolet.opacity(0.32),.clear,auroraCyan.opacity(0.12)],startPoint:.topLeading,endPoint:.bottomTrailing)
                RadialGradient(colors:[auroraViolet.opacity(0.37),.clear],center:.init(x:0.68,y:0.27),startRadius:10,endRadius:410)
            }.ignoresSafeArea()
        }
        .preferredColorScheme(.dark)
        .tint(auroraViolet)
        .task { model.refresh(); while !Task.isCancelled { if !model.profileBusy { await model.checkGateway() }; try? await Task.sleep(nanoseconds:10_000_000_000) } }
        .onReceive(NotificationCenter.default.publisher(for: NSApplication.willTerminateNotification)) { _ in model.stopConnector() }
        .onChange(of:phase) { p in if p == .active { model.refresh() } }
    }
    private func card(_ title:String,_ value:String,_ symbol:String,_ color:Color) -> some View {
        HStack(spacing:12) {
            Image(systemName:symbol).font(.system(size:25,weight:.medium)).foregroundStyle(color).frame(width:45,height:45)
                .background(color.opacity(0.14),in:RoundedRectangle(cornerRadius:13))
            VStack(alignment:.leading,spacing:4) { Text(title).font(.system(size:15,weight:.semibold)); Text(value).font(.caption).foregroundStyle(.secondary).lineLimit(2) }
            Spacer(minLength:0)
        }.frame(maxWidth:.infinity,alignment:.leading).modifier(AuroraGlass(tint:color))
    }
    private var overview: some View {
        VStack(spacing:14) {
            AuroraDevice(online:model.deviceOnline)
            Text(model.deviceOnline ? "Your Mac is connected." : "Your Mac, in your control.").font(.system(size:34,weight:.bold)).multilineTextAlignment(.center)
            Label(model.deviceOnline ? "Connected" : "Not connected",systemImage:"circle.fill").foregroundStyle(model.deviceOnline ? mint : .secondary).font(.subheadline)
            LazyVGrid(columns:[GridItem(.flexible()),GridItem(.flexible())],spacing:12) {
                Button { model.page="Connection" } label:{card("Devices",model.deviceStatus,"desktopcomputer",auroraCyan)}.buttonStyle(.plain)
                Button { model.page="Requests" } label:{card("Requests","View live history","waveform.path",auroraViolet)}.buttonStyle(.plain)
                Button { model.page="Setup" } label:{card("Permissions",model.ready ? "Setup complete" : "Review local permissions","checkmark.shield",mint)}.buttonStyle(.plain)
                Button { model.page="Connection" } label:{card("Cloud",model.gatewayStatus,"cloud",auroraViolet)}.buttonStyle(.plain)
            }
            Button { model.page = model.ready ? "AI Control" : "Setup" } label: { Label(model.ready ? "Launch AI Control" : "Set up AI Control",systemImage:"sparkle") }.buttonStyle(AuroraButton())
        }.frame(maxWidth:.infinity)
    }
    private func portal(_ title:String,_ detail:String,_ symbol:String) -> some View {
        VStack(spacing:20) {
            AuroraDevice(online:model.deviceOnline)
            Label(title,systemImage:symbol).font(.largeTitle.bold())
            Text(detail).multilineTextAlignment(.center).foregroundStyle(.secondary)
            Button("Open command center") { model.openDashboard() }.buttonStyle(AuroraButton()).disabled(model.profileBusy)
        }.frame(maxWidth:.infinity).modifier(AuroraGlass())
    }
    private var cloudPermissionsPanel: some View {
        VStack(alignment:.leading,spacing:12) {
            Text("Cloud device permissions").font(.title2.bold())
            Text("Local policy for the selected profile. These indicators do not grant access or confirm OAuth, gateway policy, OS permission, or adapter readiness.").font(.caption).foregroundStyle(.secondary)
            ForEach(["terminal", "input", "screenshot", "files", "audio"], id: \.self) { capability in
                HStack {
                    Text(["terminal":"Terminal", "input":"Mouse & keyboard", "screenshot":"Screenshot", "files":"Workspace files", "audio":"Audio control"][capability] ?? capability).font(.headline)
                    Spacer()
                    Text(model.cloudPermissionStatus[capability] ?? "Not checked").font(.caption).foregroundStyle(.secondary)
                }
            }
            Button("Refresh local policy") { model.refreshCloudPermissions() }
            Text("Review only. Changes require explicit local configuration and separate gateway grants.").font(.caption).foregroundStyle(.secondary)
        }.modifier(AuroraGlass(tint:auroraCyan))
        .onAppear { model.refreshCloudPermissions() }
    }
    private var setup: some View {
        VStack(alignment:.leading,spacing:16) {
            Text("Make this Mac ready").font(.largeTitle.bold())
            Text("Choose the capabilities you need. Each permission is checked by macOS. Denied permissions keep the related capability locked. This preview does not capture or control the screen.").foregroundStyle(.secondary)
            Toggle("Set up screen sharing and computer control",isOn:$model.desktopEnabled)
            Toggle("Set up the voice assistant",isOn:$model.voiceEnabled)
            cloudPermissionsPanel
            ProgressView(value:Double(model.required.filter{model.permissions[$0]==true}.count)+(model.workspace == nil ? 0:1),total:Double(model.required.count+1)).tint(mint)
            ForEach(model.required) { a in
                HStack(alignment:.center,spacing:14) {
                    Image(systemName:a.icon).font(.title2).frame(width:34).foregroundStyle(mint)
                    VStack(alignment:.leading,spacing:5) {
                        Text(a.rawValue).font(.headline)
                        Text(a.detail).font(.caption).foregroundStyle(.secondary)
                        Text(model.permissions[a]==true ? "Granted" : "Permission needed").font(.caption.bold()).foregroundStyle(model.permissions[a]==true ? mint : .orange)
                    }
                    Spacer()
                    if model.permissions[a] != true { Button("Grant permission") { model.request(a) } }
                    Button("Settings") { model.settings(a) }.buttonStyle(.borderless)
                }.modifier(AuroraGlass(tint:auroraCyan))
            }
            HStack {
                Image(systemName:"folder").foregroundStyle(mint)
                VStack(alignment:.leading) { Text("Project workspace").font(.headline); Text(model.workspace?.path ?? "No folder chosen").font(.caption).foregroundStyle(.secondary) }
                Spacer()
                Button("Choose folder") { model.chooseWorkspace() }
            }.modifier(AuroraGlass(tint:auroraCyan))
            HStack {
                Button("Check again") { model.refresh() }
                Spacer()
                Button("Continue") { model.page="Connection" }.buttonStyle(.borderedProminent).tint(auroraViolet).disabled(!model.ready)
            }
            Text("Full Disk Access, global input monitoring and broad Automation permissions are not required by this preview. You can change or revoke permissions in System Settings at any time.").font(.caption).foregroundStyle(.secondary)
        }
    }
    private var connection: some View {
        VStack(alignment:.leading,spacing:16) {
            Text("Connection").font(.largeTitle.bold())
            Label(model.gatewayStatus,systemImage:"network").font(.headline)
            Label(model.deviceStatus,systemImage:"circle.fill").foregroundStyle(model.deviceOnline ? mint : .secondary)
            Text("Cloud gateway • link.nabuxai.com").foregroundStyle(.secondary)
            VStack(alignment:.leading,spacing:8) {
                Toggle("SSH tasks for this connection", isOn:$model.sshEnabled)
                    .onChange(of:model.sshEnabled) { enabled in if !enabled { model.sshDeploy = false } }
                if model.sshEnabled {
                    HStack {
                        TextField("Trusted OpenSSH alias", text:$model.sshAlias)
                            .onChange(of:model.sshAlias) { _ in model.sshDeploy = false }
                        Toggle("Allow deploy", isOn:$model.sshDeploy)
                    }
                    Text("Nabu receives the alias. Each SSH task requires approval on this Mac. Disconnect to end the session.")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }.disabled(model.connectorActive || model.profileBusy)
            HStack {
                Button("Check connection") { Task { await model.checkGateway() } }
                Button("Connect / open command center") { model.openDashboard() }.buttonStyle(.borderedProminent).disabled(model.profileBusy)
            }
            Divider()
            Text("Local account profiles").font(.title2.bold())
            Picker("Active profile",selection:Binding(get:{model.activeProfile},set:{ id in Task { await model.selectProfile(id) } })) {
                ForEach(model.profiles) { profile in Text(profile.name).tag(profile.id) }
            }.disabled(model.profileBusy)
            HStack {
                TextField("New account label",text:$model.newProfileName)
                Button("Add profile") { model.addProfile() }.disabled(model.profiles.count >= 10 || model.newProfileName.trimmingCharacters(in:.whitespacesAndNewlines).isEmpty)
            }
            Button("Disconnect local agent") { model.stopConnector() }.disabled(!model.connectorActive)
            Text("Each profile requires its own browser verification. Labels are local, not proof of cloud identity.").font(.caption).foregroundStyle(.secondary)
            Divider()
            Text("NabuAuth").font(.title2.bold())
            Text("Open the command center and verify this Mac with your Nabu account.").foregroundStyle(.secondary)
            HStack {
                Button("Manage / switch accounts") { NSWorkspace.shared.open(URL(string:"https://link.nabuxai.com/")!) }
                Button("Add account") { NSWorkspace.shared.open(URL(string:"https://link.nabuxai.com/auth/nabu/login?add=1")!) }
            }
        }
    }
    private var settings: some View {
        VStack(alignment:.leading,spacing:16) {
            Text("Settings").font(.largeTitle.bold())
            Text("Launch at login").font(.headline)
            Text(model.loginStatus).foregroundStyle(.secondary)
            HStack {
                Button("Enable login item") { model.setLogin(true) }
                Button("Disable login item") { model.setLogin(false) }
            }
            Divider()
            Text("Software updates").font(.headline)
            Toggle("Install verified updates automatically when idle", isOn: $model.automaticUpdates)
                .disabled(model.updateBusy)
            Text(model.updateStatus).font(.caption).foregroundStyle(.secondary).textSelection(.enabled)
            HStack {
                Button("Check for updates") { model.checkUpdate() }
                Button("Download verified update") { model.checkUpdate(download:true) }
                Button("Install update") { model.checkUpdate(download:true,install:true) }
            }.disabled(model.updateBusy)
            Text("Packages are verified before installation. The previous version is retained for recovery.").font(.caption).foregroundStyle(.secondary)
            Divider()
            Text("Nabu Ink").font(.headline)
            Text("Screen drawing · Offline Persian voice commands").foregroundStyle(mint)
            Text("Open the separate Ink companion and tap its mic to listen for up to 60 seconds. The companion may request its own microphone permission.").foregroundStyle(.secondary)
            Button("Open Nabu Ink…") { model.openInk() }
        }
    }
}

@main struct NabuCommanderApp: App {
    @StateObject private var model = SetupModel()
    var body: some Scene {
        WindowGroup("Nabu Desktop Commander") { MainView(model:model) }
        MenuBarExtra("Nabu Commander",systemImage:"sparkle") {
            VStack(alignment:.leading,spacing:13) {
                HStack {
                    AuroraMark().frame(width:32,height:32)
                    VStack(alignment:.leading) {
                        Text("Nabu Commander").font(.headline)
                        Label(model.deviceOnline ? "Connected" : "Not connected",systemImage:"circle.fill").font(.caption).foregroundStyle(model.deviceOnline ? auroraMint : .secondary)
                    }
                }
                Divider()
                Label(model.gatewayStatus,systemImage:"cloud").font(.caption)
                Button("Open command center") { model.openDashboard() }.buttonStyle(AuroraButton()).disabled(model.profileBusy)
                Button("Check connection") { Task { await model.checkGateway() } }
                Button("Open Nabu Ink…") { model.openInk() }
                Button("Refresh permissions") { model.refresh() }
                Divider()
                Button("Quit") { NSApplication.shared.terminate(nil) }
            }.padding(18).frame(width:290)
            .background(Color(red:0.10,green:0.07,blue:0.22))
            .preferredColorScheme(.dark)
        }.menuBarExtraStyle(.window)
    }
}
