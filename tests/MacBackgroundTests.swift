import Foundation
import CryptoKit

@main enum MacBackgroundTests {
    struct Problem: Error { let why: String }

    static func expect(_ value: Bool, _ why: String) throws {
        guard value else { throw Problem(why: why) }
    }

    @MainActor static func wait(_ ready: () -> Bool) async throws {
        for _ in 0..<400 {
            if ready() { return }
            try await Task.sleep(nanoseconds: 50_000_000)
        }
        throw Problem(why: "Worker did not reach the expected state.")
    }

    @MainActor static func main() async throws {
        let fm = FileManager.default
        let temp = fm.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try fm.createDirectory(at: temp, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        defer { try? fm.removeItem(at: temp) }
        let store = BackgroundFiles(root: temp.appendingPathComponent("Background"))
        let one = temp.appendingPathComponent("متن 🚀.txt")
        let two = temp.appendingPathComponent("no extension")
        let empty = temp.appendingPathComponent("empty")
        let unreadable = temp.appendingPathComponent("unavailable")
        let link = temp.appendingPathComponent("link")
        let first = Data("abc".utf8)
        let big = Data(repeating: 0x5a, count: 3 * 1024 * 1024 + 4321)
        try first.write(to: one)
        try big.write(to: two)
        try Data().write(to: empty)
        let batch = BackgroundFiles.Batch([one, one, two, empty])
        try expect(batch.paths.count == 3, "deduplication")
        try store.exclusive {
            do {
                try store.exclusive {}
                throw Problem(why: "exclusive lock")
            } catch is BackgroundFiles.Failure {}
        }

        let cancelled = try await Task.detached {
            try store.exclusive {
                try store.run(batch) { snapshot in
                    if snapshot.done == 1 { withUnsafeCurrentTask { $0?.cancel() } }
                }
            }
        }.value
        try expect(cancelled.done == 1 && cancelled.state == "Paused", "checkpoint on pause")
        try expect(!fm.fileExists(atPath: store.report(batch).path), "no incorrect completed report")
        let restored = BackgroundTasks(root: store.root)
        try expect(restored.hasBatch && !restored.busy && restored.progress.done == 1, "restore without automatic reads")
        restored.resume()
        try await wait { !restored.running }
        try expect(restored.canReport && restored.progress.state == "Complete" && restored.progress.reused == 1, "resume")
        let results = try store.load([BackgroundFiles.Result].self, store.report(batch))
        try expect(results[0].sha256 == "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", "known digest")
        let expected = SHA256.hash(data: big).map { String(format: "%02x", $0) }.joined()
        try expect(results[1].sha256 == expected && results[1].stamp?.size == Int64(big.count), "multi-buffer read")
        try expect(results[2].sha256 == "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", "empty files")
        try Data("xyz".utf8).write(to: one, options: .atomic)
        restored.resume()
        try await wait { !restored.running }
        try expect(restored.progress.reused == 2 && restored.progress.errors == 0, "invalidate replaced file of same size")
        let after = try store.load([BackgroundFiles.Result].self, store.report(batch))
        try expect(after[0].sha256 != results[0].sha256, "new result")
        let contents = try Data(contentsOf: two)
        try expect(contents == big, "source untouched")
        print("PASS file integrity, pause, app model restart, metadata invalidation, atomic results and exclusive access")

        try store.exclusive { try store.clear(batch) }
        try expect(!fm.fileExists(atPath: store.manifest.path) && fm.fileExists(atPath: one.path), "clear metadata only")
        try fm.createSymbolicLink(at: link, withDestinationURL: two)
        let mixed = BackgroundFiles.Batch([link, unreadable, one, temp])
        let partial = try store.exclusive { try store.run(mixed) { _ in } }
        try expect(partial.done == 4 && partial.errors == 3 && partial.state == "Needs attention", "unavailable files")
        try store.exclusive { try store.clear(mixed) }
        let probe = try store.exclusive { try store.probe(steps: 3, interval: 0) { _ in } }
        try expect(probe.done == 3 && probe.state == "Test complete", "probe")
        try expect(try store.saved() == nil, "test must not overwrite saved batches")
        try expect(try !fm.contentsOfDirectory(atPath: store.root.path).contains(where: { $0.hasSuffix(".bin") }), "test fixture cleanup")
        print("PASS missing file, directory, symlink, cleanup and lock probe isolation")

        let t = BackgroundTasks(root: store.root)
        t.watchProcess("0")
        try expect(!t.busy, "refuse invalid pid")
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/bin/sleep")
        p.arguments = ["2"]
        try p.run()
        t.watchProcess(String(p.processIdentifier))
        try expect(t.busy && t.watchedPID == p.processIdentifier, "watch")
        t.stopWatching()
        try expect(!t.busy && p.isRunning, "release does not signal the task")
        t.watchProcess(String(p.processIdentifier))
        try await wait { !t.busy }
        try expect(!p.isRunning && t.watchedPID == nil, "release after exit")
        t.startTest()
        try await wait { (t.probe?.done ?? 0) > 0 }
        t.pause()
        try await wait { !t.busy }
        try expect(t.probe?.state == "Stopped", "stop lock test")
        print("PASS actual child exit, release without process control, model cancellation")
    }
}
