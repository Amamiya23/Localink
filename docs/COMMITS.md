# Git 提交规范

Localink 的提交标题和正文统一使用英文。标题采用 `<type>: <summary>`，类型小写，英文冒号后留一个空格。摘要以小写动词原形开头，用一句话说明改动及其影响，末尾不加句号。保留 Android、MyGo、APK 等名称的标准大小写。

根据本次改动的主要目的选择类型。

| 类型 | 用途 | 标题示例 |
| --- | --- | --- |
| `feat` | 新增功能 | `feat: check for Android updates when the app resumes` |
| `fix` | 修复问题 | `fix: keep the download button visible while scrolling release notes` |
| `perf` | 改善性能或资源占用 | `perf: reduce memory use when previewing large images` |
| `refactor` | 保持行为不变的重构 | `refactor: share release note parsing across platforms` |
| `test` | 新增或调整测试 | `test: cover update checks after opting out` |
| `docs` | 文档 | `docs: explain how to install Localink on Linux` |
| `style` | 代码格式 | `style: format the desktop settings code` |
| `build` | 依赖与构建配置 | `build: compress native libraries in Android packages` |
| `ci` | 持续集成与自动化流程 | `ci: install Android SDK packages on GitHub runners` |
| `chore` | 日常维护与版本发布 | `chore: release 0.1.0` |

标题能说明改动时可省略正文。需要交代原因、限制或影响时，空一行后用英文补充。

```text
fix: keep the download button visible while scrolling release notes

Long release notes pushed the download action off small screens.
Keep the footer fixed and let only the notes scroll.
```

发版提交使用 `chore: release <version>`，Git 标签沿用 `v<version>`。面向用户的 [更新日志](../CHANGELOG.md) 继续使用中文。
