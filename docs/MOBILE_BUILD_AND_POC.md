# Localink 移动端构建与真机验收

Go 模块固定 MyGo v1.0.0-beta.13。各平台的 `mygo-plugin.json` 位于 Go 依赖包目录，MyGo 从目标平台的 Go 依赖图发现插件。Kotlin 位于 `dev.mygo`，Swift 编入 MyGo 宿主。Go 调用 `mygo.Native(id).Call(ctx, method, args, reply)`，参数与结果使用 JSON。文件传输单次原生读取上限为 4 MiB，适配器把实际跨桥请求限制为 256 KiB，以控制 Base64 和 JNI/Swift 字符串所需的额外内存。快速指纹复用 Go 核心的 BLAKE3 算法。

## Android

安装 Android Studio、JDK 21、Android SDK Platform 36、Build Tools 和 NDK 28.2.13676358。用设备授权 USB 调试。以下命令从仓库根目录运行。

```sh
go install github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.13
mygo doctor
mygo build -platform android
adb devices -l
adb install -r dist/android/localink-0.1.0.apk
```

APK 的实际路径以 MyGo 输出为准。若安装时报签名不一致，使用同一签名重新构建，或在可丢弃数据的测试机上卸载旧包。包名为 `app.localink.desktop`，最低 API 29，以使用 MediaStore 的 pending 写入。Android 13 及具备 Photo Picker 系统扩展的设备使用系统 Photo Picker，较早系统使用 SAF 选择图片和视频。提供器授予持久读权限时直接保留 `content://` 引用。只有临时读权限时，发送会将文件复制到应用管理的暂存目录。SAF 持久引用受 400 条历史安全线治理。

Windows 上构建并覆盖安装 Android APK 的常见坑与一步到位流程：

1. **JDK 版本**：Gradle 需要 JDK 17+。若系统默认 `JAVA_HOME` 为 JDK 11，先在当前 PowerShell 会话切换为 Android Studio 内置的 JBR（OpenJDK 21）：`$env:JAVA_HOME = 'C:\Program Files\Android\Android Studio\jbr'` 并把 `"$env:JAVA_HOME\bin"` 放到 `PATH` 最前。
2. **SQLite CMake 路径转义**：MyGo v1.0.0-beta.13 在 Windows 下构建 SQLite 插件时可能报 `Invalid character escape`，用临时 Go workspace 复制模块并将 `build.gradle.kts` 里的路径替换为正斜杠。
3. **避免覆盖安装报签名冲突**：MyGo 默认构建可能生成临时 debug 密钥，覆盖手机已有安装时触发 `INSTALL_FAILED_UPDATE_INCOMPATIBLE`。若需保留手机上的配对与聊天数据，构建完成后用 `apksigner` 按本机 `~/.android/debug.keystore`（alias `androiddebugkey`，密码 `android`）重签再执行 `adb install -r`。
4. **多设备 / 离线条目**：`adb devices -l` 若同时出现 `offline` 记录与在线无线调试设备，必须传 `-s <serial>` 指定目标设备。

以下命令从仓库根目录运行，输出到 `build/dev-android/android/localink-0.1.0.apk` 并重签后覆盖安装：

```powershell
$env:CGO_ENABLED = '0'
$studioJbr = 'C:\Program Files\Android\Android Studio\jbr'
if (Test-Path $studioJbr) {
    $env:JAVA_HOME = $studioJbr
    $env:PATH = "$env:JAVA_HOME\bin;$env:PATH"
}
$repo = (Get-Location).Path
$tempRoot = [IO.Path]::GetFullPath([IO.Path]::GetTempPath())
$tempWork = Join-Path $tempRoot ('localink-mygo-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $tempWork | Out-Null
$previousGoWork = $env:GOWORK
try {
    $copy = Join-Path $tempWork 'mygo'
    Copy-Item -LiteralPath (Join-Path (go env GOMODCACHE) 'github.com/egoist/mygo@v1.0.0-beta.13') -Destination $copy -Recurse
    $gradle = Join-Path $copy 'plugins/sqlite/internal/sqlitecore/kotlin/build.gradle.kts'
    (Get-Item -LiteralPath $gradle).IsReadOnly = $false
    $path = 'layout.buildDirectory.dir("sqlite").get().asFile.path'
    [IO.File]::WriteAllText($gradle, [IO.File]::ReadAllText($gradle).Replace($path, ($path + ".replace('\\','/')")))
    Push-Location -LiteralPath $tempWork
    try {
        go work init $repo $copy
        if ($LASTEXITCODE -ne 0) { throw 'go work init failed' }
    } finally { Pop-Location }
    $env:GOWORK = Join-Path $tempWork 'go.work'
    go run github.com/egoist/mygo/cmd/mygo build -platform android -o build/dev-android
    if ($LASTEXITCODE -ne 0) { throw 'Android build failed' }
} finally {
    $env:GOWORK = $previousGoWork
    $resolved = (Resolve-Path -LiteralPath $tempWork).Path
    if ([IO.Path]::GetDirectoryName($resolved) -eq $tempRoot.TrimEnd('\') -and
        [IO.Path]::GetFileName($resolved) -match '^localink-mygo-[0-9a-f]{32}$') {
        Remove-Item -LiteralPath $resolved -Recurse -Force
    }
}

$apk = 'build/dev-android/android/localink-0.1.0.apk'
$keystore = Join-Path $env:USERPROFILE '.android\debug.keystore'
$apksigner = Get-ChildItem -Recurse -ErrorAction SilentlyContinue "$env:LOCALAPPDATA\Android\Sdk\build-tools\*\apksigner.bat" | Sort-Object FullName -Descending | Select-Object -First 1
if ($apksigner -and (Test-Path $keystore)) {
    & $apksigner.FullName sign --ks $keystore --ks-pass pass:android --key-pass pass:android --ks-key-alias androiddebugkey $apk
    if ($LASTEXITCODE -ne 0) { throw 'apksigner failed' }
}
# 若存在多条设备或 offline 记录，将 <serial> 替换为 `adb devices -l` 中状态为 device 的设备 ID
# adb -s <serial> install -r $apk
```

在 Android 13 及以上的设置中允许 Localink 发通知，再观察前台服务进度。切到后台之前启动传输。Android 15 及以上对 `dataSync` 服务有平台时限。

### PoC-3 检查项

- 桌面与真机在同一 Wi‑Fi，完成 mDNS/UDP 发现与二维码互信。将真机切到后台，切换 Wi‑Fi 后回前台，验证候选 IP、发现探测、断线重连和待送达消息。分别覆盖普通模式，以及允许和关闭可信探测的隐身模式。
- 关闭已配对的两端，改变一端的内网地址或监听端口后重新打开两端。确认原会话恢复在线，无需重新配对，双向文本均显示已送达。
- 使用双方都支持 `MSG_SEQ_CONFLICT` 的测试版本。保留手机身份并恢复较早的测试会话数据库，再向仍保留完整记录的桌面发送消息。确认碰到已使用序号的待发消息能自动送达，桌面旧消息仍可查看。
- 用 Android 相机扫描 Windows「添加设备」里的二维码，覆盖 125% 和 150% 显示缩放、浅色和深色主题。检查点击取景画面能对焦，扫描普通网址二维码会提示改扫 Localink 配对码，扫描有效配对码后相机关闭并开始配对。
- 准备至少 1 GiB 的本地视频和一个同级别的 SAF 文件。分别通过相册和文件选择器发给桌面端。重启 Localink 后从原卡片发送或重新拉取，核对持久授权。用相同字节的文件核对原生读取与桌面 BLAKE3。删除或替换源文件后核对失效与 `409 MODIFIED` 分支。
- 在建卡完成并空闲后采样基线。从桌面开始拉取起，每秒采样 Android 进程一次，并同时观察 Android Studio Native Allocations 或 Perfetto。分别记录开始传输前 PSS、传输期间 PSS 峰值和两者差值。`< 32 MiB` 为验收条件，包含 Go、JNI/Kotlin 和 Android 进程内分配。示例采样命令见下方。
- 收到图片和视频时检查 `Pictures/Localink` 与 `Movies/Localink`。校验前相册无可见条目，完成后仅有一份媒体；取消传输或构造错误校验时检查 pending 条目被删除。
- 从相册、浏览器和文件应用分别发送单项和多项，覆盖主 App 冷启动、前台和后台。测试临时授权的来源是否可正常暂存并发送，随后检查 24 小时清理。切到后台检查进度通知，完成与失败后检查服务退出。
- 从照片选择器和系统分享发送带 EXIF 旋转的照片，在双端会话检查宽高、缩略图和灯箱。Android 灯箱从本机原图解码（长边最多 4096 px），原图仍需拉取时显示「缩略图」和拉取入口。用云盘或第三方 SAF 分享管道文件，核对桌面接收内容，再验证 Android 本地下载文件能由系统应用打开。
- 在浅色和深色主题下检查会话背景延伸至状态栏，横图、竖图和长图均按比例完整显示，图片与后续文本卡片之间留有间距。打开灯箱，覆盖横竖屏和系统返回键，检查文件名、复制、关闭及翻页按钮都在系统安全区内。

```sh
# 开始拉取前记录基线，再运行循环采样直至传输结束
adb shell dumpsys meminfo app.localink.desktop | grep -E 'TOTAL PSS|TOTAL RSS'
while true; do
  date +%T
  adb shell dumpsys meminfo app.localink.desktop | grep -E 'TOTAL PSS|TOTAL RSS'
  sleep 1
done
```

用同一指标和采样方式计算基线与峰值。PSS 输出使用 KiB，32 MiB 等于 32768 KiB。

## iOS

需要能运行 MyGo iOS 构建的 macOS、完整 Xcode、已配对的 iPhone，并在设备开启开发者模式。App Bundle ID 为 `app.localink.desktop`，扩展为 `app.localink.desktop.share`。在同一 Apple 团队下创建两个显式 App ID，为两者启用 `group.app.localink.desktop` App Group，并安装相应开发 provisioning profile 与证书。验证共享凭证时，还要在两份 profile 中启用同一 Keychain Access Group，名称为 `<AppIdentifierPrefix>.app.localink.shared`。App Identifier Prefix 以签名 profile 为准。

在本地的 `mygo.json` 的 `ios` 节填入 `team` 和 `"distribution": "development"`。需要指定 profile 时分别填入 `ios.provisioningProfile` 与对应 `ios.extensions[].provisioningProfile`。MyGo 对设备构建使用 provisioning profile 的 entitlement。项目预留扩展路径来自 `ios.extensions[].path`。

```sh
go install github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.13
mygo doctor
xcodebuild -project native/ios/ShareExtension/LocalinkShare.xcodeproj \
  -scheme LocalinkShare -configuration Release -sdk iphoneos \
  -derivedDataPath "$PWD/build/ios" CODE_SIGNING_ALLOWED=NO build
mygo build -platform ios
unzip -q dist/ios-arm64/localink-0.1.0.ipa -d build/ios/install
xcrun devicectl list devices
xcrun devicectl device install app --device <UDID> build/ios/install/Payload/Localink.app
```

查看 MyGo 输出，若 IPA 或 .app 的产物名不同，调整解包和安装的路径。MyGo 将扩展复制到 `PlugIns/LocalinkShare.appex` 并先签扩展再签宿主。发布新版本时同时更新宿主配置和扩展 Target 的版本号。扩展的独立构建细节见 [Share Extension README](../native/ios/ShareExtension/README.md)。

### PoC-4 检查项

- 对解包后的宿主和扩展分别运行 `codesign -d --entitlements :- <bundle>`，确认 App Group 与 Keychain Access Group 一致。用 `otool -L <appex>/LocalinkShare` 检查本地扩展可执行文件只链接系统框架及 Swift 运行时。
- 首次启动验证局域网提示文案和 `_localink._tcp` 发现，拒绝权限后从系统设置重新打开并复测。扫码，验证摄像头拒绝时的错误；重复主 App 前后台切换，检查传输后台任务结束。
- 通过 Photos 选图片与视频，确认只记 `phasset://` 并能读取原件。覆盖普通照片、已编辑照片、iCloud 原件、慢动作视频和系统相册删除。UTF‑8 名称、不同位移和末尾短读要与源字节一致。只有 PhotoKit 提供可定位文件 URL 的资源支持随机读取；需验证目标设备及相册类型的覆盖率。
- 通过文件 App 从本机、iCloud Drive 和第三方文件提供器选文档。核对 `bookmark://` 重启可用、授权失效的提示与系统 Quick Look 预览。
- 接收图片和视频后检查相册与应用临时目录。成功发布后应拿到 `PHAsset` 引用，Go 随即删除已校验的 `.part`。对受限相册授权分别检查新写项目能否从本机卡片打开。
- 在移动端输入栏点「粘贴」，检查 `UIPasteControl` 的显式操作和系统授权行为。目前原生控件显示在独立系统 sheet，内联叠放需在真机验证。复测 iPad、文本和 URL 进入草稿，图片和文件确认后才发送，多选可移除，取消保留原草稿。另测快捷面板「粘贴发送」仍可直接发送。
- 从 Safari 分享链接，从 Photos 分享单个小媒体，从 Files 分享单个超过 20 MiB 的文件和多个文件。确认小媒体最多暂存 20 MiB，大文件与多文件只生成书签引用。若 provider 只提供临时副本，应明确提示用户到主 App 选择源文件。关闭扩展后手动打开 Localink，覆盖主 App 已运行与冷启动两种情况，确认有效清单只消费一次、SHA‑256 不匹配被拒绝、过期暂存被清理。
- 使用 Instruments 分别测量扩展进程分享文本、20 MiB 媒体和大文件批量引用的峰值。120 MiB 是规格红线，测试应记录与红线的余量。桌面直发、共享 Ed25519 TLS 身份、跨进程书签授权及 3–5 秒送达仍待验收。

### 已知平台与协议边界

- 当前 Share Extension 交付 App Group 暂存与引用交接。现有桌面协议通过 WSS 同步 Go 消息，媒体走接收端拉取；扩展缺少能完成此流程的独立会话、可拉取媒体的服务器和经验证的 Keychain `SecIdentity`。扩展附带 TLS 1.3/SPKI 校验客户端，在线桌面直发尚未接入，扩展文案仅报告成功写入队列。
- iOS Share Extension 无受支持的 API 可直接启动宿主 App。关闭扩展后由用户打开 Localink。宿主自身仍接受 `localink://share-handoff`，并在启动和恢复时消费队列。
- 真机 PoC-3 与 PoC-4 是独立验收项。桌面 Go 校验和 Android APK 构建无法验证真机内存、iOS 签名、系统权限提示或第三方文件提供器行为。
