# Localink Windows 构建与测试

在仓库根目录打开 PowerShell。使用项目锁定的 `go tool mygo` 构建；`mygo.json` 的 `windows.icon` 指向多尺寸 ICO，EXE 和 NSIS 安装器共用该图标。

## 本机测试（默认）

“打包”和“打包我测试下”默认只生成可直接运行的程序和必需资源，跳过 NSIS 安装器。

```powershell
$env:CGO_ENABLED='0'
go tool mygo build -skip-installer -platform windows/amd64 -o build/dev
```

直接运行 `build/dev/windows-amd64/Localink.exe`。移动或分享时，请保留同目录的 `Sqlitecore.dll`。

单纯测试打包只核对构建结果和产物。局部修改只运行直接相关的测试，纯样式调整可直接检查界面。提交应用代码或 Go 测试前、改动共享核心逻辑时，缺少覆盖再跑一次 `go test ./internal/...`。升级依赖时用 `go test ./...`。已有结果仍适用时直接复用。

## 安装包

仅在明确要求安装包、验证安装流程或正式发布时运行以下命令。

```powershell
$env:CGO_ENABLED='0'
go tool mygo build -platform windows/amd64 -o build/installer
```

打开 `build/installer/windows-amd64/localink-setup-0.1.0-amd64.exe` 安装到当前用户，安装后从开始菜单或安装时创建的桌面快捷方式启动。安装器由 MyGo 使用 NSIS 构建，支持从 Windows 设置卸载。构建机缺少 NSIS 时，MyGo 会在首次构建时下载。

启动安装器时，会自动关闭已注册安装目录中正在运行的 Localink，包括最小化到托盘的实例。这个操作发生在选择安装目录之前，即使随后取消安装，应用也已退出。若之后选择另一个目录，该目录中的运行实例由 MyGo 安装器在覆盖文件前检查和关闭。

同目录的 `Localink.exe` 也可直接双击运行，需与 `Sqlitecore.dll` 放在同一目录。版本升级后，以构建日志中的实际文件名为准。

## Windows 图标

[多尺寸 ICO](../assets/brand/windows/localink-app-icon.ico) 为 EXE 和 NSIS 提供相同的 13 档图标。16、20、24 px 使用[各自的 SVG](../assets/brand/windows/)，30–48 px 使用 32 px 设计，64 px 及以上使用[主图标](../assets/brand/localink-app-icon.svg)。每档直接从矢量文件渲染。该文件由 `uv run scripts/generate-windows-icon.py` 生成（通过 uv 加载 resvg-py），修改 SVG 后重新运行并提交 ICO。升级 MyGo 时需复核 CLI 对 `windows.icon` 的处理和 EXE 图标资源。
