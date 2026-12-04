# Localink Share Extension

`LocalinkShare.xcodeproj` 构建独立 Swift 扩展。它只编译本目录中的三个 Swift 源文件与和宿主共享的 `../ShareQueueFormat.swift`。工程使用 `APPLICATION_EXTENSION_API_ONLY=YES`。

从仓库根目录构建供 MyGo 重签的设备产物。

```sh
xcodebuild -project native/ios/ShareExtension/LocalinkShare.xcodeproj \
  -scheme LocalinkShare -configuration Release -sdk iphoneos \
  -derivedDataPath "$PWD/build/ios" CODE_SIGNING_ALLOWED=NO build
```

MyGo 从 `build/ios/Build/Products/Release-iphoneos/LocalinkShare.appex` 读取产物。宿主与扩展需要同一 App Group，并使用各自的 provisioning profile。完整签名与设备检查见 [移动端构建指南](../../../docs/MOBILE_BUILD_AND_POC.md)。

扩展将一条分享写入 App Group 的 `ShareQueue/<UUID>/pending.json`。v1 清单包含 `version`、`text` 和 `files`。单个不超过 20 MiB 的媒体以 64 KiB 分块写入，带长度和 SHA‑256。更大的媒体或多文件分享由文件提供器提供原位 URL 时保存 `bookmark://` 引用。临时授权无法持久化时，扩展提示改用 Localink 文件选择器。清单最后原子发布，Go 消费有效条目并清理 24 小时过期数据。

`SPKIPinningClient.swift` 包含独立 TLS 1.3 客户端，按可信端点的 SHA‑256 SPKI 验证服务端证书，并从指定 Keychain Access Group 取客户端 `SecIdentity`。当前桌面协议与凭证尚未提供完整的扩展直发通路，分享统一进入交接队列。扩展结束后打开 Localink 即可查看待发内容。
