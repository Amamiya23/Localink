package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"localink/internal/core/identity"
	"localink/internal/core/storage"
	"localink/internal/core/transport"
)

func TestEngineEndToEnd(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	a, b := testEngine(t, ctx, "Desktop A"), testEngine(t, ctx, "Desktop B")
	aID, _ := a.Identity()
	bID, _ := b.Identity()
	ab, ba := "peer_"+bID.DeviceID, "peer_"+aID.DeviceID
	bDir := filepath.Join(b.opts.UserDataDir, "receives")
	configure(t, ctx, b, "storage.receive_dir", bDir)
	configure(t, ctx, b, "storage.safety_valve_min_free_gb", 0)
	configure(t, ctx, b, "network.stealth_mode", true)

	t.Log("QR pairing with stealth enabled, followed by a pinned WSS connection")
	qr, err := b.StartPairingSession()
	if err != nil || qr.RemainingSeconds != 60 || !strings.HasPrefix(qr.QRURI, "localink://pair?") {
		t.Fatalf("pairing session: %+v, %v", qr, err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(qr.QRPNG))
	if err != nil || cfg.Width != 512 || cfg.Height != 512 {
		t.Fatalf("QR dimensions: %+v, %v", cfg, err)
	}
	if paired, err := a.PairByQR(ctx, qr.QRURI); err != nil || paired.DeviceID != bID.DeviceID {
		t.Fatalf("QR pairing: %+v, %v", paired, err)
	}
	if _, err := a.PairByQR(ctx, qr.QRURI); err == nil {
		t.Fatal("consumed QR token was accepted")
	}
	b.ClosePairingSession()
	await(t, ctx, "both control connections online", func() bool { return a.PeerOnline(bID.DeviceID) && b.PeerOnline(aID.DeviceID) })
	configure(t, ctx, a, "device.display_name", "Renamed A")
	await(t, ctx, "DEVICE_UPDATE stored", func() bool {
		d, _ := mustRunning(t, b).db.GetDevice(ctx, aID.DeviceID)
		return d.DisplayName == "Renamed A"
	})
	if err := b.RenameDevice(ctx, aID.DeviceID, "My desktop"); err != nil {
		t.Fatal(err)
	}

	t.Log("live text, URL and OTP extraction, search, unread and delivery ACK")
	message, err := a.SendText(ctx, bID.DeviceID, "验证码 8492，访问 https://example.org/link。")
	if err != nil {
		t.Fatal(err)
	}
	awaitDelivery(t, ctx, a, bID.DeviceID, message.MsgID, storage.DeliveryPayloadAcked)
	msgs, err := b.ListMessages(ctx, ba, "", 20)
	if err != nil || len(msgs) != 1 || msgs[0].ConvID != ba || msgs[0].ExtractedOTP != "8492" {
		t.Fatalf("received messages: %+v, %v", msgs, err)
	}
	var urls []string
	if err := json.Unmarshal([]byte(msgs[0].ExtractedURLsJSON), &urls); err != nil || len(urls) != 1 || urls[0] != "https://example.org/link" {
		t.Fatalf("URLs: %v, %v", urls, err)
	}
	if found, err := b.SearchMessages(ctx, "验证码", ba, 10); err != nil || len(found) != 1 {
		t.Fatalf("search result: %+v, %v", found, err)
	}
	if conv, err := b.ListConversations(ctx); err != nil || len(conv) != 1 || conv[0].UnreadCount != 1 {
		t.Fatalf("conversations: %+v, %v", conv, err)
	}
	if err := b.MarkConversationRead(ctx, ba); err != nil {
		t.Fatal(err)
	}
	if err := b.HideMessage(ctx, message.MsgID); err != nil {
		t.Fatal(err)
	}

	t.Log("offline outbox survives restart and synchronizes across a 100-message page")
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	await(t, ctx, "sender notices disconnection", func() bool { return !a.PeerOnline(bID.DeviceID) })
	part := filepath.Join(bDir, ".localink_tmp", "orphan.part")
	if err := os.MkdirAll(filepath.Dir(part), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(part, []byte("orphan"), 0o600); err != nil {
		t.Fatal(err)
	}
	var last storage.Message
	for i := range 105 {
		last, err = a.SendText(ctx, bID.DeviceID, fmt.Sprintf("offline %03d", i))
		if err != nil {
			t.Fatal(err)
		}
	}
	awaitDelivery(t, ctx, a, bID.DeviceID, last.MsgID, storage.DeliveryQueued)
	// Delay MSG_PUSH retries so these messages can arrive only through HELLO/SYNC.
	db := mustRunning(t, a).db
	now := time.Now()
	pending, err := db.ListPendingForTarget(ctx, bID.DeviceID, now.UnixMilli(), 200)
	if err != nil || len(pending) != 105 {
		t.Fatalf("offline outbox contains %d messages, %v", len(pending), err)
	}
	retryAt := now.Add(time.Hour).UnixMilli()
	for _, item := range pending {
		if err := db.MarkFailed(ctx, item.OutboxID, now.UnixMilli(), &retryAt); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	if err := a.Start(ctx); err != nil {
		t.Fatal(err)
	}
	awaitDelivery(t, ctx, a, bID.DeviceID, last.MsgID, storage.DeliveryQueued)
	if err := b.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(part); !os.IsNotExist(err) {
		t.Fatalf("orphan part still present: %v", err)
	}
	awaitDelivery(t, ctx, a, bID.DeviceID, last.MsgID, storage.DeliveryPayloadAcked)
	await(t, ctx, "offline sequence is fully contiguous", func() bool {
		msgs, err := b.ListMessages(ctx, ba, "", 200)
		return err == nil && len(msgs) == 105 && msgs[0].OriginSeq == 106 && msgs[104].OriginSeq == 2
	})
	if peers, err := b.ListTrustedDevices(ctx); err != nil || len(peers) != 1 || peers[0].DisplayName != "My desktop" {
		t.Fatalf("local device alias after reconnect: %+v, %v", peers, err)
	}

	t.Log("over-5-MiB file, BLAKE3, and name collision handling")
	data := bytes.Repeat([]byte("localink\x00"), 700000)
	src := filepath.Join(t.TempDir(), "payload.bin")
	if err := os.WriteFile(src, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bDir, "payload.bin"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	large := sendOne(t, ctx, a, bID.DeviceID, src)
	awaitDelivery(t, ctx, a, bID.DeviceID, large.MsgID, storage.DeliveryPayloadAcked)
	received := awaitAttachment(t, ctx, b, large.MsgID, storage.Ready)
	local := awaitAttachment(t, ctx, a, large.MsgID, storage.LocalRef)
	if received.FullBlake3 != digestBytes(data) || local.FullBlake3 != received.FullBlake3 || filepath.Base(received.Local.Locator) != "payload (1).bin" {
		t.Fatalf("large transfer: local=%+v receiver=%+v", local, received)
	}
	if payload, err := os.ReadFile(received.Local.Locator); err != nil || !bytes.Equal(payload, data) {
		t.Fatalf("downloaded bytes differ: %v", err)
	}
	if kept, _ := os.ReadFile(filepath.Join(bDir, "payload.bin")); string(kept) != "keep" {
		t.Fatalf("collision overwrote existing file: %q", kept)
	}

	t.Log("two images in one media group with WebP thumbnails and two receipts")
	images := []string{createPNG(t, 640, 360), createPNG(t, 300, 500)}
	groups, err := a.SendFiles(ctx, bID.DeviceID, images)
	if err != nil || len(groups) != 1 || groups[0].MsgType != storage.MessageMediaGroup {
		t.Fatalf("media groups: %+v, %v", groups, err)
	}
	awaitDelivery(t, ctx, a, bID.DeviceID, groups[0].MsgID, storage.DeliveryPayloadAcked)
	attachments, err := b.ListAttachments(ctx, groups[0].MsgID)
	if err != nil || len(attachments) != 2 || attachments[0].Width == nil || *attachments[0].Width != 640 || attachments[1].Height == nil || *attachments[1].Height != 500 {
		t.Fatalf("image dimensions: %+v, %v", attachments, err)
	}
	for _, att := range attachments {
		thumb, err := b.Thumbnail(att.ThumbHash)
		if err != nil || att.Local.State != storage.Ready || len(thumb) > storage.MaxThumbBytes || !isThumb(thumb) {
			t.Fatalf("invalid received thumbnail: %d bytes, %v, %+v", len(thumb), err, att)
		}
	}

	t.Log("disk valve pauses automatic GET, manual retry handles 409 and 410")
	configure(t, ctx, b, "storage.safety_valve_min_free_gb", 1<<30)
	changedPath, missingPath := filepath.Join(t.TempDir(), "changed.bin"), filepath.Join(t.TempDir(), "missing.bin")
	for _, path := range []string{changedPath, missingPath} {
		if err := os.WriteFile(path, []byte("original"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	changed, missing := sendOne(t, ctx, a, bID.DeviceID, changedPath), sendOne(t, ctx, a, bID.DeviceID, missingPath)
	awaitDelivery(t, ctx, a, bID.DeviceID, changed.MsgID, storage.DeliveryPushedMeta)
	var changedAttachment, missingAttachment storage.Attachment
	await(t, ctx, "disk valve marks both remote-only files", func() bool {
		changedAttachment = lookupAttachment(ctx, b, changed.MsgID)
		missingAttachment = lookupAttachment(ctx, b, missing.MsgID)
		return changedAttachment.Local.PauseReason == "SAFETY_VALVE" && missingAttachment.Local.PauseReason == "SAFETY_VALVE"
	})
	latest := []byte("a new version of the source")
	if err := os.WriteFile(changedPath, latest, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(missingPath); err != nil {
		t.Fatal(err)
	}
	if err := b.DownloadAttachment(changedAttachment.AttID); err != nil {
		t.Fatal(err)
	}
	updated := awaitAttachment(t, ctx, b, changed.MsgID, storage.SourceModified)
	if updated.FileSize != int64(len(latest)) || updated.QuickFingerprint == changedAttachment.QuickFingerprint {
		t.Fatalf("409 did not update source metadata: %+v", updated)
	}
	await(t, ctx, "failed transfer released its queue slot", func() bool { return len(b.ActiveTransfers()) == 0 })
	if err := b.DownloadAttachment(changedAttachment.AttID); err != nil {
		t.Fatal(err)
	}
	awaitDelivery(t, ctx, a, bID.DeviceID, changed.MsgID, storage.DeliveryPayloadAcked)
	ready := awaitAttachment(t, ctx, b, changed.MsgID, storage.Ready)
	if p, err := os.ReadFile(ready.Local.Locator); err != nil || !bytes.Equal(p, latest) {
		t.Fatalf("latest source download: %q, %v", p, err)
	}
	if err := b.DownloadAttachment(missingAttachment.AttID); err != nil {
		t.Fatal(err)
	}
	awaitAttachment(t, ctx, b, missing.MsgID, storage.SourceMissing)

	t.Log("unpair immediately rejects protected routes; short-code SPAKE2 unblocks")
	if err := b.UnpairDevice(ctx, aID.DeviceID); err != nil {
		t.Fatal(err)
	}
	if b.PeerOnline(aID.DeviceID) {
		t.Fatal("unpair left a control session registered")
	}
	verifyRejected(t, ctx, a, b, bID.DeviceID, "/v1/ws")
	verifyRejected(t, ctx, a, b, bID.DeviceID, "/v1/blobs/"+local.AttID)
	code, err := b.RefreshPairingSession()
	if err != nil {
		t.Fatal(err)
	}
	if paired, err := a.PairByShortCode(ctx, code.ShortCode); err != nil || paired.DeviceID != bID.DeviceID {
		t.Fatalf("short-code pairing: %+v, %v", paired, err)
	}
	await(t, ctx, "both sides online after re-pair", func() bool { return a.PeerOnline(bID.DeviceID) && b.PeerOnline(aID.DeviceID) })
	if trusted, _ := b.ListTrustedDevices(ctx); len(trusted) != 1 || trusted[0].DeviceID != aID.DeviceID {
		t.Fatalf("peer remained blocked: %+v", trusted)
	}
	if conversations, err := a.ListConversations(ctx); err != nil || len(conversations) != 1 || conversations[0].ConvID != ab {
		t.Fatalf("re-pair duplicated the 1v1 conversation: %+v, %v", conversations, err)
	}
	final, err := b.SendText(ctx, aID.DeviceID, "re-paired")
	if err != nil {
		t.Fatal(err)
	}
	awaitDelivery(t, ctx, b, aID.DeviceID, final.MsgID, storage.DeliveryPayloadAcked)
}

func TestRestoredPhoneOutboxRecoversReusedSequences(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	desktop := testEngine(t, ctx, "Desktop")
	phone := New(Options{UserDataDir: t.TempDir(), IdentityStore: &identity.MemorySecretStore{},
		ListenAddress: "127.0.0.1", DeviceType: "mobile", DisableDiscovery: true, OutboxInterval: 25 * time.Millisecond})
	if err := phone.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = phone.Close() })
	desktopID, _ := desktop.Identity()
	phoneID, _ := phone.Identity()
	conv := "peer_" + phoneID.DeviceID
	pair := func() {
		t.Helper()
		qr, err := desktop.StartPairingSession()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := phone.PairByQR(ctx, qr.QRURI); err != nil {
			t.Fatal(err)
		}
		desktop.ClosePairingSession()
	}
	send := func(body string) storage.Message {
		t.Helper()
		msg, err := phone.SendText(ctx, desktopID.DeviceID, body)
		if err != nil {
			t.Fatal(err)
		}
		return msg
	}
	pair()
	for _, body := range []string{"old one", "old two", "old three"} {
		msg := send(body)
		awaitDelivery(t, ctx, phone, desktopID.DeviceID, msg.MsgID, storage.DeliveryPayloadAcked)
	}

	// Restoring the phone database can lose conversation history while keeping its identity.
	if err := phone.Close(); err != nil {
		t.Fatal(err)
	}
	phone.opts.UserDataDir = t.TempDir()
	if err := phone.Start(ctx); err != nil {
		t.Fatal(err)
	}
	pair()
	first, second := send("new one"), send("new two")
	awaitDelivery(t, ctx, phone, desktopID.DeviceID, first.MsgID, storage.DeliveryPayloadAcked)
	awaitDelivery(t, ctx, phone, desktopID.DeviceID, second.MsgID, storage.DeliveryPayloadAcked)
	messages, err := desktop.ListMessages(ctx, conv, "", 10)
	if err != nil || len(messages) != 5 || messages[0].MsgID != second.MsgID ||
		messages[1].MsgID != first.MsgID || messages[1].OriginSeq <= 3 || messages[0].OriginSeq <= 3 ||
		messages[2].TextContent != "old three" {
		t.Fatalf("desktop did not preserve old and new messages: %+v, %v", messages, err)
	}

	// A fresh receiver must be able to synchronize the sender's remaining history.
	if err := desktop.Close(); err != nil {
		t.Fatal(err)
	}
	desktop.opts.UserDataDir = t.TempDir()
	if err := desktop.Start(ctx); err != nil {
		t.Fatal(err)
	}
	pair()
	await(t, ctx, "new messages synchronized across the reserved sequences", func() bool {
		messages, err := desktop.ListMessages(ctx, conv, "", 10)
		return err == nil && len(messages) == 2 && messages[0].MsgID == second.MsgID && messages[1].MsgID == first.MsgID
	})
}

func testEngine(t *testing.T, ctx context.Context, name string) *Engine {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	e := New(Options{UserDataDir: t.TempDir(), IdentityStore: &identity.MemorySecretStore{}, ListenAddress: "127.0.0.1",
		PreferredPort: port, DeviceType: "desktop", DisableDiscovery: true, OutboxInterval: 25 * time.Millisecond})
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := e.Close(); err != nil {
			t.Error(err)
		}
	})
	configure(t, ctx, e, "device.display_name", name)
	return e
}

func configure(t *testing.T, ctx context.Context, e *Engine, key string, value any) {
	t.Helper()
	if err := e.SetSetting(ctx, key, value); err != nil {
		t.Fatal(err)
	}
}

func mustRunning(t *testing.T, e *Engine) *runtime {
	t.Helper()
	r, err := e.running()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func await(t *testing.T, ctx context.Context, what string, ok func() bool) {
	t.Helper()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	for !ok() {
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatalf("%s: %v", what, ctx.Err())
		case <-deadline.C:
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func awaitDelivery(t *testing.T, ctx context.Context, e *Engine, peer, msg string, status storage.DeliveryStatus) {
	t.Helper()
	await(t, ctx, fmt.Sprintf("%s delivery status %s", msg, status), func() bool {
		s, err := e.DeliveryStatus(ctx, msg, peer)
		return err == nil && s == status
	})
}

func lookupAttachment(ctx context.Context, e *Engine, msg string) storage.Attachment {
	items, _ := e.ListAttachments(ctx, msg)
	if len(items) == 1 {
		return items[0]
	}
	return storage.Attachment{}
}

func awaitAttachment(t *testing.T, ctx context.Context, e *Engine, msg string, status storage.LocalState) storage.Attachment {
	t.Helper()
	var a storage.Attachment
	await(t, ctx, fmt.Sprintf("%s attachment state %s", msg, status), func() bool {
		a = lookupAttachment(ctx, e, msg)
		return a.Local.State == status
	})
	return a
}

func sendOne(t *testing.T, ctx context.Context, e *Engine, peer, path string) storage.Message {
	t.Helper()
	messages, err := e.SendFiles(ctx, peer, []string{path})
	if err != nil || len(messages) != 1 {
		t.Fatalf("send file %s: %+v, %v", path, messages, err)
	}
	return messages[0]
}

func createPNG(t *testing.T, width, height int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), fmt.Sprintf("%dx%d.png", width, height))
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.SetNRGBA(x, y, color.NRGBA{R: byte(x * y), G: byte(x ^ y), B: byte(x + y), A: 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func verifyRejected(t *testing.T, ctx context.Context, client, server *Engine, pin, path string) {
	t.Helper()
	httpClient, base := transport.HTTPClient(mustRunning(t, client).id, pin, transport.DialOptions{
		Port: server.Port(), LastKnownIP: netip.MustParseAddr("127.0.0.1"),
	})
	defer httpClient.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := httpClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("blocked request to %s returned %d", path, response.StatusCode)
	}
}
