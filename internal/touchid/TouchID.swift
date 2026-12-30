import Foundation
import LocalAuthentication
import CryptoKit
import Security

private struct Envelope: Codable {
    let deviceKey: Data
    let peer: Data
    let ciphertext: Data
}

private typealias DeviceKey = SecureEnclave.P256.KeyAgreement.PrivateKey

private func derive(_ key: DeviceKey, _ peer: Data) throws -> SymmetricKey {
    let publicKey = try P256.KeyAgreement.PublicKey(x963Representation: peer)
    let secret = try key.sharedSecretFromKeyAgreement(with: publicKey)
    return secret.hkdfDerivedSymmetricKey(using: SHA256.self, salt: Data("0pass-touchid-v1".utf8),
                                          sharedInfo: peer, outputByteCount: 32)
}

@_cdecl("touchID")
public func touchID(_ mode: Int32, _ input: UnsafeRawPointer?, _ count: Int,
                    _ output: UnsafeMutableRawPointer?, _ capacity: Int) -> Int {
    let context = LAContext()
    defer { context.invalidate() }
    context.localizedReason = mode == 1 ? "Enable Touch ID for 0pass" : "Unlock 0pass"
    context.localizedFallbackTitle = ""
    guard SecureEnclave.isAvailable,
          context.canEvaluatePolicy(.deviceOwnerAuthenticationWithBiometrics, error: nil),
          context.biometryType == .touchID else { return -1 }
    if mode == 2 { return 1 }
    guard let input, let output, count > 0 else { return 0 }
    do {
        let data = Data(bytes: input, count: count)
        let result: Data
        if mode == 1 {
            guard let access = SecAccessControlCreateWithFlags(nil,
                kSecAttrAccessibleWhenUnlockedThisDeviceOnly, [.privateKeyUsage, .biometryCurrentSet], nil)
                else { return -1 }
            let key = try DeviceKey(accessControl: access, authenticationContext: context)
            let peer = P256.KeyAgreement.PrivateKey().publicKey.x963Representation
            let box = try AES.GCM.seal(data, using: derive(key, peer))
            guard let ciphertext = box.combined else { return 0 }
            result = try JSONEncoder().encode(Envelope(deviceKey: key.dataRepresentation,
                                                       peer: peer, ciphertext: ciphertext))
        } else {
            let item = try JSONDecoder().decode(Envelope.self, from: data)
            let key = try DeviceKey(dataRepresentation: item.deviceKey, authenticationContext: context)
            result = try AES.GCM.open(AES.GCM.SealedBox(combined: item.ciphertext),
                                      using: derive(key, item.peer))
        }
        guard result.count <= capacity else { return 0 }
        result.copyBytes(to: output.assumingMemoryBound(to: UInt8.self), count: result.count)
        return result.count
    } catch { return 0 }
}
