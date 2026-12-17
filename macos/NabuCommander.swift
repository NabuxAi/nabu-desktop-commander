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

struct CommanderProfile: Codable, Identifiable {
    let id: String
    let name: String
}

@MainActor final class SetupModel: ObservableObject {
    @Published var profiles: [CommanderProfile] = [CommanderProfile(id:"default",name:"Default account")]
    @Published var activeProfile = "default"
    @Published var newProfileName = ""
    @Published var profileBusy = false
    private var healthGeneration = 0
    init() {
        if let data = UserDefaults.standard.data(forKey:"commander.profiles"),
           let saved = try? JSONDecoder().decode([CommanderProfile].self,from:data), !saved.isEmpty {
            profiles = saved
        }
        let chosen = UserDefaults.standard.string(forKey:"commander.activeProfile") ?? "default"
        if profiles.contains(where:{$0.id == chosen}) { activeProfile = chosen }
    }
    private func persistProfiles() {
        if let data = try? JSONEncoder().encode(profiles) { UserDefaults.standard.set(data,forKey:"commander.profiles") }
        UserDefaults.standard.set(activeProfile,forKey:"commander.activeProfile")
    }
    private var legacyService: URL {
        FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Library/LaunchAgents/com.nabuxai.nabucommander.central-agent.plist")
    }
    private func profileConfig(_ id: String) -> URL {
        let base = FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Library/Application Support/NabuCommander")
        return (id == "default" ? base : base.appendingPathComponent("profiles").appendingPathComponent(id)).appendingPathComponent("agent-central.json")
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
        guard id != activeProfile, profiles.contains(where:{$0.id == id}), !profileBusy else {return}
        guard !FileManager.default.fileExists(atPath:legacyService.path) else {
            message = "A legacy login agent is configured. Disable it explicitly before switching local accounts."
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
        persistProfiles()
        healthGeneration += 1
        deviceOnline = false
        deviceStatus = "Not connected"
        message = "Account profile selected. Connect explicitly to start this profile."
        await checkGateway()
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
    @Published var loginStatus = "Not configured"
    @Published var message = ""
    @Published var page = "Setup"
    var required: [Access] {
        (desktopEnabled ? [.screen, .accessibility] : []) + (voiceEnabled ? [.microphone] : [])
    }
    var ready: Bool { required.allSatisfy { permissions[$0] == true } && workspace != nil }
    func refresh() {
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
        let generation = healthGeneration
        let profile = activeProfile
        gatewayStatus = "Checking…"
        deviceStatus = "Checking device…"
        deviceOnline = false
        do {
            var req = URLRequest(url: URL(string:"https://link.nabuxai.com/health")!)
            req.timeoutInterval = 5
            let (data, response) = try await URLSession.shared.data(for:req)
            guard generation == healthGeneration else { return }
            let json = try JSONSerialization.jsonObject(with:data) as? [String:String]
            gatewayStatus = (response as? HTTPURLResponse)?.statusCode == 200 && json?["status"] == "ok" ? "Cloud gateway online" : "Unexpected response"
            guard gatewayStatus == "Cloud gateway online" else { deviceStatus = "Not connected"; return }
            let config = profileConfig(profile)
            guard let local = try? Data(contentsOf: config),
                  let credentials = try? JSONSerialization.jsonObject(with: local) as? [String: Any],
                  let id = credentials["device_id"] as? String,
                  let token = credentials["token"] as? String else {
                deviceStatus = "Not linked"; return
            }
            var status = URLRequest(url: URL(string: "https://link.nabuxai.com/v1/agent/link-status")!)
            status.httpMethod = "POST"
            status.timeoutInterval = 5
            status.setValue(id, forHTTPHeaderField: "X-Device-ID")
            status.setValue("Bearer " + token, forHTTPHeaderField: "Authorization")
            let (body, reply) = try await URLSession.shared.data(for: status)
            guard generation == healthGeneration else { return }
            guard (reply as? HTTPURLResponse)?.statusCode == 200,
                  let state = try JSONSerialization.jsonObject(with: body) as? [String: Bool] else {
                deviceStatus = "Not connected"; return
            }
            deviceOnline = state["linked"] == true && state["online"] == true && (connector?.isRunning == true || (profile == "default" && FileManager.default.fileExists(atPath:legacyService.path)))
            deviceStatus = deviceOnline ? "Connected" : state["linked"] == true ? "Linked · offline" : "Not linked"
        } catch {
            guard generation == healthGeneration else { return }
            if gatewayStatus == "Checking…" { gatewayStatus = "Cloud gateway unavailable" }
            deviceStatus = "Not connected"
        }
    }
    func checkUpdate(download: Bool = false, install: Bool = false) {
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
        process.arguments = install ? ["update","--install"] : download ? ["update", "--download"] : ["update"]
        let pipe = Pipe()
        process.standardOutput = pipe
        process.standardError = pipe
        process.terminationHandler = { [weak self] finished in
            let data = pipe.fileHandleForReading.readDataToEndOfFile()
            let output = String(data: data, encoding: .utf8)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            let success = finished.terminationStatus == 0
            Task { @MainActor in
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
        if connector?.isRunning == true {
            NSWorkspace.shared.open(URL(string:"https://link.nabuxai.com/")!)
            return
        }
        let process = Process()
        process.executableURL = Bundle.main.url(forAuxiliaryExecutable: "nabu-commander")
        guard !profileBusy else { return }
        process.arguments = [activeProfile == "default" && FileManager.default.fileExists(atPath:legacyService.path) ? "verify" : "connect", "--profile", activeProfile]
        do {
            try process.run()
            connector = process
        } catch { message = error.localizedDescription }
    }
    func stopConnector() {
        if connector?.isRunning == true { connector?.interrupt() }
        healthGeneration += 1
        deviceOnline = false
        deviceStatus = "Not connected"
    }
}

struct MainView: View {
    @ObservedObject var model: SetupModel
    @Environment(\.scenePhase) private var phase
    private let mint = Color(red:0.25,green:0.93,blue:0.75)
    private let violet = Color(red:0.67,green:0.46,blue:1)
    private let cyan = Color(red:0,green:0.85,blue:1)
    private let deep = Color(red:0.075,green:0.047,blue:0.16)
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var glow = false
    private var pages: [(String,String,String)] {
        [("Overview","square.grid.2x2","Overview"),("Setup","checkmark.shield","Permissions"),("Connection","desktopcomputer","Devices & accounts"),("Settings","gearshape","Settings")]
    }
    var body: some View {
        HStack(spacing:0) {
            VStack(alignment:.leading,spacing:14) {
                HStack(spacing:12) {
                    ZStack {
                        RoundedRectangle(cornerRadius:14).fill(LinearGradient(colors:[cyan,violet,.purple],startPoint:.topLeading,endPoint:.bottomTrailing))
                        Text("N").font(.system(size:28,weight:.black,design:.rounded)).foregroundStyle(.white)
                    }.frame(width:46,height:46).shadow(color:violet.opacity(0.5),radius:12)
                    VStack(alignment:.leading,spacing:2) {
                        Text("Nabu").font(.title2.bold())
                        Text("Desktop Commander").font(.caption2).foregroundStyle(.secondary)
                    }
                }
                Divider().overlay(violet.opacity(0.15))
                ForEach(pages,id:\.0) { p in
                    Button {
                        withAnimation(reduceMotion ? nil : .easeInOut(duration:0.22)) { model.page=p.0 }
                    } label: {
                        Label(p.2,systemImage:p.1)
                            .font(.system(size:13,weight:.medium))
                            .frame(maxWidth:.infinity,alignment:.leading).padding(12)
                            .background {
                                if model.page == p.0 {
                                    RoundedRectangle(cornerRadius:12).fill(LinearGradient(colors:[violet.opacity(0.68),.purple.opacity(0.35)],startPoint:.leading,endPoint:.trailing))
                                        .overlay(RoundedRectangle(cornerRadius:12).strokeBorder(violet.opacity(0.8),lineWidth:1))
                                }
                            }
                    }.buttonStyle(.plain)
                }
                Button { model.openDashboard() } label: {
                    Label("AI command center",systemImage:"sparkles").frame(maxWidth:.infinity,alignment:.leading).padding(12)
                }.buttonStyle(.plain).disabled(model.profileBusy)
                Spacer()
                Divider()
                Label(model.deviceStatus,systemImage:"circle.fill").font(.caption).foregroundStyle(model.deviceOnline ? mint : .secondary)
                Text(model.profiles.first(where:{$0.id == model.activeProfile})?.name ?? "Local profile").font(.caption).foregroundStyle(.secondary)
            }.padding(20).frame(width:225).background(.ultraThinMaterial)
            ScrollView {
                VStack(alignment:.leading,spacing:18) {
                    if model.page=="Overview" { overview }
                    else if model.page=="Setup" { setup }
                    else if model.page=="Connection" { connection }
                    else { settings }
                    if !model.message.isEmpty { Text(model.message).font(.caption).foregroundStyle(.secondary) }
                }.padding(28).frame(maxWidth:900,alignment:.leading).frame(maxWidth:.infinity,alignment:.center)
            }
        }
        .background {
            ZStack {
                deep
                RadialGradient(colors:[violet.opacity(0.46),.clear],center:.topLeading,startRadius:0,endRadius:520)
                RadialGradient(colors:[cyan.opacity(0.16),.clear],center:.bottomTrailing,startRadius:0,endRadius:420)
            }.ignoresSafeArea()
        }
        .frame(minWidth:820,minHeight:600)
        .preferredColorScheme(.dark)
        .tint(violet)
        .onAppear {
            model.refresh()
            if model.page == "Setup" { model.page = "Overview" }
            if !reduceMotion { withAnimation(.easeInOut(duration:2.4).repeatForever(autoreverses:true)) { glow=true } }
        }
        .onReceive(NotificationCenter.default.publisher(for: NSApplication.willTerminateNotification)) { _ in model.stopConnector() }
        .onChange(of:phase) { p in if p == .active { model.refresh() } }
    }
    private var overview: some View {
        VStack(alignment:.leading,spacing:18) {
            Text("Your computers, in your command.").font(.system(size:32,weight:.bold,design:.rounded))
            Text("Connect, manage and control your authorized devices.").foregroundStyle(.secondary)
            ZStack {
                RoundedRectangle(cornerRadius:24).fill(LinearGradient(colors:[violet.opacity(0.30),deep.opacity(0.55),cyan.opacity(0.12)],startPoint:.topLeading,endPoint:.bottomTrailing))
                Ellipse().stroke(LinearGradient(colors:[cyan,violet],startPoint:.leading,endPoint:.trailing),lineWidth:2)
                    .frame(width:250,height:85).rotationEffect(.degrees(-12)).opacity(glow ? 0.45 : 0.95)
                RoundedRectangle(cornerRadius:21).strokeBorder(violet.opacity(0.4),lineWidth:1).frame(width:130,height:112)
                Image(systemName:"laptopcomputer").font(.system(size:90,weight:.ultraLight)).foregroundStyle(LinearGradient(colors:[.white,cyan,violet],startPoint:.topLeading,endPoint:.bottomTrailing)).shadow(color:violet.opacity(glow ? 0.8 : 0.3),radius:18)
                VStack { Spacer(); Text(model.deviceStatus).font(.headline).foregroundStyle(model.deviceOnline ? mint : .secondary).padding(.bottom,16) }
            }.frame(height:200).overlay(RoundedRectangle(cornerRadius:24).strokeBorder(violet.opacity(0.35),lineWidth:1))
            HStack(spacing:12) {
                overviewCard("Connection",model.deviceStatus,"desktopcomputer",model.deviceOnline ? mint : violet)
                overviewCard("Cloud",model.gatewayStatus,"cloud",cyan)
                overviewCard("Permissions","\(model.permissions.values.filter{$0}.count) granted","checkmark.shield",mint)
            }
            HStack {
                Button("Check connection") { Task { await model.checkGateway() } }
                Spacer()
                Button { model.openDashboard() } label: { Label("Open AI command center",systemImage:"sparkles") }.buttonStyle(.borderedProminent).disabled(model.profileBusy)
            }
            Text("Device connection is verified independently of gateway health.").font(.caption).foregroundStyle(.secondary)
        }.task {
            while !Task.isCancelled {
                await model.checkGateway()
                try? await Task.sleep(nanoseconds:10_000_000_000)
            }
        }
    }
    private func overviewCard(_ title:String,_ value:String,_ icon:String,_ color:Color) -> some View {
        VStack(alignment:.leading,spacing:10) {
            Image(systemName:icon).font(.title2).foregroundStyle(color)
            Text(title).font(.caption).foregroundStyle(.secondary)
            Text(value).font(.headline).lineLimit(2)
        }.padding(16).frame(maxWidth:.infinity,minHeight:115,alignment:.topLeading)
        .background(.ultraThinMaterial,in:RoundedRectangle(cornerRadius:18))
        .overlay(RoundedRectangle(cornerRadius:18).strokeBorder(violet.opacity(0.24),lineWidth:1))
    }
    private var setup: some View {
        VStack(alignment:.leading,spacing:16) {
            Text("Make this Mac ready").font(.largeTitle.bold())
            Text("Choose the capabilities you need. Each permission is checked by macOS. Denied permissions keep the related capability locked. This preview does not capture or control the screen.").foregroundStyle(.secondary)
            Toggle("Set up screen sharing and computer control",isOn:$model.desktopEnabled)
            Toggle("Set up the voice assistant",isOn:$model.voiceEnabled)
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
                }.padding(14).background(.ultraThinMaterial,in:RoundedRectangle(cornerRadius:16)).overlay(RoundedRectangle(cornerRadius:16).strokeBorder(violet.opacity(0.24),lineWidth:1))
            }
            HStack {
                Image(systemName:"folder").foregroundStyle(mint)
                VStack(alignment:.leading) { Text("Project workspace").font(.headline); Text(model.workspace?.path ?? "No folder chosen").font(.caption).foregroundStyle(.secondary) }
                Spacer()
                Button("Choose folder") { model.chooseWorkspace() }
            }.padding(14).background(.ultraThinMaterial,in:RoundedRectangle(cornerRadius:16)).overlay(RoundedRectangle(cornerRadius:16).strokeBorder(violet.opacity(0.24),lineWidth:1))
            HStack {
                Button("Check again") { model.refresh() }
                Spacer()
                Button("Continue") { model.page="Connection" }.buttonStyle(.borderedProminent).tint(mint).disabled(!model.ready)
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
            Button("Disconnect local agent") { model.stopConnector() }
            Text("Each profile requires its own browser verification. Labels are local, not proof of cloud identity.").font(.caption).foregroundStyle(.secondary)
            Divider()
            Text("NabuAuth").font(.title2.bold())
            Text("Open the command center and verify this Mac with your Nabu account.").foregroundStyle(.secondary)
            HStack {
                Button("Manage / switch accounts") { NSWorkspace.shared.open(URL(string:"https://link.nabuxai.com/")!) }
                Button("Add account") { NSWorkspace.shared.open(URL(string:"https://link.nabuxai.com/auth/nabu/login?add=1")!) }
            }
        }.task {
            while !Task.isCancelled {
                await model.checkGateway()
                try? await Task.sleep(nanoseconds: 10_000_000_000)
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
            Text(model.updateStatus).font(.caption).foregroundStyle(.secondary).textSelection(.enabled)
            HStack {
                Button("Check for updates") { model.checkUpdate() }
                Button("Download verified update") { model.checkUpdate(download:true) }
                Button("Install update") { model.checkUpdate(download:true,install:true) }
            }.disabled(model.updateBusy)
            Text("Packages are verified before installation. The previous version is retained for recovery.").font(.caption).foregroundStyle(.secondary)
            Divider()
            Text("Voice models").font(.headline)
            Text("TinyASR · Qwen / LM Studio · Cilla").foregroundStyle(mint)
            Text("Provider integration is not implemented in this build. No microphone recording or audio uploads occur.").foregroundStyle(.secondary)
        }
    }
}

@main struct NabuCommanderApp: App {
    @StateObject private var model = SetupModel()
    var body: some Scene {
        WindowGroup("Nabu Desktop Commander") { MainView(model:model) }
        MenuBarExtra("Nabu Commander",systemImage:"terminal") {
            Button("Open command center") { model.openDashboard() }
            Button("Refresh permissions") { model.refresh() }
            Divider()
            Button("Quit") { NSApplication.shared.terminate(nil) }
        }
    }
}
