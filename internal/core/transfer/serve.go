package transfer

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/zeebo/blake3"

	"localink/internal/core/protocol"
	"localink/internal/core/storage"
	"localink/internal/core/transport"
)

type sourceMetadata struct {
	Size  int64  `json:"file_size"`
	Quick string `json:"quick_fingerprint"`
	Mtime int64  `json:"mtime_ms"`
	MIME  string `json:"mime_type"`
}

type blobError struct {
	Code   string          `json:"code"`
	Latest *sourceMetadata `json:"latest,omitempty"`
}

type streamError struct{ error }

func (e streamError) Unwrap() error { return e.error }

func fail(w http.ResponseWriter, status int, code string, latest *sourceMetadata) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(blobError{code, latest})
	return errors.New(code)
}

func (m *Manager) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	peer, err := transport.PeerFromRequest(r)
	if err != nil || r.Method != http.MethodGet {
		_ = fail(w, http.StatusForbidden, "UNTRUSTED_PEER", nil)
		return
	}
	attID := strings.TrimPrefix(r.URL.Path, "/v1/blobs/")
	id, quick := r.URL.Query().Get("transfer_id"), r.URL.Query().Get("quick_fingerprint")
	if attID == "" || id == "" || len(id) > 128 || !validDigest(quick) {
		_ = fail(w, http.StatusBadRequest, "INVALID_REQUEST", nil)
		return
	}
	key := transferKey{peer.DeviceID, id, Send}
	m.mu.Lock()
	if m.closed || m.blocked[peer.DeviceID] {
		m.mu.Unlock()
		_ = fail(w, http.StatusForbidden, "UNTRUSTED_PEER", nil)
		return
	}
	n := 0
	for activeKey := range m.active {
		if activeKey.peer == key.peer && activeKey.direction == Send {
			n++
		}
	}
	if n >= MaxPerPeer || m.active[key] != nil {
		m.mu.Unlock()
		_ = fail(w, http.StatusServiceUnavailable, "PEER_BUSY", nil)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	a := &active{ActiveTransfer: ActiveTransfer{TransferID: id, AttID: attID, PeerDeviceID: key.peer, Direction: Send, StartedAt: time.Now()}, cancel: cancel}
	m.active[key] = a
	m.wg.Add(1)
	m.mu.Unlock()
	defer m.wg.Done()
	defer func() { m.remove(key, a, err) }()
	err = m.serveBlob(ctx, w, a, quick)
	var aborted streamError
	if errors.As(err, &aborted) {
		panic(http.ErrAbortHandler)
	}
}

func (m *Manager) serveBlob(ctx context.Context, w http.ResponseWriter, a *active, requested string) (retErr error) {
	db := m.opts.DB
	att, err := db.GetAttachment(ctx, a.AttID)
	if err != nil {
		if !errors.Is(err, storage.ErrNotFound) {
			return fail(w, http.StatusInternalServerError, "STORAGE_ERROR", nil)
		}
		return fail(w, http.StatusNotFound, "ATTACHMENT_NOT_FOUND", nil)
	}
	msg, err := db.GetMessage(ctx, att.MsgID)
	if err != nil || msg.ConvID != "peer_"+a.PeerDeviceID || msg.OriginDeviceID != m.opts.Identity.DeviceID {
		return fail(w, http.StatusNotFound, "ATTACHMENT_NOT_FOUND", nil)
	}
	source, err := m.openSource(ctx, att.Local.Locator)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, os.ErrPermission) {
			return fail(w, http.StatusServiceUnavailable, "PEER_BUSY", nil)
		}
		att.Local.State = storage.SourceMissing
		_ = db.UpdateLocalState(ctx, att.AttID, att.Local)
		return fail(w, http.StatusGone, "SOURCE_MISSING", nil)
	}
	defer source.close()
	quick, size := source.quick, source.size
	if quick != att.QuickFingerprint {
		if err := db.UpdateAttachmentSource(ctx, att.AttID, storage.SourceModified, size, quick, att.MIMEType); err != nil {
			return fail(w, http.StatusInternalServerError, "STORAGE_ERROR", nil)
		}
		att.FullBlake3 = ""
	}
	if quick != requested {
		return fail(w, http.StatusConflict, "SOURCE_MODIFIED", &sourceMetadata{size, quick, time.Unix(0, source.mtime).UnixMilli(), att.MIMEType})
	}
	m.mu.Lock()
	a.MsgID, a.FileName, a.TotalBytes = att.MsgID, att.FileName, size
	started := a.ActiveTransfer
	m.mu.Unlock()
	if m.opts.OnProgress != nil {
		m.opts.OnProgress(started)
	}
	defer m.beginMobileTransfer(a)()
	controller := http.NewResponseController(w)
	stop := context.AfterFunc(ctx, func() { _ = controller.SetWriteDeadline(time.Now()) })
	defer stop()
	w.Header().Set("Content-Type", "application/octet-stream")
	known := validDigest(att.FullBlake3)
	if known {
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		w.Header().Set(digestHeader, att.FullBlake3)
	} else {
		w.Header().Set("Trailer", digestHeader)
		w.Header().Set(sizeHeader, strconv.FormatInt(size, 10))
	}
	w.WriteHeader(http.StatusOK)
	defer func() {
		if retErr != nil {
			retErr = streamError{retErr}
		}
	}()
	if !known {
		if err := controller.Flush(); err != nil {
			return err
		}
	}
	hash := blake3.New()
	n, err := m.stream(ctx, a, io.MultiWriter(w, hash), source.reader, size)
	if err != nil || n != size {
		return fmt.Errorf("stream source: %w", errors.Join(err, io.ErrUnexpectedEOF))
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	if known && digest != att.FullBlake3 {
		_, _ = db.FinishSourceRead(ctx, att.AttID, quick, "")
		return errors.New("source changed during transmission")
	}
	if !source.unchanged() {
		return errors.New("source changed during transmission")
	}
	source.close()
	if applied, err := db.FinishSourceRead(ctx, att.AttID, quick, digest); err != nil || !applied {
		return errors.Join(err, errors.New("file source was updated before the digest was committed"))
	}
	if !known {
		w.Header().Set(digestHeader, digest)
		if m.opts.Control != nil {
			_ = m.opts.Control(ctx, a.PeerDeviceID, protocol.BLOBDIGEST, protocol.BlobDigest{
				TransferID: a.TransferID, AttID: att.AttID, FullBlake3: digest, FileSize: size,
			})
		}
	}
	return nil
}

func validDigest(s string) bool {
	if len(s) != 64 || s != strings.ToLower(s) {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func (m *Manager) stream(ctx context.Context, a *active, dst io.Writer, src io.Reader, limit int64) (int64, error) {
	buf := make([]byte, max(1, min(ChunkSize, limit)))
	src = io.LimitReader(src, limit)
	var total int64
	for ctx.Err() == nil {
		n, readErr := src.Read(buf)
		if n > 0 {
			written, writeErr := dst.Write(buf[:n])
			total += int64(written)
			m.progress(a, written)
			if writeErr != nil {
				return total, writeErr
			}
			if n != written {
				return total, io.ErrShortWrite
			}
		}
		if readErr != nil {
			if readErr == io.EOF {
				return total, nil
			}
			return total, readErr
		}
	}
	return total, ctx.Err()
}
