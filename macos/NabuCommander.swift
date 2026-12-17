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

@MainActor final class SetupModel: ObservableObject {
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
        gatewayStatus = "Checking…"
        deviceStatus = "Checking device…"
        deviceOnline = false
        do {
            var req = URLRequest(url: URL(string:"https://link.nabuxai.com/health")!)
            req.timeoutInterval = 5
            let (data, response) = try await URLSession.shared.data(for:req)
            let json = try JSONSerialization.jsonObject(with:data) as? [String:String]
            gatewayStatus = (response as? HTTPURLResponse)?.statusCode == 200 && json?["status"] == "ok" ? "Cloud gateway online" : "Unexpected response"
                    guard gatewayStatus == "Cloud gateway online" else { deviceStatus = "Not connected"; return }
            let config = FileManager.default.homeDirectoryForCurrentUser
                .appendingPathComponent("Library/Application Support/NabuCommander/agent-central.json")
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
            guard (reply as? HTTPURLResponse)?.statusCode == 200,
                  let state = try JSONSerialization.jsonObject(with: body) as? [String: Bool] else {
                deviceStatus = "Not connected"; return
            }
            deviceOnline = state["linked"] == true && state["online"] == true
            deviceStatus = deviceOnline ? "Connected" : state["linked"] == true ? "Linked · offline" : "Not linked"
        } catch {
            if gatewayStatus == "Checking…" { gatewayStatus = "Cloud gateway unavailable" }
            deviceStatus = "Not connected"
        }
    }
    func checkUpdate(download: Bool = false) {
        guard !updateBusy, let executable = Bundle.main.url(forAuxiliaryExecutable: "nabu-commander") else { return }
        updateBusy = true
        updateStatus = download ? "Downloading verified package…" : "Checking for updates…"
        let process = Process()
        process.executableURL = executable
        process.arguments = download ? ["update", "--download"] : ["update"]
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
                if success && download {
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
        let service = FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Library/LaunchAgents/com.nabuxai.nabucommander.central-agent.plist")
        process.arguments = [FileManager.default.fileExists(atPath: service.path) ? "verify" : "connect"]
        do {
            try process.run()
            connector = process
        } catch { message = error.localizedDescription }
    }
    func stopConnector() {
        if connector?.isRunning == true { connector?.terminate() }
    }
}

struct MainView: View {
    @ObservedObject var model: SetupModel
    @Environment(\.scenePhase) private var phase
    private let mint = Color(red:0.45,green:0.88,blue:0.70)
    var body: some View {
        HStack(spacing:0) {
            VStack(alignment:.leading,spacing:16) {
                HStack { Image(systemName:"terminal.fill").foregroundStyle(mint); Text("NABU").font(.system(size:23,weight:.bold,design:.monospaced)) }
                Text("DESKTOP COMMANDER").font(.caption2).tracking(1.1).foregroundStyle(.secondary)
                Divider()
                ForEach(["Setup","Connection","Settings"],id:\.self) { p in
                    Button { model.page=p } label: {
                        Label(p,systemImage:p=="Setup" ? "checkmark.shield" : p=="Connection" ? "network" : "gearshape")
                            .frame(maxWidth:.infinity,alignment:.leading).padding(10)
                            .background(model.page==p ? mint.opacity(0.15) : .clear,in:RoundedRectangle(cornerRadius:8))
                    }.buttonStyle(.plain)
                }
                Spacer()
                Label("Native preview",systemImage:"circle.fill").font(.caption).foregroundStyle(mint)
            }.padding(20).frame(width:215).background(Color(nsColor:.controlBackgroundColor))
            ScrollView {
                VStack(alignment:.leading,spacing:18) {
                    if model.page=="Setup" { setup }
                    else if model.page=="Connection" { connection }
                    else { settings }
                    if !model.message.isEmpty { Text(model.message).font(.caption).foregroundStyle(.secondary) }
                }.padding(30).frame(maxWidth:780,alignment:.leading).frame(maxWidth:.infinity,alignment:.center)
            }
        }.frame(minWidth:800,minHeight:600)
        .preferredColorScheme(.dark)
        .onAppear { model.refresh(); model.openDashboard() }
        .onReceive(NotificationCenter.default.publisher(for: NSApplication.willTerminateNotification)) { _ in model.stopConnector() }
        .onChange(of:phase) { p in if p == .active { model.refresh() } }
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
                }.padding(14).background(.quaternary,in:RoundedRectangle(cornerRadius:12))
            }
            HStack {
                Image(systemName:"folder").foregroundStyle(mint)
                VStack(alignment:.leading) { Text("Project workspace").font(.headline); Text(model.workspace?.path ?? "No folder chosen").font(.caption).foregroundStyle(.secondary) }
                Spacer()
                Button("Choose folder") { model.chooseWorkspace() }
            }.padding(14).background(.quaternary,in:RoundedRectangle(cornerRadius:12))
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
                Button("Open command center") { model.openDashboard() }.buttonStyle(.borderedProminent)
            }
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
            }.disabled(model.updateBusy)
            Text("Packages are verified before download is made available. Install the new application explicitly.").font(.caption).foregroundStyle(.secondary)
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
