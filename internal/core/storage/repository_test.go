package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"localink/internal/platform"
)

func TestAttachmentAndOutboxRepository(t *testing.T) {
	d := openTestDB(t)
	ctx := t.Context()
	conv := testConversation(t, d, "peer-a", TrustTrusted, ConversationTrusted)
	a := Attachment{AttID: "att", FileName: "send.png", MIMEType: "image/png", QuickFingerprint: "fingerprint", EphemeralSource: true}
	insertTestMessage(t, d, Message{MsgID: "file", ConvID: conv.ConvID, OriginDeviceID: "self", OriginSeq: 1, HLCTS: "001", MsgType: MessageFile}, a)
	insertTestMessage(t, d, Message{MsgID: "text", ConvID: conv.ConvID, OriginDeviceID: "self", OriginSeq: 2, HLCTS: "002", MsgType: MessageText})
	got, err := d.ListAttachmentsByMessage(ctx, "file")
	if err != nil || len(got) != 1 || got[0].AttID != "att" || got[0].Local.State != RemoteOnly || got[0].Local.Tier != TierNone {
		t.Fatalf("inserted attachment: %+v, %v", got, err)
	}
	verified := int64(15)
	local := AttachmentLocal{State: Ready, Tier: TierDownloaded, Locator: "saved.png", FileID: "file-id", LastVerifiedAt: &verified}
	for _, write := range []func() error{
		func() error { return d.UpdateLocalState(ctx, a.AttID, local) },
		func() error { return d.SetFullBlake3(ctx, a.AttID, "digest") },
		func() error { return d.EnqueueOutbox(ctx, "o-file", "file", conv.PeerDeviceID, 5) },
		func() error { return d.EnqueueOutbox(ctx, "duplicate-outbox", "file", conv.PeerDeviceID, 6) },
		func() error { return d.EnqueueOutbox(ctx, "o-text", "text", conv.PeerDeviceID, 7) },
	} {
		if err := write(); err != nil {
			t.Fatal(err)
		}
	}
	if list, err := d.ListByStorageTier(ctx, TierDownloaded, 10); err != nil || len(list) != 1 || list[0].FullBlake3 != "digest" ||
		!reflect.DeepEqual(list[0].Local, local) || list[0].QuickFingerprint != a.QuickFingerprint || !list[0].EphemeralSource {
		t.Fatalf("attachments by tier: %+v, %v", list, err)
	}
	if err := d.MarkSourceModified(ctx, a.AttID); err != nil {
		t.Fatal(err)
	}
	if got, err := d.GetAttachment(ctx, a.AttID); err != nil || got.Local.State != SourceModified || got.FullBlake3 != "" {
		t.Fatalf("mark source modified: %+v, %v", got, err)
	}
	if list, err := d.ListPendingForTarget(ctx, conv.PeerDeviceID, 20, 10); err != nil || len(list) != 2 || list[0].OutboxID != "o-file" {
		t.Fatalf("pending outbox order/deduplication: %+v, %v", list, err)
	}
	retry := int64(50)
	if err := d.MarkFailed(ctx, "o-file", 25, &retry); err != nil {
		t.Fatal(err)
	}
	if list, err := d.ListPendingForTarget(ctx, conv.PeerDeviceID, 49, 10); err != nil || len(list) != 1 || list[0].OutboxID != "o-text" {
		t.Fatalf("outbox before next retry: %+v, %v", list, err)
	}
	if list, err := d.ListPendingForTarget(ctx, conv.PeerDeviceID, 50, 10); err != nil || len(list) != 2 || list[0].RetryCount != 1 {
		t.Fatalf("outbox at next retry: %+v, %v", list, err)
	}
	if err := d.MarkPushedMeta(ctx, "o-text", 51); err != nil {
		t.Fatal(err)
	}
	if err := d.MarkPushedMeta(ctx, "o-file", 51); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]DeliveryStatus{"text": DeliveryPayloadAcked, "file": DeliveryPushedMeta} {
		if status, err := d.GetMessageDeliveryStatus(ctx, id, conv.PeerDeviceID); err != nil || status != want {
			t.Fatalf("%s delivery = %s, %v", id, status, err)
		}
	}
	if list, err := d.ListPendingForTarget(ctx, conv.PeerDeviceID, 52, 10); err != nil || len(list) != 0 {
		t.Fatalf("metadata ACK should stop retries: %+v, %v", list, err)
	}
	if err := d.MarkFailed(ctx, "o-file", 53, nil); err != nil {
		t.Fatal(err)
	}
	if status, err := d.GetMessageDeliveryStatus(ctx, "file", conv.PeerDeviceID); err != nil || status != DeliveryFailed {
		t.Fatalf("terminal delivery failure = %s, %v", status, err)
	}
	if err := d.MarkPayloadAcked(ctx, "o-file", 54); err != nil {
		t.Fatal(err)
	}
	if err := d.MarkFailed(ctx, "o-file", 55, nil); err != nil {
		t.Fatal(err)
	}
	if status, err := d.GetMessageDeliveryStatus(ctx, "file", conv.PeerDeviceID); err != nil || status != DeliveryPayloadAcked {
		t.Fatalf("acknowledged delivery regressed: %s, %v", status, err)
	}
}

func seedMessageDetails(t testing.TB, count int) (*DB, []Message) {
	t.Helper()
	d := openTestDB(t)
	peers := [2]Conversation{
		testConversation(t, d, "desktop", TrustTrusted, ConversationTrusted),
		testConversation(t, d, "phone", TrustTrusted, ConversationTrusted),
	}
	messages := make([]Message, 0, count)
	for i := range count {
		id := fmt.Sprintf("message-%03d", i)
		peer := peers[i%len(peers)]
		msg := Message{MsgID: id, ConvID: peer.ConvID, OriginDeviceID: "self", OriginSeq: int64(i + 1),
			HLCTS: id, MsgType: MessageText, TextContent: "text"}
		if i%4 == 3 {
			msg.OriginDeviceID = peer.PeerDeviceID
		}
		var files []Attachment
		if i%2 == 0 {
			msg.MsgType = MessageMediaGroup
			files = []Attachment{
				{AttID: id + "-z", SortOrder: 1, FileName: "second.png", MIMEType: "image/png"},
				{AttID: id + "-a", SortOrder: 0, FileName: "first.png", MIMEType: "image/png"},
			}
		}
		insertTestMessage(t, d, msg, files...)
		if i%4 != 1 {
			target := peer.PeerDeviceID
			if i%4 == 2 {
				target = peers[(i+1)%len(peers)].PeerDeviceID
			}
			if err := d.EnqueueOutbox(t.Context(), id, id, target, 1); err != nil {
				t.Fatal(err)
			}
			if err := d.MarkPayloadAcked(t.Context(), id, 2); err != nil {
				t.Fatal(err)
			}
		}
		messages = append(messages, msg)
	}
	return d, messages
}

func TestLoadMessageDetailsAcrossBatches(t *testing.T) {
	d, messages := seedMessageDetails(t, 131)
	details, err := d.LoadMessageDetails(t.Context(), messages, "self")
	if err != nil {
		t.Fatal(err)
	}
	for i, msg := range messages {
		entry := details[msg.MsgID]
		if entry.Delivered != (i%4 == 0) {
			t.Errorf("%s delivered = %t", msg.MsgID, entry.Delivered)
		}
		if i%2 == 0 {
			if len(entry.Attachments) != 2 || entry.Attachments[0].AttID != msg.MsgID+"-a" || entry.Attachments[1].AttID != msg.MsgID+"-z" {
				t.Errorf("%s attachments = %+v", msg.MsgID, entry.Attachments)
			}
		} else if len(entry.Attachments) != 0 {
			t.Errorf("%s has unexpected attachments: %+v", msg.MsgID, entry.Attachments)
		}
	}
}

func BenchmarkMessageDetails(b *testing.B) {
	d, messages := seedMessageDetails(b, 60)
	b.Run("per-message", func(b *testing.B) {
		for b.Loop() {
			for _, msg := range messages {
				if msg.MsgType != MessageText {
					if _, err := d.ListAttachmentsByMessage(b.Context(), msg.MsgID); err != nil {
						b.Fatal(err)
					}
				}
				if msg.OriginDeviceID == "self" {
					peer := msg.ConvID[len("peer_"):]
					if _, err := d.GetMessageDeliveryStatus(b.Context(), msg.MsgID, peer); err != nil && !errors.Is(err, ErrNotFound) {
						b.Fatal(err)
					}
				}
			}
		}
	})
	b.Run("batch", func(b *testing.B) {
		for b.Loop() {
			if _, err := d.LoadMessageDetails(b.Context(), messages, "self"); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func TestSettingsDefaultsAndOverrides(t *testing.T) {
	d := openTestDB(t)
	ctx := t.Context()
	settings, err := d.LoadSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"device.display_name": platform.DefaultDisplayName(), "ui.theme": "system",
		"desktop.launch_at_login": false, "desktop.close_to_tray": true,
		"desktop.sidebar_material": "system", "desktop.auto_check_updates": true,
		"storage.receive_dir": platform.DefaultReceiveDir(), "storage.thumb_cache_limit_mb": 200,
		"storage.safety_valve_min_free_gb": 5, "storage.safety_valve_max_file_gb": 0,
		"mobile.auto_check_updates":  true,
		"mobile.media_save_to_album": true, "mobile.lazy_pull_threshold_mb": 20,
		"mobile.dock_material": "liquid",
		"network.stealth_mode": false, "network.stealth_allow_trusted_probe": false,
		"network.prefer_physical_nic": true, "network.listen_port": 53318,
	}
	if platform.CurrentDeviceType() == "mobile" {
		want["storage.thumb_cache_limit_mb"] = 100
	}
	if len(settings) != len(want) {
		t.Fatalf("%d defaults, want %d", len(settings), len(want))
	}
	for key, expected := range want {
		encoded, _ := json.Marshal(expected)
		if string(settings[key]) != string(encoded) {
			t.Errorf("%s = %s, want %s", key, settings[key], encoded)
		}
	}
	if _, err := d.GetSetting(ctx, "unknown"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown setting: %v", err)
	}
	if err := d.SetSetting(ctx, "network.stealth_mode", true); err != nil {
		t.Fatal(err)
	}
	if got, err := d.GetSetting(ctx, "network.stealth_mode"); err != nil || string(got) != "true" {
		t.Fatalf("saved setting: %s, %v", got, err)
	}
	if got, err := d.LoadSettings(ctx); err != nil || len(got) != len(want) || string(got["network.stealth_mode"]) != "true" {
		t.Fatalf("merged settings: %+v, %v", got, err)
	}
}

func TestPayloadReceiptRequiresEveryAttachmentFromTheTarget(t *testing.T) {
	d := openTestDB(t)
	ctx := t.Context()
	conv := testConversation(t, d, "target", TrustTrusted, ConversationTrusted)
	msg := Message{MsgID: "media", ConvID: conv.ConvID, OriginDeviceID: "self", OriginSeq: 1, HLCTS: "001", MsgType: MessageMediaGroup, CreatedAt: 1}
	atts := []Attachment{
		{AttID: "first", FileName: "a.png", MIMEType: "image/png", QuickFingerprint: "quick-a", FullBlake3: "digest-a"},
		{AttID: "second", FileName: "b.png", MIMEType: "image/png", QuickFingerprint: "quick-b", FullBlake3: "digest-b"},
	}
	if ok, err := d.InsertOutgoing(ctx, msg, atts, "outbox"); err != nil || !ok {
		t.Fatalf("insert outgoing: %v", err)
	}
	if err := d.AcknowledgeMessage(ctx, conv.PeerDeviceID, msg.MsgID, 1, 2); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		peer, attachment, digest string
		inserted                 bool
		status                   DeliveryStatus
	}{
		{"other", "first", "digest-a", false, DeliveryPushedMeta},
		{conv.PeerDeviceID, "first", "digest-a", true, DeliveryPushedMeta},
		{conv.PeerDeviceID, "first", "digest-a", false, DeliveryPushedMeta},
		{conv.PeerDeviceID, "second", "wrong", false, DeliveryPushedMeta},
		{conv.PeerDeviceID, "second", "digest-b", true, DeliveryPayloadAcked},
	} {
		added, err := d.AcknowledgeAttachment(ctx, test.peer, msg.MsgID, test.attachment, test.digest, 3)
		if err != nil || added != test.inserted {
			t.Fatalf("attachment ACK %+v: added=%v, %v", test, added, err)
		}
		status, err := d.GetMessageDeliveryStatus(ctx, msg.MsgID, conv.PeerDeviceID)
		if err != nil || status != test.status {
			t.Fatalf("delivery status %s, want %s: %v", status, test.status, err)
		}
	}
}
