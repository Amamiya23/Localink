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
	if first != 0 || last-first+1 < 2 || last-first+1 > 20 {
		t.Fatalf("unexpected visible initial rows %d..%d", first, last)
	}

	click(t, view, "底部")
	_, last = a.list.Visible()
	if last != len(a.visible)-1 {
		t.Fatalf("bottom ends at %d", last)
	}
	click(t, view, "链接")
	if first, _ := a.list.Visible(); first != 0 || len(a.visible) != 121 {
		t.Fatalf("filter from bottom kept stale position %d or count %d", first, len(a.visible))
	}
	click(t, view, "复合气泡")
	body, visible := view.Find(a.messages[0].body)
	if !visible || body.W < 400 {
		t.Fatalf("compound body missing or too narrow: %v", body)
	}
	x, y := body.X+5, body.Y+8
	view.Press(x, y)
	view.Move(x+120, y)
	view.Release(x+120, y)
	if a.event != "正文 · 已划选文字" {
		t.Fatalf("selection diagnostic: %s", a.event)
	}
	view.Key(ui.Cmd, ui.KeyC)
	if a.event != "已复制选中文字" || view.Clipboard() == "" {
		t.Fatalf("selection copy: %q, %q", a.event, view.Clipboard())
	}

	click(t, view, "图片")
	click(t, view, "预览 localink-01.png")
	if !a.preview.open() || a.preview.index != 0 {
		t.Fatal("thumbnail did not open lightbox")
	}
	view.Key(0, ui.KeyRight)
	if a.preview.index != 1 {
		t.Fatal("Right did not advance lightbox")
	}
	view.Wheel(500, 270, 0, -120)
	if a.preview.zoom <= 1 {
		t.Fatalf("wheel did not zoom: %v", a.preview.zoom)
	}
	view.Key(0, ui.KeyEscape)
	if a.preview.open() {
		t.Fatal("Escape did not close lightbox")
	}
	click(t, view, "预览 localink-01.png")
	view.ClickAt(6, 220)
	if a.preview.open() {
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
	if a.draft != "你好" || a.event != "IME · 已上屏" {
		t.Fatalf("commit left draft %q and diagnostic %q", a.draft, a.event)
	}
	view.Key(ui.Shift, ui.KeyEnter)
	view.Type("验证码：123456")
	view.Key(0, ui.KeyEnter)
	m := a.messages[len(a.messages)-1]
	if len(a.messages) != fixtureCount+1 || m.body != "你好\n验证码：123456" || a.draft != "" || !m.local || len(m.codes) != 1 {
		t.Fatalf("unexpected send result: draft %q, message %+v", a.draft, m)
	}
	if _, last := a.list.Visible(); last != fixtureCount {
		t.Fatalf("send did not reveal new message: %d", last)
	}
}

func TestRemoteDragAndIdleFrames(t *testing.T) {
	a := newApplication(generateMessages(testFixtures(t)))
	frames := 0
	view := ui.NewTester(func(c *ui.Context) {
		frames++
		a.view(c)
	}, 960, 700)
	click(t, view, "文件")
	rect, ok := view.Find("打开文件 归档样本.zip")
	if !ok {
		t.Fatal("remote file fixture is outside view")
	}
	x, y := rect.X+12, rect.Y+12
	view.Press(x, y)
	view.Move(x+36, y)
	view.Release(x+36, y)
	if !strings.Contains(a.event, "已阻止拖出") || a.toast != "请先拉取到本地后再拖出" {
		t.Fatalf("remote drag delivered %q, %q", a.event, a.toast)
	}
	view.Advance(2 * time.Second)
	if a.toast != "" {
		t.Fatal("toast did not expire")
	}
	before := frames
	view.Advance(2 * time.Second)
	if frames != before || view.FramePending() {
		t.Fatalf("idle window rebuilt %d times in 2s", frames-before)
	}
}
