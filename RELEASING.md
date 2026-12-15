# Localink 桌面版与 Android 发布

Windows、macOS、Linux 各构建 amd64 和 arm64 两个版本，Android 构建压缩原生库的 ARM64 APK。[手动构建](.github/workflows/manual-build.yml) 和[标签发布](.github/workflows/release.yml) 复用[同一个打包流程](.github/workflows/build.yml)。移动端本地测试另见[移动端构建指南](docs/MOBILE_BUILD_AND_POC.md)。

## 首次配置

在 Amamiya23/Localink 的 Settings → Secrets and variables → Actions 中新建仓库密钥 `MYGO_UPDATER_PRIVATE_KEY`，值为与 [mygo.json](mygo.json) 公钥配对的完整私钥内容。维护者本机私钥位于 `~/.localink/mygo-update.key`。请在仓库外妥善备份，后续版本沿用同一密钥。不要将私钥写入仓库或日志。

更新签名用于校验应用内更新包。macOS 安装包采用 MyGo 默认的临时签名，未使用 Developer ID 或 Apple 公证。首次启动可能需要在系统设置中允许打开。

Android 另需两个 Actions Secrets。将长期使用的 PKCS#12 签名库以单行 Base64 编码存入 `ANDROID_KEYSTORE_BASE64`，将密码存入 `ANDROID_KEYSTORE_PASSWORD`。密钥别名为 `localink`，库和密钥共用密码。首次生成可用以下命令，在仓库外备份签名库与密码。已有发布密钥时沿用原证书。

```powershell
keytool -genkeypair -storetype PKCS12 -keystore "$HOME/.localink/android-release.p12" -alias localink -keyalg RSA -keysize 3072 -validity 10000 -dname "CN=Localink"
```

本地调试签名与线上证书不同，无法直接互相覆盖安装。Android ARM64 客户端通过 GitHub API 的 `releases/latest` 比较版本，查找与标签匹配的 `localink-<version>-android-arm64.apk`。发布后在「设置 → 关于」检查新版说明、下载链接与同签名覆盖安装。系统负责确认安装，桌面更新清单不用于 Android。

## 在线试构建

在 GitHub Actions 选择 **Manual release build → Run workflow**，选择待验证的可信分支。任务并行构建四个平台，产物保留 7 天，不创建 Release。解压桌面端的 Artifact，核对安装包、更新归档、两个对应的 `update-<系统>-<架构>.json` 和 `SHA256SUMS`。解压 `release-Android` 核对 APK 和独立的 `.apk.sha256`。手动构建也需要签名密钥。

## 准备版本

1. 检查 `git status --short --branch`。确认工作已提交、位于 main 后，执行 `git pull --rebase origin main`。按 `git log <上个正式标签>..HEAD` 核对变化与外部贡献，首版查完整历史。运行 `go test ./internal/...`，已有相同输入的通过记录可复用。
2. 更新 mygo.json 的 `version`，在 [CHANGELOG.md](CHANGELOG.md) 顶部添加匹配的小节。标题为 `## 0.1.0` 这样的纯版本号，空一行后写 3–5 条 `- ` 开头的中文短句，每条尽量 15–30 字。只写用户能感知的变化，合并零碎修复，单列移除的功能。省略内部组件、协议细节、纯重构和测试。例如写“安卓端阅读更新说明时，下载按钮始终可见”，省去控件名称和布局实现。
3. 如有外部贡献，在正文后空一行写 `> 感谢 [@user](https://github.com/user) 对本版本的贡献（PR #123）。`。保留 `### 下载指南` 下的 Android APK 链接、桌面下载表格与 Linux 安装提示，更新本节所有链接的标签和文件名。GitHub 显示完整小节。桌面端读取构建时精简的更新清单，Android 读取 GitHub 正式版正文。两端共用纯文本解析，省略引用块和下载指南，保留链接文字与完整列表。3–5 条是写作建议，应用不会截断较长的说明。
4. **暂停，等待作者审阅或编辑草稿并确认。** 确认后检查 `git diff --check`，仅暂存版本配置和更新日志，再检查 `git status --short`、`git diff --cached`、`git diff --cached --check`。按[英文提交规范](docs/COMMITS.md)提交版本，例如 `chore: release 0.1.0`。

## 发布与验收

1. 先执行 `git push origin main`。若被拒，重新同步、补齐日志、审阅和验证。推送成功后再依次执行 `git tag v0.1.0` 和 `git push origin v0.1.0`，命令中的版本替换为目标版本。
2. 在 Actions 中按标签和提交检查 **Release**。工作流校验标签及更新源仓库，创建草稿，再串行上传桌面文件，保留共享校验和。Android 独立上传签名 APK 和校验文件。任何任务失败都保留草稿，修复后重新验证。
3. 全部通过后，核对草稿说明、下载表中每个文件名、六份更新清单及其对应归档和校验和。获准正式发布后，在 GitHub 发布草稿并标为 Latest，或执行 `gh release edit v0.1.0 --draft=false --latest`。
4. 逐一访问 `https://github.com/Amamiya23/Localink/releases/latest/download/update-<系统>-<架构>.json`，系统取 `windows`、`darwin`、`linux`，架构取 `amd64`、`arm64`。核对版本、归档链接和精简说明。用已安装的上个支持更新的版本验证检查、下载、重启及版本变化。首次引入更新时需手动安装一次，待下一版验证升级。

开发模式及不可写的安装目录不支持应用内更新。Linux 系统软件包由包管理器更新。
