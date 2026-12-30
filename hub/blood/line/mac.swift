// The Mac's half of `Suite`: CryptoKit's own primitives under the names linux.c gives OpenSSL's. Each answers 1, or 0 when it
// did not happen; what it wrote then is no answer. scripts/blood.sh compiles it.
import CryptoKit
import Foundation

public typealias In = UnsafePointer<UInt8>
public typealias Out = UnsafeMutablePointer<UInt8>

private let keyBytes = 32
private let tagBytes = 16
private let nonceBytes = 12

private func bytes(_ from: In?, _ n: Int) -> Data { n == 0 ? Data() : Data(bytes: from!, count: n) }

private func put<D: ContiguousBytes>(_ from: D, _ to: Out) { from.withUnsafeBytes { UnsafeMutableRawPointer(to).copyMemory(from: $0.baseAddress!, byteCount: $0.count) } }

@_cdecl("intra_line_public")
public func linePublic(_ secret: In, _ out: Out) -> Int32 {
    guard let key = try? Curve25519.KeyAgreement.PrivateKey(rawRepresentation: bytes(secret, keyBytes)) else { return 0 }
    put(key.publicKey.rawRepresentation, out)
    return 1
}

@_cdecl("intra_line_new_key")
public func lineNewKey(_ secret: Out) -> Int32 {
    put(Curve25519.KeyAgreement.PrivateKey().rawRepresentation, secret)
    return 1
}

@_cdecl("intra_line_agree")
public func lineAgree(_ secret: In, _ with: In, _ out: Out) -> Int32 {
    guard let key = try? Curve25519.KeyAgreement.PrivateKey(rawRepresentation: bytes(secret, keyBytes)),
        let peer = try? Curve25519.KeyAgreement.PublicKey(rawRepresentation: bytes(with, keyBytes)),
        let shared = try? key.sharedSecretFromKeyAgreement(with: peer)
    else { return 0 }
    let any = shared.withUnsafeBytes { $0.reduce(UInt8(0), |) }
    if any == 0 { return 0 }
    put(shared, out)
    return 1
}

/// `out` has room for `n` and the tag, which comes last.
@_cdecl("intra_line_seal")
public func lineSeal(_ key: In, _ nonce: In, _ ad: In?, _ adN: UInt32, _ from: In?, _ n: UInt32, _ out: Out) -> Int32 {
    guard let number = try? AES.GCM.Nonce(data: bytes(nonce, nonceBytes)),
        let box = try? AES.GCM.seal(bytes(from, Int(n)), using: SymmetricKey(data: bytes(key, keyBytes)), nonce: number, authenticating: bytes(ad, Int(adN)))
    else { return 0 }
    if n > 0 { put(box.ciphertext, out) }
    put(box.tag, out + Int(n))
    return 1
}

/// `n` counts the tag; `out` has room for the rest.
@_cdecl("intra_line_open")
public func lineOpen(_ key: In, _ nonce: In, _ ad: In?, _ adN: UInt32, _ from: In, _ n: UInt32, _ out: Out) -> Int32 {
    guard Int(n) >= tagBytes else { return 0 }
    let text = Int(n) - tagBytes
    guard let number = try? AES.GCM.Nonce(data: bytes(nonce, nonceBytes)),
        let box = try? AES.GCM.SealedBox(nonce: number, ciphertext: bytes(from, text), tag: bytes(from + text, tagBytes)),
        let plain = try? AES.GCM.open(box, using: SymmetricKey(data: bytes(key, keyBytes)), authenticating: bytes(ad, Int(adN)))
    else { return 0 }
    if text > 0 { put(plain, out) }
    return 1
}

@_cdecl("intra_line_hash")
public func lineHash(_ from: In?, _ n: UInt32, _ out: Out) -> Int32 {
    put(SHA256.hash(data: bytes(from, Int(n))), out)
    return 1
}

@_cdecl("intra_line_hmac")
public func lineHmac(_ key: In, _ keyN: UInt32, _ from: In?, _ n: UInt32, _ out: Out) -> Int32 {
    put(HMAC<SHA256>.authenticationCode(for: bytes(from, Int(n)), using: SymmetricKey(data: bytes(key, Int(keyN)))), out)
    return 1
}
