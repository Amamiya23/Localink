package storage

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/plugins/sqlite"
)

type MessageType string

const (
	MessageText       MessageType = "text"
	MessageMediaGroup MessageType = "media_group"
	MessageFile       MessageType = "file"
)

type Message struct {
	MsgID             string
	ConvID            string
	OriginDeviceID    string
	OriginSeq         int64
	HLCTS             string
	MsgType           MessageType
	TextContent       string
	ExtractedURLsJSON string
	ExtractedOTP      string
	LocalHidden       bool
	CreatedAt         int64
}

type MessageDetails struct {
	Attachments []Attachment
	Delivered   bool
}

// LoadMessageDetails fills the attachment and delivery fields for an already selected page.
func (d *DB) LoadMessageDetails(ctx context.Context, messages []Message, localID string) (map[string]MessageDetails, error) {
	const batchSize = 128
	details := make(map[string]MessageDetails)
	for batch := range slices.Chunk(messages, batchSize) {
		attachmentIDs := make([]any, 0, len(batch))
		outgoingIDs := make([]any, 0, len(batch))
		for _, msg := range batch {
			if msg.MsgType != MessageText {
				attachmentIDs = append(attachmentIDs, msg.MsgID)
			}
			if msg.OriginDeviceID == localID {
				outgoingIDs = append(outgoingIDs, msg.MsgID)
			}
		}
		if len(attachmentIDs) > 0 {
			rows, err := d.conn.Query(ctx, `SELECT `+attachmentColumns+` FROM attachments
				WHERE msg_id IN (`+messagePlaceholders(len(attachmentIDs))+`) ORDER BY msg_id, sort_order, att_id`, attachmentIDs...)
			if err != nil {
				return nil, err
			}
			for _, row := range rows.Values {
				attachment := decodeAttachment(row)
				entry := details[attachment.MsgID]
				entry.Attachments = append(entry.Attachments, attachment)
				details[attachment.MsgID] = entry
			}
		}
		if len(outgoingIDs) > 0 {
			rows, err := d.conn.Query(ctx, `SELECT m.msg_id FROM messages m
				JOIN conversations c ON c.conv_id = m.conv_id
				JOIN delivery_outbox o ON o.target_device_id = c.peer_device_id AND o.msg_id = m.msg_id
				WHERE m.msg_id IN (`+messagePlaceholders(len(outgoingIDs))+`) AND o.delivery_status = 'payload_acked'`, outgoingIDs...)
			if err != nil {
				return nil, err
			}
			for _, row := range rows.Values {
				id := row[0].(string)
				entry := details[id]
				entry.Delivered = true
				details[id] = entry
			}
		}
	}
	return details, nil
}

func messagePlaceholders(count int) string { return strings.Repeat("?,", count-1) + "?" }

const messageColumns = `m.msg_id, m.conv_id, m.origin_device_id, m.origin_seq, m.hlc_ts, m.msg_type,
	m.text_content, m.extracted_urls_json, m.extracted_otp, m.local_hidden, m.created_at`

func decodeMessage(row []any) Message {
	return Message{
		MsgID: row[0].(string), ConvID: row[1].(string), OriginDeviceID: row[2].(string), OriginSeq: row[3].(int64),
		HLCTS: row[4].(string), MsgType: MessageType(row[5].(string)), TextContent: stringValue(row[6]),
		ExtractedURLsJSON: stringValue(row[7]), ExtractedOTP: stringValue(row[8]),
		LocalHidden: row[9].(int64) != 0, CreatedAt: row[10].(int64),
	}
}

// InsertMessageWithAttachments reports whether the message was inserted.
// The sequence key is authoritative for duplicate deliveries.
func (d *DB) InsertMessageWithAttachments(ctx context.Context, msg Message, attachments []Attachment) (bool, error) {
	return d.insertMessage(ctx, msg, attachments, "", false)
}

func (d *DB) InsertOutgoing(ctx context.Context, msg Message, attachments []Attachment, outboxID string) (bool, error) {
	return d.insertMessage(ctx, msg, attachments, outboxID, false)
}

func (d *DB) InsertIncoming(ctx context.Context, msg Message, attachments []Attachment) (bool, error) {
	return d.insertMessage(ctx, msg, attachments, "", true)
}

func (d *DB) insertMessage(ctx context.Context, msg Message, attachments []Attachment, outboxID string, unread bool) (bool, error) {
	batch := make([]sqlite.Statement, 0, len(attachments)+4)
	batch = append(batch, sqlite.Statement{
		SQL: `INSERT INTO messages (msg_id, conv_id, origin_device_id, origin_seq, hlc_ts, msg_type,
			text_content, extracted_urls_json, extracted_otp, local_hidden, created_at)
			VALUES (?, ?, ?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), ?, ?)
			ON CONFLICT(conv_id, origin_device_id, origin_seq) DO NOTHING`,
		Args: []any{msg.MsgID, msg.ConvID, msg.OriginDeviceID, msg.OriginSeq, msg.HLCTS, msg.MsgType,
			msg.TextContent, msg.ExtractedURLsJSON, msg.ExtractedOTP, msg.LocalHidden, msg.CreatedAt},
	})
	// Every dependent statement writes one row if the preceding statement
	// wrote one. Using changes() keeps duplicate handling inside the batch.
	searchTerms := make([]string, 0, len(attachments)+1)
	searchTerms = append(searchTerms, msg.TextContent)
	for _, attachment := range attachments {
		if attachment.MsgID != "" && attachment.MsgID != msg.MsgID {
			return false, fmt.Errorf("attachment %q belongs to a different message", attachment.AttID)
		}
		batch = append(batch, insertAttachment(msg.MsgID, attachment))
		searchTerms = append(searchTerms, attachment.FileName)
	}
	batch = append(batch, sqlite.Statement{
		SQL:  `INSERT INTO messages_fts (msg_id, conv_id, searchable_text) SELECT ?, ?, ? WHERE changes() = 1`,
		Args: []any{msg.MsgID, msg.ConvID, strings.Join(searchTerms, "\n")},
	}, sqlite.Statement{
		SQL: `UPDATE conversations SET last_msg_id = (
			SELECT msg_id FROM messages WHERE conv_id = conversations.conv_id
			ORDER BY hlc_ts DESC, msg_id DESC LIMIT 1
		), updated_at = MAX(updated_at, ?), unread_count = unread_count + ? WHERE conv_id = ? AND changes() = 1`,
		Args: []any{msg.CreatedAt, unread, msg.ConvID},
	}, sqlite.Statement{
		SQL: `INSERT INTO sync_watermarks (conv_id, origin_device_id, max_seq, updated_at)
			SELECT ?, ?, MAX(0, ?), ? WHERE changes() = 1` + watermarkConflict,
		Args: []any{msg.ConvID, msg.OriginDeviceID, msg.OriginSeq, msg.CreatedAt},
	})
	if outboxID != "" {
		batch = append(batch, sqlite.Statement{
			SQL: `INSERT INTO delivery_outbox (outbox_id, msg_id, target_device_id, delivery_status, created_at, updated_at)
				SELECT ?, ?, peer_device_id, 'queued', ?, ? FROM conversations WHERE conv_id = ? AND changes() = 1`,
			Args: []any{outboxID, msg.MsgID, msg.CreatedAt, msg.CreatedAt, msg.ConvID},
		})
	}
	results, err := d.conn.Transaction(ctx, batch)
	if err != nil {
		return false, err
	}
	return results[0].Changes == 1, nil
}

func (d *DB) GetMessage(ctx context.Context, msgID string) (Message, error) {
	return queryOne(ctx, d, decodeMessage, `SELECT `+messageColumns+` FROM messages m WHERE m.msg_id = ?`, msgID)
}

func (d *DB) LatestHLC(ctx context.Context) (string, error) {
	return queryOne(ctx, d, func(row []any) string { return stringValue(row[0]) }, `SELECT MAX(hlc_ts) FROM messages`)
}

func (d *DB) ListMessagesByConv(ctx context.Context, convID, beforeHLC string, limit int) ([]Message, error) {
	sql := `SELECT ` + messageColumns + ` FROM messages m WHERE m.conv_id = ? AND m.local_hidden = 0`
	args := []any{convID}
	if beforeHLC != "" {
		sql += ` AND m.hlc_ts < ?`
		args = append(args, beforeHLC)
	}
	return queryList(ctx, d, decodeMessage, sql+` ORDER BY m.hlc_ts DESC, m.msg_id DESC LIMIT ?`, append(args, pageLimit(limit))...)
}

type ReceivedFilter struct {
	MsgType      MessageType
	HasLinks     bool
	PeerDeviceID string
	BeforeHLC    string
	Limit        int
}

const trustedMessageJoins = ` JOIN conversations c ON c.conv_id = m.conv_id
	JOIN devices d ON d.device_id = c.peer_device_id`
const trustedMessages = ` AND c.conv_type = 'trusted' AND d.trust_level = 'trusted'`

// ListAllReceived is the All Content view, including both directions of
// each mutually trusted conversation.
func (d *DB) ListAllReceived(ctx context.Context, filter ReceivedFilter) ([]Message, error) {
	sql := `SELECT ` + messageColumns + ` FROM messages m` + trustedMessageJoins + ` WHERE m.local_hidden = 0` + trustedMessages
	var args []any
	if filter.MsgType != "" {
		sql += ` AND m.msg_type = ?`
		args = append(args, filter.MsgType)
	}
	if filter.HasLinks {
		sql += ` AND json_array_length(CASE WHEN json_valid(m.extracted_urls_json) THEN m.extracted_urls_json END) > 0`
	}
	if filter.PeerDeviceID != "" {
		sql += ` AND c.peer_device_id = ?`
		args = append(args, filter.PeerDeviceID)
	}
	if filter.BeforeHLC != "" {
		sql += ` AND m.hlc_ts < ?`
		args = append(args, filter.BeforeHLC)
	}
	return queryList(ctx, d, decodeMessage, sql+` ORDER BY m.hlc_ts DESC, m.msg_id DESC LIMIT ?`, append(args, pageLimit(filter.Limit))...)
}

var likeEscape = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

func (d *DB) SearchMessages(ctx context.Context, query, convID string, limit int) ([]Message, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return []Message{}, nil
	}
	sql := `SELECT ` + messageColumns + ` FROM messages_fts JOIN messages m ON m.msg_id = messages_fts.msg_id`
	if convID == "" {
		sql += trustedMessageJoins
	}
	sql += ` WHERE m.local_hidden = 0`
	var args []any
	if utf8.RuneCountInString(query) < 3 {
		sql += ` AND messages_fts.searchable_text LIKE ? ESCAPE '!'`
		args = append(args, "%"+likeEscape.Replace(query)+"%")
	} else {
		sql += ` AND messages_fts MATCH ?`
		args = append(args, `"`+strings.ReplaceAll(query, `"`, `""`)+`"`)
	}
	if convID != "" {
		sql += ` AND m.conv_id = ?`
		args = append(args, convID)
	} else {
		sql += trustedMessages
	}
	return queryList(ctx, d, decodeMessage, sql+` ORDER BY m.hlc_ts DESC, m.msg_id DESC LIMIT ?`, append(args, pageLimit(limit))...)
}

// ListMessagesSinceSeq includes locally hidden messages for protocol sync.
// The caller sends only shared message fields and the associated metadata.
func (d *DB) ListMessagesSinceSeq(ctx context.Context, convID, originDeviceID string, sinceSeq int64, limit int) ([]Message, error) {
	return queryList(ctx, d, decodeMessage, `SELECT `+messageColumns+` FROM messages m
		WHERE m.conv_id = ? AND m.origin_device_id = ? AND m.origin_seq > ?
		ORDER BY m.origin_seq LIMIT ?`, convID, originDeviceID, sinceSeq, pageLimit(limit))
}

func (d *DB) HideMessageLocal(ctx context.Context, msgID string) error {
	return d.update(ctx, `UPDATE messages SET local_hidden = 1 WHERE msg_id = ?`, msgID)
}
