import AppKit
import SwiftUI
import Darwin

// Scoped to live work. No login agent, display assertion or change to Energy settings.
final class WorkActivity {
    private let token: NSObjectProtocol
    init(_ reason: String) {
        token = ProcessInfo.processInfo.beginActivity(options: [.userInitiated, .idleSystemSleepDisabled], reason: reason)
    }
    deinit { ProcessInfo.processInfo.endActivity(token) }
}

@MainActor final class BackgroundTasks: ObservableObject {
    typealias Progress = BackgroundFiles.Progress
    private let store: BackgroundFiles
    private var selection: BackgroundFiles.Batch?
    private var worker: Task<Void, Never>?
    private var watch: DispatchSourceProcess?
    private var hold: WorkActivity?
    private var watchID = UUID()
    private var generation = 0

    @Published private(set) var progress = Progress()
    @Published private(set) var probe: Progress?
    @Published private(set) var running = false
    @Published private(set) var testing = false
    @Published private(set) var stopping = false
    @Published private(set) var problem = ""
    @Published private(set) var watchedPID: Int32?
    @Published private(set) var watchNote = ""

    var busy: Bool { running || watchedPID != nil }
    var hasBatch: Bool { selection != nil }
    var canReport: Bool {
        guard let selection, !running else { return false }
        return FileManager.default.fileExists(atPath: store.report(selection).path)
    }
    var status: String {
        if testing { return "Lock test · \(probe?.done ?? 0) / \(probe?.total ?? 120)" }
        if running { return "Checking · \(progress.done) / \(progress.total)" }
        if let watchedPID { return "Keeping awake · PID \(watchedPID)" }
        return hasBatch ? "\(progress.state) · \(progress.done) / \(progress.total)" : "Background Tasks"
    }

    init(root: URL = FileManager.default.homeDirectoryForCurrentUser
        .appendingPathComponent("Library/Application Support/NabuCommander/Background")) {
        store = BackgroundFiles(root: root)
        do {
            selection = try store.saved()
            if let selection {
                progress = (try? store.load(Progress.self, store.summary(selection))) ??
                    Progress(state: "Paused", total: selection.paths.count)
                if progress.state == "Checking" { progress.state = "Interrupted" }
            }
            probe = try? store.load(Progress.self, store.probeLog)
            if probe?.state == "Lock test" { probe?.state = "Interrupted" }
        } catch { problem = error.localizedDescription }
    }

    func chooseFiles() {
        guard !running, !hasBatch else { return }
        let panel = NSOpenPanel()
        panel.allowsMultipleSelection = true
        panel.canChooseDirectories = false
        panel.resolvesAliases = false
        panel.prompt = "Start checking"
        panel.message = "Check files locally. Nabu saves paths, sizes and SHA-256 checksums on this Mac. Clear results to remove them."
        if panel.runModal() == .OK, !panel.urls.isEmpty { start(BackgroundFiles.Batch(panel.urls)) }
    }

    func resume() { if let selection { start(selection) } }
    func startTest() { start(nil) }
    func pause() {
        guard running else { return }
        stopping = true
        worker?.cancel()
    }
    func showReport() {
        guard let selection, canReport else { return }
        NSWorkspace.shared.activateFileViewerSelecting([store.report(selection)])
    }
    func clear() {
        guard !running, let selection else { return }
        let ask = NSAlert()
        ask.messageText = "Clear this batch and its report?"
        ask.informativeText = "Only Nabu’s saved progress, file list and checksums will be removed. Your documents stay in place."
        ask.addButton(withTitle: "Cancel")
        ask.addButton(withTitle: "Clear results")
        guard ask.runModal() == .alertSecondButtonReturn, !running else { return }
        do {
            try store.exclusive { try store.clear(selection) }
            self.selection = nil
            progress = Progress()
            problem = ""
        } catch { problem = error.localizedDescription }
    }

    // Owned by SetupModel for the app's lifetime. Closing a SwiftUI view or
    // ending a screen control session must not cancel a local job.
    func start(_ batch: BackgroundFiles.Batch?) {
        guard !running else { return }
        let isProbe = batch == nil
        if let batch { selection = batch; progress = Progress(state: "Starting", total: batch.paths.count) }
        else { probe = Progress(state: "Lock test", total: 120) }
        problem = ""
        testing = isProbe
        running = true
        stopping = false
        generation += 1
        let ticket = generation
        let storage = store
        let model = self
        worker = Task.detached(priority: .utility) {
            func publish(_ snapshot: Progress) {
                DispatchQueue.main.async {
                    guard model.running, model.generation == ticket else { return }
                    if isProbe { model.probe = snapshot } else { model.progress = snapshot }
                }
            }
            do {
                let last = try storage.exclusive {
                    try withExtendedLifetime(WorkActivity("Nabu local background work")) {
                        if let batch { return try storage.run(batch, publish: publish) }
                        return try storage.probe(publish: publish)
                    }
                }
                await model.finish(last, error: nil)
            } catch {
                await model.finish(nil, error: error.localizedDescription)
            }
        }
    }

    private func finish(_ last: Progress?, error: String?) {
        if testing { probe = last ?? Progress(state: "Failed") }
        else if let last { progress = last }
        else {
            selection = try? store.saved()
            progress.state = "Interrupted"
        }
        worker = nil
        running = false
        testing = false
        stopping = false
        problem = error ?? ""
    }

    // A process already started by the user can opt into the same sleep
    // behavior. No command line, environment or Terminal output is collected.
    func watchProcess(_ value: String) {
        guard watch == nil else { return }
        guard let pid = Int32(value.trimmingCharacters(in: .whitespacesAndNewlines)),
              pid > 1, pid != getpid(), kill(pid, 0) == 0 else {
            watchNote = "Enter the PID of a running task that you own."
            return
        }
        let source = DispatchSource.makeProcessSource(identifier: pid, eventMask: .exit, queue: .main)
        let ticket = UUID()
        watchID = ticket
        source.setRegistrationHandler { [weak self] in
            guard self?.watchID == ticket, self?.watchedPID == pid else { return }
            if kill(pid, 0) != 0 { self?.stopWatching(ended: true) }
        }
        source.setEventHandler { [weak self] in
            guard self?.watchID == ticket, self?.watchedPID == pid else { return }
            self?.stopWatching(ended: true)
        }
        watch = source
        watchedPID = pid
        hold = WorkActivity("Nabu Terminal task")
        watchNote = "PID \(pid) is running. Keep its Terminal session open."
        source.resume()
        if kill(pid, 0) != 0 { stopWatching(ended: true) }
    }
    func stopWatching(ended: Bool = false) {
        watch?.cancel()
        watch = nil
        hold = nil
        watchedPID = nil
        watchNote = ended ? "Process finished. Sleep settings restored." : "Stopped watching. The process is unaffected."
    }
    func shutdown() {
        pause()
        if watch != nil { stopWatching() }
    }
}

struct BackgroundPage: View {
    @ObservedObject var tasks: BackgroundTasks
    @State private var pid = ""
    private let green = Color(red: 0.25, green: 0.93, blue: 0.75)

    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            Text("Background Tasks").font(.largeTitle.bold())
            Label(tasks.busy ? "Working on this Mac" : "Ready on this Mac", systemImage: "lock.laptopcomputer")
                .foregroundStyle(green).font(.headline)
            Text("Lock your screen or close this window. Leave Nabu open. Active work prevents idle sleep and may use more battery. Closing the lid can still put the Mac to sleep.")
                .foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            files
            terminal
            test
        }.frame(maxWidth: .infinity, alignment: .leading)
    }

    private var files: some View {
        let p = tasks.progress
        return VStack(alignment: .leading, spacing: 12) {
            Label("Check files", systemImage: "doc.on.doc").font(.title3.bold())
            Text("Check for changes without modifying your documents. File paths, sizes and checksums stay on this Mac.")
                .fixedSize(horizontal: false, vertical: true).foregroundStyle(.secondary)
            if tasks.hasBatch {
                HStack {
                    Text(p.state).bold()
                    Spacer()
                    Text("\(p.done) of \(p.total) files").monospacedDigit()
                }
                ProgressView(value: p.fraction).tint(green)
                if !p.current.isEmpty {
                    Text(p.current).lineLimit(1).truncationMode(.middle)
                }
                Text("\(p.reused) unchanged · \(p.errors) unavailable").font(.caption).foregroundStyle(.secondary)
                if let problem = p.lastProblem { Text(problem).foregroundStyle(.orange) }
                HStack {
                    if tasks.running && !tasks.testing {
                        Button(tasks.stopping ? "Pausing…" : "Pause") { tasks.pause() }.disabled(tasks.stopping)
                    } else {
                        Button(p.state == "Complete" ? "Check again" : "Resume") { tasks.resume() }.buttonStyle(.borderedProminent)
                        if tasks.canReport { Button("Show report") { tasks.showReport() } }
                        Button("Clear results") { tasks.clear() }
                    }
                }.disabled(tasks.testing)
            } else {
                Button("Choose files…") { tasks.chooseFiles() }.buttonStyle(.borderedProminent).disabled(tasks.running)
            }
            if !tasks.problem.isEmpty { Text(tasks.problem).foregroundStyle(.orange).textSelection(.enabled) }
        }.padding(18).frame(maxWidth: .infinity, alignment: .leading)
            .background(green.opacity(0.08), in: RoundedRectangle(cornerRadius: 16))
    }

    private var terminal: some View {
        VStack(alignment: .leading, spacing: 10) {
            Label("Terminal task", systemImage: "terminal").font(.headline)
            Text("Keep the Mac awake until a local process exits. Find its PID in Activity Monitor. Nabu cannot read its output or stop the process.")
                .foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            if tasks.watchedPID != nil {
                Button("Stop watching") { tasks.stopWatching() }
            } else {
                HStack {
                    TextField("Process ID", text: $pid).frame(width: 135)
                    Button("Keep awake") { tasks.watchProcess(pid) }.disabled(pid.isEmpty)
                }
            }
            if !tasks.watchNote.isEmpty { Text(tasks.watchNote).font(.caption) }
        }.padding(18).frame(maxWidth: .infinity, alignment: .leading)
            .background(.white.opacity(0.055), in: RoundedRectangle(cornerRadius: 16))
    }

    private var test: some View {
        VStack(alignment: .leading, spacing: 10) {
            Label("Lock test", systemImage: "checkmark.shield").font(.headline)
            Text("Start the two-minute test, then press Control–Command–Q. Nabu checks a temporary file once a second. No screen access is needed.")
                .fixedSize(horizontal: false, vertical: true).foregroundStyle(.secondary)
            if let p = tasks.probe {
                ProgressView(value: p.fraction).tint(green)
                Text("\(p.state) · \(p.done) verified · \(p.lockedSteps) while locked").monospacedDigit()
                if p.state == "Test complete" && p.lockedSteps == 0 {
                    Text("No locked interval was detected.").font(.caption).foregroundStyle(.orange)
                }
            }
            if tasks.testing { Button("Stop test") { tasks.pause() }.disabled(tasks.stopping) }
            else { Button("Start lock test") { tasks.startTest() }.disabled(tasks.running) }
        }.padding(18).frame(maxWidth: .infinity, alignment: .leading)
            .background(.white.opacity(0.055), in: RoundedRectangle(cornerRadius: 16))
    }
}

struct BackgroundMenu: View {
    @ObservedObject var tasks: BackgroundTasks
    @Environment(\.openWindow) private var openWindow
    let show: () -> Void
    var body: some View {
        Button {
            show()
            if let window = NSApp.windows.first(where: { $0.title == "Nabu Desktop Commander" && ($0.isVisible || $0.isMiniaturized) }) {
                window.deminiaturize(nil)
                window.makeKeyAndOrderFront(nil)
            } else {
                openWindow(id: "commander")
            }
            NSApplication.shared.activate(ignoringOtherApps: true)
        } label: {
            Label(tasks.status, systemImage: tasks.busy ? "progress.indicator" : "clock.arrow.circlepath")
        }
    }
}
