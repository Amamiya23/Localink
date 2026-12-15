package desktop

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"localink/internal/core/storage"
)

// The old lightbox could only step through attachments of a single message.
func TestLightboxAcrossMessages(t *testing.T) {
	a := testApp(t, testEngine(t, "Desktop"))
	a.settings["ui.theme"] = []byte(`"light"`)
	var buttons mygo.ThemeSource
	a.setButtonsTheme = func(mode mygo.ThemeSource) { buttons = mode }
	a.syncButtonsTheme()
	a.page = "peer"
	f := a.feed()
	f.loaded = true
	photo := func(id string) card {
		return card{
			Message: storage.Message{MsgID: id, OriginDeviceID: a.page, MsgType: storage.MessageMediaGroup},
			files:   []storage.Attachment{{AttID: id, FileName: id + ".jpg"}},
		}
	}
	file := card{Message: storage.Message{MsgID: "file", MsgType: storage.MessageFile}, files: []storage.Attachment{{AttID: "other", FileName: "other.txt"}}}
	f.cards = []card{photo("1000072342"), file, photo("1000072343"), photo("1000072344")}
	v := ui.NewTester(a.view, 960, 700)
	click(t, v, "预览 1000072342.jpg")
	click(t, v, "下一张")
	v.Advance(time.Second)
	if a.preview.Current().ID != "1000072343" || buttons != mygo.ThemeLight {
		t.Fatal("preview did not skip file or preserve the light window controls")
	}
	click(t, v, "放大")
	if a.preview.Zoom <= 1 {
		t.Fatal("zoom failed")
	}
	click(t, v, "适应窗口")
	if a.preview.Zoom != 1 {
		t.Fatal("reset failed")
	}
	click(t, v, "缩小")
	if a.preview.Zoom >= 1 {
		t.Fatal("zoom out failed")
	}
	v.Key(0, ui.KeyRight)
	if a.preview.Current().ID != "1000072344" || a.preview.Zoom != 1 {
		t.Fatal("right key did not change photo and reset zoom")
	}
	click(t, v, "上一张")
	v.Key(0, ui.KeyLeft)
	if a.preview.Current().ID != "1000072342" {
		t.Fatal("backward navigation failed")
	}
	click(t, v, "关闭")
	if a.preview.Active() || buttons != mygo.ThemeLight {
		t.Fatal("preview did not restore the window")
	}
}
