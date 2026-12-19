package engine

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSendFilesWithProgressAdvances(t *testing.T) {
	ctx := t.Context()
	sender, receiver := testEngine(t, ctx, "发送端"), testEngine(t, ctx, "接收端")
	session, err := receiver.StartPairingSession()
	if err != nil {
		t.Fatal(err)
	}
	peer, err := sender.PairByQR(ctx, session.QRURI)
	if err != nil {
		t.Fatal(err)
	}
	receiver.ClosePairingSession()
	dir := t.TempDir()
	paths := make([]string, 0, 2)
	for _, name := range []string{"one.txt", "two.txt"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	var progress []FileSendProgress
	if _, err := sender.SendFilesWithProgress(ctx, peer.DeviceID, paths, func(current FileSendProgress) {
		progress = append(progress, current)
	}); err != nil {
		t.Fatal(err)
	}
	if len(progress) < 3 || progress[0] != (FileSendProgress{Total: 2}) {
		t.Fatalf("unexpected progress: %+v", progress)
	}
	prepared, queued := false, false
	previous := FileSendProgress{}
	for _, current := range progress {
		if current.Total != 2 || current.Prepared < previous.Prepared || current.Queued < previous.Queued {
			t.Fatalf("progress moved backwards: %+v -> %+v", previous, current)
		}
		prepared = prepared || current.Prepared == 2 && current.Queued == 0
		queued = queued || current.Prepared == 2 && current.Queued == 2
		previous = current
	}
	if !prepared || !queued {
		t.Fatalf("missing preparation or queue states: %+v", progress)
	}
}
