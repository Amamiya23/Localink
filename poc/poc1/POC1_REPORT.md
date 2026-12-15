# Localink PoC-1 验收报告

PoC-1 位于独立模块 `localink/poc1`，使用 Go **1.27.3** 和 MyGo `v1.0.0-beta.13`。应用启动时生成 1,200 条确定性消息及一组真实 TXT、JSON、PNG 样本。样本保存在系统临时目录的 `localink-poc1-samples-*` 中，正常退出时清理。拖入的文件保留原路径。

## 构建与启动

从仓库根目录在 PowerShell 执行：

```powershell
Set-Location .\poc\poc1
$env:CGO_ENABLED = '0'
go test -v ./...
go build -o ..\..\build\localink-poc1.exe .
& ..\..\build\localink-poc1.exe
```

macOS 可在 `poc/poc1` 中执行 `CGO_ENABLED=0 go run .`。

## MyGo v1.0.0-beta.13 迁移

视图使用信号更新列表、草稿、诊断信息和灯箱。列表按消息 ID 标识行，`ListElement.Visible()` 返回左闭右开区间。文件拖动、滚轮和双指缩放分别由 `OnPointer`、`OnScroll` 和 `OnPinch` 处理。下方的 API 表和真机验证结果保留原始版本记录，当前版本的原生交互需按清单重新验收。

## MyGo v0.11.1 API 核实（历史记录）

| PoC 门禁 | 核实结果 | 实现与限制 |
| --- | --- | --- |
| 原生窗口、标题栏、拖窗 | 确认可用 | `mygo.NewWindow(WindowOptions{Content: ui.View(...)})`。Windows 用 `TitleBarHidden`，保留系统缩小、最大化/还原和关闭按钮。macOS 用 `TitleBarHiddenInset`，结合 `c.TitleBar()` 预留交通灯区域。顶栏和侧栏空白元素使用 `DragWindow()`。Windows 启动尺寸实测 960 × 700。 [窗口 API](https://github.com/egoist/mygo/blob/v0.11.1/window.go) |
| 1,200 条变高图文流 | 存在差异，已适配 | `ui.List(c, &state, n).ItemKey(...).Rows(...)` 按锚点虚拟化并实测可见行。公开 `ListState.RowHeight` 是 Table 的等高设置，没有逐项高度回调。应用从图片尺寸预计算各宫格行的固定占位高度，文件卡片固定 52 DIP，文本由 MyGo 实际排版。列表会用测量值修正全局滚动条估算。 `ScrollTo` / `ScrollToEnd` 已用于定位。 [List 源码](https://github.com/egoist/mygo/blob/v0.11.1/ui/list.go) |
| 复合气泡划词、点击、拖出 | 确认 API，系统交互待验 | 正文独立容器 `Selectable().CopyData(...)`，链接、OTP 和文件卡是同一气泡内的独立交互区。测试器验证了划词和复制。已经初始化状态的控件应通过 `c.Key(key)` 在构造前设键，给已初始化的 `Link` 调用 `Element.Key` 会 panic。 [选择 API](https://github.com/egoist/mygo/blob/v0.11.1/ui/textinput.go) · [元素身份](https://github.com/egoist/mygo/blob/v0.11.1/ui/frame.go) |
| 链接和系统文件操作 | 确认可用 | `ui.Link(c, label, "")` 保留链接角色及 Enter 激活，通过 `OnClick` 调 `Shell.OpenExternal(url) error`。文件调用 `Shell.OpenPath(path) error`。 `Shell.ShowItemInFolder(path)` 无错误返回，诊断条显示请求已提交。 [Link 源码](https://github.com/egoist/mygo/blob/v0.11.1/ui/widgets.go) · [Shell API](https://github.com/egoist/mygo/blob/v0.11.1/modules.go) |
| 文件卡原生拖出 | 存在差异，目标应用待验 | `transfer.FileData(paths ...string) (Data, error)` 要求绝对路径，只打包文件 URL。应用在手势中检查路径存在，跨过 4 DIP 后调用 `win.StartDataDrag(data, mygo.DragOptions{...}) error`，并用 `Done` 记录放置、取消或错误。文件卡只提供 Copy；`REMOTE_ONLY` 在同一手势阈值显示 Toast。MyGo 也提供带框架预览的 `Element.DragData`；此 PoC 使用显式入口和文件预览图。Windows OLE 和 macOS AppKit 后端均在源码中实现，目标能否接收取决于应用的落点和支持格式。 [拖出 API](https://github.com/egoist/mygo/blob/v0.11.1/drag.go) · [transfer.FileData](https://github.com/egoist/mygo/blob/v0.11.1/transfer/data.go) |
| 中文 IME 和发送 | 确认 API，真实输入法待验 | `TextArea.OnTextKey(func(ui.TextKey) bool)` 将组合态按键留给 IME；普通 Enter 用 `TextKey.Text()` 读取、`SetText("")` 清空，Shift+Enter 保留框架换行。 `Element.Composing()` 用于诊断和禁用发送按钮。MyGo 原生 text client 可直接提交文本，诊断据组合态结束及已提交的草稿变化更新。测试器覆盖组合期间 Enter、上屏、换行及追加。 [输入 API](https://github.com/egoist/mygo/blob/v0.11.1/ui/textinput.go) · [Windows 输入](https://github.com/egoist/mygo/blob/v0.11.1/internal/windows/surface.go) |
| 系统拖入和悬停 | 确认 API，系统手势待验 | 根元素的 `FileDragOver()` / `DroppedFiles()` 同时处理 Dropzone 和有命中元素时的放置，`Window.OnFileDrop(func(*FileDropEvent))` 作为未被 UI 消费的放置后备。检测、解码在后台完成。PNG、JPEG 和 GIF 首帧可作为图片预览，超过 32 MiB / 2,000 万像素上限或无法解码的图片保留为普通本地文件卡。 [UI 拖入](https://github.com/egoist/mygo/blob/v0.11.1/ui/drop.go) · [窗口事件分派](https://github.com/egoist/mygo/blob/v0.11.1/content.go) |
| 灯箱、滚轮、剪贴板 | 确认 API，跨应用粘贴待验 | 用 `ui.Overlay` 和 `Element.Modal()` 限制焦点，`HandleInput` 接收 `InputScroll` / `InputZoom`，`OverlayShortcut` 接收方向键和 Escape。文本用 `Clipboard.Write(transfer.TextData(code))`；图片编码为 PNG 后用 `transfer.PNG` 写入。测试器通过了缩放、方向键、Escape 和点遮罩。 [模态层](https://github.com/egoist/mygo/blob/v0.11.1/ui/scope.go) · [输入事件](https://github.com/egoist/mygo/blob/v0.11.1/ui/handler.go) · [剪贴板](https://github.com/egoist/mygo/blob/v0.11.1/clipboard.go) |
| 托盘、隐藏与恢复 | 可用，Explorer 注册和前台焦点需真机验收 | `NewTray(TrayOptions) (*Tray, error)` 在 `App.WhenReady` 中调用，`Icon` 接受 PNG 字节，嵌入的单色 PNG 通过初始化。Windows 左击恢复，右击打开菜单；macOS 从菜单恢复。 `OnClose` 调 `PreventDefault()` 和 `Hide()`，恢复调用 `Show()`、必要时 `Restore()`、再 `Focus()`。初始化返回错误时关闭直接退出。Windows 的 Explorer 注册延迟，后端可能只记录拒绝日志，公开 `Bounds()` 为空也可能只是图标在折叠区。重复启动会请求现有窗口恢复，macOS 也可从 Dock 恢复。 [托盘 API](https://github.com/egoist/mygo/blob/v0.11.1/modules.go) · [Windows 托盘](https://github.com/egoist/mygo/blob/v0.11.1/internal/windows/tray.go) |
| 明暗主题与静止帧 | 确认可用 | `c.SetTheme` 应用 §1.2 的 Radix 双套令牌，按钮显式映射 `AccentText`。应用只有 Toast 到期和滚动后的卡片 hover 恢复这类一次性调度。测试器在未聚焦输入框、Toast 消失后推进 2 秒，视图重建为 0。编辑焦点仍由 MyGo 维护插入光标闪烁。 [主题 API](https://github.com/egoist/mygo/blob/v0.11.1/ui/theme.go) · [Radix 色阶说明](https://www.radix-ui.com/colors/docs/palette-composition/understanding-the-scale) |

项目规格中的主操作前景与背景，浅色和深色的 WCAG 对比分别约为 16.39:1 和 16.25:1。浅色 OTP 的 Blue 11 / Blue 3 对比约为 4.25:1，胶囊使用 19 DIP 粗体。浅色状态徽标和两套占位符的普通小字对比仍需在界面验收中检查。 [Radix 浅色值](https://raw.githubusercontent.com/radix-ui/colors/main/src/light.ts) · [Radix 深色值](https://raw.githubusercontent.com/radix-ui/colors/main/src/dark.ts)

## MyGo v0.11.1 验证结果（历史记录）

- Windows amd64，Go 1.27.3，`CGO_ENABLED=0`。8 项测试和 `go vet ./...` 通过，Windows 可执行文件构建成功。
- Windows 原生冒烟验证打开了 960 × 700 窗口并创建托盘，关闭保留且隐藏了窗口，直接运行恢复回调后窗口可见，退出销毁了窗口。自动回调后的即时焦点检查返回 `false`，需要通过托盘实际点击验收前台焦点。
- macOS arm64，`CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build ./...` 交叉编译成功，macOS 界面及交互待真机验收。

## Windows 真机验收清单

- [ ] **窗口与主题**　启动后检查 960 × 700，拖动边缘确认最小 800 × 580。在顶栏与侧栏空白处拖窗，验证原生缩小、最大化、还原及关闭。切换两次主题，确认主按钮和已选筛选胶囊文字清晰。
- [ ] **虚拟列表**　核对初始计数为 1,200。连续滚轮滚动、拖动滚动条，查看 2 图、3 图、2×2 和 `+N` 卡片。切换全部、文本、链接、图片、文件并确认跳顶、跳底和复合气泡定位。
- [ ] **复合气泡**　点击「复合气泡」。拖动划选中英文，按 Ctrl+C 粘贴到记事本，再用键盘 Enter 或鼠标打开链接。点击 `482619`，确认弹出「已复制」并粘贴出验证码。在同一气泡中拖文件，再确认链接、OTP、划词均可继续操作。
- [ ] **原生拖出**　窗口化运行。分别将 `READY` 和 `LOCAL_REF` 卡片拖到桌面、资源管理器目录、浏览器文件上传落点和微信聊天输入区。核对目标收到源文件、源文件仍在，诊断记录完成或取消。用 Escape 取消一次，再尝试拖出 `REMOTE_ONLY`，确认只提示「请先拉取到本地后再拖出」。再检查主点击打开与「在文件夹中显示」。
- [ ] **灯箱**　点击图格进入灯箱。检查滚轮缩放、上一张/下一张按钮、方向键、从第 4 张向后访问折叠图。复制后粘贴到画图等接收 PNG 的应用，检查「在文件夹中显示」、Escape 和点遮罩三种相关交互。
- [ ] **输入法与拖入**　微软拼音输入 `nihao`，按 Enter 选词上屏；计数应保持。按 Shift+Enter 换行，输入含 HTTP(S) 链接和验证码的下一行，再按 Enter 发送，确认计数递增、列表定位到新消息。用资源管理器同时拖入 TXT 和 PNG，检查 Dropzone、`LOCAL_REF`、灯箱及拖出。
- [ ] **托盘与焦点**　关闭窗口，在通知区域或折叠区找到图标。左击恢复，然后通过右键菜单隐藏及再次显示，直接键入内容检查焦点归属。将窗口最小化后从托盘恢复。最后选「退出 PoC-1」，确认窗口和进程均消失。
- [ ] **静止帧和 macOS**　在窗体静止、输入框失焦、Toast 消失后，对比可见与隐藏状态的 CPU/帧活动。macOS 重复核心用例，并验证左上交通灯安全区、Finder 收发、系统剪贴板和菜单栏托盘。
