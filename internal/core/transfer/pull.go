package transfer

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"syscall"
	"time"

	"github.com/zeebo/blake3"
	"localink/internal/core/protocol"
	"localink/internal/core/storage"
	"localink/internal/core/transport"
	"localink/internal/platform"
)

var (
	errBusy        = errors.New("PEER_BUSY")
	errSafetyValve = errors.New(SafetyValve)
)

func (m *Manager) Queue(ctx context.Context, peer, attID string, manual bool) error {
	att, err := m.opts.DB.GetAttachment(ctx, attID)
	if err != nil {
		return err
	}
	msg, err := m.opts.DB.GetMessage(ctx, att.MsgID)
	if err != nil {
		return err
	}
	if msg.ConvID != "peer_"+peer || msg.OriginDeviceID != peer {
		return errors.New("attachment is not from this peer")
	}
	if att.Local.State == storage.Ready || !manual && att.Local.State != storage.RemoteOnly {
		return nil
	}
	if trusted, err := m.opts.DB.IsTrusted(ctx, peer); err != nil || !trusted {
		return errors.Join(err, errors.New("attachment peer is not trusted"))
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.blocked[peer] {
		return context.Canceled
	}
	if m.pending[attID] {
		if manual {
			items := m.queued[peer]
			for i := range items {
				if items[i].att == attID {
					items[i].manual = true
				}
			}
		}
		return nil
	}
	m.pending[attID] = true
	m.queued[peer] = append(m.queued[peer], download{peer, attID, manual})
	m.schedule(peer)
	return nil
}

// schedule runs with mu held. Only the head of a peer's queue can claim a slot.
func (m *Manager) schedule(peer string) {
	for !m.closed && !m.blocked[peer] && m.running[peer] < MaxPerPeer && len(m.queued[peer]) > 0 {
		job := m.queued[peer][0]
		m.queued[peer] = m.queued[peer][1:]
		if len(m.queued[peer]) == 0 {
			delete(m.queued, peer)
		}
		m.running[peer]++
		ctx, cancel := context.WithCancel(m.ctx)
		id := protocol.NewUUIDv7()
		key := transferKey{peer, id, Receive}
		a := &active{ActiveTransfer: ActiveTransfer{TransferID: id, AttID: job.att, PeerDeviceID: peer,
			Direction: Receive, StartedAt: time.Now()}, cancel: cancel, digest: make(chan protocol.BlobDigest, 1)}
		m.active[key] = a
		m.wg.Go(func() {
			err := m.pull(ctx, a, job.manual)
			m.remove(key, a, err)
		})
	}
}

func (m *Manager) pull(ctx context.Context, a *active, manual bool) error {
	db := m.opts.DB
	att, err := db.GetAttachment(ctx, a.AttID)
	if err != nil {
		return err
	}
	if att.Local.State == storage.Ready {
		return nil
	}
	p := m.opts.Policy()
	if !manual && !ShouldAutoPull("", p.DeviceType, att.FileSize, p.LazyPullThresholdMB) {
		return nil
	}
	if !manual && p.DeviceType == "desktop" {
		if err := os.MkdirAll(p.ReceiveDir, 0o700); err != nil {
			return err
		}
		var lowSpace bool
		if p.MinFreeGB > 0 {
			free, err := m.opts.FreeSpace(p.ReceiveDir)
			lowSpace = err != nil || free < uint64(limitBytes(p.MinFreeGB, 1<<30))
		}
		if lowSpace || p.MaxFileGB > 0 && att.FileSize > limitBytes(p.MaxFileGB, 1<<30) {
			att.Local.PauseReason = SafetyValve
			if err := db.UpdateLocalState(ctx, att.AttID, att.Local); err != nil {
				return err
			}
			return errSafetyValve
		}
	}
	if err := db.UpdateLocalState(ctx, att.AttID, storage.AttachmentLocal{State: storage.RemoteOnly, Tier: storage.TierNone}); err != nil {
		return err
	}
	m.mu.Lock()
	a.MsgID, a.FileName, a.TotalBytes = att.MsgID, att.FileName, att.FileSize
	started := a.ActiveTransfer
	m.mu.Unlock()
	if m.opts.OnProgress != nil {
		m.opts.OnProgress(started)
	}
	defer m.beginMobileTransfer(a)()
	for _, delay := range []time.Duration{0, 500 * time.Millisecond, time.Second, 2 * time.Second, 5 * time.Second} {
		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
		err = m.pullOnce(ctx, a, att, p)
		if !errors.Is(err, errBusy) {
			return err
		}
	}
	return err
}

func (m *Manager) client(ctx context.Context, peer string) (peerHTTP, error) {
	endpoint, err := m.opts.Resolve(ctx, peer)
	if err != nil {
		return peerHTTP{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.blocked[peer] || ctx.Err() != nil {
		return peerHTTP{}, context.Canceled
	}
	if existing, ok := m.clients[peer]; ok {
		if reflect.DeepEqual(existing.options, endpoint) {
			return existing, nil
		}
		existing.client.CloseIdleConnections()
	}
	client, base := transport.HTTPClient(m.opts.Identity, peer, endpoint)
	c := peerHTTP{endpoint, client, base}
	m.clients[peer] = c
	return c, nil
}

func (m *Manager) pullOnce(ctx context.Context, a *active, att storage.Attachment, policy Policy) error {
	c, err := m.client(ctx, a.PeerDeviceID)
	if err != nil {
		return err
	}
	query := url.Values{"quick_fingerprint": {att.QuickFingerprint}, "transfer_id": {a.TransferID}}
	address := c.base + "/v1/blobs/" + url.PathEscape(att.AttID) + "?" + query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	res, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return m.handleBlobError(ctx, att, res)
	}
	expected := res.ContentLength
	if expected < 0 {
		expected, err = strconv.ParseInt(res.Header.Get(sizeHeader), 10, 64)
	}
	if err != nil || expected != att.FileSize || expected < 0 || expected == 1<<63-1 {
		return errors.New("invalid blob size")
	}
	target, err := m.receiveTarget(ctx, a, att, policy)
	if err != nil {
		return err
	}
	defer target.abort()
	hash := blake3.New()
	n, err := m.stream(ctx, a, io.MultiWriter(target, hash), res.Body, expected+1)
	if err != nil {
		return err
	}
	if n != expected {
		return fmt.Errorf("blob size mismatch: got %d bytes, expected %d", n, expected)
	}
	digest := res.Header.Get(digestHeader)
	if digest == "" {
		digest = res.Trailer.Get(digestHeader)
	}
	if digest == "" {
		timer := time.NewTimer(m.opts.DigestTimeout)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return errors.New("blob digest timed out")
		case frame := <-a.digest:
			digest = frame.FullBlake3
		}
	}
	if digest != hex.EncodeToString(hash.Sum(nil)) {
		return errors.New("blob BLAKE3 mismatch")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := target.finish(digest); err != nil {
		return err
	}
	m.mu.Lock()
	a.Received = true
	m.mu.Unlock()
	if m.opts.Control != nil {
		_ = m.opts.Control(ctx, a.PeerDeviceID, protocol.PAYLOADACKED, protocol.PayloadAck{MsgID: a.MsgID, AttID: att.AttID, FullBlake3: digest})
	}
	return nil
}

func (m *Manager) handleBlobError(ctx context.Context, att storage.Attachment, res *http.Response) error {
	var body blobError
	_ = json.NewDecoder(io.LimitReader(res.Body, 8192)).Decode(&body)
	switch res.StatusCode {
	case http.StatusConflict:
		if v := body.Latest; body.Code == "SOURCE_MODIFIED" && v != nil && v.Size >= 0 && validDigest(v.Quick) {
			return errors.Join(errors.New(body.Code), m.opts.DB.UpdateAttachmentSource(ctx, att.AttID, storage.SourceModified, v.Size, v.Quick, v.MIME))
		}
	case http.StatusGone:
		return errors.Join(errors.New("SOURCE_MISSING"), m.opts.DB.UpdateLocalState(ctx, att.AttID,
			storage.AttachmentLocal{State: storage.SourceMissing, Tier: storage.TierNone}))
	case http.StatusServiceUnavailable:
		if body.Code == "PEER_BUSY" {
			return errBusy
		}
	}
	return fmt.Errorf("blob request returned HTTP %d (%s)", res.StatusCode, body.Code)
}

func (m *Manager) commit(ctx context.Context, part, dir string, att storage.Attachment, digest string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dst, err := storage.UniqueFilePath(dir, att.FileName)
	if err != nil {
		return err
	}
	if err := publishFile(ctx, part, dst); err != nil {
		_ = os.Remove(dst)
		return err
	}
	fileID, err := platform.FileID(dst)
	if err == nil {
		err = m.opts.DB.CommitDownload(ctx, att.AttID, dst, fileID, digest, time.Now().UnixMilli())
	}
	if err != nil {
		_ = os.Remove(dst)
	}
	return err
}

func publishFile(ctx context.Context, src, dst string) error {
	err := os.Rename(src, dst)
	if !errors.Is(err, syscall.EXDEV) && !differentVolume(err) {
		return err
	}
	// Copy to an unpublished file on the destination volume, then publish it.
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	file, err := os.CreateTemp(filepath.Dir(dst), ".localink-*.part")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = io.CopyBuffer(file, struct{ io.Reader }{in}, make([]byte, ChunkSize))
	if err := errors.Join(err, file.Close(), ctx.Err()); err != nil {
		return err
	}
	return os.Rename(file.Name(), dst)
}
