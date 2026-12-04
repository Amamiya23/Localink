import Foundation
import QuickLook
import UIKit

final class LocalinkScopedFile {
    let url: URL

    init(_ url: URL) throws {
        guard url.startAccessingSecurityScopedResource() else {
            throw PluginFailure("NotFound", "文件授权已失效，请重新选择")
        }
        self.url = url
    }

    deinit { url.stopAccessingSecurityScopedResource() }

    func coordinate<T>(_ work: (URL) throws -> T) throws -> T {
        var failure: NSError?
        var result: Result<T, Error>?
        NSFileCoordinator().coordinate(readingItemAt: url, options: [], error: &failure) { url in
            result = Result { try work(url) }
        }
        if let failure { throw failure }
        guard let result else { throw PluginFailure("NotFound", "无法访问该文件") }
        return try result.get()
    }
}

struct LocalinkFile {
    let url: URL
    var scope: LocalinkScopedFile? = nil
    var keepAlive: AnyObject? = nil
    var modified: Date? = nil

    func access<T>(_ work: (URL) throws -> T) throws -> T {
        try withExtendedLifetime(self) {
            if let scope { return try scope.coordinate(work) }
            return try work(url)
        }
    }
}

final class LocalinkIOSFiles {
    private let worker = DispatchQueue(label: "app.localink.files", qos: .userInitiated)
    private var photo: (id: String, file: LocalinkFile)?

    func access(_ locator: String, method: String, args: [String: Any], reply: @escaping PluginReply) {
        worker.async {
            do {
                if locator.hasPrefix("phasset://") {
                    let id = String(locator.dropFirst("phasset://".count))
                    if method == "readChunk", let photo = self.photo, photo.id == id {
                        self.answer(photo.file, method, args, reply)
                    } else {
                        let asset = try LocalinkPhotos.asset(id)
                        LocalinkPhotos.original(asset) { result in
                            self.worker.async {
                                switch result {
                                case .success(let file):
                                    self.photo = (id, file)
                                    self.answer(file, method, args, reply)
                                case .failure(let error):
                                    self.photo = nil
                                    reply(.failure(error))
                                }
                            }
                        }
                    }
                } else if locator.hasPrefix("bookmark://"),
                          let bytes = Data(base64Encoded: String(locator.dropFirst("bookmark://".count))) {
                    var stale = false
                    let url = try URL(resolvingBookmarkData: bytes, options: [.withoutUI], relativeTo: nil, bookmarkDataIsStale: &stale)
                    guard !stale else { throw PluginFailure("NotFound", "文件引用已失效，请重新选择") }
                    let scope = try LocalinkScopedFile(url)
                    self.answer(LocalinkFile(url: url, scope: scope), method, args, reply)
                } else {
                    reply(.failure(PluginFailure("Invalid", "不支持的文件引用")))
                }
            } catch { self.fail(error, reply) }
        }
    }

    private func answer(_ file: LocalinkFile, _ method: String, _ args: [String: Any], _ reply: @escaping PluginReply) {
        do {
            switch method {
            case "stat":
                let values = try file.access { try $0.resourceValues(forKeys: [.isRegularFileKey, .fileSizeKey, .contentModificationDateKey]) }
                guard values.isRegularFile == true, let size = values.fileSize else {
                    throw PluginFailure("NotFound", "文件已失效")
                }
                let mtime = file.modified ?? values.contentModificationDate
                reply(.success(["size": size, "mtimeNS": Int64((mtime?.timeIntervalSince1970 ?? 0) * 1_000_000_000)]))
            case "readChunk":
                guard let offset = args["offset"] as? Int64, offset >= 0,
                      let length = args["length"] as? Int, (0...4 * 1024 * 1024).contains(length) else {
                    throw PluginFailure("Invalid", "无效的读取范围")
                }
                let data = try file.access { url in
                    let handle = try FileHandle(forReadingFrom: url)
                    defer { try? handle.close() }
                    try handle.seek(toOffset: UInt64(offset))
                    return try handle.read(upToCount: length) ?? Data()
                }
                reply(.success(data.base64EncodedString()))
            case "openFile":
                DispatchQueue.main.async {
                    guard QLPreviewController.canPreview(file.url as NSURL) else {
                        reply(.failure(PluginFailure("Preview", "系统无法预览此文件")))
                        return
                    }
                    PluginHost.present(LocalinkFilePreview(file: file))
                    reply(.success(nil))
                }
            default: reply(.failure(PluginFailure("NoMethod", method)))
            }
        } catch { fail(error, reply) }
    }

    private func fail(_ error: Error, _ reply: PluginReply) {
        if let failure = error as? PluginFailure {
            reply(.failure(failure))
        } else {
            let missing = (error as NSError).domain == NSCocoaErrorDomain &&
                [NSFileNoSuchFileError, NSFileReadNoSuchFileError, NSFileReadNoPermissionError].contains((error as NSError).code)
            reply(.failure(PluginFailure(missing ? "NotFound" : "File", error.localizedDescription)))
        }
    }
}

private final class LocalinkFilePreview: QLPreviewController, QLPreviewControllerDataSource {
    private let file: LocalinkFile

    init(file: LocalinkFile) {
        self.file = file
        super.init(nibName: nil, bundle: nil)
        dataSource = self
    }

    required init?(coder: NSCoder) { return nil }

    func numberOfPreviewItems(in controller: QLPreviewController) -> Int { 1 }

    func previewController(_ controller: QLPreviewController, previewItemAt index: Int) -> QLPreviewItem {
        file.url as NSURL
    }
}
