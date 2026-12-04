package storage

import (
	"context"

	"github.com/egoist/mygo/plugins/sqlite"
)

type DeliveryStatus string

const (
	DeliveryQueued       DeliveryStatus = "queued"
	DeliveryPushedMeta   DeliveryStatus = "pushed_meta"
	DeliveryPayloadAcked DeliveryStatus = "payload_acked"
	DeliveryFailed       DeliveryStatus = "failed"
)

type OutboxEntry struct {
	OutboxID       string
	MsgID          string
	TargetDeviceID string
	Status         DeliveryStatus
	RetryCount     int64
	NextRetryAt    *int64
	CreatedAt      int64
	UpdatedAt      int64
}

const outboxColumns = `outbox_id, msg_id, target_device_id, delivery_status, retry_count,
	next_retry_at, created_at, updated_at`

func decodeOutbox(row []any) OutboxEntry {
	return OutboxEntry{
		OutboxID: row[0].(string), MsgID: row[1].(string), TargetDeviceID: row[2].(string),
		Status: DeliveryStatus(row[3].(string)), RetryCount: row[4].(int64), NextRetryAt: intPointer(row[5]),
		CreatedAt: row[6].(int64), UpdatedAt: row[7].(int64),
	}
}

func (d *DB) EnqueueOutbox(ctx context.Context, outboxID, msgID, targetID string, createdAt int64) error {
	return d.update(ctx, `INSERT INTO delivery_outbox (outbox_id, msg_id, target_device_id, delivery_status, created_at, updated_at)
		SELECT ?, ?, ?, 'queued', ?, ? WHERE NOT EXISTS (
			SELECT 1 FROM delivery_outbox WHERE target_device_id = ? AND msg_id = ?
		)`, outboxID, msgID, targetID, createdAt, createdAt, targetID, msgID)
}

// ListPendingForTarget contains only due entries still awaiting metadata ACK.
func (d *DB) ListPendingForTarget(ctx context.Context, targetID string, nowMS int64, limit int) ([]OutboxEntry, error) {
	return queryList(ctx, d, decodeOutbox, `SELECT `+outboxColumns+` FROM delivery_outbox
		WHERE target_device_id = ? AND delivery_status = 'queued' AND (next_retry_at IS NULL OR next_retry_at <= ?)
		ORDER BY created_at, outbox_id LIMIT ?`, targetID, nowMS, pageLimit(limit))
}

func (d *DB) MarkPushedMeta(ctx context.Context, outboxID string, at int64) error {
	return d.update(ctx, `UPDATE delivery_outbox SET delivery_status = CASE WHEN EXISTS (
			SELECT 1 FROM attachments WHERE msg_id = delivery_outbox.msg_id
		) THEN 'pushed_meta' ELSE 'payload_acked' END, next_retry_at = NULL, updated_at = MAX(updated_at, ?)
		WHERE outbox_id = ? AND delivery_status IN ('queued', 'failed')`, at, outboxID)
}

// MarkPayloadAcked applies a message-level ACK after all attachments are acknowledged.
func (d *DB) MarkPayloadAcked(ctx context.Context, outboxID string, at int64) error {
	return d.update(ctx, `UPDATE delivery_outbox SET delivery_status = 'payload_acked', next_retry_at = NULL,
		updated_at = MAX(updated_at, ?) WHERE outbox_id = ? AND delivery_status != 'payload_acked'`, at, outboxID)
}

// MarkFailed schedules another metadata retry when nextRetryAt is present,
// or records a terminal failure when it is nil.
func (d *DB) MarkFailed(ctx context.Context, outboxID string, at int64, nextRetryAt *int64) error {
	if nextRetryAt != nil {
		return d.update(ctx, `UPDATE delivery_outbox SET retry_count = retry_count + 1, next_retry_at = ?,
			updated_at = MAX(updated_at, ?) WHERE outbox_id = ? AND delivery_status = 'queued'`, *nextRetryAt, at, outboxID)
	}
	return d.update(ctx, `UPDATE delivery_outbox SET delivery_status = 'failed', retry_count = retry_count + 1,
		next_retry_at = NULL, updated_at = MAX(updated_at, ?) WHERE outbox_id = ? AND delivery_status IN ('queued', 'pushed_meta')`, at, outboxID)
}

func (d *DB) GetMessageDeliveryStatus(ctx context.Context, msgID, targetID string) (DeliveryStatus, error) {
	decode := func(row []any) DeliveryStatus { return DeliveryStatus(row[0].(string)) }
	return queryOne(ctx, d, decode, `SELECT delivery_status FROM delivery_outbox WHERE target_device_id = ? AND msg_id = ?`, targetID, msgID)
}

func (d *DB) AcknowledgeMessage(ctx context.Context, peerID, msgID string, originSeq, at int64) error {
	return d.update(ctx, `UPDATE delivery_outbox SET delivery_status = CASE WHEN EXISTS (
			SELECT 1 FROM attachments WHERE msg_id = delivery_outbox.msg_id
		) THEN 'pushed_meta' ELSE 'payload_acked' END, next_retry_at = NULL, updated_at = MAX(updated_at, ?)
		WHERE target_device_id = ? AND msg_id = ? AND delivery_status IN ('queued', 'failed')
		AND EXISTS (SELECT 1 FROM messages WHERE msg_id = ? AND origin_seq = ?)`, at, peerID, msgID, msgID, originSeq)
}

// ResequenceQueuedMessage moves only the rejected version of a still-pending message.
func (d *DB) ResequenceQueuedMessage(ctx context.Context, peerID, originID, msgID string, rejectedSeq, receivedThrough, at int64) error {
	_, err := d.conn.Transaction(ctx, []sqlite.Statement{{
		SQL: `UPDATE messages SET origin_seq = MAX(?, COALESCE((
				SELECT max_seq FROM sync_watermarks WHERE conv_id = messages.conv_id AND origin_device_id = messages.origin_device_id
			), 0)) + 1
			WHERE msg_id = ? AND conv_id = ? AND origin_device_id = ? AND origin_seq = ?
			AND EXISTS (SELECT 1 FROM delivery_outbox WHERE msg_id = messages.msg_id AND target_device_id = ? AND delivery_status = 'queued')`,
		Args: []any{receivedThrough, msgID, "peer_" + peerID, originID, rejectedSeq, peerID},
	}, {
		SQL: `INSERT INTO sync_watermarks (conv_id, origin_device_id, max_seq, updated_at)
			SELECT conv_id, origin_device_id, origin_seq, ? FROM messages WHERE msg_id = ? AND changes() = 1` + watermarkConflict,
		Args: []any{at, msgID},
	}, {
		SQL: `UPDATE delivery_outbox SET retry_count = 0, next_retry_at = NULL, updated_at = MAX(updated_at, ?)
			WHERE msg_id = ? AND target_device_id = ? AND changes() = 1`,
		Args: []any{at, msgID, peerID},
	}})
	return err
}

// AcknowledgeAttachment records each verified receipt once and advances the
// outbox only when all attachments have a receipt from this target.
func (d *DB) AcknowledgeAttachment(ctx context.Context, peerID, msgID, attID, digest string, at int64) (bool, error) {
	results, err := d.conn.Transaction(ctx, []sqlite.Statement{{
		SQL: `INSERT INTO payload_receipts (outbox_id, att_id)
			SELECT o.outbox_id, a.att_id FROM delivery_outbox o JOIN attachments a ON a.msg_id = o.msg_id
			WHERE o.target_device_id = ? AND o.msg_id = ? AND a.att_id = ? AND a.full_blake3 = ?
			ON CONFLICT(outbox_id, att_id) DO NOTHING`,
		Args: []any{peerID, msgID, attID, digest},
	}, {
		SQL: `UPDATE delivery_outbox SET delivery_status = 'payload_acked', next_retry_at = NULL, updated_at = MAX(updated_at, ?)
			WHERE target_device_id = ? AND msg_id = ? AND delivery_status != 'payload_acked' AND changes() = 1
			AND NOT EXISTS (SELECT 1 FROM attachments a WHERE a.msg_id = ? AND NOT EXISTS (
				SELECT 1 FROM payload_receipts p WHERE p.outbox_id = delivery_outbox.outbox_id AND p.att_id = a.att_id))`,
		Args: []any{at, peerID, msgID, msgID},
	}})
	if err != nil {
		return false, err
	}
	return results[0].Changes == 1, nil
}
