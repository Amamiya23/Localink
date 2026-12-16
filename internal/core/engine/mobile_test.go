package engine

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"localink/internal/core/discovery"
	"localink/internal/core/identity"
	"localink/internal/core/mobilebridge"
	"localink/internal/core/protocol"
	"localink/internal/core/storage"
)

type safBridge struct {
	mobilebridge.Unavailable
	released []string
}

func (b *safBridge) ReleaseSAF(_ context.Context, locator string) error {
	b.released = append(b.released, locator)
	return nil
}

func insertMobileAttachment(t *testing.T, r *runtime, peer string, index int, stamp int64, local storage.AttachmentLocal, size int64) storage.Attachment {
	t.Helper()
	msgID, attID := protocol.NewUUIDv7(), protocol.NewUUIDv7()
	digest := strings.Repeat("1", 64)
	att := storage.Attachment{AttID: attID, MsgID: msgID, FileName: "foo.pdf", MIMEType: "application/pdf",
		FileSize: size, QuickFingerprint: digest, FullBlake3: digest, Local: local,
		EphemeralSource: local.Tier == storage.TierStaging, ThumbHash: strings.Repeat("2", 64)}
	msg := storage.Message{MsgID: msgID, ConvID: "peer_" + peer, OriginDeviceID: r.id.DeviceID,
		OriginSeq: int64(index), HLCTS: r.clock.Now(), MsgType: storage.MessageFile, CreatedAt: stamp}
	if inserted, err := r.db.InsertOutgoing(t.Context(), msg, []storage.Attachment{att}, msgID); !inserted || err != nil {
		t.Fatalf("inserting attachment: %v (%v)", inserted, err)
	}
	return att
}

func trustMobileTestPeer(t *testing.T, r *runtime) string {
	t.Helper()
	peer := strings.Repeat("f", 64)
	if err := r.db.TrustDevice(t.Context(), storage.Device{DeviceID: peer, DeviceType: "desktop", DisplayName: "peer",
		PublicKeySPKI: []byte("test"), CreatedAt: 1, LastSeenAt: 1}); err != nil {
		t.Fatal(err)
	}
	return peer
}

func TestMobileStagingAcknowledgmentQuotaAndTTL(t *testing.T) {
	e := testEngine(t, t.Context(), "staging")
	r := mustRunning(t, e)
	peer := trustMobileTestPeer(t, r)
	now := time.Now()
	dir := filepath.Join(r.userDataDir, "staging")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	stage := func(i int, created time.Time, size int64) storage.Attachment {
		path := filepath.Join(dir, fmt.Sprintf("%d.pdf", i))
		if err := os.WriteFile(path, []byte("staged"), 0o600); err != nil {
			t.Fatal(err)
		}
		return insertMobileAttachment(t, r, peer, i, created.UnixMilli(),
			storage.AttachmentLocal{State: storage.StagingTemp, Tier: storage.TierStaging, Locator: path}, size)
	}
	assertEvicted := func(att storage.Attachment) {
		t.Helper()
		if _, err := os.Stat(att.Local.Locator); !os.IsNotExist(err) {
			t.Fatalf("staging file still present: %v", err)
		}
		entry, err := r.db.GetAttachment(t.Context(), att.AttID)
		if err != nil || entry.Local.State != storage.SourceMissing || entry.Local.Locator != "" || entry.ThumbHash != att.ThumbHash {
			t.Fatalf("staging metadata: %+v, %v", entry, err)
		}
	}
	released := stage(1, now, 50<<20)
	if err := r.payloadAck(t.Context(), peer, protocol.PayloadAck{
		MsgID: released.MsgID, AttID: released.AttID, FullBlake3: released.FullBlake3,
	}); err != nil {
		t.Fatal(err)
	}
	// A receipt used to delete the sender's only readable copy immediately.
	if err := r.governStaging(t.Context(), now, 0, stagingSoftLimit, stagingHardLimit); err != nil {
		t.Fatal(err)
	}
	kept, err := r.db.GetAttachment(t.Context(), released.AttID)
	if err != nil || kept.Local.State != storage.StagingTemp {
		t.Fatalf("delivered staging metadata: %+v, %v", kept, err)
	}
	if data, err := os.ReadFile(kept.Local.Locator); err != nil || string(data) != "staged" {
		t.Fatalf("delivered file unavailable: %v", err)
	}
	expired := stage(2, now.Add(-24*time.Hour), 40<<20)
	oldest := stage(3, now.Add(-3*time.Hour), 190<<20)
	middle := stage(4, now.Add(-2*time.Hour), 190<<20)
	newest := stage(5, now.Add(-time.Hour), 150<<20)
	if err := r.governStaging(t.Context(), now, 0, stagingSoftLimit, stagingHardLimit); err != nil {
		t.Fatal(err)
	}
	for _, att := range []storage.Attachment{expired, released, oldest} {
		assertEvicted(att)
	}
	if _, err := os.Stat(middle.Local.Locator); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(newest.Local.Locator); err != nil {
		t.Fatal(err)
	}
	stats, err := e.StorageStats()
	if err != nil || stats.StagingBytes != 340<<20 {
		t.Fatalf("staging usage %+v, %v", stats, err)
	}
}

func TestMobileSAFDistinctHistoryLRUAndProtection(t *testing.T) {
	e := testEngine(t, t.Context(), "saf")
	r := mustRunning(t, e)
	bridge := &safBridge{}
	e.opts.Bridge = bridge
	peer := trustMobileTestPeer(t, r)
	locator := func(i int) string { return fmt.Sprintf("content://document/%03d", i) }
	seed := func(i int, uri string, saf, ack bool) storage.Attachment {
		state := storage.AttachmentLocal{State: storage.LocalRef, Tier: storage.TierReference, Locator: uri}
		if saf {
			state.FileID = storage.SAFFileID
		}
		att := insertMobileAttachment(t, r, peer, i+1, int64(i), state, 1)
		if ack {
			added, err := r.db.AcknowledgeAttachment(t.Context(), peer, att.MsgID, att.AttID, att.FullBlake3, 1000)
			if !added || err != nil {
				t.Fatalf("ack fixture: %v, %v", added, err)
			}
		}
		return att
	}
	protected := seed(0, locator(0), true, false)
	oldest := seed(1, locator(1), true, true)
	for i := 2; i <= 401; i++ {
		seed(i, locator(i), true, true)
	}
	// The historical reference to the same URI shares the pending grant.
	seed(402, locator(0), true, true)
	album := seed(403, "content://media/1", false, true)
	r.maintainSAF(t.Context())
	if len(bridge.released) != 1 || bridge.released[0] != locator(1) {
		t.Fatalf("unexpected grants released: %v", bridge.released)
	}
	for _, want := range []struct {
		att   storage.Attachment
		state storage.LocalState
	}{{oldest, storage.SourceMissing}, {protected, storage.LocalRef}, {album, storage.LocalRef}} {
		att, err := r.db.GetAttachment(t.Context(), want.att.AttID)
		if err != nil || att.Local.State != want.state || att.ThumbHash != want.att.ThumbHash {
			t.Fatalf("SAF state %+v, %v", att, err)
		}
	}
}

func TestMobilePreviewPairingAndLazyPull(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	desktop := testEngine(t, ctx, "Desktop")
	phone := New(Options{UserDataDir: t.TempDir(), IdentityStore: &identity.MemorySecretStore{},
		ListenAddress: "127.0.0.1", PreferredPort: desktop.Port(), DeviceType: "mobile",
		Bridge: &mobilebridge.Preview{}, DisableDiscovery: true})
	if err := phone.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = phone.Close() })
	if phone.Port() == desktop.Port() {
		t.Fatal("second profile did not obtain its own port")
	}
	desktopID, _ := desktop.Identity()
	phoneID, _ := phone.Identity()
	pairResult := make(chan error, 1)
	outgoingCode := make(chan string, 1)
	go func() {
		ad := discovery.Advertisement{DeviceID: desktopID.DeviceID, DeviceType: "desktop", DisplayName: "Desktop",
			Port: desktop.Port(), CandidateIPs: []string{"127.0.0.1"}}
		_, err := phone.RequestPair(ctx, ad, func(code string) { outgoingCode <- code })
		pairResult <- err
	}()
	var requestID, incomingCode string
	await(t, ctx, "desktop sees the mobile pair request", func() bool {
		if req := desktop.PendingPairRequest(); req != nil {
			requestID, incomingCode = req.RequestID, req.SASCode
		}
		return requestID != ""
	})
	select {
	case sas := <-outgoingCode:
		if sas != incomingCode || len(sas) != 4 {
			t.Fatalf("pair verification did not match: %s, %s", sas, incomingCode)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := desktop.RespondPairRequest(requestID, true); err != nil {
		t.Fatal(err)
	}
	if err := <-pairResult; err != nil {
		t.Fatal(err)
	}
	await(t, ctx, "pair is online", func() bool {
		return desktop.PeerOnline(phoneID.DeviceID) && phone.PeerOnline(desktopID.DeviceID)
	})
	path := filepath.Join(t.TempDir(), "large.bin")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate((20 << 20) + 1024); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	item := sendOne(t, ctx, desktop, phoneID.DeviceID, path)
	received := awaitAttachment(t, ctx, phone, item.MsgID, storage.RemoteOnly)
	awaitDelivery(t, ctx, desktop, phoneID.DeviceID, item.MsgID, storage.DeliveryPushedMeta)
	if len(phone.ActiveTransfers()) != 0 {
		t.Fatal("above-threshold delivery started before a pull")
	}
	if err := phone.DownloadAttachment(received.AttID); err != nil {
		t.Fatal(err)
	}
	awaitAttachment(t, ctx, phone, item.MsgID, storage.Ready)
	configure(t, ctx, desktop, "storage.receive_dir", t.TempDir())
	configure(t, ctx, desktop, "storage.safety_valve_min_free_gb", 0)
	messages, err := phone.SendNativeFiles(ctx, desktopID.DeviceID, []mobilebridge.NativeFileRef{
		{Locator: path, Name: "staged.bin", Temporary: true},
	})
	if err != nil || len(messages) != 1 {
		t.Fatalf("sending a staged file: %v", err)
	}
	awaitAttachment(t, ctx, desktop, messages[0].MsgID, storage.Ready)
	awaitDelivery(t, ctx, phone, desktopID.DeviceID, messages[0].MsgID, storage.DeliveryPayloadAcked)
	staged := awaitAttachment(t, ctx, phone, messages[0].MsgID, storage.StagingTemp)
	if stats, err := phone.StorageStats(); err != nil || stats.StagingBytes != staged.FileSize || stats.DownloadedBytes != received.FileSize {
		t.Fatalf("mobile storage stats after ACK: %+v, %v", stats, err)
	}
}

type nativeImageBridge struct {
	mobilebridge.Unavailable
	data []byte
}

func (b nativeImageBridge) QuickFingerprint(context.Context, string) (string, int64, int64, error) {
	return digestBytes(b.data), int64(len(b.data)), 0, nil
}

func (b nativeImageBridge) ReadChunk(_ context.Context, _ string, offset int64, length int) ([]byte, error) {
	return b.data[offset:min(offset+int64(length), int64(len(b.data)))], nil
}

func TestNativeImageMetadataSurvivesReferenceAndStaging(t *testing.T) {
	ctx := t.Context()
	pngData, err := os.ReadFile(createPNG(t, 8, 12))
	if err != nil {
		t.Fatal(err)
	}
	thumb, _, _ := thumbnail(bytes.NewReader(pngData))
	if len(thumb) == 0 {
		t.Fatal("test thumbnail is empty")
	}
	e := New(Options{UserDataDir: t.TempDir(), IdentityStore: &identity.MemorySecretStore{}, ListenAddress: "127.0.0.1",
		DeviceType: "mobile", DisableDiscovery: true, Bridge: nativeImageBridge{data: []byte("native image data")}})
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close() })
	r := mustRunning(t, e)
	peer := trustMobileTestPeer(t, r)
	for _, state := range []storage.LocalState{storage.LocalRef, storage.StagingTemp} {
		t.Run(string(state), func(t *testing.T) {
			payload := fmt.Sprintf(`{"locator":"content://picker/image/42","name":"camera.heic","mime":"image/heic",
				"width":3024,"height":4032,"thumbnail":%q,"temporary":%t}`,
				base64.StdEncoding.EncodeToString(thumb), state == storage.StagingTemp)
			var ref mobilebridge.NativeFileRef
			if err := json.Unmarshal([]byte(payload), &ref); err != nil {
				t.Fatal(err)
			}
			if ref.Width != 3024 || ref.Height != 4032 || !bytes.Equal(ref.Thumbnail, thumb) {
				t.Fatalf("decoded native metadata = %+v", ref)
			}
			messages, err := e.SendNativeFiles(ctx, peer, []mobilebridge.NativeFileRef{ref})
			if err != nil || len(messages) != 1 || messages[0].MsgType != storage.MessageMediaGroup {
				t.Fatalf("send = %+v, %v", messages, err)
			}
			files, err := e.ListAttachments(ctx, messages[0].MsgID)
			if err != nil || len(files) != 1 {
				t.Fatalf("attachments = %+v, %v", files, err)
			}
			att := files[0]
			if att.Local.State != state || att.Width == nil || *att.Width != ref.Width ||
				att.Height == nil || *att.Height != ref.Height || att.MIMEType != ref.MIME || att.ThumbHash != digestBytes(thumb) {
				t.Fatalf("attachment metadata = %+v", att)
			}
			if data, err := e.Thumbnail(att.ThumbHash); err != nil || !bytes.Equal(data, thumb) {
				t.Fatalf("thumbnail cache mismatch: %v", err)
			}
			wire, err := r.wireMessage(ctx, messages[0])
			if err != nil || len(wire.Attachments) != 1 || !bytes.Equal(wire.Attachments[0].Thumb, thumb) {
				t.Fatalf("thumbnail missing from outgoing message: %v", err)
			}
			if state == storage.StagingTemp {
				if data, err := os.ReadFile(att.Local.Locator); err != nil || string(data) != "native image data" {
					t.Fatalf("staged payload mismatch: %v", err)
				}
			}
		})
	}
}
