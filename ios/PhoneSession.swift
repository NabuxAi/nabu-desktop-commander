import Foundation

struct MobileJob: Decodable, Identifiable {
    let id: String
    let device_id: String
    let operation: String
    let path: String
}
struct MobileCommand: Decodable {
    let device_id: String
    let action: String
    let target: String?
}

// A delayed response from a previous connection cannot authorize a new one.
struct PhoneSession {
    private(set) var generation: UInt64 = 0
    private(set) var connected = false

    mutating func invalidate() {
        generation &+= 1
        connected = false
    }
    mutating func receivedHeartbeat(_ request: UInt64) -> Bool {
        guard generation == request else { return false }
        connected = true
        return true
    }

    static func linked(_ data: Data) throws -> Bool {
        struct Reply: Decodable { let linked: Bool }
        return try JSONDecoder().decode(Reply.self, from: data).linked
    }
    static func command(_ job: MobileJob, device: String) -> MobileCommand? {
        guard job.device_id == device, job.operation == "mobile_action",
              job.id.utf8.count == 24, job.id.utf8.allSatisfy({ (48...57).contains($0) || (97...102).contains($0) }),
              let command = try? JSONDecoder().decode(MobileCommand.self, from: Data(job.path.utf8)),
              command.device_id == device,
              ["speak","file_info","file_share","status","open_url","shortcut_run"].contains(command.action)
        else { return nil }
        return command
    }
}
