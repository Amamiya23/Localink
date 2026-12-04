package storage

import "context"

type ConversationType string

const (
	ConversationTrusted   ConversationType = "trusted"
	ConversationTemporary ConversationType = "temporary"
)

type Conversation struct {
	ConvID       string
	ConvType     ConversationType
	PeerDeviceID string
	UnreadCount  int64
	LastMsgID    string
	UpdatedAt    int64
}

type ConversationSummary struct {
	Conversation
	PeerDisplayName string
	PeerDeviceType  string
	PeerTrustLevel  TrustLevel
	LastMessage     *MessageSummary
}

type MessageSummary struct {
	MsgID       string
	MsgType     MessageType
	TextContent string
	CreatedAt   int64
}

const conversationColumns = `c.conv_id, c.conv_type, c.peer_device_id, c.unread_count, c.last_msg_id, c.updated_at`

func decodeConversation(row []any) Conversation {
	return Conversation{
		ConvID: row[0].(string), ConvType: ConversationType(row[1].(string)), PeerDeviceID: row[2].(string),
		UnreadCount: row[3].(int64), LastMsgID: stringValue(row[4]), UpdatedAt: row[5].(int64),
	}
}

func (d *DB) EnsureConversation(ctx context.Context, peerDeviceID string, kind ConversationType, updatedAt int64) (Conversation, error) {
	convID := "peer_" + peerDeviceID
	err := d.update(ctx, `INSERT INTO conversations (conv_id, conv_type, peer_device_id, updated_at)
		VALUES (?, ?, ?, ?) ON CONFLICT(conv_id) DO UPDATE SET conv_type = excluded.conv_type
		WHERE conversations.conv_type = 'temporary' AND excluded.conv_type = 'trusted'`, convID, kind, peerDeviceID, updatedAt)
	if err != nil {
		return Conversation{}, err
	}
	return d.GetConversation(ctx, convID)
}

func (d *DB) GetConversation(ctx context.Context, convID string) (Conversation, error) {
	return queryOne(ctx, d, decodeConversation, `SELECT `+conversationColumns+` FROM conversations c WHERE c.conv_id = ?`, convID)
}

func (d *DB) ListConversations(ctx context.Context) ([]ConversationSummary, error) {
	decode := func(row []any) ConversationSummary {
		summary := ConversationSummary{
			Conversation: decodeConversation(row), PeerDisplayName: row[6].(string),
			PeerDeviceType: row[7].(string), PeerTrustLevel: TrustLevel(row[8].(string)),
		}
		if row[9] != nil {
			summary.LastMessage = &MessageSummary{
				MsgID: row[9].(string), MsgType: MessageType(row[10].(string)),
				TextContent: stringValue(row[11]), CreatedAt: row[12].(int64),
			}
		}
		return summary
	}
	return queryList(ctx, d, decode, `SELECT `+conversationColumns+`, COALESCE(a.alias, d.display_name), d.device_type, d.trust_level,
		m.msg_id, m.msg_type, m.text_content, m.created_at
		FROM conversations c JOIN devices d ON d.device_id = c.peer_device_id
		LEFT JOIN device_aliases a ON a.device_id = d.device_id
		LEFT JOIN messages m ON m.msg_id = (
			SELECT msg_id FROM messages WHERE conv_id = c.conv_id AND local_hidden = 0
			ORDER BY hlc_ts DESC, msg_id DESC LIMIT 1
		) ORDER BY c.updated_at DESC, c.conv_id`)
}

func (d *DB) IncrementUnread(ctx context.Context, convID string) error {
	return d.update(ctx, `UPDATE conversations SET unread_count = unread_count + 1 WHERE conv_id = ?`, convID)
}

func (d *DB) ClearUnread(ctx context.Context, convID string) error {
	return d.update(ctx, `UPDATE conversations SET unread_count = 0 WHERE conv_id = ?`, convID)
}
