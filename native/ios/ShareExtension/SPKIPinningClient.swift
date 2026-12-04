import CryptoKit
import Foundation
import Security

/// A TLS transport for an explicitly selected, paired desktop endpoint.
final class SPKIPinningClient: NSObject, URLSessionTaskDelegate {
    private let pin: Data
    private let endpoint: URL
    private let identity: SecIdentity

    init?(endpoint: URL, pin: Data, accessGroup: String, label: String) {
        guard endpoint.scheme == "https", endpoint.host != nil, endpoint.port != nil,
              endpoint.user == nil, endpoint.password == nil, pin.count == 32 else { return nil }
        let query: [String: Any] = [
            kSecClass as String: kSecClassIdentity,
            kSecAttrAccessGroup as String: accessGroup,
            kSecAttrLabel as String: label,
            kSecMatchLimit as String: kSecMatchLimitOne,
            kSecReturnRef as String: true
        ]
        var item: CFTypeRef?
        guard SecItemCopyMatching(query as CFDictionary, &item) == errSecSuccess,
              let item, CFGetTypeID(item) == SecIdentityGetTypeID() else { return nil }
        self.identity = item as! SecIdentity
        self.endpoint = endpoint
        self.pin = pin
    }

    func makeSession() -> URLSession {
        let config = URLSessionConfiguration.ephemeral
        config.tlsMinimumSupportedProtocolVersion = .TLSv13
        config.timeoutIntervalForRequest = 5
        config.timeoutIntervalForResource = 5
        config.httpShouldSetCookies = false
        return URLSession(configuration: config, delegate: self, delegateQueue: nil)
    }

    func urlSession(_ session: URLSession, task: URLSessionTask,
                    willPerformHTTPRedirection response: HTTPURLResponse,
                    newRequest request: URLRequest, completionHandler: @escaping (URLRequest?) -> Void) {
        completionHandler(nil)
    }

    func urlSession(_ session: URLSession, didReceive challenge: URLAuthenticationChallenge,
                    completionHandler: @escaping (URLSession.AuthChallengeDisposition, URLCredential?) -> Void) {
        authenticate(challenge, completionHandler)
    }

    func urlSession(_ session: URLSession, task: URLSessionTask, didReceive challenge: URLAuthenticationChallenge,
                    completionHandler: @escaping (URLSession.AuthChallengeDisposition, URLCredential?) -> Void) {
        authenticate(challenge, completionHandler)
    }

    private func authenticate(_ challenge: URLAuthenticationChallenge,
                              _ complete: (URLSession.AuthChallengeDisposition, URLCredential?) -> Void) {
        let peer = challenge.protectionSpace
        guard challenge.previousFailureCount == 0, peer.host == endpoint.host, peer.port == endpoint.port else {
            complete(.cancelAuthenticationChallenge, nil)
            return
        }
        switch peer.authenticationMethod {
        case NSURLAuthenticationMethodServerTrust:
            guard let trust = peer.serverTrust,
                  let chain = SecTrustCopyCertificateChain(trust) as? [SecCertificate],
                  let leaf = chain.first,
                  let spki = Self.publicKeyInfo(SecCertificateCopyData(leaf) as Data),
                  Data(SHA256.hash(data: spki)) == pin else {
                complete(.cancelAuthenticationChallenge, nil)
                return
            }
            complete(.useCredential, URLCredential(trust: trust))
        case NSURLAuthenticationMethodClientCertificate:
            complete(.useCredential, URLCredential(identity: identity, certificates: nil, persistence: .forSession))
        default:
            complete(.rejectProtectionSpace, nil)
        }
    }

    // RFC 5280 TBSCertificate starts with optional [0] version, then
    // serialNumber, signature, issuer, validity, subject and SPKI.
    private static func publicKeyInfo(_ certificate: Data) -> Data? {
        let bytes = Array(certificate)
        struct DER {
            let tag: UInt8
            let encoded: Range<Int>
            let body: Range<Int>
        }
        func read(_ offset: inout Int, limit: Int) -> DER? {
            let start = offset
            guard limit - offset >= 2 else { return nil }
            let tag = bytes[offset]
            let size = Int(bytes[offset + 1])
            offset += 2
            var length = size
            if size >= 128 {
                let count = size - 128
                guard (1...4).contains(count), limit - offset >= count, bytes[offset] != 0 else { return nil }
                length = 0
                for _ in 0..<count {
                    length = (length << 8) | Int(bytes[offset])
                    offset += 1
                }
                guard length >= 128 else { return nil }
            }
            guard length <= limit - offset else { return nil }
            let body = offset..<(offset + length)
            offset = body.upperBound
            return DER(tag: tag, encoded: start..<offset, body: body)
        }
        var offset = 0
        guard let cert = read(&offset, limit: bytes.count), cert.tag == 0x30, offset == bytes.count else { return nil }
        offset = cert.body.lowerBound
        guard let tbs = read(&offset, limit: cert.body.upperBound), tbs.tag == 0x30 else { return nil }
        offset = tbs.body.lowerBound
        let limit = tbs.body.upperBound
        if offset < limit && bytes[offset] == 0xa0 {
            guard read(&offset, limit: limit) != nil else { return nil }
        }
        let fields: [UInt8] = [0x02, 0x30, 0x30, 0x30, 0x30]
        for expected in fields {
            guard read(&offset, limit: limit)?.tag == expected else { return nil }
        }
        guard let spki = read(&offset, limit: limit), spki.tag == 0x30 else { return nil }
        return Data(bytes[spki.encoded])
    }
}
