package storage

import "github.com/egoist/mygo/plugins/sqlite"

var schema = []sqlite.Statement{
	{SQL: `CREATE TABLE IF NOT EXISTS devices (
		device_id TEXT PRIMARY KEY,
		display_name TEXT NOT NULL,
		device_type TEXT NOT NULL CHECK (device_type IN ('desktop', 'mobile')),
		public_key_spki BLOB NOT NULL,
		trust_level TEXT NOT NULL CHECK (trust_level IN ('trusted', 'blocked', 'temporary')),
		last_known_ip TEXT,
		last_known_port INTEGER,
		last_seen_at INTEGER NOT NULL,
		created_at INTEGER NOT NULL
	)`},
	{SQL: `CREATE TABLE IF NOT EXISTS conversations (
		conv_id TEXT PRIMARY KEY,
		conv_type TEXT NOT NULL CHECK (conv_type IN ('trusted', 'temporary')),
		peer_device_id TEXT NOT NULL UNIQUE REFERENCES devices(device_id),
		unread_count INTEGER NOT NULL DEFAULT 0,
		last_msg_id TEXT,
		updated_at INTEGER NOT NULL
	)`},
	{SQL: `CREATE TABLE IF NOT EXISTS messages (
		msg_id TEXT PRIMARY KEY,
		conv_id TEXT NOT NULL REFERENCES conversations(conv_id),
		origin_device_id TEXT NOT NULL,
		origin_seq INTEGER NOT NULL,
		hlc_ts TEXT NOT NULL,
		msg_type TEXT NOT NULL CHECK (msg_type IN ('text', 'media_group', 'file')),
		text_content TEXT,
		extracted_urls_json TEXT,
		extracted_otp TEXT,
		local_hidden INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL,
		UNIQUE (conv_id, origin_device_id, origin_seq)
	)`},
	{SQL: `CREATE INDEX IF NOT EXISTS idx_messages_conv_hlc ON messages(conv_id, hlc_ts DESC)`},
	{SQL: `CREATE INDEX IF NOT EXISTS idx_messages_all_hlc ON messages(hlc_ts DESC) WHERE local_hidden = 0`},
	{SQL: `CREATE VIRTUAL TABLE IF NOT EXISTS messages_fts USING fts5(
		msg_id UNINDEXED,
		conv_id UNINDEXED,
		searchable_text,
		tokenize = 'trigram'
	)`},
	{SQL: `CREATE TABLE IF NOT EXISTS attachments (
		att_id TEXT PRIMARY KEY,
		msg_id TEXT NOT NULL REFERENCES messages(msg_id) ON DELETE CASCADE,
		sort_order INTEGER NOT NULL DEFAULT 0,
		file_name TEXT NOT NULL,
		mime_type TEXT NOT NULL,
		file_size INTEGER NOT NULL,
		width INTEGER,
		height INTEGER,
		duration_ms INTEGER,
		quick_fingerprint TEXT NOT NULL,
		full_blake3 TEXT,
		thumb_hash TEXT,
		ephemeral_source INTEGER NOT NULL DEFAULT 0,
		local_state TEXT NOT NULL CHECK (local_state IN (
			'LOCAL_REF', 'STAGING_TEMP', 'REMOTE_ONLY', 'READY', 'SOURCE_MODIFIED', 'SOURCE_MISSING'
		)),
		storage_tier TEXT NOT NULL CHECK (storage_tier IN (
			'none', 'tier1_ref', 'tier2_staging', 'downloaded', 'system_album'
		)),
		local_locator TEXT,
		local_file_id TEXT,
		pause_reason TEXT,
		last_verified_at INTEGER
	)`},
	{SQL: `CREATE INDEX IF NOT EXISTS idx_attachments_msg ON attachments(msg_id, sort_order)`},
	{SQL: `CREATE INDEX IF NOT EXISTS idx_attachments_tier ON attachments(storage_tier, last_verified_at)`},
	{SQL: `CREATE TABLE IF NOT EXISTS sync_watermarks (
		conv_id TEXT NOT NULL REFERENCES conversations(conv_id),
		origin_device_id TEXT NOT NULL,
		max_seq INTEGER NOT NULL DEFAULT 0,
		updated_at INTEGER NOT NULL,
		PRIMARY KEY (conv_id, origin_device_id)
	)`},
	{SQL: `CREATE TABLE IF NOT EXISTS delivery_outbox (
		outbox_id TEXT PRIMARY KEY,
		msg_id TEXT NOT NULL REFERENCES messages(msg_id) ON DELETE CASCADE,
		target_device_id TEXT NOT NULL REFERENCES devices(device_id),
		delivery_status TEXT NOT NULL CHECK (delivery_status IN ('queued', 'pushed_meta', 'payload_acked', 'failed')),
		retry_count INTEGER NOT NULL DEFAULT 0,
		next_retry_at INTEGER,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	)`},
	{SQL: `CREATE INDEX IF NOT EXISTS idx_outbox_target ON delivery_outbox(target_device_id, delivery_status)`},
	{SQL: `CREATE INDEX IF NOT EXISTS idx_outbox_target_message ON delivery_outbox(target_device_id, msg_id)`},
	{SQL: `CREATE TABLE IF NOT EXISTS payload_receipts (
		outbox_id TEXT NOT NULL REFERENCES delivery_outbox(outbox_id) ON DELETE CASCADE,
		att_id TEXT NOT NULL REFERENCES attachments(att_id) ON DELETE CASCADE,
		PRIMARY KEY (outbox_id, att_id)
	)`},
	{SQL: `CREATE TABLE IF NOT EXISTS device_aliases (
		device_id TEXT PRIMARY KEY REFERENCES devices(device_id) ON DELETE CASCADE,
		alias TEXT NOT NULL
	)`},
	{SQL: `CREATE TABLE IF NOT EXISTS app_settings (
		key TEXT PRIMARY KEY,
		value_json TEXT NOT NULL,
		updated_at INTEGER NOT NULL
	)`},
}
