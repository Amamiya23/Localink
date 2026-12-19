package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/HugoSmits86/nativewebp"
	"golang.org/x/image/draw"
	"golang.org/x/image/webp"
	"localink/internal/core/mobilebridge"
	"localink/internal/core/photo"
	"localink/internal/core/protocol"
	"localink/internal/core/storage"
	"localink/internal/platform"
)

func (e *Engine) SendText(ctx context.Context, peer, text string) (storage.Message, error) {
	r, err := e.running()
	if err != nil {
		return storage.Message{}, err
	}
	if strings.TrimSpace(text) == "" || len(text) > protocol.MaxFrameBytes {
		return storage.Message{}, errors.New("text is empty or exceeds the control frame limit")
	}
	return r.send(ctx, peer, storage.MessageText, text, nil)
}

func (e *Engine) SendFiles(ctx context.Context, peer string, paths []string) ([]storage.Message, error) {
	refs := make([]mobilebridge.NativeFileRef, 0, len(paths))
	for _, path := range paths {
		refs = append(refs, mobilebridge.NativeFileRef{Locator: path})
	}
	return e.SendNativeFiles(ctx, peer, refs)
}

// FileSendProgress reports files prepared from disk and files durably queued.
// Prepared and Queued can differ while image metadata is collected before a
// media group is inserted.
type FileSendProgress struct {
	Prepared int
	Queued   int
	Total    int
}

// SendFilesWithProgress is SendFiles with progress for UI batching.
func (e *Engine) SendFilesWithProgress(ctx context.Context, peer string, paths []string, progress func(FileSendProgress)) ([]storage.Message, error) {
	refs := make([]mobilebridge.NativeFileRef, 0, len(paths))
	for _, path := range paths {
		refs = append(refs, mobilebridge.NativeFileRef{Locator: path})
	}
	return e.sendNativeFiles(ctx, peer, refs, progress)
}

func (e *Engine) SendNativeFiles(ctx context.Context, peer string, refs []mobilebridge.NativeFileRef) ([]storage.Message, error) {
	return e.sendNativeFiles(ctx, peer, refs, nil)
}

func (e *Engine) sendNativeFiles(ctx context.Context, peer string, refs []mobilebridge.NativeFileRef, progress func(FileSendProgress)) ([]storage.Message, error) {
	r, err := e.running()
	if err != nil {
		return nil, err
	}
	saf := slices.ContainsFunc(refs, func(ref mobilebridge.NativeFileRef) bool { return ref.PersistentSAF && !ref.Temporary })
	if saf {
		r.safMu.Lock()
	}
	sent, err := r.sendNativeFiles(ctx, peer, refs, progress)
	if saf {
		r.safMu.Unlock()
		r.maintainSAF(ctx)
	}
	return sent, err
}

func (r *runtime) sendNativeFiles(ctx context.Context, peer string, refs []mobilebridge.NativeFileRef, progress func(FileSendProgress)) ([]storage.Message, error) {
	if len(refs) == 0 {
		return nil, errors.New("no files selected")
	}
	prepared, queued, total := 0, 0, len(refs)
	report := func() {
		if progress != nil {
			progress(FileSendProgress{Prepared: prepared, Queued: queued, Total: total})
		}
	}
	report()
	var images, files []storage.Attachment
	var sent []storage.Message
	for _, ref := range refs {
		if err := ctx.Err(); err != nil {
			return sent, err
		}
		if ref.Temporary {
			msg, err := r.sendStagedReference(ctx, peer, ref)
			if err != nil {
				return sent, err
			}
			sent = append(sent, msg)
			prepared, queued = prepared+1, queued+1
			report()
			continue
		}
		att, err := r.nativeReference(ctx, ref)
		if err != nil {
			return sent, err
		}
		prepared++
		report()
		if strings.HasPrefix(att.MIMEType, "image/") {
			images = append(images, att)
		} else {
			files = append(files, att)
		}
	}
	// Ten maximum-sized inline thumbnails plus metadata fit inside a v1 frame.
	for len(images) > 0 {
		n := min(10, len(images))
		msg, err := r.send(ctx, peer, storage.MessageMediaGroup, "", images[:n])
		if err != nil {
			return sent, err
		}
		sent = append(sent, msg)
		queued += n
		report()
		images = images[n:]
	}
	for _, file := range files {
		msg, err := r.send(ctx, peer, storage.MessageFile, "", []storage.Attachment{file})
		if err != nil {
			return sent, err
		}
		sent = append(sent, msg)
		queued++
		report()
	}
	return sent, nil
}

func (r *runtime) send(ctx context.Context, peer string, kind storage.MessageType, text string, attachments []storage.Attachment) (storage.Message, error) {
	r.sendMu.Lock()
	defer r.sendMu.Unlock()
	r.trustMu.Lock()
	defer r.trustMu.Unlock()
	if trusted, err := r.db.IsTrusted(ctx, peer); err != nil || !trusted {
		return storage.Message{}, errors.Join(err, errors.New("device is not trusted"))
	}
	conv := "peer_" + peer
	seq, err := r.db.GetWatermark(ctx, conv, r.id.DeviceID)
	if err != nil {
		return storage.Message{}, err
	}
	urls, otp := protocol.ExtractURLsAndOTP(text)
	urlJSON, err := json.Marshal(urls)
	if err != nil {
		return storage.Message{}, err
	}
	msg := storage.Message{MsgID: protocol.NewUUIDv7(), ConvID: conv, OriginDeviceID: r.id.DeviceID, OriginSeq: seq + 1,
		HLCTS: r.clock.Now(), MsgType: kind, TextContent: text, ExtractedURLsJSON: string(urlJSON), ExtractedOTP: otp, CreatedAt: time.Now().UnixMilli()}
	for i := range attachments {
		attachments[i].MsgID, attachments[i].SortOrder = msg.MsgID, int64(i)
	}
	wire := r.toWire(msg, attachments)
	// A stored message must fit in both MSG_PUSH and a one-message SYNC_RESP.
	if _, err := protocol.EncodeFrame(protocol.SYNCRESP, protocol.SyncResponse{Messages: []protocol.Message{wire}, HasMore: true, NextSinceSeq: msg.OriginSeq}); err != nil {
		return storage.Message{}, err
	}
	encoded, err := json.Marshal(wire)
	if err != nil || len(encoded)+257 > protocol.MaxFrameBytes {
		return storage.Message{}, errors.Join(err, errors.New("message exceeds the sync frame limit"))
	}
	inserted, err := r.db.InsertOutgoing(ctx, msg, attachments, protocol.NewUUIDv7())
	if err != nil || !inserted {
		return storage.Message{}, errors.Join(err, errors.New("message was not queued"))
	}
	r.engine.emit(Event{Type: EventMessages, PeerID: peer, MsgID: msg.MsgID})
	r.wakeOutbox()
	return msg, nil
}

func (r *runtime) wireMessage(ctx context.Context, msg storage.Message) (protocol.Message, error) {
	atts, err := r.db.ListAttachmentsByMessage(ctx, msg.MsgID)
	if err != nil {
		return protocol.Message{}, err
	}
	return r.toWire(msg, atts), nil
}

func (r *runtime) toWire(msg storage.Message, atts []storage.Attachment) protocol.Message {
	var urls []string
	_ = json.Unmarshal([]byte(msg.ExtractedURLsJSON), &urls)
	wire := protocol.Message{MsgID: msg.MsgID, OriginDeviceID: msg.OriginDeviceID, OriginSeq: msg.OriginSeq, HLCTS: msg.HLCTS,
		MsgType: string(msg.MsgType), TextContent: msg.TextContent, ExtractedURLs: urls, ExtractedOTP: msg.ExtractedOTP, CreatedAt: msg.CreatedAt}
	for _, a := range atts {
		item := protocol.Attachment{AttID: a.AttID, SortOrder: a.SortOrder, FileName: a.FileName, MIMEType: a.MIMEType,
			FileSize: a.FileSize, Width: a.Width, Height: a.Height, DurationMS: a.DurationMS, QuickFingerprint: a.QuickFingerprint,
			FullBlake3: a.FullBlake3, ThumbHash: a.ThumbHash, EphemeralSource: a.EphemeralSource}
		if a.ThumbHash != "" {
			if thumb, err := r.thumbs.Get(a.ThumbHash); err == nil && len(thumb) <= storage.MaxThumbBytes {
				item.Thumb = thumb
			}
		}
		wire.Attachments = append(wire.Attachments, item)
	}
	return wire
}

func (r *runtime) fileReference(path string) (storage.Attachment, error) {
	return r.fileReferenceWithMetadata(path, mobilebridge.NativeFileRef{})
}

func (r *runtime) fileReferenceWithMetadata(path string, ref mobilebridge.NativeFileRef) (storage.Attachment, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return storage.Attachment{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return storage.Attachment{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return storage.Attachment{}, errors.Join(err, errors.New("attachment must be a regular file"))
	}
	quick, err := storage.QuickFingerprintReader(f, info.Size(), info.ModTime().UnixNano())
	if err != nil {
		return storage.Attachment{}, err
	}
	fileID, err := platform.FileID(path)
	if err != nil {
		return storage.Attachment{}, err
	}
	now := time.Now().UnixMilli()
	mimeType := ref.MIME
	if mimeType == "" || mimeType == "application/octet-stream" {
		mimeType = fileMIME(f, path)
	}
	att := storage.Attachment{AttID: protocol.NewUUIDv7(), FileName: storage.SanitizeFilename(filepath.Base(path)),
		MIMEType: mimeType, FileSize: info.Size(), QuickFingerprint: quick,
		Local: storage.AttachmentLocal{State: storage.LocalRef, Tier: storage.TierReference, Locator: path, FileID: fileID, LastVerifiedAt: &now}}
	if strings.HasPrefix(att.MIMEType, "image/") {
		if mobilebridge.IsNativeLocator(ref.Locator) {
			r.applyNativeImageMetadata(&att, ref)
			return att, nil
		}
		thumb, width, height := thumbnail(f)
		if width > 0 && height > 0 {
			att.Width, att.Height = &width, &height
		}
		if len(thumb) > 0 {
			r.cacheThumbnail(&att, thumb)
		}
	}
	return att, nil
}

func (r *runtime) cacheThumbnail(att *storage.Attachment, data []byte) {
	hash := digestBytes(data)
	if err := r.thumbs.Put(hash, data); err != nil {
		r.engine.emit(Event{Type: EventError, AttID: att.AttID, Err: err})
		return
	}
	att.ThumbHash = hash
}

func fileMIME(f *os.File, path string) string {
	var header [512]byte
	n, _ := f.ReadAt(header[:], 0)
	sniffed := http.DetectContentType(header[:n])
	if strings.HasPrefix(sniffed, "image/") {
		return sniffed
	}
	if typed := mime.TypeByExtension(strings.ToLower(filepath.Ext(path))); typed != "" {
		return typed
	}
	return sniffed
}

func thumbnail(src io.ReadSeeker) ([]byte, int64, int64) {
	config, _, err := image.DecodeConfig(src)
	if err != nil || config.Width < 1 || config.Height < 1 {
		return nil, 0, 0
	}
	w, h := int64(config.Width), int64(config.Height)
	const maxSourcePixels = 32 * 1024 * 1024
	if w > maxSourcePixels/h {
		return nil, w, h
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return nil, w, h
	}
	img, err := photo.Decode(src)
	if err != nil {
		return nil, w, h
	}
	long := max(w, h)
	for size := min(long, 320); size >= 1; size = size * 3 / 4 {
		thumb := image.NewNRGBA(image.Rect(0, 0, int(max(1, w*size/long)), int(max(1, h*size/long))))
		draw.ApproxBiLinear.Scale(thumb, thumb.Bounds(), img, img.Bounds(), draw.Src, nil)
		var b bytes.Buffer
		if nativewebp.Encode(&b, thumb, nil) != nil {
			return nil, w, h
		}
		if b.Len() <= storage.MaxThumbBytes {
			return b.Bytes(), w, h
		}
	}
	return nil, w, h
}

func isThumb(data []byte) bool {
	config, err := webp.DecodeConfig(bytes.NewReader(data))
	return err == nil && config.Width > 0 && config.Height > 0 && max(config.Width, config.Height) <= 320
}

func (e *Engine) ListMessages(ctx context.Context, convID, beforeHLC string, limit int) ([]storage.Message, error) {
	r, err := e.running()
	if err != nil {
		return nil, err
	}
	return r.db.ListMessagesByConv(ctx, convID, beforeHLC, limit)
}

func (e *Engine) ListAllReceived(ctx context.Context, filter storage.ReceivedFilter) ([]storage.Message, error) {
	r, err := e.running()
	if err != nil {
		return nil, err
	}
	return r.db.ListAllReceived(ctx, filter)
}

func (e *Engine) SearchMessages(ctx context.Context, query, convID string, limit int) ([]storage.Message, error) {
	r, err := e.running()
	if err != nil {
		return nil, err
	}
	return r.db.SearchMessages(ctx, query, convID, limit)
}

func (e *Engine) MarkConversationRead(ctx context.Context, convID string) error {
	r, err := e.running()
	if err != nil {
		return err
	}
	if err := r.db.ClearUnread(ctx, convID); err != nil {
		return err
	}
	e.emit(Event{Type: EventMessages, PeerID: strings.TrimPrefix(convID, "peer_")})
	return nil
}

func (e *Engine) HideMessage(ctx context.Context, msgID string) error {
	r, err := e.running()
	if err != nil {
		return err
	}
	if err := r.db.HideMessageLocal(ctx, msgID); err != nil {
		return err
	}
	e.emit(Event{Type: EventMessages, MsgID: msgID})
	return nil
}

func (e *Engine) ListAttachments(ctx context.Context, msgID string) ([]storage.Attachment, error) {
	r, err := e.running()
	if err != nil {
		return nil, err
	}
	return r.db.ListAttachmentsByMessage(ctx, msgID)
}

func (e *Engine) LoadMessageDetails(ctx context.Context, messages []storage.Message, localID string) (map[string]storage.MessageDetails, error) {
	r, err := e.running()
	if err != nil {
		return nil, err
	}
	return r.db.LoadMessageDetails(ctx, messages, localID)
}

func (e *Engine) Thumbnail(hash string) ([]byte, error) {
	r, err := e.running()
	if err != nil {
		return nil, err
	}
	return r.thumbs.Get(hash)
}

func (e *Engine) DeliveryStatus(ctx context.Context, msgID, peer string) (storage.DeliveryStatus, error) {
	r, err := e.running()
	if err != nil {
		return "", err
	}
	return r.db.GetMessageDeliveryStatus(ctx, msgID, peer)
}
