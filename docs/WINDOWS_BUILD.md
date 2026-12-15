# Localink Windows 安装包

在仓库根目录运行以下命令。发布构建使用与 Go 模块一致的 MyGo 版本。

```powershell
go install github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.13
& (Join-Path (go env GOPATH) 'bin/mygo.exe') build -platform windows/amd64
```

打开 `dist/windows-amd64/localink-setup-0.1.0-amd64.exe` 安装到当前用户，安装后从开始菜单或安装时创建的桌面快捷方式启动。安装器由 MyGo 使用 NSIS 构建，支持从 Windows 设置卸载。构建机缺少 NSIS 时，MyGo 会在首次构建时下载。

启动安装器时，会自动关闭已注册安装目录中正在运行的 Localink，包括最小化到托盘的实例。这个操作发生在选择安装目录之前，即使随后取消安装，应用也已退出。若之后选择另一个目录，该目录中的运行实例由 MyGo 安装器在覆盖文件前检查和关闭。

同目录的 `Localink.exe` 也可直接双击运行，需与 `Sqlitecore.dll` 放在同一目录。MyGo 发布构建会将 `mygo.json` 中的应用图标和版本信息写入 EXE，并使用 Windows GUI 子系统启动。版本升级后，以构建日志中的实际文件名为准。
