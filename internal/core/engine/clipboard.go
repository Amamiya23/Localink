package engine

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"os"
	"path/filepath"

	"localink/internal/core/mobilebridge"
	"localink/internal/core/storage"
)

// SendClipboardImage gives an in-memory PNG a durable source for offline pulls.
func (e *Engine) SendClipboardImage(ctx context.Context, peer string, data []byte) (storage.Message, error) {
	r, err := e.running()
	if err != nil {
		return storage.Message{}, err
	}
	if _, err := png.DecodeConfig(bytes.NewReader(data)); err != nil {
		return storage.Message{}, err
	}
	if r.deviceType == "mobile" {
		return r.sendStaged(ctx, peer, mobilebridge.NativeFileRef{Name: "clipboard.png"}, bytes.NewReader(data), int64(len(data)))
	}
	dir := filepath.Join(r.userDataDir, "clipboard")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return storage.Message{}, err
	}
	f, err := os.CreateTemp(dir, "clipboard-*.png")
	if err != nil {
		return storage.Message{}, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(f.Name())
		}
	}()
	_, err = f.Write(data)
	if err := errors.Join(err, f.Close()); err != nil {
		return storage.Message{}, err
	}
	messages, err := e.SendFiles(ctx, peer, []string{f.Name()})
	if err != nil {
		return storage.Message{}, err
	}
	keep = true
	return messages[0], nil
}
