package storage

import (
	"context"
)

// SAFFileID identifies explicitly persisted document grants. MediaStore assets
// also have content:// locators, so the URI scheme alone cannot identify a grant.
const SAFFileID = "android-saf"

type StagingEntry struct {
	AttID, MsgID, Path string
	Size, CreatedAt    int64
	Acknowledged       bool
}

func (d *DB) StagingEntries(ctx context.Context) ([]StagingEntry, error) {
	return queryList(ctx, d, func(row []any) StagingEntry {
		return StagingEntry{stringValue(row[0]), stringValue(row[1]), stringValue(row[2]),
			intValue(row[3]), intValue(row[4]), intValue(row[5]) != 0}
	}, `SELECT a.att_id, a.msg_id, a.local_locator, a.file_size, m.created_at, NOT EXISTS (
		SELECT 1 FROM delivery_outbox o WHERE o.msg_id = a.msg_id AND NOT EXISTS (
			SELECT 1 FROM payload_receipts r WHERE r.outbox_id = o.outbox_id AND r.att_id = a.att_id)) AS acknowledged
		FROM attachments a JOIN messages m ON m.msg_id = a.msg_id WHERE a.storage_tier = 'tier2_staging'
		ORDER BY acknowledged DESC, COALESCE(a.last_verified_at, m.created_at), a.att_id`)
}

type SAFGrant struct {
	Locator   string
	Protected bool
}

func (d *DB) SAFGrants(ctx context.Context) ([]SAFGrant, error) {
	return queryList(ctx, d, func(row []any) SAFGrant {
		return SAFGrant{stringValue(row[0]), intValue(row[1]) != 0}
	}, `SELECT a.local_locator, MAX(EXISTS (
		SELECT 1 FROM delivery_outbox o WHERE o.msg_id = a.msg_id AND o.delivery_status != 'payload_acked'))
		FROM attachments a JOIN messages m ON m.msg_id = a.msg_id
		WHERE a.storage_tier = 'tier1_ref' AND a.local_file_id = ? AND a.local_locator IS NOT NULL
		GROUP BY a.local_locator ORDER BY MAX(COALESCE(a.last_verified_at, m.created_at)), a.local_locator`, SAFFileID)
}

func (d *DB) MarkSAFReleased(ctx context.Context, locator string) error {
	return d.update(ctx, `UPDATE attachments SET local_state = 'SOURCE_MISSING', storage_tier = 'none',
		local_locator = NULL, local_file_id = NULL WHERE storage_tier = 'tier1_ref' AND local_file_id = ? AND local_locator = ?`, SAFFileID, locator)
}
