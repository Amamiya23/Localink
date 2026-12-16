package engine

import (
	"context"
	"errors"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"

	"localink/internal/core/mobilebridge"
	"localink/internal/core/protocol"
	"localink/internal/core/storage"
	"localink/internal/core/transfer"
)

const (
	stagingSoftLimit = 200 << 20
	stagingHardLimit = 500 << 20
	stagingTTL       = 24 * time.Hour
	safHistoryLimit  = 400
)

func (e *Engine) MobileBridge() mobilebridge.Bridge { return e.opts.Bridge }

func (r *runtime) nativeReference(ctx context.Context, ref mobilebridge.NativeFileRef) (storage.Attachment, error) {
	if !mobilebridge.IsNativeLocator(ref.Locator) {
		return r.fileReference(ref.Locator)
	}
	b := r.engine.opts.Bridge
	if b == nil {
		return storage.Attachment{}, mobilebridge.ErrUnsupported
	}
	quick, size, _, err := b.QuickFingerprint(ctx, ref.Locator)
	if err != nil {
		return storage.Attachment{}, err
	}
	if !hashString(quick) || size < 0 || ref.Name == "" {
		return storage.Attachment{}, errors.New("invalid native file reference")
	}
	mimeType := ref.MIME
	if mimeType == "" {
		mimeType = mime.TypeByExtension(strings.ToLower(filepath.Ext(ref.Name)))
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	now := time.Now().UnixMilli()
	att := storage.Attachment{AttID: protocol.NewUUIDv7(), FileName: storage.SanitizeFilename(ref.Name),
		MIMEType: mimeType, FileSize: size, QuickFingerprint: quick,
		Local: storage.AttachmentLocal{State: storage.LocalRef, Tier: storage.TierReference, Locator: ref.Locator, LastVerifiedAt: &now}}
	if ref.PersistentSAF {
		att.Local.FileID = storage.SAFFileID
	}
	r.applyNativeImageMetadata(&att, ref)
	return att, nil
}

func (r *runtime) applyNativeImageMetadata(att *storage.Attachment, ref mobilebridge.NativeFileRef) {
	if ref.Width > 0 && ref.Height > 0 {
		att.Width, att.Height = &ref.Width, &ref.Height
	}
	if len(ref.Thumbnail) <= storage.MaxThumbBytes && isThumb(ref.Thumbnail) {
		r.cacheThumbnail(att, ref.Thumbnail)
	}
}

func (r *runtime) sendStagedReference(ctx context.Context, peer string, ref mobilebridge.NativeFileRef) (storage.Message, error) {
	var src io.Reader
	var size int64
	if mobilebridge.IsNativeLocator(ref.Locator) {
		if r.engine.opts.Bridge == nil {
			return storage.Message{}, mobilebridge.ErrUnsupported
		}
		_, fileSize, _, err := r.engine.opts.Bridge.QuickFingerprint(ctx, ref.Locator)
		if err != nil {
			return storage.Message{}, err
		}
		src = &mobilebridge.ChunkReader{Context: ctx, Bridge: r.engine.opts.Bridge, Locator: ref.Locator}
		size = fileSize
	} else {
		f, err := os.Open(ref.Locator)
		if err != nil {
			return storage.Message{}, err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			return storage.Message{}, errors.Join(err, errors.New("staging source must be a regular file"))
		}
		src, size = f, info.Size()
		if ref.Name == "" {
			ref.Name = filepath.Base(ref.Locator)
		}
	}
	return r.sendStaged(ctx, peer, ref, src, size)
}

func (r *runtime) sendStaged(ctx context.Context, peer string, ref mobilebridge.NativeFileRef, src io.Reader, size int64) (storage.Message, error) {
	if size < 0 || size > stagingHardLimit {
		return storage.Message{}, errors.New("file exceeds the staging quota")
	}
	r.stagingMu.Lock()
	defer r.stagingMu.Unlock()
	if err := r.governStaging(ctx, time.Now(), size, stagingSoftLimit, stagingHardLimit); err != nil {
		return storage.Message{}, err
	}
	dir := filepath.Join(r.userDataDir, "staging")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return storage.Message{}, err
	}
	name := storage.SanitizeFilename(ref.Name)
	path := filepath.Join(dir, protocol.NewUUIDv7()+filepath.Ext(name))
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return storage.Message{}, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(path)
		}
	}()
	written, err := io.CopyBuffer(f, io.LimitReader(src, size), make([]byte, transfer.ChunkSize))
	if err := errors.Join(err, f.Close(), ctx.Err()); err != nil {
		return storage.Message{}, err
	}
	if written != size {
		return storage.Message{}, io.ErrUnexpectedEOF
	}
	att, err := r.fileReferenceWithMetadata(path, ref)
	if err != nil {
		return storage.Message{}, err
	}
	att.FileName, att.EphemeralSource = name, true
	att.Local.State, att.Local.Tier = storage.StagingTemp, storage.TierStaging
	kind := storage.MessageFile
	if strings.HasPrefix(att.MIMEType, "image/") {
		kind = storage.MessageMediaGroup
	}
	msg, err := r.send(ctx, peer, kind, "", []storage.Attachment{att})
	keep = err == nil
	return msg, err
}

func (r *runtime) releaseStaging(ctx context.Context, entry storage.StagingEntry) error {
	dir := filepath.Join(r.userDataDir, "staging")
	path, err := filepath.Rel(dir, entry.Path)
	if err != nil || !filepath.IsLocal(path) || filepath.Base(path) != path || path == "." {
		return errors.New("staging locator is outside the managed directory")
	}
	if err := os.Remove(entry.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := r.db.UpdateLocalState(ctx, entry.AttID, storage.AttachmentLocal{State: storage.SourceMissing, Tier: storage.TierNone}); err != nil {
		return err
	}
	r.engine.emit(Event{Type: EventAttachment, AttID: entry.AttID, MsgID: entry.MsgID})
	return nil
}

// governStaging runs while stagingMu is held. Crossing the hard watermark
// evicts delivered files first, oldest first within each group.
func (r *runtime) governStaging(ctx context.Context, now time.Time, incoming, soft, hard int64) error {
	entries, err := r.db.StagingEntries(ctx)
	if err != nil {
		return err
	}
	remaining := entries[:0]
	total := incoming
	for _, entry := range entries {
		if entry.CreatedAt <= now.Add(-stagingTTL).UnixMilli() {
			if err := r.releaseStaging(ctx, entry); err != nil {
				return err
			}
			continue
		}
		total += entry.Size
		remaining = append(remaining, entry)
	}
	if total <= hard {
		return nil
	}
	for _, entry := range remaining {
		if total <= max(soft, incoming) || !entry.Acknowledged && total <= hard {
			break
		}
		if err := r.releaseStaging(ctx, entry); err != nil {
			return err
		}
		total -= entry.Size
	}
	return nil
}

func (r *runtime) maintainMobileStorage() {
	r.stagingMu.Lock()
	err := r.governStaging(r.ctx, time.Now(), 0, stagingSoftLimit, stagingHardLimit)
	r.stagingMu.Unlock()
	if err != nil {
		r.engine.emit(Event{Type: EventError, Err: err})
	}
	r.maintainSAF(r.ctx)
}

func (r *runtime) cleanStagingOrphans(ctx context.Context) error {
	dir := filepath.Join(r.userDataDir, "staging")
	files, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	entries, err := r.db.StagingEntries(ctx)
	if err != nil {
		return err
	}
	referenced := make(map[string]bool, len(entries))
	for _, entry := range entries {
		referenced[entry.Path] = true
	}
	for _, file := range files {
		path := filepath.Join(dir, file.Name())
		if !file.IsDir() && !referenced[path] {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

func (r *runtime) maintainSAF(ctx context.Context) {
	b := r.engine.opts.Bridge
	if b == nil {
		return
	}
	r.safMu.Lock()
	defer r.safMu.Unlock()
	grants, err := r.db.SAFGrants(ctx)
	if err == nil {
		history := 0
		for _, grant := range grants {
			if !grant.Protected {
				history++
			}
		}
		for _, grant := range grants {
			if history <= safHistoryLimit {
				break
			}
			if grant.Protected {
				continue
			}
			if err = b.ReleaseSAF(ctx, grant.Locator); err != nil {
				break
			}
			if err = r.db.MarkSAFReleased(ctx, grant.Locator); err != nil {
				break
			}
			history--
			r.engine.emit(Event{Type: EventAttachment})
		}
	}
	if err != nil {
		r.engine.emit(Event{Type: EventError, Err: err})
	}
}
