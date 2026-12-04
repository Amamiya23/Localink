package engine

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"time"

	"github.com/zeebo/blake3"
	"localink/internal/core/protocol"
	"localink/internal/core/storage"
)

func (r *runtime) hello(ctx context.Context, peer string) (protocol.Hello, error) {
	p := r.profile()
	watermarks := make(map[string]int64, 2)
	for _, origin := range []string{p.DeviceID, peer} {
		seq, err := r.db.GetWatermark(ctx, "peer_"+peer, origin)
		if err != nil {
			return protocol.Hello{}, err
		}
		watermarks[origin] = seq
	}
	return protocol.Hello{Version: 1, DeviceID: p.DeviceID, DisplayName: p.DisplayName,
		DeviceType: p.DeviceType, ListenPort: p.ListenPort, ConvWatermark: watermarks}, nil
}

func decodeControl(data json.RawMessage, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value)
}

func decodeAs[T any](data json.RawMessage, apply func(T) error) error {
	var value T
	if err := decodeControl(data, &value); err != nil {
		return err
	}
	return apply(value)
}

func (r *runtime) control(ctx context.Context, s *protocol.Session, f protocol.Frame) error {
	err := r.applyControl(ctx, s, f)
	if err != nil && ctx.Err() == nil {
		r.engine.emit(Event{Type: EventError, PeerID: s.PeerID, Err: fmt.Errorf("apply %s: %w", f.Type, err)})
	}
	return err
}

func (r *runtime) applyControl(ctx context.Context, s *protocol.Session, f protocol.Frame) error {
	if trusted, err := r.db.IsTrusted(ctx, s.PeerID); err != nil || !trusted {
		return errors.Join(err, errors.New("device is not trusted"))
	}
	switch f.Type {
	case protocol.HELLO:
		return decodeAs(f.Payload, func(h protocol.Hello) error { return r.remoteHello(ctx, s, h) })
	case protocol.MSGPUSH:
		return decodeAs(f.Payload, func(msg protocol.Message) error { return r.incoming(ctx, s, msg, false) })
	case protocol.MSGACK:
		return decodeAs(f.Payload, func(ack protocol.MessageAck) error {
			if err := r.db.AcknowledgeMessage(ctx, s.PeerID, ack.MsgID, ack.OriginSeq, time.Now().UnixMilli()); err != nil {
				return err
			}
			r.engine.emit(Event{Type: EventDelivery, PeerID: s.PeerID, MsgID: ack.MsgID})
			return nil
		})
	case protocol.MSGCONFLICT:
		return decodeAs(f.Payload, func(conflict protocol.MessageSequenceConflict) error { return r.resequence(ctx, s.PeerID, conflict) })
	case protocol.SYNCREQ:
		return decodeAs(f.Payload, func(req protocol.SyncRequest) error { return r.syncPage(ctx, s, req) })
	case protocol.SYNCRESP:
		return decodeAs(f.Payload, func(resp protocol.SyncResponse) error { return r.applyPage(ctx, s, resp) })
	case protocol.BLOBDIGEST:
		return decodeAs(f.Payload, func(digest protocol.BlobDigest) error {
			if !hashString(digest.FullBlake3) {
				return errors.New("invalid blob digest")
			}
			r.blobs.AcceptDigest(s.PeerID, digest)
			return nil
		})
	case protocol.PAYLOADACKED:
		return decodeAs(f.Payload, func(ack protocol.PayloadAck) error { return r.payloadAck(ctx, s.PeerID, ack) })
	case protocol.DEVICEUPDATE:
		return decodeAs(f.Payload, func(update protocol.DeviceUpdate) error { return r.seenPeer(ctx, s, update) })
	case protocol.ERROR:
		return decodeAs(f.Payload, func(signal protocol.SignalError) error {
			r.engine.emit(Event{Type: EventError, PeerID: s.PeerID, Err: errors.New(signal.Code + ": " + signal.Message)})
			return nil
		})
	default:
		return errors.New("unknown control frame type")
	}
}

func (r *runtime) resequence(ctx context.Context, peer string, conflict protocol.MessageSequenceConflict) error {
	if !protocol.IsUUIDv7(conflict.MsgID) || conflict.OriginSeq <= 0 ||
		conflict.ReceivedThrough < conflict.OriginSeq || conflict.ReceivedThrough == math.MaxInt64 {
		return errors.New("invalid message sequence conflict")
	}
	r.sendMu.Lock()
	defer r.sendMu.Unlock()
	err := r.db.ResequenceQueuedMessage(ctx, peer, r.id.DeviceID, conflict.MsgID,
		conflict.OriginSeq, conflict.ReceivedThrough, time.Now().UnixMilli())
	if err == nil {
		r.wakeOutbox()
	}
	return err
}

func (r *runtime) remoteHello(ctx context.Context, s *protocol.Session, h protocol.Hello) error {
	if h.DeviceType != "desktop" && h.DeviceType != "mobile" {
		return errors.New("invalid peer device type")
	}
	if err := r.seenPeer(ctx, s, protocol.DeviceUpdate{DisplayName: h.DisplayName, ListenPort: h.ListenPort}); err != nil {
		return err
	}
	seq, err := r.db.GetWatermark(ctx, "peer_"+s.PeerID, s.PeerID)
	if err != nil {
		return err
	}
	if h.ConvWatermark[s.PeerID] > seq {
		return s.Send(ctx, protocol.SYNCREQ, protocol.SyncRequest{SinceSeq: seq, Limit: 100})
	}
	return nil
}

func (r *runtime) replayReceipts(peer string) error {
	// A verified download remains a receipt even if its first ACK was lost
	// with the control connection. Receipts are idempotent on the sender.
	receipts, err := r.db.ListPayloadReceipts(r.ctx, peer)
	if err != nil {
		return err
	}
	for _, a := range receipts {
		if err := r.ws.Send(r.ctx, peer, protocol.PAYLOADACKED, protocol.PayloadAck{MsgID: a.MsgID, AttID: a.AttID, FullBlake3: a.FullBlake3}); err != nil {
			return err
		}
	}
	return nil
}

func (r *runtime) syncPage(ctx context.Context, s *protocol.Session, req protocol.SyncRequest) error {
	if req.SinceSeq < 0 {
		return errors.New("invalid sync sequence")
	}
	limit := req.Limit
	if limit < 1 || limit > 100 {
		limit = 100
	}
	messages, err := r.db.ListMessagesSinceSeq(ctx, "peer_"+s.PeerID, r.id.DeviceID, req.SinceSeq, limit+1)
	if err != nil {
		return err
	}
	budget := protocol.MaxFrameBytes - 256
	resp := protocol.SyncResponse{Messages: make([]protocol.Message, 0, min(limit, len(messages))), NextSinceSeq: req.SinceSeq}
	for _, msg := range messages[:min(limit, len(messages))] {
		wire, err := r.wireMessage(ctx, msg)
		if err != nil {
			return err
		}
		data, err := json.Marshal(wire)
		if err != nil {
			return err
		}
		if len(data)+1 > budget {
			if len(resp.Messages) == 0 {
				return errors.New("message does not fit in a sync page")
			}
			break
		}
		budget -= len(data) + 1
		resp.Messages = append(resp.Messages, wire)
		resp.NextSinceSeq = msg.OriginSeq
	}
	resp.HasMore = len(resp.Messages) < len(messages)
	return s.Send(ctx, protocol.SYNCRESP, resp)
}

func (r *runtime) applyPage(ctx context.Context, s *protocol.Session, resp protocol.SyncResponse) error {
	if len(resp.Messages) > 100 || resp.HasMore && len(resp.Messages) == 0 || resp.NextSinceSeq < 0 {
		return errors.New("invalid sync page")
	}
	var previous int64
	for i, msg := range resp.Messages {
		if msg.OriginSeq <= previous || i == len(resp.Messages)-1 && msg.OriginSeq != resp.NextSinceSeq {
			return errors.New("unordered sync page")
		}
		if err := r.incoming(ctx, s, msg, true); err != nil {
			return err
		}
		previous = msg.OriginSeq
	}
	if resp.HasMore {
		seq, err := r.db.GetWatermark(ctx, "peer_"+s.PeerID, s.PeerID)
		if err != nil {
			return err
		}
		return s.Send(ctx, protocol.SYNCREQ, protocol.SyncRequest{SinceSeq: seq, Limit: 100})
	}
	return nil
}

func (r *runtime) incoming(ctx context.Context, s *protocol.Session, wire protocol.Message, fromSync bool) error {
	if wire.OriginDeviceID != s.PeerID || wire.OriginSeq <= 0 || !protocol.IsUUIDv7(wire.MsgID) || wire.CreatedAt <= 0 {
		return errors.New("invalid message origin")
	}
	conv := "peer_" + s.PeerID
	seq, err := r.db.GetWatermark(ctx, conv, s.PeerID)
	if err != nil {
		return err
	}
	if !fromSync && wire.OriginSeq > seq && wire.OriginSeq-seq > 1 {
		return s.Send(ctx, protocol.SYNCREQ, protocol.SyncRequest{SinceSeq: seq, Limit: 100})
	}
	ack := protocol.MessageAck{MsgID: wire.MsgID, OriginSeq: wire.OriginSeq}
	if wire.OriginSeq <= seq {
		msg, err := r.db.GetMessage(ctx, wire.MsgID)
		if errors.Is(err, storage.ErrNotFound) {
			return s.Send(ctx, protocol.MSGCONFLICT, protocol.MessageSequenceConflict{MessageAck: ack, ReceivedThrough: seq})
		}
		if err != nil {
			return err
		}
		if msg.ConvID != conv || msg.OriginDeviceID != s.PeerID || msg.OriginSeq != wire.OriginSeq {
			return errors.New("message ID does not match its stored origin")
		}
		return s.Send(ctx, protocol.MSGACK, ack)
	}
	kind := storage.MessageType(wire.MsgType)
	if kind == storage.MessageText && len(wire.Attachments) != 0 || kind != storage.MessageText && kind != storage.MessageFile && kind != storage.MessageMediaGroup ||
		kind != storage.MessageText && len(wire.Attachments) == 0 {
		return errors.New("invalid message type or attachments")
	}
	if len(wire.HLCTS) != 24+len(s.PeerID) || !strings.HasSuffix(wire.HLCTS, s.PeerID) {
		return errors.New("invalid message clock identity")
	}
	if _, err := r.clock.Receive(wire.HLCTS); err != nil {
		return err
	}
	urls, err := json.Marshal(wire.ExtractedURLs)
	if err != nil {
		return err
	}
	msg := storage.Message{MsgID: wire.MsgID, ConvID: conv, OriginDeviceID: s.PeerID, OriginSeq: wire.OriginSeq, HLCTS: wire.HLCTS,
		MsgType: kind, TextContent: wire.TextContent, ExtractedURLsJSON: string(urls), ExtractedOTP: wire.ExtractedOTP, CreatedAt: wire.CreatedAt}
	atts := make([]storage.Attachment, 0, len(wire.Attachments))
	for _, item := range wire.Attachments {
		if !protocol.IsUUIDv7(item.AttID) || item.FileSize < 0 || item.FileName == "" || !hashString(item.QuickFingerprint) ||
			item.FullBlake3 != "" && !hashString(item.FullBlake3) || item.ThumbHash != "" && !hashString(item.ThumbHash) ||
			len(item.Thumb) > storage.MaxThumbBytes {
			return errors.New("invalid attachment metadata")
		}
		if len(item.Thumb) != 0 {
			if !isThumb(item.Thumb) || item.ThumbHash != digestBytes(item.Thumb) {
				return errors.New("invalid inline thumbnail")
			}
			if err := r.thumbs.Put(item.ThumbHash, item.Thumb); err != nil {
				r.engine.emit(Event{Type: EventError, Err: err})
			}
		}
		atts = append(atts, storage.Attachment{AttID: item.AttID, MsgID: msg.MsgID, SortOrder: item.SortOrder,
			FileName: storage.SanitizeFilename(item.FileName), MIMEType: item.MIMEType, FileSize: item.FileSize,
			Width: item.Width, Height: item.Height, DurationMS: item.DurationMS, QuickFingerprint: item.QuickFingerprint,
			FullBlake3: item.FullBlake3, ThumbHash: item.ThumbHash, EphemeralSource: item.EphemeralSource})
	}
	inserted, err := r.db.InsertIncoming(ctx, msg, atts)
	if err != nil {
		return err
	}
	ackErr := s.Send(ctx, protocol.MSGACK, ack)
	if inserted {
		r.engine.emit(Event{Type: EventMessages, PeerID: s.PeerID, MsgID: msg.MsgID})
		for _, att := range atts {
			if err := r.blobs.Queue(r.ctx, s.PeerID, att.AttID, false); err != nil {
				r.engine.emit(Event{Type: EventError, PeerID: s.PeerID, AttID: att.AttID, Err: err})
			}
		}
	}
	return ackErr
}

func hashString(value string) bool {
	b, err := hex.DecodeString(value)
	return err == nil && len(b) == 32 && value == strings.ToLower(value)
}

func digestBytes(data []byte) string {
	h := blake3.Sum256(data)
	return hex.EncodeToString(h[:])
}

func (r *runtime) payloadAck(ctx context.Context, peer string, ack protocol.PayloadAck) error {
	if !hashString(ack.FullBlake3) {
		return errors.New("invalid payload acknowledgement")
	}
	added, err := r.db.AcknowledgeAttachment(ctx, peer, ack.MsgID, ack.AttID, ack.FullBlake3, time.Now().UnixMilli())
	if err != nil || !added {
		return err
	}
	r.engine.emit(Event{Type: EventDelivery, PeerID: peer, MsgID: ack.MsgID, AttID: ack.AttID})
	a, err := r.db.GetAttachment(ctx, ack.AttID)
	if err != nil {
		return err
	}
	switch a.Local.Tier {
	case storage.TierStaging:
		r.stagingMu.Lock()
		defer r.stagingMu.Unlock()
		return r.governStaging(ctx, time.Now(), 0, stagingSoftLimit, stagingHardLimit)
	case storage.TierReference:
		if a.Local.FileID == storage.SAFFileID {
			r.maintainSAF(ctx)
		}
	}
	return nil
}

func (r *runtime) wakeOutbox() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *runtime) maintain() {
	interval := r.engine.opts.OutboxInterval
	if interval <= 0 {
		interval = time.Second
	}
	outbox := time.NewTicker(interval)
	defer outbox.Stop()
	window := time.NewTicker(time.Second)
	defer window.Stop()
	var storageTick <-chan time.Time
	if r.deviceType == "mobile" {
		r.maintainMobileStorage()
		gc := time.NewTicker(time.Minute)
		defer gc.Stop()
		storageTick = gc.C
	}
	var previous uint64
	for {
		select {
		case <-r.ctx.Done():
			return
		case <-storageTick:
			r.maintainMobileStorage()
		case <-r.wake:
			r.flushOutbox()
		case <-outbox.C:
			r.flushOutbox()
		case <-window.C:
			if version := r.pair.Revision(); version != previous {
				previous = version
				r.updateDiscovery()
				r.engine.emit(Event{Type: EventPairing})
			}
		}
	}
}

func (r *runtime) flushOutbox() {
	peers, err := r.db.ListDevices(r.ctx, storage.TrustTrusted)
	if err != nil {
		return
	}
	for _, peer := range peers {
		if !r.ws.PeerOnline(peer.DeviceID) {
			continue
		}
		r.mu.Lock()
		replay := r.receiptPeers[peer.DeviceID]
		delete(r.receiptPeers, peer.DeviceID)
		r.mu.Unlock()
		if replay {
			if err := r.replayReceipts(peer.DeviceID); err != nil && !errors.Is(err, protocol.ErrOffline) {
				r.engine.emit(Event{Type: EventError, PeerID: peer.DeviceID, Err: err})
			}
		}
		now := time.Now()
		pending, err := r.db.ListPendingForTarget(r.ctx, peer.DeviceID, now.UnixMilli(), 100)
		if err != nil {
			r.engine.emit(Event{Type: EventError, PeerID: peer.DeviceID, Err: err})
			continue
		}
		for _, entry := range pending {
			msg, err := r.db.GetMessage(r.ctx, entry.MsgID)
			if err != nil {
				break
			}
			wire, err := r.wireMessage(r.ctx, msg)
			if err != nil {
				break
			}
			if err := r.ws.Send(r.ctx, peer.DeviceID, protocol.MSGPUSH, wire); err != nil {
				break
			}
			next := now.Add(time.Duration(1<<min(entry.RetryCount, 4)) * time.Second).UnixMilli()
			_ = r.db.MarkFailed(r.ctx, entry.OutboxID, now.UnixMilli(), &next)
		}
	}
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := blake3.New()
	if _, err := io.CopyBuffer(h, struct{ io.Reader }{f}, make([]byte, 64<<10)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
