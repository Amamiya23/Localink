import Photos
import PhotosUI
import UIKit
import UniformTypeIdentifiers

final class LocalinkPickers: NSObject, PHPickerViewControllerDelegate, UIDocumentPickerDelegate {
    private var reply: PluginReply?

    func pickMedia(_ reply: @escaping PluginReply) {
        guard self.reply == nil else {
            reply(.failure(PluginFailure("Busy", "文件选择器已打开")))
            return
        }
        PHPhotoLibrary.requestAuthorization(for: .readWrite) { [weak self] status in
            DispatchQueue.main.async {
                guard let self else { return }
                guard status == .authorized || status == .limited else {
                    reply(.failure(PluginFailure("PhotosPermission", "需要相册读取权限")))
                    return
                }
                guard self.reply == nil else {
                    reply(.failure(PluginFailure("Busy", "文件选择器已打开")))
                    return
                }
                self.reply = reply
                var configuration = PHPickerConfiguration(photoLibrary: .shared())
                configuration.filter = .any(of: [.images, .videos])
                configuration.selectionLimit = 0
                configuration.preferredAssetRepresentationMode = .current
                let picker = PHPickerViewController(configuration: configuration)
                picker.delegate = self
                picker.isModalInPresentation = true
                PluginHost.present(picker)
            }
        }
    }

    func picker(_ picker: PHPickerViewController, didFinishPicking results: [PHPickerResult]) {
        picker.dismiss(animated: true)
        complete {
            try results.map { result in
                guard let id = result.assetIdentifier else {
                    throw PluginFailure("PhotosPermission", "无法访问所选相册项目")
                }
                return try LocalinkPhotos.reference(id)
            }
        }
    }

    func pickDocuments(_ reply: @escaping PluginReply) {
        guard self.reply == nil else {
            reply(.failure(PluginFailure("Busy", "文件选择器已打开")))
            return
        }
        self.reply = reply
        let picker = UIDocumentPickerViewController(forOpeningContentTypes: [.item], asCopy: false)
        picker.allowsMultipleSelection = true
        picker.delegate = self
        picker.isModalInPresentation = true
        PluginHost.present(picker)
    }

    func documentPicker(_ controller: UIDocumentPickerViewController, didPickDocumentsAt urls: [URL]) {
        complete {
            try urls.map { url in
                let access = try LocalinkScopedFile(url)
                let locator = try access.coordinate { try LocalinkShareManifest.bookmark(for: $0) }
                let mime = UTType(filenameExtension: url.pathExtension)?.preferredMIMEType ?? "application/octet-stream"
                return ["locator": locator, "name": url.lastPathComponent, "mime": mime]
            }
        }
    }

    func documentPickerWasCancelled(_ controller: UIDocumentPickerViewController) {
        complete { [] }
    }

    private func complete(_ refs: @escaping () throws -> [[String: Any]]) {
        guard let callback = reply else { return }
        reply = nil
        DispatchQueue.global(qos: .userInitiated).async {
            do { callback(.success(try refs())) }
            catch let failure as PluginFailure { callback(.failure(failure)) }
            catch { callback(.failure(PluginFailure("Picker", error.localizedDescription))) }
        }
    }
}
