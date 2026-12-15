# Localink

Localink 是一款局域网文件与剪贴板共享工具。手机和电脑连接到同一局域网后，可以通过扫码或输入配对码建立连接，直接互传文字、图片和文件。

项目基于 Go 和 [MyGo](https://github.com/egoist/mygo) 开发，目前仍在早期开发阶段。

## Windows 本地构建

安装 Go 1.27.3，在项目根目录打开 PowerShell，运行以下命令。

```powershell
$env:CGO_ENABLED = '0'
go tool mygo build -skip-installer -platform windows/amd64 -o build/dev
.\build\dev\windows-amd64\Localink.exe
```

首次构建需要联网下载依赖。分享构建产物时，请保留可执行文件同目录下的资源文件。
