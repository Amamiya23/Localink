package mobile

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"localink/internal/core/mobilebridge"
	"localink/internal/core/storage"
)

type testPasteBridge struct {
	mobilebridge.Unavailable
}

func (testPasteBridge) HasNativePasteControl() bool { return true }
func (testPasteBridge) Paste(context.Context) (mobilebridge.SharePayload, error) {
	return mobilebridge.SharePayload{Files: []mobilebridge.NativeFileRef{
		{Name: "a.txt"}, {Name: "b.txt"},
	}}, nil
}

// Chat paste used to send files immediately, unlike pasted text.
func TestMobilePasteReview(t *testing.T) {
	a := mobileTestApp(t, t.TempDir())
	a.bridge = testPasteBridge{}
	a.page, a.peer = chatScreen, "work"
	a.deviceInfo = map[string]storage.Device{"work": {DisplayName: "Work-PC"}}
	v := ui.NewTester(a.view, 360, 740)
	a.drafts["work"].Set("draft")
	v.Frame()
	click(t, v, "粘贴")
	v.Advance(250 * time.Millisecond)
	click(t, v, "移除a.txt")
	v.Frame()
	if v.HasText("a.txt") || !v.HasText("b.txt") {
		t.Fatal("removing the first file changed the wrong attachment")
	}
	click(t, v, "取消")
	v.Advance(250 * time.Millisecond)
	if a.modal != nil || a.drafts["work"].Peek() != "draft" {
		t.Fatal("cancel did not return to the original draft")
	}
	var sent []mobilebridge.NativeFileRef
	payload, _ := (testPasteBridge{}).Paste(t.Context())
	a.previewPaste("work", payload.Files, nil, func(files []mobilebridge.NativeFileRef) { sent = files })
	v.Advance(250 * time.Millisecond)
	click(t, v, "移除b.txt")
	click(t, v, "发送附件")
	if len(sent) != 1 || sent[0].Name != "a.txt" || a.modal != nil {
		t.Fatalf("unexpected selection after confirmation: %v", sent)
	}
}
