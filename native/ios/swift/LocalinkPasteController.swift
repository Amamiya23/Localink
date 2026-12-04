import UIKit
import UniformTypeIdentifiers

final class LocalinkPasteController: UIViewController {
    private let reply: PluginReply
    private var finished = false

    init(reply: @escaping PluginReply) {
        self.reply = reply
        super.init(nibName: nil, bundle: nil)
        isModalInPresentation = true
        pasteConfiguration = UIPasteConfiguration(acceptableTypeIdentifiers: [
            UTType.plainText.identifier, UTType.url.identifier, UTType.fileURL.identifier, UTType.image.identifier
        ])
    }

    required init?(coder: NSCoder) { return nil }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = .systemBackground
        var configuration = UIPasteControl.Configuration()
        configuration.displayMode = .iconAndLabel
        let paste = UIPasteControl(configuration: configuration)
        paste.target = self
        let cancel = UIButton(type: .system, primaryAction: UIAction(title: "取消") { [weak self] _ in
            self?.finish(.failure(PluginFailure("Cancelled")))
        })
        let controls = UIStackView(arrangedSubviews: [paste, cancel])
        controls.axis = .vertical
        controls.spacing = 16
        controls.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(controls)
        NSLayoutConstraint.activate([
            controls.centerXAnchor.constraint(equalTo: view.centerXAnchor),
            controls.centerYAnchor.constraint(equalTo: view.centerYAnchor),
            paste.widthAnchor.constraint(greaterThanOrEqualToConstant: 136),
            paste.heightAnchor.constraint(greaterThanOrEqualToConstant: 44)
        ])
        sheetPresentationController?.detents = [.medium()]
    }

    override func paste(itemProviders: [NSItemProvider]) {
        if let provider = itemProviders.first(where: { $0.hasItemConformingToTypeIdentifier(UTType.fileURL.identifier) }) {
            _ = provider.loadObject(ofClass: NSURL.self) { [weak self] value, error in
                let result = Result<Any?, Error> {
                    if let error { throw error }
                    guard let value = value as? NSURL, value.isFileURL else {
                        throw PluginFailure("Paste", "剪贴板没有可读取的文件")
                    }
                    let url = value as URL
                    let access = try LocalinkScopedFile(url)
                    let locator = try access.coordinate { try LocalinkShareManifest.bookmark(for: $0) }
                    return ["files": [["locator": locator, "name": url.lastPathComponent]]]
                }
                DispatchQueue.main.async { self?.finish(result.mapError(Self.failure)) }
            }
        } else if let provider = itemProviders.first(where: { $0.hasItemConformingToTypeIdentifier(UTType.image.identifier) }),
                  let identifier = provider.registeredTypeIdentifiers.first(where: { UTType($0)?.conforms(to: .image) == true }) {
            _ = provider.loadFileRepresentation(forTypeIdentifier: identifier) { [weak self] url, error in
                let result = Result<Any?, Error> {
                    if let error { throw error }
                    guard let url else { throw PluginFailure("Paste", "剪贴板没有可读取的图片") }
                    return ["files": [try Self.copyImage(url, type: UTType(identifier))]]
                }
                DispatchQueue.main.async { self?.finish(result.mapError(Self.failure)) }
            }
        } else if let provider = itemProviders.first(where: { $0.canLoadObject(ofClass: NSString.self) }) {
            _ = provider.loadObject(ofClass: NSString.self) { [weak self] value, error in
                DispatchQueue.main.async {
                    self?.pasteFinished(text: (value as? NSString).map { $0 as String }, error: error)
                }
            }
        } else if let provider = itemProviders.first(where: { $0.canLoadObject(ofClass: NSURL.self) }) {
            _ = provider.loadObject(ofClass: NSURL.self) { [weak self] value, error in
                DispatchQueue.main.async {
                    self?.pasteFinished(text: (value as? NSURL)?.absoluteString, error: error)
                }
            }
        } else {
            finish(.failure(PluginFailure("Paste", "剪贴板没有可发送的内容")))
        }
    }

    private static func copyImage(_ url: URL, type: UTType?) throws -> [String: Any] {
        let values = try url.resourceValues(forKeys: [.isRegularFileKey, .fileSizeKey])
        guard values.isRegularFile == true, let size = values.fileSize, Int64(size) <= LocalinkShareManifest.maxStagedBytes else {
            throw PluginFailure("Paste", "请通过相册选择此图片")
        }
        let manager = FileManager.default
        let root = manager.temporaryDirectory.appendingPathComponent("localink-paste", isDirectory: true)
        let cutoff = Date().addingTimeInterval(-LocalinkShareManifest.ttl)
        for entry in (try? manager.contentsOfDirectory(at: root, includingPropertiesForKeys: [.contentModificationDateKey])) ?? [] {
            if let modified = try? entry.resourceValues(forKeys: [.contentModificationDateKey]).contentModificationDate,
               modified < cutoff {
                try? manager.removeItem(at: entry)
            }
        }
        let folder = root.appendingPathComponent(UUID().uuidString, isDirectory: true)
        try manager.createDirectory(at: folder, withIntermediateDirectories: true)
        let name = "clipboard." + (type?.preferredFilenameExtension ?? "image")
        let destination = folder.appendingPathComponent(name)
        try manager.copyItem(at: url, to: destination)
        return ["locator": destination.path, "name": name, "mime": type?.preferredMIMEType ?? "application/octet-stream", "temporary": true]
    }

    private static func failure(_ error: Error) -> PluginFailure {
        (error as? PluginFailure) ?? PluginFailure("Paste", error.localizedDescription)
    }

    private func pasteFinished(text: String?, error: Error?) {
        if let error {
            finish(.failure(PluginFailure("Paste", error.localizedDescription)))
        } else {
            finish(.success(["text": text ?? ""]))
        }
    }

    private func finish(_ result: Result<Any?, PluginFailure>) {
        guard !finished else { return }
        finished = true
        dismiss(animated: true)
        reply(result)
    }
}
