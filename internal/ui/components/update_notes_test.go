package components

import "testing"

// A GitHub-only download guide must not hide older versions or leak into the app.
func TestPlainUpdateNotes(t *testing.T) {
	input := "## 0.3.0\r\n- **加快** [文件传输](https://example.org)\r\n* 支持 `APK`\n+ __优化预览__\n- 四\n- 五\n- 六\n\n > 感谢贡献者\n\n### 下载指南\n| 安装包 |\n- 下载链接\n## 0.2.0\n- 上一版"
	want := "0.3.0\n• 加快 文件传输\n• 支持 APK\n• 优化预览\n• 四\n• 五\n• 六\n\n0.2.0\n• 上一版"
	if got := PlainUpdateNotes(input); got != want {
		t.Fatalf("unexpected notes %q", got)
	}
	if got := PlainUpdateNotes("> 致谢\n### 下载指南\n下载"); got != "包含体验优化与问题修复" {
		t.Fatalf("empty notes: %q", got)
	}
}
