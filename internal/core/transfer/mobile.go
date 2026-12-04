package transfer

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"localink/internal/core/mobilebridge"
	"localink/internal/core/storage"
)

func (m *Manager) beginMobileTransfer(a *active) func() {
	b := m.opts.Bridge
	if b == nil || m.opts.Policy == nil || m.opts.Policy().DeviceType != "mobile" {
		return func() {}
	}
	m.mobileMu.Lock()
	a.mobile = true
	m.mobileTransfers++
	background := b.BeginBackgroundTask()
	b.StartTransferService(a.FileName, 0)
	m.mobileMu.Unlock()
	return func() {
		m.mobileMu.Lock()
		defer m.mobileMu.Unlock()
		if background != "" {
			b.EndBackgroundTask(background)
		}
		m.mobileTransfers--
		if m.mobileTransfers == 0 {
			b.StopTransferService()
		}
	}
}

func (m *Manager) mobileProgress(a ActiveTransfer) {
	m.mobileMu.Lock()
	defer m.mobileMu.Unlock()
	m.opts.Bridge.StartTransferService(a.FileName, min(1, float32(a.BytesDone)/float32(max(1, a.TotalBytes))))
}

type blobSource struct {
	reader      io.Reader
	quick       string
	size, mtime int64
	close       func()
	unchanged   func() bool
}

func (m *Manager) openSource(ctx context.Context, path string) (blobSource, error) {
	if mobilebridge.IsNativeLocator(path) {
		b := m.opts.Bridge
		if b == nil {
			return blobSource{}, os.ErrNotExist
		}
		quick, size, mtime, err := b.QuickFingerprint(ctx, path)
		if err != nil {
			return blobSource{}, err
		}
		if size < 0 || !validDigest(quick) {
			return blobSource{}, errors.New("invalid native source metadata")
		}
		return blobSource{
			reader: &mobilebridge.ChunkReader{Context: ctx, Bridge: b, Locator: path},
			quick:  quick, size: size, mtime: mtime, close: func() {},
			unchanged: func() bool {
				q, s, t, err := b.QuickFingerprint(ctx, path)
				return err == nil && q == quick && s == size && t == mtime
			},
		}, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return blobSource{}, err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		return blobSource{}, errors.Join(os.ErrNotExist, err)
	}
	quick, err := storage.QuickFingerprintReader(f, info.Size(), info.ModTime().UnixNano())
	if err != nil {
		f.Close()
		return blobSource{}, err
	}
	return blobSource{reader: f, quick: quick, size: info.Size(), mtime: info.ModTime().UnixNano(),
		close: func() { _ = f.Close() },
		unchanged: func() bool {
			current, err := f.Stat()
			return err == nil && current.Size() == info.Size() && current.ModTime().Equal(info.ModTime())
		},
	}, nil
}

type receiveTarget struct {
	io.Writer
	finish func(string) error
	abort  func()
}

func (m *Manager) receiveTarget(ctx context.Context, a *active, att storage.Attachment, policy Policy) (receiveTarget, error) {
	b := m.opts.Bridge
	video := strings.HasPrefix(att.MIMEType, "video/")
	album := policy.DeviceType == "mobile" && policy.MediaSaveToAlbum && b != nil &&
		b.SupportsAlbumDirectWrite() && (video || strings.HasPrefix(att.MIMEType, "image/"))
	if album {
		handle, err := b.BeginMediaStoreWrite(ctx, storage.SanitizeFilename(att.FileName), att.MIMEType)
		if err == nil {
			committed := false
			return receiveTarget{
				Writer: chunkWriter(func(data []byte) error { return b.WriteChunk(ctx, handle, data) }),
				finish: func(digest string) error {
					locator, err := b.CommitMediaStoreWrite(ctx, handle)
					if err != nil {
						return err
					}
					committed = true
					return m.commitAlbum(ctx, att, locator, digest)
				},
				abort: func() {
					if !committed {
						_ = b.AbortMediaStoreWrite(context.WithoutCancel(ctx), handle)
					}
				},
			}, nil
		}
		if !errors.Is(err, mobilebridge.ErrUnsupported) {
			return receiveTarget{}, err
		}
	}
	dir := policy.ReceiveDir
	tmp := filepath.Join(dir, ".localink_tmp")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return receiveTarget{}, err
	}
	part := filepath.Join(tmp, a.TransferID+".part")
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return receiveTarget{}, err
	}
	return receiveTarget{
		Writer: f,
		finish: func(digest string) error {
			if err := f.Close(); err != nil {
				return err
			}
			if album {
				var locator string
				var err error
				// The verified part uses a transfer ID and a .part suffix.
				// PhotoKit uses the attachment metadata to identify the resource.
				if photos, ok := b.(interface {
					CommitNamedPhoto(context.Context, string, string, string, bool) (string, error)
				}); ok {
					locator, err = photos.CommitNamedPhoto(ctx, part, att.FileName, att.MIMEType, video)
				} else {
					locator, err = b.CommitToPhotoLibrary(ctx, part, video)
				}
				if err == nil {
					if !mobilebridge.IsNativeLocator(locator) && locator != "" {
						locator = "phasset://" + locator
					}
					return errors.Join(m.commitAlbum(ctx, att, locator, digest), os.Remove(part))
				}
				if !errors.Is(err, mobilebridge.ErrUnsupported) {
					return err
				}
			}
			return m.commit(ctx, part, dir, att, digest)
		},
		abort: func() { _ = f.Close(); _ = os.Remove(part) },
	}, nil
}

func (m *Manager) commitAlbum(ctx context.Context, att storage.Attachment, locator, digest string) error {
	if !mobilebridge.IsNativeLocator(locator) {
		return errors.New("album write returned an invalid locator")
	}
	return m.opts.DB.CommitAlbum(context.WithoutCancel(ctx), att.AttID, locator, digest, time.Now().UnixMilli())
}

type chunkWriter func([]byte) error

func (write chunkWriter) Write(data []byte) (int, error) {
	if err := write(data); err != nil {
		return 0, err
	}
	return len(data), nil
}
