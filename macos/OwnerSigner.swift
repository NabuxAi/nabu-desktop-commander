// Release-owner tool only. This file and executable are never shipped in the app.
import Foundation
import Security
import CryptoKit

typealias SigningKey = Curve25519.Signing.PrivateKey

func fail(_ message: String) -> Never {
    FileHandle.standardError.write(Data(("Nabu signing stopped. " + message + "\n").utf8))
    exit(1)
}

// The release key is a separate item in this user's login keychain. Do not
// delete or replace it, and never print, export or pass a seed to a subprocess.
func ownerKey(create: Bool) throws -> SigningKey {
    let item: [String: Any] = [
        kSecClass as String: kSecClassGenericPassword,
        kSecAttrService as String: "com.nabuxai.commander.ota.owner.v1",
        kSecAttrAccount as String: "Nabu Desktop Commander Mac OTA"
    ]
    var query = item
    query[kSecReturnData as String] = true
    query[kSecMatchLimit as String] = kSecMatchLimitOne
    var result: CFTypeRef?
    let status = SecItemCopyMatching(query as CFDictionary, &result)
    if status == errSecSuccess, let raw = result as? Data {
        return try SigningKey(rawRepresentation: raw)
    }
    guard status == errSecItemNotFound && create else {
        fail("Keychain access failed or the previous key is missing (OSStatus \(status)). No key was replaced.")
    }
    let key = SigningKey()
    var newItem = item
    newItem[kSecAttrLabel as String] = "Nabu Commander • Mac OTA signing"
    newItem[kSecValueData as String] = key.rawRepresentation
    let added = SecItemAdd(newItem as CFDictionary, nil)
    guard added == errSecSuccess else { fail("Cannot add the signing key (OSStatus \(added)).") }
    let saved = try ownerKey(create: false)
    guard saved.publicKey.rawRepresentation == key.publicKey.rawRepresentation else {
        fail("The saved public key changed.")
    }
    return saved
}

func run() throws {
    let args = Array(CommandLine.arguments.dropFirst())
    guard let operation = args.first, ["prepare", "sign", "sign-release"].contains(operation) else {
        fail("Expected prepare, sign or sign-release.")
    }
    let home = FileManager.default.homeDirectoryForCurrentUser
    let folder = home.appendingPathComponent("Library/Application Support/NabuCommander/Publisher")
    let pin = folder.appendingPathComponent("mac-ota-public.txt")
    try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true,
                                           attributes: [.posixPermissions: 0o700])
    guard folder.resolvingSymlinksInPath().path == folder.path,
          pin.resolvingSymlinksInPath().path == pin.path else { fail("Unexpected publisher path.") }
    let hasPin = FileManager.default.fileExists(atPath: pin.path)
    let expected = ProcessInfo.processInfo.environment["OTA_PUBLIC_KEY"] ?? ""
    let key = try ownerKey(create: operation == "prepare" && !hasPin && expected.isEmpty)
    let publicKey = key.publicKey.rawRepresentation.base64EncodedString()
    if !expected.isEmpty && publicKey != expected { fail("The configured release key differs from the owner's key.") }
    if hasPin {
        let previous = try String(contentsOf: pin, encoding: .utf8)
        guard previous == publicKey else { fail("Release key mismatch. Restore the original Keychain item.") }
    } else {
        guard operation == "prepare" else { fail("Release pin missing.") }
        try Data(publicKey.utf8).write(to: pin, options: .withoutOverwriting)
    }
    if operation == "prepare" {
        print(publicKey)
        return
    }
    guard expected == publicKey, args.count == 4,
          args[1].range(of: #"^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$"#, options: .regularExpression) != nil
    else { fail("Invalid release parameters.") }
    let targets: [String]
    if operation == "sign-release" {
        guard args[2] == "all" else { fail("Expected all six release archives.") }
        targets = ["darwin-amd64", "darwin-arm64", "linux-amd64", "linux-arm64", "windows-amd64", "windows-arm64"]
    } else {
        guard ["amd64", "arm64"].contains(args[2]) else { fail("Invalid Mac architecture.") }
        targets = ["darwin-" + args[2]]
    }
    let out = URL(fileURLWithPath: args[3], isDirectory: true)
    var assets = [String: [String: Any]]()
    for target in targets {
        let name = "nabu-commander-" + target + ".zip"
        let file = out.appendingPathComponent(name)
        let info = try file.resourceValues(forKeys: [.isRegularFileKey, .isSymbolicLinkKey, .fileSizeKey])
        guard info.isRegularFile == true, info.isSymbolicLink == false,
              let size = info.fileSize, size > 0, size <= 512 * 1024 * 1024 else { fail("Invalid update archive.") }
        let data = try Data(contentsOf: file, options: .mappedIfSafe)
        let hash = SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined()
        assets[target] = ["name": name, "size": size, "sha256": hash]
    }
    let expires = ISO8601DateFormatter().string(from: Date().addingTimeInterval(90 * 86400))
    let manifest: [String: Any] = ["version": args[1], "expires": expires, "assets": assets]
    let payload = try JSONSerialization.data(withJSONObject: manifest, options: [.sortedKeys])
    let signature = try key.signature(for: payload)
    guard key.publicKey.isValidSignature(signature, for: payload) else { fail("Signature verification failed.") }
    let envelope = ["payload": payload.base64EncodedString(), "signature": signature.base64EncodedString()]
    let signed = try JSONSerialization.data(withJSONObject: envelope, options: [.sortedKeys])
    try signed.write(to: out.appendingPathComponent("ota-manifest.json"), options: .withoutOverwriting)
}
do { try run() } catch { fail("Could not prepare or sign this archive. Check Keychain and the output folder.") }
