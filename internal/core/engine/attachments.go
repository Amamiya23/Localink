package engine

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"time"

	"github.com/zeebo/blake3"
	"localink/internal/core/mobilebridge"
	"localink/internal/core/storage"
	"localink/internal/core/transfer"
	"localink/internal/platform"
)

func (e *Engine) DownloadAttachment(attID string) error {
	r, err := e.running()
	if err != nil {
		return err
	}
	att, err := r.db.GetAttachment(r.ctx, attID)
	if err != nil {
		return err
	}
	msg, err := r.db.GetMessage(r.ctx, att.MsgID)
	if err != nil {
		return err
	}
	return r.blobs.Queue(r.ctx, msg.OriginDeviceID, attID, true)
}

func (e *Engine) CancelTransfer(attID string) {
	if r, err := e.running(); err == nil {
		r.blobs.CancelTransfer(attID)
	}
}

func (e *Engine) ActiveTransfers() []transfer.ActiveTransfer {
	if r, err := e.running(); err == nil {
		return r.blobs.ActiveTransfers()
	}
	return nil
}

func (e *Engine) RelinkAttachment(ctx context.Context, attID, newPath string) error {
	return e.RelinkNativeAttachment(ctx, attID, mobilebridge.NativeFileRef{Locator: newPath})
}

func (e *Engine) RelinkNativeAttachment(ctx context.Context, attID string, ref mobilebridge.NativeFileRef) error {
	r, err := e.running()
	if err != nil {
		return err
	}
	att, err := r.db.GetAttachment(ctx, attID)
	if err != nil {
		return err
	}
	msg, err := r.db.GetMessage(ctx, att.MsgID)
	if err != nil {
		return err
	}
	if r.isTransferring(attID) {
		return errors.New("attachment is being transferred")
	}
	if ref.Temporary {
		return errors.New("cannot relink an attachment to a temporary source")
	}
	candidate, err := r.nativeReference(ctx, ref)
	if err != nil {
		return err
	}
	quick := candidate.QuickFingerprint
	digest := func() (string, error) {
		if !mobilebridge.IsNativeLocator(candidate.Local.Locator) {
			return hashFile(candidate.Local.Locator)
		}
		h := blake3.New()
		_, err := io.CopyBuffer(h, &mobilebridge.ChunkReader{Context: ctx, Bridge: e.opts.Bridge, Locator: candidate.Local.Locator},
			make([]byte, transfer.ChunkSize))
		return hex.EncodeToString(h.Sum(nil)), err
	}
	state := storage.LocalRef
	if msg.OriginDeviceID == r.id.DeviceID {
		if quick != att.QuickFingerprint {
			att.FullBlake3 = ""
		}
		att.FileSize, att.QuickFingerprint = candidate.FileSize, quick
	} else {
		state = storage.Ready
		if att.FullBlake3 != "" {
			actual, err := digest()
			if err != nil || actual != att.FullBlake3 {
				return errors.Join(err, errors.New("selected file does not match the attachment digest"))
			}
		} else if quick != att.QuickFingerprint {
			return errors.New("selected file does not match the attachment fingerprint")
		} else if att.FullBlake3, err = digest(); err != nil {
			return err
		}
	}
	att.Local = candidate.Local
	att.Local.State = state
	if err := r.db.RelinkAttachment(ctx, att); err != nil {
		return err
	}
	e.emit(Event{Type: EventAttachment, AttID: attID, MsgID: att.MsgID})
	return nil
}

func (e *Engine) VerifyAttachmentsAsync(attIDs []string) {
	r, err := e.running()
	if err != nil || len(attIDs) == 0 {
		return
	}
	r.verifyMu.Lock()
	for _, id := range attIDs {
		r.verifyIDs[id] = struct{}{}
	}
	r.verifyMu.Unlock()
	select {
	case r.wakeVerify <- struct{}{}:
	default:
	}
}

func (r *runtime) verifyLoop() {
	for r.ctx.Err() == nil {
		select {
		case <-r.ctx.Done():
			return
		case <-r.wakeVerify:
		}
		r.verifyMu.Lock()
		ids := r.verifyIDs
		r.verifyIDs = make(map[string]struct{})
		r.verifyMu.Unlock()
		for id := range ids {
			if r.ctx.Err() != nil {
				return
			}
			if err := r.verify(id); err != nil && !errors.Is(err, storage.ErrNotFound) {
				r.engine.emit(Event{Type: EventError, AttID: id, Err: err})
			}
		}
	}
}

func (r *runtime) isTransferring(attID string) bool {
	for _, active := range r.blobs.ActiveTransfers() {
		if active.AttID == attID {
			return true
		}
	}
	return false
}

func (r *runtime) verify(attID string) error {
	a, err := r.db.GetAttachment(r.ctx, attID)
	if err != nil || a.Local.Locator == "" || r.isTransferring(attID) {
		return err
	}
	msg, err := r.db.GetMessage(r.ctx, a.MsgID)
	if err != nil {
		return err
	}
	local := a.Local
	if mobilebridge.IsNativeLocator(local.Locator) {
		return r.verifyNative(a, msg.OriginDeviceID == r.id.DeviceID)
	}
	info, statErr := os.Stat(local.Locator)
	if statErr != nil || !info.Mode().IsRegular() {
		local.State = storage.SourceMissing
	} else {
		fileID, err := platform.FileID(local.Locator)
		if err != nil {
			return err
		}
		if msg.OriginDeviceID == r.id.DeviceID {
			quick, err := storage.QuickFingerprintFile(local.Locator)
			if err != nil {
				return err
			}
			switch {
			case quick != a.QuickFingerprint:
				local.State = storage.SourceModified
			case local.Tier == storage.TierStaging:
				local.State = storage.StagingTemp
			default:
				local.State = storage.LocalRef
			}
		} else if info.Size() != a.FileSize {
			local.State = storage.SourceMissing
		} else if local.State != storage.Ready || local.FileID != fileID || local.LastVerifiedAt == nil || info.ModTime().UnixMilli() > *local.LastVerifiedAt {
			// Downloaded files have local mtimes, so their sender fingerprint is
			// not comparable. Rehash only on a changed stat or file ID.
			digest, err := hashFile(local.Locator)
			if err != nil {
				return err
			}
			local.State = storage.SourceMissing
			if digest == a.FullBlake3 {
				local.State = storage.Ready
			}
		}
		local.FileID = fileID
	}
	now := time.Now().UnixMilli()
	local.LastVerifiedAt = &now
	applied, err := r.db.UpdateVerifiedLocal(r.ctx, attID, local)
	if err != nil {
		return err
	}
	if applied && local.State != a.Local.State {
		r.engine.emit(Event{Type: EventAttachment, AttID: attID, MsgID: a.MsgID})
	}
	return nil
}

func (r *runtime) verifyNative(a storage.Attachment, outgoing bool) error {
	bridge := r.engine.opts.Bridge
	if bridge == nil {
		return nil
	}
	previous := a.Local.State
	quick, size, _, err := bridge.QuickFingerprint(r.ctx, a.Local.Locator)
	switch {
	case errors.Is(err, os.ErrNotExist), errors.Is(err, os.ErrPermission):
		a.Local.State = storage.SourceMissing
	case err != nil:
		return err
	case outgoing && quick != a.QuickFingerprint:
		a.Local.State = storage.SourceModified
	case outgoing:
		a.Local.State = storage.LocalRef
	case size != a.FileSize:
		a.Local.State = storage.SourceMissing
	default:
		a.Local.State = storage.Ready
	}
	now := time.Now().UnixMilli()
	a.Local.LastVerifiedAt = &now
	applied, err := r.db.UpdateVerifiedLocal(r.ctx, a.AttID, a.Local)
	if err != nil {
		return err
	}
	if applied && a.Local.State != previous {
		r.engine.emit(Event{Type: EventAttachment, AttID: a.AttID, MsgID: a.MsgID})
	}
	return nil
}

type StorageStats struct {
	DownloadedBytes, ThumbnailBytes, StagingBytes int64
}

func (e *Engine) StorageStats() (StorageStats, error) {
	r, err := e.running()
	if err != nil {
		return StorageStats{}, err
	}
	downloaded, err := r.db.StoredBytes(r.ctx, storage.TierDownloaded)
	if err != nil {
		return StorageStats{}, err
	}
	staged, err := r.db.StoredBytes(r.ctx, storage.TierStaging)
	return StorageStats{DownloadedBytes: downloaded, ThumbnailBytes: r.thumbs.Size(), StagingBytes: staged}, err
}

func (e *Engine) ClearCache() error {
	r, err := e.running()
	if err != nil {
		return err
	}
	return r.thumbs.Clear()
}
