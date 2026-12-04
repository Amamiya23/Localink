import CryptoKit
import Foundation
import UniformTypeIdentifiers

final class AppGroupQueue {
    private let directory: URL
    private let files = FileManager.default

    init() throws {
        guard let root = LocalinkShareManifest.queueRoot else { throw QueueError.missingAppGroup }
        directory = root.appendingPathComponent(UUID().uuidString, isDirectory: true)
        try files.createDirectory(at: directory, withIntermediateDirectories: true)
    }

    func save(_ providers: [NSItemProvider], text initialText: String) async throws -> Bool {
        let selected = providers.compactMap { provider -> (NSItemProvider, String)? in
            guard let type = provider.registeredTypeIdentifiers.first(where: Self.isFileType) else { return nil }
            return (provider, type)
        }
        var text = initialText
        for provider in providers where !provider.registeredTypeIdentifiers.contains(where: Self.isFileType) {
            if let value = try await Self.readText(provider), !value.isEmpty,
               !text.split(separator: "\n").contains(Substring(value)) {
                if !text.isEmpty { text += "\n" }
                text += value
                guard text.utf8.count <= 1 << 20 else { throw QueueError.textTooLong }
            }
        }
        var attachments: [LocalinkShareManifest.Attachment] = []
        for (provider, identifier) in selected {
            attachments.append(try await attachment(provider, identifier, allowStaging: selected.count == 1))
        }
        guard !text.isEmpty || !attachments.isEmpty else { throw QueueError.empty }
        guard text.utf8.count <= 1 << 20 else { throw QueueError.textTooLong }
        let manifest = LocalinkShareManifest(version: LocalinkShareManifest.schemaVersion, text: text, files: attachments)
        let encoded = try JSONEncoder().encode(manifest)
        guard encoded.count <= 2 << 20 else { throw QueueError.textTooLong }
        try encoded.write(to: directory.appendingPathComponent("pending.json"), options: .atomic)
        return attachments.contains { $0.kind == .bookmark }
    }

    func discard() {
        try? files.removeItem(at: directory)
    }

    private static func isFileType(_ identifier: String) -> Bool {
        guard let type = UTType(identifier) else { return false }
        return type.conforms(to: .fileURL) ||
            (type.conforms(to: .data) && !type.conforms(to: .text) && !type.conforms(to: .url))
    }

    private static func readText(_ provider: NSItemProvider) async throws -> String? {
        if provider.canLoadObject(ofClass: NSURL.self) {
            return try await withCheckedThrowingContinuation { continuation in
                _ = provider.loadObject(ofClass: NSURL.self) { value, error in
                    if let error { continuation.resume(throwing: error) }
                    else { continuation.resume(returning: (value as? NSURL)?.absoluteString) }
                }
            }
        }
        if provider.canLoadObject(ofClass: NSString.self) {
            return try await withCheckedThrowingContinuation { continuation in
                _ = provider.loadObject(ofClass: NSString.self) { value, error in
                    if let error { continuation.resume(throwing: error) }
                    else { continuation.resume(returning: (value as? NSString).map { $0 as String }) }
                }
            }
        }
        return nil
    }

    private func attachment(_ provider: NSItemProvider, _ identifier: String, allowStaging: Bool) async throws -> LocalinkShareManifest.Attachment {
        try await withCheckedThrowingContinuation { continuation in
            _ = provider.loadInPlaceFileRepresentation(forTypeIdentifier: identifier) { url, inPlace, error in
                if let error { continuation.resume(throwing: error); return }
                guard let url else { continuation.resume(throwing: QueueError.empty); return }
                let scoped = url.startAccessingSecurityScopedResource()
                defer { if scoped { url.stopAccessingSecurityScopedResource() } }
                var coordinationError: NSError?
                var result: Result<LocalinkShareManifest.Attachment, Error>?
                NSFileCoordinator().coordinate(readingItemAt: url, options: [], error: &coordinationError) { source in
                    result = Result {
                        let metadata = try source.resourceValues(forKeys: [.fileSizeKey, .isRegularFileKey, .contentTypeKey])
                        guard metadata.isRegularFile == true, let size = metadata.fileSize, size >= 0 else { throw QueueError.empty }
                        let name = source.lastPathComponent
                        let type = metadata.contentType ?? UTType(identifier)
                        let mime = type?.preferredMIMEType ?? "application/octet-stream"
                        let media = type?.conforms(to: .image) == true || type?.conforms(to: .movie) == true
                        if allowStaging && media && Int64(size) <= LocalinkShareManifest.maxStagedBytes {
                            return try self.stage(source, name: name, mime: mime, size: Int64(size))
                        }
                        guard inPlace else { throw QueueError.referenceUnavailable }
                        let bookmark: String
                        do { bookmark = try LocalinkShareManifest.bookmark(for: source) }
                        catch { throw QueueError.referenceUnavailable }
                        return .init(kind: .bookmark, name: name, mime: mime, size: Int64(size), path: nil, sha256: nil, locator: bookmark)
                    }
                }
                if let result { continuation.resume(with: result) }
                else { continuation.resume(throwing: coordinationError ?? (QueueError.empty as NSError)) }
            }
        }
    }

    private func stage(_ source: URL, name: String, mime: String, size: Int64) throws -> LocalinkShareManifest.Attachment {
        let relative = UUID().uuidString
        let destination = directory.appendingPathComponent(relative)
        guard files.createFile(atPath: destination.path, contents: nil) else { throw QueueError.empty }
        let reader = try FileHandle(forReadingFrom: source)
        defer { try? reader.close() }
        let writer = try FileHandle(forWritingTo: destination)
        defer { try? writer.close() }
        var hash = SHA256()
        var written: Int64 = 0
        while let data = try reader.read(upToCount: 64 * 1024), !data.isEmpty {
            written += Int64(data.count)
            guard written <= size else { throw QueueError.changed }
            hash.update(data: data)
            try writer.write(contentsOf: data)
        }
        guard written == size else { throw QueueError.changed }
        try writer.close()
        let checksum = hash.finalize().map { String(format: "%02x", $0) }.joined()
        return .init(kind: .staged, name: name, mime: mime, size: size, path: relative, sha256: checksum, locator: nil)
    }
}

enum QueueError: LocalizedError {
    case missingAppGroup, empty, referenceUnavailable, changed, textTooLong

    var errorDescription: String? {
        switch self {
        case .missingAppGroup: return "无法访问 Localink 共享容器"
        case .empty: return "没有可分享的内容"
        case .referenceUnavailable: return "来源 App 无法交接此文件，请在 Localink 中选择原文件"
        case .changed: return "分享文件已变化，请重试"
        case .textTooLong: return "分享内容超出暂存上限"
        }
    }
}
