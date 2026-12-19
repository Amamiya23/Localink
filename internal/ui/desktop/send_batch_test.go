package desktop

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"localink/internal/core/engine"
	"localink/internal/core/storage"
	blob "localink/internal/core/transfer"
)

func TestMultiFileDropShowsOneBatchProgress(t *testing.T) {
	sender, _, peer := testPair(t)
	a := testApp(t, sender)
	a.navigate(peer, "")
	a.devices[0].online = true

	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 16, 16))); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	paths := make([]string, 0, 3)
	for _, name := range []string{"one.png", "two.png", "three.png"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, encoded.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}

	originalRun := a.run
	var pending []func()
	a.run = func(fn func()) { pending = append(pending, fn) }
	v := ui.NewTester(a.view, 960, 700)
	if !v.DropFiles(ui.Point{X: 500, Y: 250}, paths...) {
		t.Fatal("chat view rejected the file drop")
	}
	has(t, v, "正在准备 3 个文件")
	has(t, v, "0%")
	if len(pending) != 1 {
		t.Fatalf("drop did not start one send operation: %d", len(pending))
	}

	a.run = originalRun
	pending[0]()
	v.Frame()
	has(t, v, "等待接收 3 个文件")
	has(t, v, "50%")

	messages, err := sender.ListMessages(t.Context(), "peer_"+peer, "", 10)
	if err != nil || len(messages) != 1 || messages[0].MsgType != storage.MessageMediaGroup {
		t.Fatalf("drop messages: %+v, %v", messages, err)
	}
	attachments, err := sender.ListAttachments(t.Context(), messages[0].MsgID)
	if err != nil || len(attachments) != 3 {
		t.Fatalf("drop attachments: %+v, %v", attachments, err)
	}

	tr := blob.ActiveTransfer{
		AttID: attachments[0].AttID, Direction: blob.Send,
		BytesDone: attachments[0].FileSize / 2, TotalBytes: attachments[0].FileSize, SpeedBPS: 1024,
	}
	if !a.active.Sync([]blob.ActiveTransfer{tr}) {
		t.Fatal("active transfer was not registered")
	}
	a.invalidate()
	v.Frame()
	has(t, v, "正在发送 3 个文件")
	has(t, v, "58%")
	if v.HasText("取消传输") {
		t.Fatal("batched photos still exposed per-image transfer progress")
	}

	events := make([]engine.Event, 0, len(attachments))
	for _, att := range attachments {
		events = append(events, engine.Event{
			Type: engine.EventTransferDone, AttID: att.AttID,
			Transfer: blob.ActiveTransfer{AttID: att.AttID, Direction: blob.Send, BytesDone: att.FileSize, TotalBytes: att.FileSize},
		})
	}
	a.applyEvents(events)
	if len(a.sends) != 0 {
		t.Fatalf("completed batch was not cleared: %d", len(a.sends))
	}
	v.Frame()
	has(t, v, "已发送 3 个文件")
}
