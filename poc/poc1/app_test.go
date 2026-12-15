package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func click(t *testing.T, view *ui.Tester, label string) {
	t.Helper()
	if err := view.Click(label); err != nil {
		t.Fatal(err)
	}
}

func TestVirtualListJumpSelectionAndLightbox(t *testing.T) {
	a := newApplication(generateMessages(testFixtures(t)))
	view := ui.NewTester(a.view, 800, 580)
	first, last := a.list.Visible()
	if first != 0 || last-first < 2 || last-first > 20 {
		t.Fatalf("unexpected visible initial rows [%d,%d)", first, last)
	}

	click(t, view, "底部")
	_, last = a.list.Visible()
	if last != len(a.visible.Peek()) {
		t.Fatalf("bottom ends at %d", last)
	}
	click(t, view, "链接")
	if first, _ := a.list.Visible(); first != 0 || len(a.visible.Peek()) != 121 {
		t.Fatalf("filter from bottom kept stale position %d or count %d", first, len(a.visible.Peek()))
	}
	click(t, view, "复合气泡")
	body, visible := view.Find(a.messages[0].body)
	if !visible || body.W < 400 {
		t.Fatalf("compound body missing or too narrow: %v", body)
	}
	x, y := body.X+5, body.Y+8
	view.Drag(ui.Point{X: x, Y: y}, ui.Point{X: x + 120, Y: y})
	if a.event.Peek() != "正文 · 已划选文字" {
		t.Fatalf("selection diagnostic: %s", a.event.Peek())
	}
	view.Key(ui.Cmd, ui.KeyC)
	if a.event.Peek() != "已复制选中文字" || view.Clipboard() == "" {
		t.Fatalf("selection copy: %q, %q", a.event.Peek(), view.Clipboard())
	}

	click(t, view, "图片")
	click(t, view, "预览 localink-01.png")
	if !a.preview.Peek().open() || a.preview.Peek().index != 0 {
		t.Fatal("thumbnail did not open lightbox")
	}
	view.Key(0, ui.KeyRight)
	if a.preview.Peek().index != 1 {
		t.Fatal("Right did not advance lightbox")
	}
	view.Wheel(ui.Point{X: 500, Y: 270}, 0, -120, false, 0)
	if a.preview.Peek().zoom.Peek() <= 1 {
		t.Fatalf("wheel did not zoom: %v", a.preview.Peek().zoom.Peek())
	}
	view.Key(0, ui.KeyEscape)
	if a.preview.Peek().open() {
		t.Fatal("Escape did not close lightbox")
	}
	click(t, view, "预览 localink-01.png")
	view.ClickAt(ui.Point{X: 6, Y: 220})
	if a.preview.Peek().open() {
		t.Fatal("backdrop did not close lightbox")
	}
}

func TestComposerIMEAndTextareaShortcut(t *testing.T) {
	a := newApplication(generateMessages(testFixtures(t)))
	view := ui.NewTester(a.view, 960, 700)
	click(t, view, "消息输入")
	view.Compose("nihao", 5)
	view.Key(0, ui.KeyEnter)
	if len(a.messages) != fixtureCount || !a.composing {
		t.Fatalf("Enter sent a message while composing: composing=%v, count=%d", a.composing, len(a.messages))
	}
	view.Type("你好")
	if a.draft.Peek() != "你好" || a.event.Peek() != "IME · 已上屏" {
		t.Fatalf("commit left draft %q and diagnostic %q", a.draft.Peek(), a.event.Peek())
	}
	view.Key(ui.Shift, ui.KeyEnter)
	view.Type("验证码：123456")
	view.Key(0, ui.KeyEnter)
	m := a.messages[len(a.messages)-1]
	if len(a.messages) != fixtureCount+1 || m.body != "你好\n验证码：123456" || a.draft.Peek() != "" || !m.local || len(m.codes) != 1 {
		t.Fatalf("unexpected send result: draft %q, message %+v", a.draft.Peek(), m)
	}
	if _, last := a.list.Visible(); last != fixtureCount+1 {
		t.Fatalf("send did not reveal new message: %d", last)
	}
}

func TestThemeKeepsFeedAndDraft(t *testing.T) {
	a := newApplication(generateMessages(testFixtures(t)))
	view := ui.NewTester(a.view, 960, 700)
	click(t, view, "消息输入")
	view.Type("草稿")
	click(t, view, "链接")
	click(t, view, "底部")
	for _, label := range []string{"深色", "浅色"} {
		click(t, view, label)
		if _, last := a.list.Visible(); last != 121 || a.draft.Peek() != "草稿" {
			t.Fatalf("switch to %s left last=%d draft=%q", label, last, a.draft.Peek())
		}
	}
}

func TestRemoteDragAndIdleFrames(t *testing.T) {
	a := newApplication(generateMessages(testFixtures(t)))
	view := ui.NewTester(a.view, 960, 700)
	click(t, view, "文件")
	rect, ok := view.Find("打开文件 归档样本.zip")
	if !ok {
		t.Fatal("remote file fixture is outside view")
	}
	x, y := rect.X+12, rect.Y+12
	view.Drag(ui.Point{X: x, Y: y}, ui.Point{X: x + 36, Y: y})
	if !strings.Contains(a.event.Peek(), "已阻止拖出") || a.toast.Peek() != "请先拉取到本地后再拖出" {
		t.Fatalf("remote drag delivered %q, %q", a.event.Peek(), a.toast.Peek())
	}
	view.Advance(2 * time.Second)
	if a.toast.Peek() != "" {
		t.Fatal("toast did not expire")
	}
	before := view.Stats()
	view.Advance(2 * time.Second)
	// Advance always pumps one final frame, even when idle.
	if after := view.Stats(); after.Frames-before.Frames > 1 || after.Made != before.Made {
		t.Fatalf("idle window drew %d frames, made %d nodes in 2s", after.Frames-before.Frames, after.Made-before.Made)
	}
}
