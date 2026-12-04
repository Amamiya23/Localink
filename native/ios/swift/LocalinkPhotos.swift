import AVFoundation
import Photos
import UniformTypeIdentifiers

enum LocalinkPhotos {
    static func asset(_ id: String) throws -> PHAsset {
        guard let asset = PHAsset.fetchAssets(withLocalIdentifiers: [id], options: nil).firstObject else {
            throw PluginFailure("NotFound", "相册项目已删除或不可访问")
        }
        return asset
    }

    static func reference(_ id: String) throws -> [String: Any] {
        let asset = try asset(id)
        let resources = PHAssetResource.assetResources(for: asset)
        let primary: PHAssetResourceType = asset.mediaType == .video ? .video : .photo
        guard let resource = resources.first(where: { $0.type == primary }) ?? resources.first else {
            throw PluginFailure("NotFound", "相册项目没有媒体资源")
        }
        let mime = UTType(resource.uniformTypeIdentifier)?.preferredMIMEType ?? "application/octet-stream"
        return [
            "locator": "phasset://" + asset.localIdentifier,
            "name": resource.originalFilename, "mime": mime,
            "width": asset.pixelWidth, "height": asset.pixelHeight
        ]
    }

    static func original(_ asset: PHAsset, completion: @escaping (Result<LocalinkFile, PluginFailure>) -> Void) {
        if asset.mediaType == .video {
            let options = PHVideoRequestOptions()
            options.version = .original
            options.isNetworkAccessAllowed = true
            PHImageManager.default().requestAVAsset(forVideo: asset, options: options) { video, _, info in
                guard let video = video as? AVURLAsset, video.url.isFileURL else {
                    let error = info?[PHImageErrorKey] as? Error
                    completion(.failure(PluginFailure("PhotosResource", error?.localizedDescription ?? "相册未提供可定位的视频原件")))
                    return
                }
                completion(.success(LocalinkFile(url: video.url, keepAlive: video, modified: asset.modificationDate)))
            }
        } else {
            let options = PHContentEditingInputRequestOptions()
            options.isNetworkAccessAllowed = true
            options.canHandleAdjustmentData = { _ in true }
            asset.requestContentEditingInput(with: options) { input, _ in
                guard let input, let url = input.fullSizeImageURL else {
                    completion(.failure(PluginFailure("PhotosResource", "相册未提供可定位的图片原件")))
                    return
                }
                completion(.success(LocalinkFile(url: url, keepAlive: input, modified: asset.modificationDate)))
            }
        }
    }

    static func commit(path: String, name: String, mime: String, video: Bool, reply: @escaping PluginReply) {
        PHPhotoLibrary.requestAuthorization(for: .addOnly) { status in
            guard status == .authorized || status == .limited else {
                reply(.failure(PluginFailure("PhotosPermission", "需要相册写入权限")))
                return
            }
            var identifier: String?
            PHPhotoLibrary.shared().performChanges {
                let request = PHAssetCreationRequest.forAsset()
                let resource = PHAssetResourceCreationOptions()
                if !name.isEmpty { resource.originalFilename = name }
                resource.uniformTypeIdentifier = UTType(mimeType: mime)?.identifier
                request.addResource(with: video ? .video : .photo, fileURL: URL(fileURLWithPath: path), options: resource)
                identifier = request.placeholderForCreatedAsset?.localIdentifier
            } completionHandler: { success, error in
                guard success, let identifier else {
                    reply(.failure(PluginFailure("PhotosWrite", error?.localizedDescription ?? "无法写入相册")))
                    return
                }
                reply(.success("phasset://" + identifier))
            }
        }
    }
}
