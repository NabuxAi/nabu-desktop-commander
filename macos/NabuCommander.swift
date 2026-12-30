import SwiftUI
import AppKit
import ApplicationServices
import CoreGraphics
import AVFoundation
import ServiceManagement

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

// The bundled CLI reports one JSON result. A stale package left in the
// cache must never cause a relaunch, a quit, or an open-in-Finder action.
private struct UpdateReport: Decodable, Sendable {
    enum State: String, Decodable, Sendable {
        case current, available, downloaded, installed, error
        case noManifest = "no_manifest"
        case installerStarted = "installer_started"
    }
    let state: State
    let message: String
}

@MainActor final class SetupModel: ObservableObject {
    let localControls = DesktopControls()
    let background = BackgroundTasks()
    private var openedBackground = false
    func openBackgroundIfRequested() {
        guard !openedBackground, CommandLine.arguments.contains("--background-lock-test") else { return }
        openedBackground = true
        page = "Background"
        background.startTest()
    }
    private var offeredSession = false
    func showControlRequestIfNeeded() {
        guard !offeredSession, installed, CommandLine.arguments.contains("--show-local-control") else { return }
        offeredSession = true
        localControls.requestStart()
    }

    @Published var profiles: [CommanderProfile] = [CommanderProfile(id:"default",name:"Default account")]
    @Published var activeProfile = "default"
    @Published var newProfileName = ""
    @Published var profileBusy = false
    enum SystemChecks: String, CaseIterable {
        case profile = "Use saved profile"
        case checks = "System checks only"
        case disabled = "Disable execution"
    }
    @Published var systemChecks = SystemChecks.profile
    @Published var sshEnabled = false
    @Published var sshAlias = ""
    @Published var sshDeploy = false
    @Published var connectorActive = false
    @Published var studioEnabled = false
    @Published var studioBlender = false
    @Published var studioPeer = ""
    @Published var studioStatus = ""
    @Published var studioProgram: URL?
    @Published var studioFeedback = ""
    @Published var studioTesting = false
    @Published var waitingForLock = false
    private var studioProbe: Task<Void, Never>?
    func chooseStudioPeer() {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = false
        panel.allowsMultipleSelection = false
        panel.prompt = "Choose trusted program"
        panel.message = "Nabu will launch this local MCP executable over stdio without arguments. Select a program you trust."
        guard panel.runModal() == .OK, let url = panel.url else { return }
        guard FileManager.default.isExecutableFile(atPath: url.path) else {
            studioFeedback = "Choose a local MCP executable."
            return
        }
        studioPeer = ""
        studioProgram = url
        studioFeedback = ""
    }
    func showStudioFolder() {
        let root = FileManager.default.homeDirectoryForCurrentUser
            .appendingPathComponent("Library/Application Support/NabuCommander/Studio")
        if !NSWorkspace.shared.open(root) { studioFeedback = "Run a local note or Blender test first." }
    }
    private func lockReported() -> Bool {
        (CGSessionCopyCurrentDictionary() as? [String: Any])?["CGSSessionScreenIsLocked"] as? Bool == true
    }
    func stopWaiting() { if waitingForLock { studioProbe?.cancel() } }
    func testStudio(_ kind: String, onLock: Bool = false) {
        guard !studioTesting, !updateBusy, let cli = Bundle.main.url(forAuxiliaryExecutable: "nabu-commander") else { return }
        let isPeer = kind == "peer" || kind == "send"
        let address = studioProgram?.path ?? studioPeer
        if isPeer && (address.isEmpty || ConnectionOptions.studioSelection(blender: false, peer: studioPeer, program: studioProgram) == nil) {
            studioFeedback = "Choose a trusted executable or enter an HTTPS or loopback MCP URL."
            return
        }
        studioTesting = true
        waitingForLock = onLock
        studioProbe = Task { @MainActor in
            let activity = WorkActivity("Nabu Studio local test")
            defer {
                withExtendedLifetime(activity) {}
                studioTesting = false
                waitingForLock = false
                studioProbe = nil
            }
            if onLock {
                studioFeedback = "Lock this Mac within two minutes. Nabu will run date, create a note and check its edit."
                for _ in 0..<120 {
                    if lockReported() || Task.isCancelled { break }
                    try? await Task.sleep(nanoseconds: 1_000_000_000)
                }
                guard !Task.isCancelled, lockReported() else {
                    studioFeedback = "Test stopped without a confirmed screen lock."
                    return
                }
                waitingForLock = false
            }
            studioFeedback = "Testing…"
            let result = await Self.runStudioCheck(cli, kind, isPeer ? address : "")
            let prefix = onLock ? (lockReported() ? "Locked at start and finish · " : "Lock only confirmed at start · ") : ""
            studioFeedback = prefix + result
        }
    }
    private nonisolated static func runStudioCheck(_ cli: URL, _ kind: String, _ peer: String) async -> String {
        await Task.detached(priority: .utility) { () -> String in
            let process = Process()
            let output = Pipe()
            let input = Pipe()
            process.executableURL = cli
            process.arguments = ["studio-check", kind]
            process.standardInput = input
            process.standardOutput = output
            process.standardError = output
            do {
                if !peer.isEmpty { try input.fileHandleForWriting.write(contentsOf: JSONEncoder().encode(peer)) }
                try input.fileHandleForWriting.close()
                try process.run()
                let data = output.fileHandleForReading.readDataToEndOfFile()
                process.waitUntilExit()
                let text = String(decoding: data.prefix(2400), as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
                return process.terminationStatus == 0 && !text.isEmpty ? text : "Test failed. " + text
            } catch { return "The local Studio check could not start." }
        }.value
    }
    private var studioActivity: WorkActivity?
    var missingSSH: Bool {
        sshEnabled && ConnectionOptions.sshArguments(true, sshAlias, sshDeploy).isEmpty
    }
    var canReconnect: Bool { lastDeviceID != nil && !deviceOnline && !connectorActive }
    func connectOnly() {
        clearSSH()
        endFolderSession()
        openDashboard()
    }
    private var healthGeneration = 0
    private var checkedEnrollment = false
    #if NABU_PINNED_UPDATES
    let hasUpdateKey = true
    #else
    let hasUpdateKey = false
    #endif
    init() {
        if let data = UserDefaults.standard.data(forKey: Self.setupKey),
           let saved = try? JSONDecoder().decode(PermissionSetup.self, from: data) {
            setupPlan = saved
        } else {
            page = "Setup"
        }
        if let data = UserDefaults.standard.data(forKey:"commander.profiles"),
           let saved = try? JSONDecoder().decode([CommanderProfile].self,from:data), !saved.isEmpty {
            profiles = saved
        }
        let chosen = UserDefaults.standard.string(forKey:"commander.activeProfile") ?? "default"
        if profiles.contains(where:{$0.id == chosen}) { activeProfile = chosen }
        if CommandLine.arguments.contains("--background-lock-test") { page = "Background" }
        guard hasUpdateKey else { return }
        if CommandLine.arguments.contains("--enable-signed-updates") {
            automaticUpdates = true
            UserDefaults.standard.set(true, forKey: "commander.autoUpdate")
            updateStatus = "Automatic updates enabled. First check in about 15 seconds."
            page = "Settings"
        }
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
        detected = nil
        releasedID = nil
        lastDeviceID = nil
        lastProbe = .distantPast
        workspace = nil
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
    @Published var allowFinder = false
    @Published private(set) var reportedVersion: String?
    @Published private(set) var reportedFolder: String?
    private var folderLease: FileHandle?
    private var folderPolicyEnabled = true
    @Published var settingsIssue: String?
    @Published var gatewayStatus = "Not checked"
    @Published var deviceStatus = "Not connected"
    @Published var deviceOnline = false
    @Published var updateStatus = "Not checked"
    @Published var updateBusy = false
    @Published private(set) var missingStableManifest = false
    @Published var automaticUpdates = (UserDefaults.standard.object(forKey: "commander.autoUpdate") as? Bool) ?? true {
        didSet {
            UserDefaults.standard.set(automaticUpdates, forKey: "commander.autoUpdate")
            schedule = MacUpdateSchedule()
            if !automaticUpdates { updateStatus = "Automatic updates paused." }
        }
    }
    @Published private(set) var checkingFeed = false
    private var schedule = MacUpdateSchedule()
    private var idleForUpdate: Bool {
        !localControls.active && !studioTesting && !background.busy && !connectorActive &&
        !profileBusy && connector?.isRunning != true && NSApp.modalWindow == nil && !NSApp.isActive
    }
    private func automaticUpdateIfIdle() {
        let action = schedule.action(at: Date(), enabled: installed && automaticUpdates,
                                     busy: updateBusy || checkingFeed, idle: idleForUpdate)
        switch action {
        case .check: checkUpdate(automatic: true, metadataOnly: true)
        case .install: checkUpdate(automatic: true)
        case .wait: break
        }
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
    @Published var page = "Overview" {
        didSet {
            if page != "Setup" && setupStep != nil { endWalkthrough() }
        }
    }
    private static let setupKey = "commander.permissionSetup.v1"
    @Published private(set) var setupStep: Access?
    @Published private(set) var setupPlan = PermissionSetup() {
        didSet {
            if setupPlan != oldValue, let data = try? JSONEncoder().encode(setupPlan) {
                UserDefaults.standard.set(data, forKey: Self.setupKey)
            }
        }
    }
    private var didStartSetup = false
    @Published private(set) var waitingForMic = false
    var required: [Access] { setupPlan.required }
    var ready: Bool { required.allSatisfy { permissions[$0] == true } && workspace != nil }

    func setIncluded(_ access: Access, _ included: Bool) {
        setupPlan.include(access, included, granted: permissions[access] == true)
        if setupStep == access && !included && permissions[access] != true { nextStep() }
    }
    func refresh() {
        refreshCloudPermissions()
        loginStatus = String(describing: SMAppService.mainApp.status)
        refreshPermissions()
    }
    private func refreshPermissions() {
        guard installed else { permissions = [:]; return }
        let current: [Access: Bool] = [
            .screen: CGPreflightScreenCaptureAccess(),
            .accessibility: AXIsProcessTrusted(),
            .microphone: AVCaptureDevice.authorizationStatus(for: .audio) == .authorized
        ]
        if current != permissions || !didStartSetup {
            permissions = current
            setupPlan.observe(grants: current)
        }
    }
    func foregroundCheck() {
        refresh()
        guard page != "Background", installed, NSApp.isActive, guide == nil, !waitingForMic else { return }
        if !didStartSetup {
            didStartSetup = true
            nextStep()
        } else {
            advanceIfResolved()
        }
    }
    func checkVisiblePermissions() {
        guard NSApp.isActive, installed, page == "Setup", setupStep != nil || guide != nil else { return }
        refreshPermissions()
        advanceIfResolved()
    }
    private func advanceIfResolved() {
        guard let current = setupStep, page == "Setup", guide == nil, !waitingForMic else { return }
        if permissions[current] == true || (current == .microphone && AVCaptureDevice.authorizationStatus(for: .audio) != .notDetermined) {
            nextStep()
        }
    }
    private func nextStep() {
        guard page != "Background", installed, NSApp.isActive, guide == nil, !waitingForMic else { return }
        refreshPermissions()
        settingsIssue = nil
        let undecided = AVCaptureDevice.authorizationStatus(for: .audio) == .notDetermined
        let next = setupPlan.next(installed: installed, foreground: NSApp.isActive, microphoneUndecided: undecided)
        setupStep = next
        guard let next = next else { return }
        page = "Setup"
        request(next)
    }
    func endWalkthrough() {
        setupPlan.finish()
        setupStep = nil
        settingsIssue = nil
    }
    func settings(_ access: Access) {
        guard installed else { showInstall(); return }
        settingsIssue = nil
        revealApp()
        guard let url = access.settingsURL, NSWorkspace.shared.open(url) else {
            settingsIssue = "Open System Settings manually and go to " + access.settingsPath + "."
            return
        }
    }
    // Do not race asynchronous prompts with an automatic Settings redirect.
    func request(_ access: Access) {
        guard installed else { showInstall(); return }
        guard NSApp.isActive, !waitingForMic else { return }
        settingsIssue = nil
        switch access {
        case .screen:
            if !CGPreflightScreenCaptureAccess() { _ = CGRequestScreenCaptureAccess() }
        case .accessibility:
            if !AXIsProcessTrusted() {
                let options = [kAXTrustedCheckOptionPrompt.takeUnretainedValue() as String: true] as CFDictionary
                _ = AXIsProcessTrustedWithOptions(options)
            }
        case .microphone:
            if AVCaptureDevice.authorizationStatus(for: .audio) == .notDetermined {
                waitingForMic = true
                AVCaptureDevice.requestAccess(for: .audio) { _ in
                    Task { @MainActor in
                        self.waitingForMic = false
                        self.foregroundCheck()
                    }
                }
            }
        }
        refresh()
    }
    func chooseWorkspace() {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.allowsMultipleSelection = false
        panel.message = "Choose only the project folder you want Commander to use."
        if panel.runModal() == .OK, let item = panel.url {
            let folder = item.resolvingSymlinksInPath().standardizedFileURL
            guard folder.path != "/",
                  let values = try? folder.resourceValues(forKeys: [.isDirectoryKey, .isPackageKey]),
                  values.isDirectory == true, values.isPackage != true else {
                message = "Choose an ordinary project folder inside a drive."
                return
            }
            workspace = folder
            allowFinder = false
        }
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
                lastDeviceID = nil
                deviceStatus = "Not linked"
                folderPolicyEnabled = true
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
            folderPolicyEnabled = credentials["allow_desktop_navigation"] as? Bool == true
            if lastDeviceID != id {
                detected = nil
                releasedID = nil
                lastProbe = .distantPast
            }
            lastDeviceID = linked ? id : nil
            deviceOnline = linked && online
            reportedVersion = nil
            reportedFolder = nil
            if connectorActive && studioEnabled {
                if !deviceOnline { studioStatus = "Waiting for this agent to come online…" }
                else if let caps = (reply as? HTTPURLResponse)?.value(forHTTPHeaderField: "X-Nabu-Studio"), !caps.isEmpty {
                    studioStatus = "Gateway granted " + caps + ". Chat also needs Studio tools and account access."
                } else {
                    studioStatus = "Studio unavailable on the gateway for this device. Local MCP still works."
                }
            }
            if deviceOnline {
                let response = reply as? HTTPURLResponse
                if let v = response?.value(forHTTPHeaderField: "X-Nabu-Agent-Version"),
                   v.range(of: #"^v?[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}(-[A-Za-z0-9.-]{1,32})?$"#, options: .regularExpression) != nil {
                    reportedVersion = v
                }
                if let state = response?.value(forHTTPHeaderField: "X-Nabu-Open-Folder"), state == "on" || state == "off" {
                    reportedFolder = state
                }
                deviceStatus = connector?.isRunning == true ? "Connected" : "Connected via another agent"
                if let checks = state["diagnostic"] {
                    deviceStatus += checks ? " · system checks on" : " · system checks off"
                }
                if releasedID == id, !connectorActive, let stopped = releaseTime, Date().timeIntervalSince(stopped) < 48 {
                    deviceStatus = "Local agent stopped · awaiting cloud confirmation"
                } else if !connectorActive && page == "Connection" && Date().timeIntervalSince(lastProbe) >= 20 {
                    await inspectAgent()
                }
            } else {
                detected = nil
                deviceStatus = linked ? "Linked · offline" : "Not linked"
            }
        } catch {
            guard generation == healthGeneration else { return }
            if !reachedGateway { gatewayStatus = "Cloud gateway unavailable" }
            deviceOnline = false
            deviceStatus = "Not connected"
        }
    }
    func openOfflineConsole() {
        guard let script = Bundle.main.url(forResource: "Nabu-Offline", withExtension: "command"),
              FileManager.default.isExecutableFile(atPath: script.path),
              Bundle.main.url(forAuxiliaryExecutable: "nabu-assist") != nil,
              Bundle.main.url(forAuxiliaryExecutable: "NabuReview") != nil else {
            message = "The offline console is missing. Reinstall the complete Mac app."
            return
        }
        let launcher = Process()
        launcher.executableURL = URL(fileURLWithPath: "/usr/bin/open")
        launcher.arguments = ["-b", "com.apple.Terminal", script.path]
        do {
            try launcher.run()
            launcher.waitUntilExit()
            message = launcher.terminationStatus == 0
                ? "Check Terminal for the offline menu. Press q to end the session."
                : "Terminal could not open the offline console."
        } catch {
            message = error.localizedDescription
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
    func checkUpdate(download: Bool = false, install: Bool = false, automatic: Bool = false, metadataOnly: Bool = false) {
        guard hasUpdateKey, !updateBusy, !checkingFeed, let executable = Bundle.main.url(forAuxiliaryExecutable: "nabu-commander") else { return }
        if automatic && !metadataOnly && !idleForUpdate { return }
        if install && (background.busy || localControls.active || studioTesting || connectorActive || profileBusy) {
            updateStatus = "Finish active sessions and background tasks before installing."
            return
        }
        if install {
            let alert = NSAlert()
            alert.messageText = "Install verified update?"
            alert.informativeText = "Commander will quit after staging the signed package. Stop any separately running agent first. Reopen the app after installation."
            alert.addButton(withTitle:"Install and quit")
            alert.addButton(withTitle:"Cancel")
            guard alert.runModal() == .alertFirstButtonReturn else { return }
        }
        checkingFeed = metadataOnly
        updateBusy = !metadataOnly
        updateStatus = download ? "Downloading verified package…" : "Checking for updates…"
        let process = Process()
        process.executableURL = executable
        let action: [String] = metadataOnly ? [] : automatic ? ["--apply-app"] : install ? ["--install"] : download ? ["--download"] : []
        process.arguments = ["update", "--json"] + action
        let pipe = Pipe()
        process.standardOutput = pipe
        // The structured result includes failure details. Do not mix a
        // second, timestamped copy from the CLI log into the JSON stream.
        process.standardError = FileHandle.nullDevice
        process.terminationHandler = { [weak self] finished in
            let data = pipe.fileHandleForReading.readDataToEndOfFile()
            let result = try? JSONDecoder().decode(UpdateReport.self, from: data)
            let success = finished.terminationReason == .exit && finished.terminationStatus == 0
            Task { @MainActor in
                guard let self = self else { return }
                self.checkingFeed = false
                if metadataOnly && !self.automaticUpdates { return }
                self.missingStableManifest = result?.state == .noManifest
                if automatic && !metadataOnly && success && result?.state == .installed {
                    self.reopenVerifiedApp()
                    return
                }
                let available = success && (result?.state == .available || result?.state == .downloaded)
                self.schedule.finish(at: Date(), available: available,
                    retry: !self.missingStableManifest && (!success || result == nil))
                self.updateBusy = false
                self.updateStatus = result?.message ?? "Could not read the update result. Check the installed app and try again."
                if available && self.automaticUpdates {
                    self.updateStatus += " Will install when idle after active sessions finish."
                    if metadataOnly { self.automaticUpdateIfIdle() }
                }
                if success && install && result?.state == .installerStarted {
                    self.stopConnector()
                    NSApplication.shared.terminate(nil)
                } else if success && download && result?.state == .downloaded {
                    if let root = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first {
                        NSWorkspace.shared.open(root.appendingPathComponent("NabuCommander/updates"))
                    }
                }
            }
        }
        do { try process.run() } catch {
            missingStableManifest = false
            checkingFeed = false
            schedule.finish(at: Date(), available: false, retry: true)
            updateBusy = false
            updateStatus = error.localizedDescription
        }
    }
    func openSignedUpdatesFolder() {
        let folder = FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Library/Application Support/NabuCommander/Signed-Mac")
        do {
            try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
            NSWorkspace.shared.open(folder)
        } catch { updateStatus = error.localizedDescription }
    }
    func setLogin(_ enabled: Bool) {
        do {
            if enabled { try SMAppService.mainApp.register() } else { try SMAppService.mainApp.unregister() }
            message = "Login item updated. macOS may require approval in System Settings."
        } catch { message = error.localizedDescription }
        refresh()
    }
    struct LocalAgent: Decodable, Sendable {
        let pid: Int
        let source, path, key: String
    }
    struct LocalReport: Decodable, Sendable {
        let agents: [LocalAgent]?
        let stopped: String?
        let unloaded: Bool?
    }
    @Published var detected: LocalAgent?
    @Published var agentNote = "Identify the local process before disconnecting."
    @Published var guide: Access? { didSet { settingsIssue = nil } }
    @Published var chromeBusy = false
    @Published var chromeNote = ""
    @Published var useChrome = NSWorkspace.shared.urlForApplication(withBundleIdentifier: "com.google.Chrome") != nil
    private var lastDeviceID: String?
    private var releasedID: String?
    private var releaseTime: Date?
    private var lastProbe = Date.distantPast
    var canTakeOver: Bool {
        releasedID != nil && releasedID == lastDeviceID && !deviceOnline && checkedEnrollment
    }
    var installed: Bool {
        let parent = Bundle.main.bundleURL.deletingLastPathComponent().resolvingSymlinksInPath().path
        return parent == "/Applications" || parent == FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Applications").path
    }
    func revealApp() {
        NSWorkspace.shared.activateFileViewerSelecting([Bundle.main.bundleURL])
    }
    func showInstall() {
        revealApp()
        NSWorkspace.shared.open(URL(fileURLWithPath: "/Applications", isDirectory: true))
    }
    private nonisolated static func helper(_ name: String, args: [String]) async -> Data? {
        guard let url = Bundle.main.url(forResource: name, withExtension: "py") else { return nil }
        return await Task.detached(priority: .utility) { () -> Data? in
            let proc = Process()
            proc.executableURL = URL(fileURLWithPath: "/usr/bin/python3")
            proc.arguments = ["-I", "-B", url.path] + args
            let pipe = Pipe()
            proc.standardOutput = pipe
            proc.standardError = FileHandle.nullDevice
            do {
                try proc.run()
                let data = pipe.fileHandleForReading.readDataToEndOfFile()
                proc.waitUntilExit()
                return proc.terminationStatus == 0 ? data : nil
            } catch { return nil }
        }.value
    }
    func inspectAgent() async {
        guard !connectorActive, deviceOnline, !profileBusy, let device = lastDeviceID else { return }
        let profile = activeProfile
        lastProbe = Date()
        let data = await Self.helper("agent_session", args: [profileConfig(profile).path])
        guard profile == activeProfile, lastDeviceID == device, !profileBusy, !connectorActive, deviceOnline else { return }
        guard let data = data, let report = try? JSONDecoder().decode(LocalReport.self, from: data),
              let agents = report.agents else {
            detected = nil
            agentNote = "Could not inspect local sessions. Check the developer tools on this Mac."
            return
        }
        detected = agents.count == 1 ? agents[0] : nil
        if detected != nil {
            agentNote = "The session matches the selected local enrollment."
            releasedID = nil
        } else if agents.isEmpty {
            agentNote = "No matching local process found. The previous heartbeat can remain visible for 45 seconds."
        } else {
            agentNote = "Multiple matches. Disconnect in the original app. " + agents.map { $0.source + " (PID " + String($0.pid) + ")" }.joined(separator: ", ")
        }
    }
    func disconnectPrevious() async {
        guard let agent = detected, !profileBusy, !connectorActive, let device = lastDeviceID, deviceOnline else { return }
        profileBusy = true
        defer { profileBusy = false }
        let review = NSAlert()
        review.messageText = "Disconnect the previous Nabu session?"
        review.informativeText = agent.source + " · PID " + String(agent.pid) + "\n" + agent.path
            + "\nActive requests can be interrupted. The app window and enrollment stay in place. A login agent can return at next sign-in."
        review.addButton(withTitle: "Cancel")
        review.addButton(withTitle: "Disconnect session")
        guard review.runModal() == .alertSecondButtonReturn else { return }
        detected = nil
        agentNote = "Rechecking the session…"
        let args = [profileConfig(activeProfile).path, "--stop", agent.key]
        guard let data = await Self.helper("agent_session", args: args),
              let result = try? JSONDecoder().decode(LocalReport.self, from: data),
              let method = result.stopped else {
            agentNote = "Could not confirm disconnection. Inspect the session again."
            lastProbe = .distantPast
            return
        }
        releasedID = device
        releaseTime = Date()
        clearSSH()
        agentNote = "Local session stopped using " + method + ". Waiting up to 45 seconds for the previous heartbeat to expire."
        await checkGateway()
    }
    func openPortal(addAccount: Bool = false) {
        let address = addAccount ? "https://link.nabuxai.com/auth/nabu/login?add=1" : "https://link.nabuxai.com/connect"
        if useChrome {
            let proc = Process()
            proc.executableURL = URL(fileURLWithPath: "/usr/bin/open")
            proc.arguments = ["-b", "com.google.Chrome", address]
            do { try proc.run() } catch { message = "Could not start Google Chrome." }
        } else if let url = URL(string: address) {
            NSWorkspace.shared.open(url)
        }
    }
    func setupChrome() async {
        guard !chromeBusy else { return }
        let panel = NSOpenPanel()
        panel.canChooseDirectories = false
        panel.allowsMultipleSelection = false
        panel.directoryURL = FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Downloads")
        panel.message = "Select the Nabu-Pilot-Mac ZIP from your local build. This installs Pilot if missing and registers its local Chrome host for Nabu Chrome Pilot only. Use only your own local build. You control which tabs to share."
        panel.prompt = "Set up Chrome"
        guard panel.runModal() == .OK, let archive = panel.url else { return }
        chromeBusy = true
        defer { chromeBusy = false }
        chromeNote = "Checking Pilot and preparing the Chrome bridge…"
        guard let data = await Self.helper("setup_chrome", args: [archive.path]),
              let result = try? JSONDecoder().decode([String:String].self, from: data) else {
            chromeNote = "Setup could not finish. Verify the Pilot ZIP and SHA256SUMS are together, then retry."
            return
        }
        chromeNote = result["message"] ?? "Check Chrome bridge settings in Pilot."
        if result["ready"] == "yes" {
            useChrome = true
            openPortal()
        }
    }
    private var connector: Process?
    func openDashboard() {
        guard !profileBusy else { return }
        guard !updateBusy else { message = "An update check is in progress."; return }
        if connector?.isRunning == true {
            openPortal()
            return
        }
        guard !connectorActive else { message = "Finishing the previous session. Try again in a moment."; return }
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
            if canReconnect, activeProfile == "default", !canTakeOver,
               standaloneInstalled || FileManager.default.fileExists(atPath: legacyService.path) {
                let data = await Self.helper("agent_session", args: [profileConfig(activeProfile).path])
                guard expected == healthGeneration, !Task.isCancelled, !updateBusy, !deviceOnline else { return }
                guard let data, let report = try? JSONDecoder().decode(LocalReport.self, from: data),
                      report.agents?.isEmpty == true, report.unloaded == true else {
                    message = "A login agent may still manage this Mac. Check its status in Login Items and retry."
                    return
                }
                releasedID = lastDeviceID
            }
            openCheckedDashboard()
        }
    }
    private func openCheckedDashboard() {
        if connector?.isRunning == true || deviceOnline || (activeProfile == "default" && standaloneInstalled && !canTakeOver) {
            if connector?.isRunning != true {
                message = deviceOnline
                    ? "An external agent manages this connection. Review changes in the active agent."
                    : "The standalone login agent is offline. Start it locally and check the connection again."
            }
            openPortal()
            return
        }
        let process = Process()
        process.executableURL = Bundle.main.url(forAuxiliaryExecutable: "nabu-commander")
        let legacy = activeProfile == "default" && FileManager.default.fileExists(atPath:legacyService.path)
        let resumeHere = ConnectionOptions.resume(linked: lastDeviceID != nil, online: deviceOnline,
            managed: legacy || (activeProfile == "default" && standaloneInstalled), released: canTakeOver)
        var args = resumeHere ? ["agent", "--config", profileConfig(activeProfile).path] : [legacy ? "verify" : "connect", "--profile", activeProfile]
        if !resumeHere && useChrome { args.append("--chrome") }
        var folderPipe: Pipe?
        var grants = Data()
        var notices: [String] = []
        if systemChecks != .profile {
            guard !legacy || resumeHere else {
                message = "Disconnect the older agent before changing system checks."
                return
            }
            args.append("--checks-stdin")
            grants.append(Data((systemChecks == .checks ? "checks\n" : "disabled\n").utf8))
        }
        if studioEnabled {
            guard !legacy || resumeHere else {
                message = "Disconnect the legacy agent before starting Studio."
                return
            }
            guard let data = ConnectionOptions.studioSelection(blender: studioBlender, peer: studioPeer, program: studioProgram) else {
                message = "Use an HTTPS or loopback MCP URL without credentials, query or fragment."
                return
            }
            args.append("--studio-stdin")
            grants.append(data)
            grants.append(10)
        }
        if allowFinder {
            if (!legacy || resumeHere), folderPolicyEnabled, let workspace,
               (try? workspace.resourceValues(forKeys: [.isDirectoryKey]).isDirectory) == true,
               (try? workspace.resourceValues(forKeys: [.isSymbolicLinkKey]).isSymbolicLink) == false,
               let data = try? JSONEncoder().encode(workspace.path), data.count < 4096 {
                grants.append(data)
                grants.append(10)
                args.append("--folder-stdin")
            } else {
                allowFinder = false
                notices.append("Finder skipped. Choose an available folder in a profile with navigation enabled.")
            }
        }
        if !grants.isEmpty {
            let pipe = Pipe()
            do { try pipe.fileHandleForWriting.write(contentsOf: grants) } catch {
                message = "Could not start the private session."
                return
            }
            folderPipe = pipe
            process.standardInput = pipe
        }
        if sshEnabled {
            let ssh = ConnectionOptions.sshArguments(!legacy || resumeHere, sshAlias, sshDeploy)
            if ssh.isEmpty {
                clearSSH()
                notices.append("SSH and deploy skipped. To use SSH, supply a trusted alias next time.")
            } else { args += ssh }
        }
        message = notices.joined(separator: " ")
        process.arguments = args
        process.terminationHandler = { [weak self] finished in
            Task { @MainActor in
                guard let self = self, self.connector === finished else { return }
                self.clearSSH()
                self.endFolderSession()
                self.connectorActive = false
                if finished.terminationStatus != 0 && finished.terminationReason == .exit {
                    self.message = "The local agent exited. Check your connection and local settings."
                }
            }
        }
        do {
            try process.run()
            connector = process
            folderLease = folderPipe?.fileHandleForWriting
            connectorActive = true
            detected = nil
            if studioEnabled {
                studioActivity = WorkActivity("Nabu Studio connection")
                studioStatus = "Waiting for gateway capability report…"
            }
            if resumeHere {
                releaseTime = nil
                deviceStatus = "Reconnecting with the saved profile…"
            }
            Task { @MainActor [weak self] in
                try? await Task.sleep(nanoseconds: 1_500_000_000)
                guard let self, self.connector === process, process.isRunning else { return }
                await self.checkGateway()
            }
        } catch { message = error.localizedDescription }
    }
    private func clearSSH() {
        sshEnabled = false
        sshDeploy = false
        sshAlias = ""
    }
    private func endFolderSession() {
        systemChecks = .profile
        studioActivity = nil
        studioEnabled = false
        studioBlender = false
        studioPeer = ""
        studioProgram = nil
        studioStatus = ""
        try? folderLease?.close()
        folderLease = nil
        allowFinder = false
    }
    func stopConnector() {
        clearSSH()
        endFolderSession()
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
    private let links = [("Overview","square.grid.2x2"),("Connection","desktopcomputer"),("Background","clock.arrow.circlepath"),("AI Control","sparkles"),("Requests","terminal"),("Setup","checkmark.shield"),("Accounts","person.crop.circle"),("Settings","gearshape")]
    var body: some View {
        HStack(spacing:0) {
            VStack(alignment:.leading,spacing:8) {
                HStack(spacing:10) {
                    AuroraMark().frame(width:38,height:38)
                    VStack(alignment:.leading,spacing:2) {
                        Text("Nabu").font(.system(size:25,weight:.bold))
                        Text("Desktop Commander · " + (Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "dev"))
                            .font(.system(size:11)).foregroundStyle(.white.opacity(0.68)).lineLimit(1).minimumScaleFactor(0.8)
                    }
                }.padding(.bottom,10)
                ForEach(links,id:\.0) { item in
                    Button { withAnimation(reduced ? nil : .easeInOut(duration:0.18)) { model.page=item.0 } } label: {
                        HStack(spacing:12) {
                            Image(systemName:item.1).font(.system(size:17)).frame(width:23)
                            Text(item.0 == "Setup" ? "Permissions" : item.0 == "Background" ? "Background Tasks" : item.0).font(.system(size:14,weight:model.page == item.0 ? .semibold : .regular))
                            Spacer(minLength:0)
                        }.padding(10)
                            .background(model.page==item.0 ? auroraViolet.opacity(0.35) : .clear,in:RoundedRectangle(cornerRadius:12))
                            .overlay(RoundedRectangle(cornerRadius:12).strokeBorder(model.page==item.0 ? Color.white.opacity(0.25) : .clear,lineWidth:1))
                    }.buttonStyle(.plain)
                }
                Spacer()
                DesktopControlButton(controls: model.localControls).disabled(model.updateBusy)
                    .buttonStyle(.plain).frame(maxWidth: .infinity, alignment: .leading)
                Button { model.openOfflineConsole() } label: {
                    Label("Offline console", systemImage: "terminal.fill")
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(10)
                        .foregroundStyle(mint)
                        .background(mint.opacity(0.12), in: RoundedRectangle(cornerRadius: 10))
                }
                .buttonStyle(.plain)
                .help("Open a local menu in Terminal. Press q to quit. No account required.")
                .disabled(model.updateBusy)
                Label(model.deviceOnline ? "Device connected" : "Device not connected",systemImage:"circle.fill").font(.caption).foregroundStyle(model.deviceOnline ? mint : .white.opacity(0.6))
            }.padding(19).frame(width:220).background(Color.white.opacity(0.055))
            ScrollView {
                VStack(alignment:.leading,spacing:17) {
                    if !model.installed { installGuide }
                    switch model.page {
                    case "Overview": overview
                    case "Background": BackgroundPage(tasks: model.background).disabled(model.updateBusy)
                    case "Setup": setup
                    case "Connection","Accounts": connection
                    case "AI Control": portal("AI Control","Open the authorized cloud workspace to select a device and send supported commands.","sparkles")
                    case "Requests": portal("Requests","Open the cloud workspace to inspect real request history and results.","terminal")
                    default: settings
                    }
                    if !model.message.isEmpty && model.page != "Connection" && model.page != "Accounts" { Text(model.message).font(.caption).foregroundStyle(.secondary).textSelection(.enabled) }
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
        .task { model.openBackgroundIfRequested(); model.showControlRequestIfNeeded(); model.foregroundCheck(); while !Task.isCancelled { if !model.profileBusy { await model.checkGateway() }; try? await Task.sleep(nanoseconds:10_000_000_000) } }
        .sheet(item: $model.guide, onDismiss: { model.foregroundCheck() }) { access in permissionGuide(access) }
        .onReceive(NotificationCenter.default.publisher(for: NSApplication.willTerminateNotification)) { _ in model.background.shutdown(); model.stopWaiting(); model.stopConnector() }
        .onChange(of:phase) { p in if p == .active { model.foregroundCheck() } }
        .onReceive(NotificationCenter.default.publisher(for: NSApplication.didBecomeActiveNotification)) { _ in model.foregroundCheck() }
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
    private func appTile(_ subtitle: String) -> some View {
        HStack(spacing: 15) {
            Image(nsImage: NSWorkspace.shared.icon(forFile: Bundle.main.bundlePath))
                .resizable().frame(width: 60, height: 60)
            VStack(alignment: .leading, spacing: 5) {
                Text("Nabu Desktop Commander.app").font(.headline)
                Text(subtitle).font(.callout).fixedSize(horizontal: false, vertical: true)
                Text(Bundle.main.bundlePath).font(.caption).foregroundStyle(.secondary).textSelection(.enabled)
            }
            Spacer()
            Button("Show in Finder") { model.revealApp() }
        }.onDrag { NSItemProvider(object: Bundle.main.bundleURL as NSURL) }
    }
    private var installGuide: some View {
        VStack(alignment: .leading, spacing: 14) {
            Label("Install in Applications first", systemImage: "folder.badge.plus").font(.title2.bold())
            appTile("Drag this app into Applications. Open the copy in Applications before granting permissions.")
            Button("Show app and Applications") { model.showInstall() }.buttonStyle(.borderedProminent)
        }.modifier(AuroraGlass(tint: auroraMint))
    }
    private func permissionHelp(_ access: Access) -> some View {
        let granted = model.permissions[access] == true
        return VStack(alignment: .leading, spacing: 12) {
            Label(access.title, systemImage: access.icon).font(.title2.bold())
            Text(access.settingsPath).font(.headline).textSelection(.enabled)
            appTile(access.instructions)
            if access == .accessibility {
                Text("macOS calls this Accessibility or System & App Protection Override. You can skip control for screen viewing, voice or a basic connection.")
                    .font(.callout).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            }
            HStack {
                if model.setupStep != access && !granted && (access != .microphone || AVCaptureDevice.authorizationStatus(for: .audio) == .notDetermined) {
                    Button(access == .microphone ? "Request microphone" : "Request access") { model.request(access) }
                }
                Button("Open settings and Finder") { model.settings(access) }.buttonStyle(.borderedProminent)
                Button("Check again") { model.foregroundCheck() }
            }.disabled(model.waitingForMic)
            if let issue = model.settingsIssue {
                Text(issue).foregroundStyle(.orange).fixedSize(horizontal: false, vertical: true)
            }
            Label(access.status(granted: granted), systemImage: granted ? "checkmark.circle.fill" : "info.circle")
            Text("If macOS asks, reopen the copy in Applications.").font(.caption).foregroundStyle(.secondary)
        }
    }
    private func permissionGuide(_ access: Access) -> some View {
        VStack(alignment: .leading, spacing: 16) {
            if model.installed { permissionHelp(access) } else { installGuide }
            HStack {
                Spacer()
                Button("Done") { model.guide = nil }.keyboardShortcut(.defaultAction)
            }
        }.padding(26).frame(width: 630)
    }
    private func permissionRow(_ access: Access) -> some View {
        let granted = model.permissions[access] == true
        let included = Binding<Bool>(
            get: { model.permissions[access] == true || model.required.contains(access) },
            set: { model.setIncluded(access, $0) }
        )
        return HStack(spacing: 12) {
            Image(systemName: access.icon).font(.title2).frame(width: 28).foregroundStyle(mint)
            VStack(alignment: .leading, spacing: 4) {
                Text(access.title).font(.headline)
                Text(access.settingsPath).font(.caption).foregroundStyle(.secondary)
                Label(access.status(granted: granted), systemImage: granted ? "checkmark.circle.fill" : "info.circle")
                    .font(.caption.bold()).foregroundStyle(granted ? mint : .orange)
            }
            Spacer(minLength: 0)
            VStack(alignment: .trailing, spacing: 6) {
                Toggle("Include in setup", isOn: included).toggleStyle(.checkbox).font(.caption)
                    .disabled(granted || model.waitingForMic)
                if model.setupStep == access {
                    Button("Open settings") { model.settings(access) }.disabled(model.waitingForMic)
                    Button("Skip this step") { model.setIncluded(access, false) }
                        .font(.caption).buttonStyle(.borderless).disabled(model.waitingForMic)
                } else {
                    Button("Review") { model.guide = access }.disabled(model.waitingForMic)
                }
            }
        }.modifier(AuroraGlass(tint: model.setupStep == access ? auroraViolet : auroraCyan))
    }
    private var setup: some View {
        VStack(alignment:.leading,spacing:14) {
            Text("Make this Mac ready").font(.largeTitle.bold())
            Text("All three checks start selected. A green check means macOS confirmed access. Change or revoke access in System Settings.").foregroundStyle(.secondary)
            ProgressView(value:Double(model.required.filter{model.permissions[$0]==true}.count)+(model.workspace == nil ? 0:1),total:Double(model.required.count+1)).tint(mint)
            ForEach(Access.allCases) { access in permissionRow(access) }
            if let current = model.setupStep {
                VStack(alignment: .leading, spacing: 12) {
                    permissionHelp(current)
                    Button("Finish later") { model.endWalkthrough() }.disabled(model.waitingForMic)
                }.modifier(AuroraGlass(tint:auroraViolet))
            }
            HStack {
                Image(systemName:"folder").foregroundStyle(mint)
                VStack(alignment:.leading) { Text("Project workspace").font(.headline); Text(model.workspace?.path ?? "No folder chosen").font(.caption).foregroundStyle(.secondary) }
                Spacer()
                Button("Choose folder") { model.chooseWorkspace() }
                    .disabled(model.connectorActive || model.profileBusy)
            }.modifier(AuroraGlass(tint:auroraCyan))
            HStack {
                Button("Check again") { model.foregroundCheck() }
                Spacer()
                if !model.ready {
                    Button("Go to Connection") { model.page = "Connection" }
                }
                Button("Continue") { model.page="Connection" }.buttonStyle(.borderedProminent).tint(auroraViolet).disabled(!model.ready)
            }
            cloudPermissionsPanel
            Text("Full Disk Access, global input monitoring and broad Automation permissions are not required by this preview. You can change or revoke permissions in System Settings at any time.").font(.caption).foregroundStyle(.secondary)
        }
        .task(id: phase) {
            guard phase == .active else { return }
            while !Task.isCancelled {
                do { try await Task.sleep(nanoseconds: 2_500_000_000) } catch { return }
                model.checkVisiblePermissions()
            }
        }
    }
    private var localConnectionInfo: some View {
        VStack(alignment: .leading, spacing: 6) {
            let build = Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "dev"
            let profile = model.profiles.first(where: { $0.id == model.activeProfile })?.name ?? "Unknown"
            Text("App " + build + " · Local profile " + profile).font(.subheadline.bold())
            Text(Bundle.main.bundlePath).textSelection(.enabled)
            if model.deviceOnline {
                Text("Reported agent " + (model.reportedVersion ?? "unknown") + " · Folder navigation " + (model.reportedFolder ?? "unknown"))
            }
        }.font(.caption).foregroundStyle(.secondary)
    }
    private var finderSession: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Button("Choose folder…") { model.chooseWorkspace() }
                Text(model.workspace?.path ?? "No project folder selected").font(.caption).textSelection(.enabled)
            }
            Toggle("Allow Finder to open this folder and its subfolders for this connection", isOn: $model.allowFinder)
                .disabled(model.workspace == nil)
            Text("Use . for the chosen folder. This option grants no file reading or writing. Disconnect to end it.")
                .font(.caption).foregroundStyle(.secondary)
        }.disabled(model.connectorActive || model.profileBusy || model.deviceOnline)
    }
    private var studioPeerOptions: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                if let program = model.studioProgram {
                    Text(program.lastPathComponent).textSelection(.enabled)
                    Button("Clear program") { model.studioProgram = nil }
                } else {
                    TextField("Optional trusted MCP URL", text: $model.studioPeer)
                    Button("Choose stdio…") { model.chooseStudioPeer() }
                }
            }.disabled(model.connectorActive || model.profileBusy || model.studioTesting)
            Text("Choose a trusted executable or enter an HTTPS or loopback URL without secrets. Studio can request tool names and scene info, or send a shape and color.")
                .font(.caption).foregroundStyle(.secondary)
            if model.studioProgram != nil || !model.studioPeer.isEmpty {
                HStack {
                    Button("List peer tools") { model.testStudio("peer") }
                    Button("Send torus to peer") { model.testStudio("send") }
                }.disabled(model.studioTesting || model.updateBusy)
            }
        }
    }
    private var studioOptions: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Studio · MCP").font(.headline)
            HStack {
                Button("Test now") { model.testStudio("notes") }
                Button("Test on lock") { model.testStudio("notes", onLock: true) }
                Button("Create .blend sample") { model.testStudio("blender") }
                Button("Show files") { model.showStudioFolder() }
            }.disabled(model.studioTesting || model.updateBusy)
            Text("Local tests work offline. They create a new note or a purple torus in the Studio folder.").font(.caption).foregroundStyle(.secondary)
            if model.waitingForLock { Button("Cancel lock test") { model.stopWaiting() } }
            if !model.studioFeedback.isEmpty { Text(model.studioFeedback).font(.callout).textSelection(.enabled) }
            studioPeerOptions
            Divider()
            VStack(alignment: .leading, spacing: 8) {
                Toggle("Studio for this connection", isOn: $model.studioEnabled)
                Text("Allow date, uptime, architecture, Nabu text notes and the selected MCP peer during this connection. Runs while locked and prevents idle sleep. Disconnect to stop.")
                    .font(.caption).foregroundStyle(.secondary)
                if model.studioEnabled {
                    Toggle("Build new .blend files with Blender", isOn: $model.studioBlender)
                }
            }.disabled(model.connectorActive || model.profileBusy || model.deviceOnline)
        }.modifier(AuroraGlass(tint: auroraMint))
    }
    private var connectionBar: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                if model.connectorActive {
                    Button("Disconnect and stop", role: .destructive) { model.stopConnector() }
                } else if !model.deviceOnline {
                    Button(model.canReconnect ? "Reconnect" : "Connect") { model.openDashboard() }
                        .buttonStyle(.borderedProminent)
                    Button("Connect without extras") { model.connectOnly() }
                }
                Button("Check connection") { Task { await model.checkGateway() } }
                Button("Offline console") { model.openOfflineConsole() }.disabled(model.updateBusy)
            }.disabled(model.profileBusy)
            if !model.message.isEmpty {
                Text(model.message).font(.callout).textSelection(.enabled)
            }
            if !model.studioStatus.isEmpty {
                Text(model.studioStatus).font(.callout).textSelection(.enabled)
            }
        }
    }
    private var connection: some View {
        VStack(alignment:.leading,spacing:16) {
            Text("Connection").font(.largeTitle.bold())
            Label(model.gatewayStatus,systemImage:"network").font(.headline)
                .task { await model.inspectAgent() }
            Label(model.deviceStatus,systemImage:"circle.fill").foregroundStyle(model.deviceOnline ? mint : .secondary)
            Text("Cloud gateway • link.nabuxai.com").foregroundStyle(.secondary)
            localConnectionInfo
            connectionBar
            studioOptions
            if model.deviceOnline && !model.connectorActive {
                VStack(alignment: .leading, spacing: 8) {
                    Text("Previous connection").font(.headline)
                    if let agent = model.detected {
                        Text(agent.source + " · PID " + String(agent.pid))
                        Text(agent.path).font(.caption).textSelection(.enabled).foregroundStyle(.secondary)
                    }
                    Text(model.agentNote).font(.callout)
                    HStack {
                        Button("Identify agent") { Task { await model.inspectAgent() } }
                        Button("Disconnect previous session", role: .destructive) {
                            Task { await model.disconnectPrevious() }
                        }.disabled(model.detected == nil)
                    }.disabled(model.profileBusy)
                }.modifier(AuroraGlass(tint: auroraCyan))
            } else if model.canTakeOver {
                Text("Previous session disconnected. Start this Mac using the same enrollment.").foregroundStyle(mint)
            }
            VStack(alignment: .leading, spacing: 9) {
                Toggle("Open Nabu links in Google Chrome", isOn: $model.useChrome)
                HStack {
                    Button("Open workspace") { model.openPortal() }
                    Button("Set up Chrome Pilot…") { Task { await model.setupChrome() } }.disabled(model.chromeBusy)
                }
                if !model.chromeNote.isEmpty { Text(model.chromeNote).font(.callout).textSelection(.enabled) }
                Text("In Chrome open chrome://extensions, choose Developer mode → Load unpacked and select the highlighted Chrome folder. If already installed, reload the extension. Connect a tab from the Nabu extension when needed.").font(.caption).foregroundStyle(.secondary).textSelection(.enabled)
            }.modifier(AuroraGlass(tint: auroraViolet))

            VStack(alignment:.leading,spacing:8) {
                finderSession
                Picker("Local commands for this connection", selection: $model.systemChecks) {
                    ForEach(SetupModel.SystemChecks.allCases, id: \.self) { choice in
                        Text(choice.rawValue).tag(choice)
                    }
                }.disabled(model.deviceOnline)
                Text("System checks share uptime, disk space and process names with your linked account. The choice resets on disconnect. SSH has separate controls.")
                    .font(.caption).foregroundStyle(.secondary)
                Toggle("SSH tasks for this connection", isOn:$model.sshEnabled)
                    .onChange(of:model.sshEnabled) { enabled in if !enabled { model.sshDeploy = false } }
                if model.sshEnabled {
                    HStack {
                        TextField("Trusted OpenSSH alias", text:$model.sshAlias)
                            .onChange(of:model.sshAlias) { _ in model.sshDeploy = false }
                        Toggle("Allow deploy", isOn:$model.sshDeploy).disabled(model.missingSSH)
                    }
                    if model.missingSSH {
                        Text("Without a valid alias, Nabu will connect with SSH and deploy off.").font(.caption).foregroundStyle(.orange)
                    }
                    Text("Nabu receives the alias. Each SSH task requires approval on this Mac. Disconnect to end the session.")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }.disabled(model.connectorActive || model.profileBusy)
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
            Text("If Chrome asks for verification, check the Mac name and click Verify. Your browser never approves a new device automatically.").foregroundStyle(.secondary)
            HStack {
                Button("Manage / switch accounts") { model.openPortal() }
                Button("Add account") { model.openPortal(addAccount: true) }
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
            if model.hasUpdateKey {
                Toggle("Install verified updates automatically when idle", isOn: $model.automaticUpdates)
                    .disabled(model.updateBusy)
                if model.missingStableManifest && !model.updateBusy {
                    Label("Waiting for a signed release", systemImage: "clock").font(.headline)
                    if model.automaticUpdates {
                        Text("Commander will check again in about an hour.").font(.caption)
                    }
                    Text("A public preview without a matching signature will be skipped. Your existing version remains installed.")
                        .font(.caption).fixedSize(horizontal: false, vertical: true)
                    Link("Review the Mac upgrade guide", destination: URL(string: "https://github.com/NabuxAi/nabu-desktop-commander/blob/main/macos/README.md#upgrade-a-local-mac-app")!)
                    Link("View releases on GitHub", destination: URL(string: "https://github.com/NabuxAi/nabu-desktop-commander/releases")!)
                }
                Text(model.updateStatus).font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true).textSelection(.enabled)
                HStack {
                    Button(model.missingStableManifest ? "Check again" : "Check for updates") { model.checkUpdate() }
                    Button("Download verified update") { model.checkUpdate(download:true) }
                        .disabled(model.missingStableManifest)
                    Button("Install update") { model.checkUpdate(download:true,install:true) }
                        .disabled(model.missingStableManifest)
                }.disabled(model.updateBusy || model.checkingFeed)
                Text("Checks start about 15 seconds after launch, then hourly. Installation waits until the app is idle. Updates must match this app’s signing key. A local publisher can provide a signed package in the Signed-Mac folder.").font(.caption).foregroundStyle(.secondary)
                Button("Open signed update folder") { model.openSignedUpdatesFolder() }
                Text("Packages are verified before installation. The previous version is retained for recovery.").font(.caption).foregroundStyle(.secondary)
            } else {
                Label("Manual updates only", systemImage: "info.circle").font(.headline)
                Text("This build has no release verification key. To enable automatic updates on a local build, run Upgrade-Auto-Mac.command from a newer trusted source release.").fixedSize(horizontal: false, vertical: true)
                Text("For a local app, review the new source and run Upgrade-Mac.command from the extracted folder.").font(.caption).foregroundStyle(.secondary)
                Link("Review the Mac upgrade guide", destination: URL(string: "https://github.com/NabuxAi/nabu-desktop-commander/blob/main/macos/README.md#upgrade-a-local-mac-app")!)
                Link("View releases on GitHub", destination: URL(string: "https://github.com/NabuxAi/nabu-desktop-commander/releases")!)
            }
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
        WindowGroup("Nabu Desktop Commander", id: "commander") { MainView(model:model) }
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
                if model.connectorActive && model.studioEnabled {
                    Text("Studio connection active").foregroundStyle(auroraMint)
                    Button("Disconnect and stop Studio") { model.stopConnector() }
                }
                Button("Open command center") { model.openDashboard() }.buttonStyle(AuroraButton()).disabled(model.profileBusy)
                BackgroundMenu(tasks: model.background) { model.page = "Background" }.disabled(model.updateBusy)
                DesktopControlButton(controls: model.localControls).disabled(model.updateBusy)
                Button("Offline console") { model.openOfflineConsole() }.disabled(model.updateBusy)
                Button("Check connection") { Task { await model.checkGateway() } }.disabled(model.profileBusy)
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
