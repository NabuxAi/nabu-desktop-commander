import Foundation
import CryptoKit
import Darwin
import CoreGraphics

/// A single local batch. The manifest and results live in a private directory.
/// Only explicit Start / Resume can cause any user document to be opened.
struct BackgroundFiles: Sendable {
    struct Batch: Codable, Sendable {
        let id: UUID
        let paths: [String]
        init(_ urls: [URL]) {
            id = UUID()
            var unique = Set<String>()
            paths = urls.filter(\.isFileURL).map(\.path).filter { unique.insert($0).inserted }
        }
    }

    struct Stamp: Codable, Equatable, Sendable {
        let device: Int32
        let inode: UInt64
        let size: Int64
        let modified, changed: [Int]
        init(_ s: stat) throws {
            guard s.st_mode & S_IFMT == S_IFREG else { throw Failure("Select a regular file.") }
            device = s.st_dev
            inode = s.st_ino
            size = s.st_size
            modified = [s.st_mtimespec.tv_sec, s.st_mtimespec.tv_nsec]
            changed = [s.st_ctimespec.tv_sec, s.st_ctimespec.tv_nsec]
        }
    }

    struct Result: Codable, Sendable {
        let path: String
        let stamp: Stamp?
        let sha256: String?
        let problem: String?
    }

    struct Progress: Codable, Sendable {
        var state = "Ready"
        var total = 0, done = 0, reused = 0, errors = 0
        var current = ""
        var bytes: Int64 = 0, size: Int64 = 0
        var lockedSteps = 0
        var lastProblem: String?
        var updated = Date()
        var fraction: Double {
            guard total > 0 else { return 0 }
            let part = size > 0 ? min(1, Double(bytes) / Double(size)) : 0
            return min(1, (Double(done) + part) / Double(total))
        }
    }

    struct Failure: LocalizedError {
        let errorDescription: String?
        init(_ message: String) { errorDescription = message }
    }

    let root: URL
    var manifest: URL { root.appendingPathComponent("batch.json") }
    var probeLog: URL { root.appendingPathComponent("lock-test.json") }
    func folder(_ b: Batch) -> URL { root.appendingPathComponent(b.id.uuidString) }
    func report(_ b: Batch) -> URL { folder(b).appendingPathComponent("report.json") }
    func summary(_ b: Batch) -> URL { folder(b).appendingPathComponent("progress.json") }

    private func directory(_ dir: URL) throws {
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: 0o700])
        var s = stat()
        guard lstat(dir.path, &s) == 0, s.st_mode & S_IFMT == S_IFDIR,
              s.st_uid == getuid(), s.st_mode & 0o077 == 0 else {
            throw Failure("The background folder must be private to this Mac account.")
        }
    }

    private func write<T: Encodable>(_ value: T, _ url: URL) throws {
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        try encoder.encode(value).write(to: url, options: .atomic)
    }

    func load<T: Decodable>(_ type: T.Type, _ url: URL) throws -> T {
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        return try decoder.decode(type, from: Data(contentsOf: url))
    }

    /// A second app instance must never replace or clear the running batch.
    func exclusive<T>(_ body: () throws -> T) throws -> T {
        try directory(root)
        let fd = open(root.appendingPathComponent("activity.lock").path,
                      O_CREAT | O_RDWR | O_CLOEXEC | O_NOFOLLOW, 0o600)
        guard fd >= 0 else { throw Failure("Cannot open local progress storage.") }
        defer { close(fd) }
        guard flock(fd, LOCK_EX | LOCK_NB) == 0 else {
            throw Failure("Another Commander window is processing a batch.")
        }
        return try body()
    }

    func saved() throws -> Batch? {
        guard FileManager.default.fileExists(atPath: manifest.path) else { return nil }
        return try load(Batch.self, manifest)
    }

    func clear(_ b: Batch) throws {
        guard try saved()?.id == b.id else { throw Failure("The selection has changed. Reopen Background Tasks.") }
        let dir = folder(b)
        if FileManager.default.fileExists(atPath: dir.path) { try FileManager.default.removeItem(at: dir) }
        try FileManager.default.removeItem(at: manifest)
    }

    private func stamp(_ path: String, fd: Int32? = nil) throws -> Stamp {
        var s = stat()
        let status: Int32
        if let fd { status = fstat(fd, &s) } else { status = lstat(path, &s) }
        guard status == 0 else { throw Failure("File unavailable or read access denied.") }
        return try Stamp(s)
    }

    private func check(_ path: String, previous: Result?,
                       update: (Int64, Int64) -> Void) throws -> (Result, Bool) {
        try Task.checkCancellation()
        let before = try stamp(path)
        let fd = open(path, O_RDONLY | O_NOFOLLOW | O_NONBLOCK | O_CLOEXEC)
        guard fd >= 0 else { throw Failure("Cannot open this file for reading.") }
        defer { close(fd) }
        guard try stamp(path, fd: fd) == before else { throw Failure("File changed before reading.") }
        if let previous, previous.path == path, previous.stamp == before,
           previous.problem == nil, previous.sha256?.count == 64, try stamp(path) == before {
            return (previous, true)
        }
        var hash = SHA256()
        var buffer = [UInt8](repeating: 0, count: 1024 * 1024)
        var bytes: Int64 = 0
        var last = ProcessInfo.processInfo.systemUptime
        while true {
            try Task.checkCancellation()
            let n = buffer.withUnsafeMutableBytes { Darwin.read(fd, $0.baseAddress, $0.count) }
            if n < 0 && errno == EINTR { continue }
            guard n >= 0 else { throw Failure("Could not finish reading.") }
            if n == 0 { break }
            bytes += Int64(n)
            guard bytes <= before.size else { throw Failure("File grew during the check. Try again.") }
            buffer.withUnsafeBytes { hash.update(bufferPointer: UnsafeRawBufferPointer(rebasing: $0[..<n])) }
            let now = ProcessInfo.processInfo.systemUptime
            if now - last >= 0.2 { update(bytes, before.size); last = now }
        }
        guard bytes == before.size, try stamp(path, fd: fd) == before, try stamp(path) == before else {
            throw Failure("File changed during the check. Try again.")
        }
        let hex = hash.finalize().map { String(format: "%02x", $0) }.joined()
        return (Result(path: path, stamp: before, sha256: hex, problem: nil), false)
    }

    /// The progress snapshot is constant size. One atomic record per completed file
    /// lets a restart re-check metadata without hashing every document again.
    func run(_ b: Batch, publish: (Progress) -> Void) throws -> Progress {
        guard !b.paths.isEmpty else { throw Failure("Select at least one file.") }
        if let existing = try saved(), existing.id != b.id || existing.paths != b.paths {
            throw Failure("Finish or clear the saved selection first.")
        }
        try directory(folder(b))
        try write(b, manifest)
        let oldReport = report(b)
        if FileManager.default.fileExists(atPath: oldReport.path) { try FileManager.default.removeItem(at: oldReport) }
        var progress = Progress(state: "Checking", total: b.paths.count)
        var results: [Result] = []
        func checkpoint() throws {
            progress.updated = Date()
            try write(progress, summary(b))
            publish(progress)
        }
        try checkpoint()
        do {
            for (i, path) in b.paths.enumerated() {
                try Task.checkCancellation()
                let item = folder(b).appendingPathComponent("file-\(i).json")
                let prior = try? load(Result.self, item)
                progress.current = URL(fileURLWithPath: path).lastPathComponent
                publish(progress)
                let result: Result
                do {
                    let (checked, reused) = try check(path, previous: prior) { amount, size in
                        progress.bytes = amount
                        progress.size = size
                        publish(progress)
                    }
                    result = checked
                    if reused { progress.reused += 1 }
                } catch is CancellationError { throw CancellationError() }
                catch {
                    progress.errors += 1
                    progress.lastProblem = progress.current + " — " + error.localizedDescription
                    result = Result(path: path, stamp: nil, sha256: nil, problem: error.localizedDescription)
                }
                try write(result, item)
                results.append(result)
                progress.done += 1
                progress.current = ""
                progress.bytes = 0
                progress.size = 0
                try checkpoint()
            }
            try Task.checkCancellation()
            try write(results, oldReport)
            progress.state = progress.errors == 0 ? "Complete" : "Needs attention"
        } catch is CancellationError {
            progress.state = "Paused"
        }
        try checkpoint()
        return progress
    }

    // Only a generated fixture is used. Lock state is diagnostic, never an
    // authorization signal. If macOS doesn't report a lock, don't claim one.
    func probe(steps: Int = 120, interval: TimeInterval = 1, publish: (Progress) -> Void) throws -> Progress {
        let file = root.appendingPathComponent("probe-\(UUID().uuidString).bin")
        let bytes = Data(repeating: 0x4e, count: 1024 * 1024)
        let expected = SHA256.hash(data: bytes).map { String(format: "%02x", $0) }.joined()
        try bytes.write(to: file, options: .withoutOverwriting)
        defer { try? FileManager.default.removeItem(at: file) }
        var p = Progress(state: "Lock test", total: steps)
        for _ in 0..<steps {
            if Task.isCancelled { p.state = "Stopped"; break }
            let locked = (CGSessionCopyCurrentDictionary() as? [String: Any])?["CGSSessionScreenIsLocked"] as? Bool == true
            do {
                let (r, _) = try check(file.path, previous: nil) { _, _ in }
                guard r.sha256 == expected else { throw Failure("The test file did not match.") }
            } catch is CancellationError { p.state = "Stopped"; break }
            p.done += 1
            if locked { p.lockedSteps += 1 }
            p.updated = Date()
            if p.done == steps { p.state = "Test complete" }
            try write(p, probeLog)
            publish(p)
            if p.done < steps { Thread.sleep(forTimeInterval: interval) }
        }
        try write(p, probeLog)
        return p
    }
}
