package storage

import (
	"context"

	"github.com/egoist/mygo/plugins/sqlite"
)

type LocalState string

const (
	LocalRef       LocalState = "LOCAL_REF"
	StagingTemp    LocalState = "STAGING_TEMP"
	RemoteOnly     LocalState = "REMOTE_ONLY"
	Ready          LocalState = "READY"
	SourceModified LocalState = "SOURCE_MODIFIED"
	SourceMissing  LocalState = "SOURCE_MISSING"
)

type StorageTier string

const (
	TierNone        StorageTier = "none"
	TierReference   StorageTier = "tier1_ref"
	TierStaging     StorageTier = "tier2_staging"
	TierDownloaded  StorageTier = "downloaded"
	TierSystemAlbum StorageTier = "system_album"
)

type AttachmentLocal struct {
	State          LocalState
	Tier           StorageTier
	Locator        string
	FileID         string
	PauseReason    string
	LastVerifiedAt *int64
}

type Attachment struct {
	AttID            string
	MsgID            string
	SortOrder        int64
	FileName         string
	MIMEType         string
	FileSize         int64
	Width            *int64
	Height           *int64
	DurationMS       *int64
	QuickFingerprint string
	FullBlake3       string
	ThumbHash        string
	EphemeralSource  bool
	Local            AttachmentLocal `json:"-"`
}

const attachmentColumns = `att_id, msg_id, sort_order, file_name, mime_type, file_size,
	width, height, duration_ms, quick_fingerprint, full_blake3, thumb_hash, ephemeral_source,
	local_state, storage_tier, local_locator, local_file_id, pause_reason, last_verified_at`

func decodeAttachment(row []any) Attachment {
	return Attachment{
		AttID: row[0].(string), MsgID: row[1].(string), SortOrder: row[2].(int64),
		FileName: row[3].(string), MIMEType: row[4].(string), FileSize: row[5].(int64),
		Width: intPointer(row[6]), Height: intPointer(row[7]), DurationMS: intPointer(row[8]),
		QuickFingerprint: row[9].(string), FullBlake3: stringValue(row[10]), ThumbHash: stringValue(row[11]),
		EphemeralSource: row[12].(int64) != 0,
		Local: AttachmentLocal{
			State: LocalState(row[13].(string)), Tier: StorageTier(row[14].(string)), Locator: stringValue(row[15]),
			FileID: stringValue(row[16]), PauseReason: stringValue(row[17]), LastVerifiedAt: intPointer(row[18]),
		},
	}
}

func insertAttachment(msgID string, a Attachment) sqlite.Statement {
	local := a.Local
	if local.State == "" {
		local.State = RemoteOnly
	}
	if local.Tier == "" {
		local.Tier = TierNone
	}
	return sqlite.Statement{
		SQL: `INSERT INTO attachments (` + attachmentColumns + `)
			SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?,
			NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), ? WHERE changes() = 1`,
		Args: []any{a.AttID, msgID, a.SortOrder, a.FileName, a.MIMEType, a.FileSize,
			intArg(a.Width), intArg(a.Height), intArg(a.DurationMS), a.QuickFingerprint,
			a.FullBlake3, a.ThumbHash, a.EphemeralSource, local.State, local.Tier,
			local.Locator, local.FileID, local.PauseReason, intArg(local.LastVerifiedAt)},
	}
}

func (d *DB) GetAttachment(ctx context.Context, attID string) (Attachment, error) {
	return queryOne(ctx, d, decodeAttachment, `SELECT `+attachmentColumns+` FROM attachments WHERE att_id = ?`, attID)
}

func (d *DB) ListAttachmentsByMessage(ctx context.Context, msgID string) ([]Attachment, error) {
	return queryList(ctx, d, decodeAttachment, `SELECT `+attachmentColumns+` FROM attachments
		WHERE msg_id = ? ORDER BY sort_order, att_id`, msgID)
}

func (d *DB) UpdateLocalState(ctx context.Context, attID string, local AttachmentLocal) error {
	return d.update(ctx, `UPDATE attachments SET local_state = ?, storage_tier = ?, local_locator = NULLIF(?, ''),
		local_file_id = NULLIF(?, ''), pause_reason = NULLIF(?, ''), last_verified_at = ? WHERE att_id = ?`,
		local.State, local.Tier, local.Locator, local.FileID, local.PauseReason, intArg(local.LastVerifiedAt), attID)
}

// UpdateVerifiedLocal applies a viewport check only while its locator is current.
func (d *DB) UpdateVerifiedLocal(ctx context.Context, attID string, local AttachmentLocal) (bool, error) {
	result, err := d.conn.Execute(ctx, `UPDATE attachments SET local_state = ?, local_file_id = NULLIF(?, ''),
		last_verified_at = ?, full_blake3 = CASE WHEN ? = 'SOURCE_MODIFIED' THEN NULL ELSE full_blake3 END
		WHERE att_id = ? AND storage_tier = ? AND local_locator = ?`,
		local.State, local.FileID, intArg(local.LastVerifiedAt), local.State, attID, local.Tier, local.Locator)
	return err == nil && result.Changes == 1, err
}

func (d *DB) SetFullBlake3(ctx context.Context, attID, digest string) error {
	return d.update(ctx, `UPDATE attachments SET full_blake3 = NULLIF(?, '') WHERE att_id = ?`, digest, attID)
}

func (d *DB) FinishSourceRead(ctx context.Context, attID, quick, digest string) (bool, error) {
	res, err := d.conn.Execute(ctx, `UPDATE attachments SET full_blake3 = NULLIF(?, ''),
		local_state = CASE WHEN ? = '' THEN local_state WHEN storage_tier = 'tier2_staging' THEN 'STAGING_TEMP' ELSE 'LOCAL_REF' END
		WHERE att_id = ? AND quick_fingerprint = ? AND storage_tier IN ('tier1_ref', 'tier2_staging')`, digest, digest, attID, quick)
	return err == nil && res.Changes == 1, err
}

func (d *DB) UpdateAttachmentSource(ctx context.Context, attID string, state LocalState, size int64, quick, mime string) error {
	return d.update(ctx, `UPDATE attachments SET local_state = ?, file_size = ?, quick_fingerprint = ?, mime_type = ?,
		full_blake3 = NULL, pause_reason = NULL WHERE att_id = ?`, state, size, quick, mime, attID)
}

func (d *DB) CommitDownload(ctx context.Context, attID, path, fileID, digest string, at int64) error {
	return d.update(ctx, `UPDATE attachments SET local_state = 'READY', storage_tier = 'downloaded',
		local_locator = ?, local_file_id = ?, full_blake3 = ?, pause_reason = NULL, last_verified_at = ? WHERE att_id = ?`,
		path, fileID, digest, at, attID)
}

func (d *DB) CommitAlbum(ctx context.Context, attID, locator, digest string, at int64) error {
	return d.update(ctx, `UPDATE attachments SET local_state = 'READY', storage_tier = 'system_album',
		local_locator = ?, local_file_id = NULL, full_blake3 = ?, pause_reason = NULL, last_verified_at = ? WHERE att_id = ?`,
		locator, digest, at, attID)
}

func (d *DB) RelinkAttachment(ctx context.Context, a Attachment) error {
	return d.update(ctx, `UPDATE attachments SET file_size = ?, quick_fingerprint = ?, full_blake3 = NULLIF(?, ''),
		local_state = ?, storage_tier = ?, local_locator = ?, local_file_id = ?, pause_reason = NULL,
		last_verified_at = ? WHERE att_id = ?`, a.FileSize, a.QuickFingerprint, a.FullBlake3,
		a.Local.State, a.Local.Tier, a.Local.Locator, a.Local.FileID, intArg(a.Local.LastVerifiedAt), a.AttID)
}

func (d *DB) ListPayloadReceipts(ctx context.Context, peerID string) ([]Attachment, error) {
	return queryList(ctx, d, decodeAttachment, `SELECT `+attachmentColumns+` FROM attachments WHERE msg_id IN (
		SELECT msg_id FROM messages WHERE conv_id = ? AND origin_device_id = ?)
		AND local_state = 'READY' AND full_blake3 IS NOT NULL`, "peer_"+peerID, peerID)
}

func (d *DB) StoredBytes(ctx context.Context, tier StorageTier) (int64, error) {
	return queryOne(ctx, d, func(row []any) int64 { return intValue(row[0]) },
		`SELECT COALESCE(SUM(file_size), 0) FROM attachments WHERE storage_tier = ?
			AND (storage_tier = 'tier2_staging' OR local_state = 'READY')`, tier)
}

func (d *DB) MarkSourceModified(ctx context.Context, attID string) error {
	return d.update(ctx, `UPDATE attachments SET local_state = 'SOURCE_MODIFIED', full_blake3 = NULL, pause_reason = NULL
		WHERE att_id = ?`, attID)
}

func (d *DB) ListByStorageTier(ctx context.Context, tier StorageTier, limit int) ([]Attachment, error) {
	return queryList(ctx, d, decodeAttachment, `SELECT `+attachmentColumns+` FROM attachments
		WHERE storage_tier = ? ORDER BY last_verified_at, att_id LIMIT ?`, tier, pageLimit(limit))
}
