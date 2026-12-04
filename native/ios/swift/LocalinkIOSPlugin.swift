import UIKit

final class LocalinkIOSPlugin: NSObject, MyGoPlugin {
    private let pickers = LocalinkPickers()
    private let files = LocalinkIOSFiles()
    private var backgroundTasks: [String: UIBackgroundTaskIdentifier] = [:]

    func call(_ method: String, _ args: [String: Any], _ reply: @escaping PluginReply) {
        switch method {
        case "pickMedia": pickers.pickMedia(reply)
        case "pickDocuments": pickers.pickDocuments(reply)
        case "stat", "readChunk", "openFile":
            guard let locator = args["locator"] as? String else {
                reply(.failure(PluginFailure("Invalid", "缺少文件引用")))
                return
            }
            files.access(locator, method: method, args: args, reply: reply)
        case "commitPhoto":
            guard let path = args["path"] as? String, let video = args["video"] as? Bool else {
                reply(.failure(PluginFailure("Invalid", "缺少相册文件路径")))
                return
            }
            LocalinkPhotos.commit(
                path: path, name: args["name"] as? String ?? "", mime: args["mime"] as? String ?? "",
                video: video, reply: reply
            )
        case "beginBackground":
            let id = UUID().uuidString
            let task = UIApplication.shared.beginBackgroundTask(withName: "Localink transfer") { [weak self] in
                self?.endBackground(id)
            }
            if task == .invalid {
                reply(.success(""))
            } else {
                backgroundTasks[id] = task
                reply(.success(id))
            }
        case "endBackground":
            if let id = args["id"] as? String { endBackground(id) }
            reply(.success(nil))
        case "shareQueueRoot":
            reply(.success(LocalinkShareManifest.queueRoot?.path ?? ""))
        case "paste": PluginHost.present(LocalinkPasteController(reply: reply))
        case "scanQR": LocalinkQRScanner.present(reply)
        default: reply(.failure(PluginFailure("NoMethod", method)))
        }
    }

    private func endBackground(_ id: String) {
        if let task = backgroundTasks.removeValue(forKey: id) {
            UIApplication.shared.endBackgroundTask(task)
        }
    }
}
