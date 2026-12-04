package storage

import (
	"context"
	"errors"
)

const watermarkConflict = ` ON CONFLICT(conv_id, origin_device_id) DO UPDATE SET
	max_seq = excluded.max_seq, updated_at = MAX(sync_watermarks.updated_at, excluded.updated_at)
	WHERE excluded.max_seq > sync_watermarks.max_seq`

func (d *DB) GetWatermark(ctx context.Context, convID, originDeviceID string) (int64, error) {
	decode := func(row []any) int64 { return row[0].(int64) }
	seq, err := queryOne(ctx, d, decode, `SELECT max_seq FROM sync_watermarks WHERE conv_id = ? AND origin_device_id = ?`,
		convID, originDeviceID)
	if errors.Is(err, ErrNotFound) {
		return 0, nil
	}
	return seq, err
}

func (d *DB) AdvanceWatermark(ctx context.Context, convID, originDeviceID string, seq, updatedAt int64) error {
	return d.update(ctx, `INSERT INTO sync_watermarks (conv_id, origin_device_id, max_seq, updated_at)
		VALUES (?, ?, MAX(0, ?), ?)`+watermarkConflict, convID, originDeviceID, seq, updatedAt)
}
