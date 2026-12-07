// ocluso-touch-id: the part of ocluso that talks to the Secure Enclave.
// It reads one JSON request from stdin and answers with one line of JSON.
// It never sees a key's value: it only works out the secret that ocluso
// encrypted the value with, and only after you approved that.
//
//   {"do":"status"}                        -> {"enclave":true,"person":""}
//   {"do":"new"}                           -> {"blob":…,"pub":…}   asks nothing
//   {"do":"open","blob":…,"eph":…,"reason":…,"wait":60} -> {"secret":…}   asks you
//
// The blob is the enclave's own encrypted form of a key that can't leave this
// Mac's chip. No certificate or entitlement is involved, so another program
// can load the blob too. It still has to ask you.
import CoreGraphics
import CryptoKit
import Foundation
import LocalAuthentication

typealias EnclaveKey = SecureEnclave.P256.KeyAgreement.PrivateKey

struct Request: Decodable {
    var `do`: String
    var blob, eph, reason: String?
    var wait: Double?
    var quiet: Bool? // fail instead of asking (tests)
    var plain: Bool? // a key that never asks (test builds only)
}

func answer(_ o: [String: Any]) -> Never {
    let d = (try? JSONSerialization.data(withJSONObject: o)) ?? Data("{\"error\":\"failed\"}".utf8)
    FileHandle.standardOutput.write(d + Data("\n".utf8))
    exit(0)
}

/// Why there is nobody to ask, or "". A prompt behind a locked screen or at an
/// empty desk would only hang.
func missingPerson() -> String {
    guard let s = CGSessionCopyCurrentDictionary() as? [String: Any], s["kCGSSessionOnConsoleKey"] as? Bool == true else { return "no-screen" }
    if s["CGSSessionScreenIsLocked"] as? Bool == true { return "locked" }
    let any = CGEventType(rawValue: ~0)!
    return CGEventSource.secondsSinceLastEventType(.combinedSessionState, eventType: any) > 600 ? "away" : ""
}

func secret(_ key: EnclaveKey, _ eph: Data) throws -> String {
    let shared = try key.sharedSecretFromKeyAgreement(with: P256.KeyAgreement.PublicKey(x963Representation: eph))
    return shared.hkdfDerivedSymmetricKey(using: SHA256.self, salt: eph, sharedInfo: Data("ocluso-touch-id-1".utf8), outputByteCount: 32)
        .withUnsafeBytes { Data($0).base64EncodedString() }
}

guard let r = try? JSONDecoder().decode(Request.self, from: FileHandle.standardInput.readDataToEndOfFile()) else { answer(["error": "bad request"]) }
switch r.do {
case "status":
    answer(["enclave": SecureEnclave.isAvailable, "person": missingPerson()])
case "new":
    guard SecureEnclave.isAvailable else { answer(["error": "no-enclave"]) }
    do {
        var key: EnclaveKey
        // userPresence: Touch ID or the login password. Unlike a rule about
        // fingerprints, it survives adding or removing one.
        guard let ac = SecAccessControlCreateWithFlags(nil, kSecAttrAccessibleWhenUnlockedThisDeviceOnly, [.privateKeyUsage, .userPresence], nil) else { answer(["error": "failed"]) }
        key = try EnclaveKey(accessControl: ac)
        #if TESTS
        if r.plain == true { key = try EnclaveKey() }
        #endif
        answer(["blob": key.dataRepresentation.base64EncodedString(), "pub": key.publicKey.x963Representation.base64EncodedString()])
    } catch { answer(["error": "failed", "detail": "\(error)"]) }
case "open":
    guard let blob = Data(base64Encoded: r.blob ?? ""), let eph = Data(base64Encoded: r.eph ?? ""), !blob.isEmpty else { answer(["error": "bad request"]) }
    let context = LAContext()
    context.localizedReason = r.reason ?? "use a key"
    context.touchIDAuthenticationAllowableReuseDuration = 0 // unlocking the Mac a moment ago doesn't count
    if r.quiet == true {
        context.interactionNotAllowed = true
    } else {
        let who = missingPerson()
        if !who.isEmpty { answer(["error": "nobody", "detail": who]) }
    }
    let key: EnclaveKey
    do { key = try EnclaveKey(dataRepresentation: blob, authenticationContext: context) } catch { answer(["error": "other-mac", "detail": "\(error)"]) }
    DispatchQueue.global().asyncAfter(deadline: .now() + (r.wait ?? 60)) {
        context.invalidate() // takes the window away
        answer(["error": "timeout"])
    }
    do { answer(["secret": try secret(key, eph)]) } catch {
        // The enclave reports "no" and "can't" with codes that differ between
        // macOS versions, so ocluso treats everything here as "not opened".
        let e = error as NSError
        let no = [LAError.userCancel, .systemCancel, .appCancel, .authenticationFailed, .userFallback, .biometryLockout].map(\.rawValue)
        let codes = [e] + e.underlyingErrors.map { $0 as NSError }
        if codes.contains(where: { $0.domain == LAError.errorDomain && no.contains($0.code) || $0.code == Int(errSecUserCanceled) }) { answer(["error": "cancelled"]) }
        answer(["error": "refused", "detail": "\(e.domain) \(e.code)"])
    }
default:
    answer(["error": "bad request"])
}
