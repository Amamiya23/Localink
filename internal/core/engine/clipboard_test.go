package engine

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestClipboardImageRemovesUnqueuedSource(t *testing.T) {
	e := testEngine(t, t.Context(), "clipboard sender")
	if _, err := e.SendClipboardImage(t.Context(), "unpaired", []byte("invalid PNG")); err == nil {
		t.Fatal("invalid PNG was accepted")
	}
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SendClipboardImage(t.Context(), "unpaired", data.Bytes()); err == nil {
		t.Fatal("clipboard message was queued for an untrusted peer")
	}
	files, err := os.ReadDir(filepath.Join(e.opts.UserDataDir, "clipboard"))
	if err != nil || len(files) != 0 {
		t.Fatalf("unqueued clipboard files = %v, %v", files, err)
	}
}
