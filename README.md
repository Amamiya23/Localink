# Localink

Localink 是一款局域网文件与剪贴板共享工具。手机和电脑连接到同一局域网后，可以通过扫码或输入配对码建立连接，直接互传文字、图片和文件。

项目基于 Go 和 [MyGo](https://github.com/egoist/mygo) 开发，目前仍在早期开发阶段。

## 检查更新

支持应用内更新的桌面版默认通过 GitHub 检查新版本。在「设置 → 关于」中可以关闭自动检查或手动检查。发现新版本时，将鼠标悬停在侧边栏 Localink 右侧的「更新」上查看说明，点击后下载并验证签名，完成后点击「重启」。离线时仍可在局域网内传输。

Android ARM64 版启动和回到前台时默认通过 GitHub 检查更新，自动检查间隔至少一小时。可在「设置 → 关于」关闭自动检查或手动检查。发现新版本后，点版本行查看更新说明，选择「下载 APK」，下载完成后打开文件并按系统提示安装。

Windows、macOS、Linux 和 Android 的 GitHub Actions 构建与发布步骤见[发版指南](RELEASING.md)。

## Windows 本地构建

安装 Go 1.27.3 和 [uv](https://docs.astral.sh/uv/)，在项目根目录打开 PowerShell，运行以下命令。

```powershell
$env:CGO_ENABLED = '0'
uv run scripts/build-windows.py -skip-installer -platform windows/amd64 -o build/dev
.\build\dev\windows-amd64\Localink.exe
```

首次构建需要联网下载依赖。分享构建产物时，请保留可执行文件同目录下的资源文件。
