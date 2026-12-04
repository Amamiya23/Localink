import Foundation

struct LocalinkShareManifest: Codable {
    static let schemaVersion = 1
    static let appGroup = "group.app.localink.desktop"
    static let maxStagedBytes: Int64 = 20 * 1024 * 1024
    static let ttl: TimeInterval = 24 * 60 * 60

    struct Attachment: Codable {
        enum Kind: String, Codable { case staged, bookmark }
        let kind: Kind
        let name: String
        let mime: String
        let size: Int64
        let path: String?
        let sha256: String?
        let locator: String?
    }

    let version: Int
    let text: String
    let files: [Attachment]

    #if os(iOS)
    static var queueRoot: URL? {
        FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: appGroup)?
            .appendingPathComponent("ShareQueue", isDirectory: true)
    }

    static func bookmark(for url: URL) throws -> String {
        let bookmark = try url.bookmarkData(options: .minimalBookmark, includingResourceValuesForKeys: nil, relativeTo: nil)
        return "bookmark://" + bookmark.base64EncodedString()
    }
    #endif
}
