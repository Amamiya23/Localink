package transfer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"localink/internal/core/mobilebridge"
	"localink/internal/core/storage"
)

type nativeSource struct {
	mobilebridge.Unavailable
	mu    sync.Mutex
	reads [][2]int64
	data  []byte
	quick string
}

func (b *nativeSource) QuickFingerprint(_ context.Context, _ string) (string, int64, int64, error) {
	return b.quick, int64(len(b.data)), 42, nil
}

func (b *nativeSource) ReadChunk(_ context.Context, _ string, offset int64, length int) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reads = append(b.reads, [2]int64{offset, int64(length)})
	if offset >= int64(len(b.data)) {
		return nil, io.EOF
	}
	return b.data[offset:min(int64(len(b.data)), offset+int64(length))], nil
}

type albumBridge struct {
	mobilebridge.Unavailable
	android                   bool
	name, mime, part          string
	begun, committed, aborted bool
	data                      bytes.Buffer
}

func (*albumBridge) SupportsAlbumDirectWrite() bool { return true }

func (b *albumBridge) BeginMediaStoreWrite(_ context.Context, name, mime string) (mobilebridge.MediaWriteHandle, error) {
	if !b.android {
		return "", mobilebridge.ErrUnsupported
	}
	b.name, b.mime, b.begun = name, mime, true
	return "pending", nil
}

func (b *albumBridge) WriteChunk(_ context.Context, handle mobilebridge.MediaWriteHandle, data []byte) error {
	if handle != "pending" || !b.begun || b.committed || b.aborted {
		return errors.New("media write on inactive pending row")
	}
	_, err := b.data.Write(data)
	return err
}

func (b *albumBridge) CommitMediaStoreWrite(_ context.Context, handle mobilebridge.MediaWriteHandle) (string, error) {
	if !b.begun || b.committed || handle != "pending" {
		return "", errors.New("unexpected MediaStore commit")
	}
	b.committed = true
	return "content://media/1", nil
}

func (b *albumBridge) AbortMediaStoreWrite(ctx context.Context, handle mobilebridge.MediaWriteHandle) error {
	if ctx.Err() != nil || handle != "pending" || b.committed {
		return errors.New("unexpected MediaStore cleanup")
	}
	b.aborted = true
	return nil
}

func (b *albumBridge) CommitToPhotoLibrary(_ context.Context, path string, video bool) (string, error) {
	if b.android || !video || filepath.Ext(path) != ".part" {
		return "", errors.New("unexpected Photos commit")
	}
	b.part = path
	data, err := os.ReadFile(path)
	if err == nil {
		b.committed = true
		b.data.Write(data)
	}
	return "album-asset", err
}

func TestNativeSourceAndMobileAlbumTransfer(t *testing.T) {
	for _, name := range []string{"MediaStore", "PhotoLibrary", "DownloadsFallback"} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, 2*ChunkSize+13, 1)
			att := f.sendAtt[0]
			source := &nativeSource{data: f.data, quick: att.QuickFingerprint}
			att.Local.Locator = "content://document/42"
			if err := f.sendDB.UpdateLocalState(f.ctx, att.AttID, att.Local); err != nil {
				t.Fatal(err)
			}
			if err := f.receiveDB.UpdateAttachmentSource(f.ctx, att.AttID, storage.RemoteOnly, att.FileSize, att.QuickFingerprint, "video/mp4"); err != nil {
				t.Fatal(err)
			}
			sender := New(f.ctx, Options{Identity: f.sender, DB: f.sendDB, Bridge: source})
			t.Cleanup(sender.Close)
			endpoint := serveFixture(t, f, sender)
			album := &albumBridge{android: name == "MediaStore"}
			results := make(chan error, 1)
			options := receiverOptions(f, endpoint)
			options.Policy = func() Policy {
				return Policy{ReceiveDir: f.dir, DeviceType: "mobile", MediaSaveToAlbum: true, LazyPullThresholdMB: 20}
			}
			if name != "DownloadsFallback" {
				options.Bridge = album
			}
			options.OnResult = func(_ ActiveTransfer, err error) { results <- err }
			receiver := New(f.ctx, options)
			t.Cleanup(receiver.Close)
			if err := receiver.Queue(f.ctx, f.sender.DeviceID, att.AttID, false); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-results:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("mobile transfer timed out")
			}
			source.mu.Lock()
			reads := append([][2]int64(nil), source.reads...)
			source.mu.Unlock()
			if want := [][2]int64{{0, ChunkSize}, {ChunkSize, ChunkSize}, {2 * ChunkSize, 13}}; !reflect.DeepEqual(reads, want) {
				t.Fatalf("native reads: %v, want %v", reads, want)
			}
			received, err := f.receiveDB.GetAttachment(f.ctx, att.AttID)
			if err != nil || received.Local.State != storage.Ready || received.FullBlake3 != digestOf(f.data) {
				t.Fatalf("received %+v, %v", received, err)
			}
			if name == "DownloadsFallback" {
				data, err := os.ReadFile(received.Local.Locator)
				if err != nil || received.Local.Tier != storage.TierDownloaded || !bytes.Equal(data, f.data) {
					t.Fatalf("fallback write: %+v, %v", received.Local, err)
				}
				return
			}
			wantLocator := "phasset://album-asset"
			if album.android {
				wantLocator = "content://media/1"
				if album.part != "" || !album.begun || album.mime != "video/mp4" {
					t.Fatal("MediaStore did not publish directly")
				}
			} else if _, err := os.Stat(album.part); !os.IsNotExist(err) {
				t.Fatalf("Photos part file survived: %v", err)
			}
			if received.Local.Tier != storage.TierSystemAlbum || received.Local.Locator != wantLocator ||
				!album.committed || album.aborted || !bytes.Equal(album.data.Bytes(), f.data) {
				t.Fatal("wrong album payload or final state")
			}
			_ = filepath.WalkDir(f.dir, func(path string, d os.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					t.Error(fmt.Sprintf("album transfer left a private copy: %s", path))
				}
				return err
			})
		})
	}
}

func TestMobileMediaStoreAbortUsesLiveCleanupContext(t *testing.T) {
	bridge := &albumBridge{android: true}
	m := New(t.Context(), Options{Bridge: bridge})
	defer m.Close()
	ctx, cancel := context.WithCancel(t.Context())
	target, err := m.receiveTarget(ctx, &active{}, storage.Attachment{FileName: "photo.png", MIMEType: "image/png"},
		Policy{DeviceType: "mobile", MediaSaveToAlbum: true})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	cancel()
	target.abort()
	if !bridge.aborted {
		t.Fatal("cancelled download left a pending MediaStore row")
	}
}
