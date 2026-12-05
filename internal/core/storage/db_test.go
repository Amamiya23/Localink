package storage

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/plugins/sqlite"
)

func openTestDB(t testing.TB) *DB {
	t.Helper()
	d, err := OpenPath(t.Context(), filepath.Join(t.TempDir(), "localink.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Error(err)
		}
	})
	return d
}

func TestSQLiteWALAndSchema(t *testing.T) {
	d := openTestDB(t)
	ctx := t.Context()
	for _, check := range []struct {
		pragma string
		want   any
	}{
		{"journal_mode", "wal"}, {"foreign_keys", int64(1)}, {"busy_timeout", int64(5000)},
	} {
		rows, err := d.conn.Query(ctx, "PRAGMA "+check.pragma)
		if err != nil || len(rows.Values) != 1 || rows.Values[0][0] != check.want {
			t.Fatalf("%s = %v, %v", check.pragma, rows.Values, err)
		}
		t.Logf("PRAGMA %s = %v", check.pragma, rows.Values[0][0])
	}
	rows, err := d.conn.Query(ctx, `SELECT name FROM pragma_table_list WHERE schema = 'main'
		AND type IN ('table', 'virtual') AND name != 'sqlite_schema' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(rows.Values))
	for _, row := range rows.Values {
		names = append(names, row[0].(string))
	}
	if !slices.Equal(names, []string{"app_settings", "attachments", "conversations", "delivery_outbox", "device_aliases", "devices", "messages", "messages_fts", "payload_receipts", "sync_watermarks"}) {
		t.Fatalf("tables: %v", names)
	}
	_, err = d.EnsureConversation(ctx, "missing", ConversationTrusted, 1)
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) || sqliteErr.ExtendedCode != 787 {
		t.Fatalf("expected foreign key constraint, got %v", err)
	}
}

func TestSQLiteCloseReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "localink.db")
	d, err := OpenPath(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if err := d.SetSetting(t.Context(), "ui.theme", "dark"); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := d.LoadSettings(t.Context()); !errors.Is(err, sqlite.ErrClosed) {
		t.Fatalf("query after close: %v", err)
	}
	reopened, err := OpenPath(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	if theme, err := reopened.GetSetting(t.Context(), "ui.theme"); err != nil || string(theme) != `"dark"` {
		t.Fatalf("get setting after reopen: %s, %v", theme, err)
	}
}

func testConversation(t testing.TB, d *DB, deviceID string, trust TrustLevel, kind ConversationType) Conversation {
	t.Helper()
	err := d.UpsertDevice(t.Context(), Device{
		DeviceID: deviceID, DisplayName: "Peer " + deviceID, DeviceType: "desktop", PublicKeySPKI: []byte(deviceID),
		TrustLevel: trust, LastSeenAt: 1, CreatedAt: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	conv, err := d.EnsureConversation(t.Context(), deviceID, kind, 1)
	if err != nil || conv.ConvID != "peer_"+deviceID {
		t.Fatalf("ensure conversation: %+v, %v", conv, err)
	}
	return conv
}

func insertTestMessage(t testing.TB, d *DB, msg Message, attachments ...Attachment) {
	t.Helper()
	if ok, err := d.InsertMessageWithAttachments(t.Context(), msg, attachments); err != nil || !ok {
		t.Fatalf("insert %q: inserted=%v, error=%v", msg.MsgID, ok, err)
	}
}

func requireIDs(t *testing.T, query func() ([]Message, error), want ...string) {
	t.Helper()
	messages, err := query()
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(messages))
	for _, message := range messages {
		ids = append(ids, message.MsgID)
	}
	if !slices.Equal(ids, want) {
		t.Fatalf("message IDs %v, want %v", ids, want)
	}
}

func TestMessagesTrigramWatermarksAndRollback(t *testing.T) {
	d := openTestDB(t)
	ctx := t.Context()
	conv := testConversation(t, d, "peer-a", TrustTrusted, ConversationTrusted)
	first := Message{
		MsgID: "first", ConvID: conv.ConvID, OriginDeviceID: conv.PeerDeviceID, OriginSeq: 8,
		HLCTS: "0020", MsgType: MessageFile, TextContent: `局域网传输工具，含%_以及"x"`, CreatedAt: 20,
	}
	a := Attachment{AttID: "a", FileName: "附件名.pdf", MIMEType: "application/pdf", FileSize: 200, SortOrder: 1}
	b := Attachment{AttID: "b", FileName: "另一个文件.png", MIMEType: "image/png", FileSize: 100}
	insertTestMessage(t, d, first, a, b)
	for _, query := range []string{"传输工", "附件名", "另一个", "传", "传输", "附件", "%_", `"x"`, "PDF"} {
		t.Run(query, func(t *testing.T) {
			requireIDs(t, func() ([]Message, error) { return d.SearchMessages(ctx, query, conv.ConvID, 10) }, "first")
		})
	}
	second := first
	second.MsgID, second.OriginSeq, second.HLCTS, second.CreatedAt = "older", 7, "0010", 10
	second.MsgType, second.TextContent = MessageText, "早先的消息"
	insertTestMessage(t, d, second)
	if got, err := d.GetConversation(ctx, conv.ConvID); err != nil || got.LastMsgID != first.MsgID || got.UpdatedAt != 20 {
		t.Fatalf("backfill changed conversation head: %+v, %v", got, err)
	}
	if inserted, err := d.InsertMessageWithAttachments(ctx, first, []Attachment{a, b}); inserted || err != nil {
		t.Fatalf("same message duplicate: inserted=%v, %v", inserted, err)
	}
	duplicate := first
	duplicate.MsgID, duplicate.HLCTS, duplicate.CreatedAt, duplicate.TextContent = "duplicate", "0300", 300, "重复元数据"
	if inserted, err := d.InsertMessageWithAttachments(ctx, duplicate, []Attachment{{AttID: "dup", FileName: "重复附件名"}}); inserted || err != nil {
		t.Fatalf("sequence duplicate: inserted=%v, %v", inserted, err)
	}
	if _, err := d.GetAttachment(ctx, "dup"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("duplicate wrote an attachment: %v", err)
	}
	bad := first
	bad.MsgID, bad.OriginSeq, bad.HLCTS, bad.CreatedAt = "failed", 9, "0400", 400
	if inserted, err := d.InsertMessageWithAttachments(ctx, bad, []Attachment{{AttID: "will-rollback"}, a}); inserted || err == nil {
		t.Fatalf("invalid attachment should roll back the transaction: inserted=%v, %v", inserted, err)
	}
	if _, err := d.GetAttachment(ctx, "will-rollback"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rollback left an attachment: %v", err)
	}
	requireIDs(t, func() ([]Message, error) { return d.ListMessagesByConv(ctx, conv.ConvID, "", 10) }, "first", "older")
	requireIDs(t, func() ([]Message, error) { return d.ListMessagesByConv(ctx, conv.ConvID, "0020", 1) }, "older")
	if err := d.AdvanceWatermark(ctx, conv.ConvID, conv.PeerDeviceID, 6, 99); err != nil {
		t.Fatal(err)
	}
	if err := d.HideMessageLocal(ctx, first.MsgID); err != nil {
		t.Fatal(err)
	}
	if got, err := d.GetWatermark(ctx, conv.ConvID, conv.PeerDeviceID); err != nil || got != 8 {
		t.Fatalf("sync watermark after hide: %d, %v", got, err)
	}
	requireIDs(t, func() ([]Message, error) { return d.SearchMessages(ctx, "附件名", "", 10) })
	requireIDs(t, func() ([]Message, error) { return d.ListMessagesByConv(ctx, conv.ConvID, "", 10) }, "older")
	requireIDs(t, func() ([]Message, error) { return d.ListMessagesSinceSeq(ctx, conv.ConvID, conv.PeerDeviceID, 7, 10) }, "first")
	summaries, err := d.ListConversations(ctx)
	if err != nil || len(summaries) != 1 || summaries[0].LastMessage == nil || summaries[0].LastMessage.MsgID != "older" {
		t.Fatalf("conversation should preview latest visible message: %+v, %v", summaries, err)
	}
}

func TestTrustedAggregationAndDeviceRepository(t *testing.T) {
	d := openTestDB(t)
	ctx := t.Context()
	conv := testConversation(t, d, "peer-a", TrustTrusted, ConversationTrusted)
	blocked := testConversation(t, d, "peer-b", TrustBlocked, ConversationTrusted)
	temporary := testConversation(t, d, "peer-c", TrustTemporary, ConversationTemporary)
	insertTestMessage(t, d, Message{MsgID: "incoming", ConvID: conv.ConvID, OriginDeviceID: conv.PeerDeviceID, OriginSeq: 1, HLCTS: "001", MsgType: MessageText})
	insertTestMessage(t, d, Message{MsgID: "outgoing", ConvID: conv.ConvID, OriginDeviceID: "self", OriginSeq: 1, HLCTS: "002", MsgType: MessageText, ExtractedURLsJSON: `["https://example.com"]`})
	insertTestMessage(t, d, Message{MsgID: "blocked", ConvID: blocked.ConvID, OriginDeviceID: blocked.PeerDeviceID, OriginSeq: 1, HLCTS: "003", MsgType: MessageText})
	insertTestMessage(t, d, Message{MsgID: "temporary", ConvID: temporary.ConvID, OriginDeviceID: temporary.PeerDeviceID, OriginSeq: 1, HLCTS: "004", MsgType: MessageText})
	requireIDs(t, func() ([]Message, error) { return d.ListAllReceived(ctx, ReceivedFilter{}) }, "outgoing", "incoming")
	requireIDs(t, func() ([]Message, error) {
		return d.ListAllReceived(ctx, ReceivedFilter{HasLinks: true, MsgType: MessageText, PeerDeviceID: conv.PeerDeviceID})
	}, "outgoing")
	requireIDs(t, func() ([]Message, error) {
		return d.ListAllReceived(ctx, ReceivedFilter{MsgType: MessageFile, PeerDeviceID: conv.PeerDeviceID})
	})
	for _, write := range []func() error{
		func() error { return d.RenameDevice(ctx, conv.PeerDeviceID, "Renamed peer") },
		func() error { return d.UpdateEndpoint(ctx, conv.PeerDeviceID, "192.168.0.50", 53318, 5) },
		func() error { return d.IncrementUnread(ctx, conv.ConvID) },
		func() error { return d.IncrementUnread(ctx, conv.ConvID) },
	} {
		if err := write(); err != nil {
			t.Fatal(err)
		}
	}
	if device, err := d.GetDevice(ctx, conv.PeerDeviceID); err != nil || device.DisplayName != "Renamed peer" ||
		device.LastKnownIP != "192.168.0.50" || device.LastKnownPort != 53318 || device.LastSeenAt != 5 || device.CreatedAt != 1 {
		t.Fatalf("updated device: %+v, %v", device, err)
	}
	trusted, err := d.ListDevices(ctx, TrustTrusted)
	if err != nil || len(trusted) != 1 || trusted[0].DeviceID != conv.PeerDeviceID {
		t.Fatalf("trusted devices: %+v, %v", trusted, err)
	}
	if got, err := d.GetConversation(ctx, conv.ConvID); err != nil || got.UnreadCount != 2 {
		t.Fatalf("unread count: %d, %v", got.UnreadCount, err)
	}
	if err := d.ClearUnread(ctx, conv.ConvID); err != nil {
		t.Fatal(err)
	}
	if got, err := d.GetConversation(ctx, conv.ConvID); err != nil || got.UnreadCount != 0 {
		t.Fatalf("cleared unread count: %d, %v", got.UnreadCount, err)
	}
	if err := d.SetTrustLevel(ctx, conv.PeerDeviceID, TrustBlocked); err != nil {
		t.Fatal(err)
	}
	if trusted, err := d.IsTrusted(ctx, conv.PeerDeviceID); err != nil || trusted {
		t.Fatalf("blocked device trust: %v, %v", trusted, err)
	}
	requireIDs(t, func() ([]Message, error) { return d.ListAllReceived(ctx, ReceivedFilter{}) })
}

func TestSQLiteTransactionCancellation(t *testing.T) {
	d := openTestDB(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := d.InsertMessageWithAttachments(ctx, Message{MsgID: "cancelled"}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation: %v", err)
	}
}
