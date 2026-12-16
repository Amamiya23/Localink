package transfer

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zeebo/blake3"
	"localink/internal/core/identity"
	"localink/internal/core/protocol"
	"localink/internal/core/storage"
	"localink/internal/core/transport"
)

type fixture struct {
	ctx                 context.Context
	sender, receiver    *identity.Identity
	sendDB, receiveDB   *storage.DB
	dir, source         string
	data                []byte
	sendAtt, receiveAtt []storage.Attachment
}

func TestStreamReadsWithinLimit(t *testing.T) {
	for _, limit := range []int64{0, 3, 4} {
		t.Run(strconv.FormatInt(limit, 10), func(t *testing.T) {
			src := bytes.NewBufferString("abcd")
			var dst bytes.Buffer
			m := &Manager{}
			n, err := m.stream(t.Context(), &active{}, &dst, src, limit)
			if err != nil || n != limit || dst.String() != "abcd"[:limit] {
				t.Fatalf("streamed %d bytes (%q), err = %v", n, dst.String(), err)
			}
		})
	}
}

func newFixture(t *testing.T, size, count int) *fixture {
	t.Helper()
	f := &fixture{ctx: t.Context(), dir: t.TempDir(), data: bytes.Repeat([]byte{0x52}, size)}
	var err error
	for _, dest := range []**identity.Identity{&f.sender, &f.receiver} {
		*dest, err = identity.Generate()
		if err != nil {
			t.Fatal(err)
		}
	}
	f.source = filepath.Join(t.TempDir(), "source.bin")
	if err := os.WriteFile(f.source, f.data, 0o600); err != nil {
		t.Fatal(err)
	}
	quick, err := storage.QuickFingerprintFile(f.source)
	if err != nil {
		t.Fatal(err)
	}
	initDB := func(peer *identity.Identity) *storage.DB {
		db, err := storage.OpenPath(f.ctx, filepath.Join(t.TempDir(), "transfer.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		if err := db.TrustDevice(f.ctx, storage.Device{DeviceID: peer.DeviceID, DisplayName: "peer", DeviceType: "desktop",
			PublicKeySPKI: peer.TLSCertificate.Leaf.RawSubjectPublicKeyInfo, LastSeenAt: 1, CreatedAt: 1}); err != nil {
			t.Fatal(err)
		}
		return db
	}
	f.sendDB, f.receiveDB = initDB(f.receiver), initDB(f.sender)
	for i := range count {
		msgID, attID := protocol.NewUUIDv7(), protocol.NewUUIDv7()
		attachment := storage.Attachment{AttID: attID, MsgID: msgID, FileName: fmt.Sprintf("file-%d.bin", i), MIMEType: "application/octet-stream",
			FileSize: int64(size), QuickFingerprint: quick}
		source := attachment
		source.Local = storage.AttachmentLocal{State: storage.LocalRef, Tier: storage.TierReference, Locator: f.source}
		for _, entry := range []struct {
			db   *storage.DB
			peer *identity.Identity
			att  storage.Attachment
		}{{f.sendDB, f.receiver, source}, {f.receiveDB, f.sender, attachment}} {
			msg := storage.Message{MsgID: msgID, ConvID: "peer_" + entry.peer.DeviceID, OriginDeviceID: f.sender.DeviceID,
				OriginSeq: int64(i + 1), HLCTS: msgID, MsgType: storage.MessageFile, CreatedAt: int64(i + 1)}
			if ok, err := entry.db.InsertMessageWithAttachments(f.ctx, msg, []storage.Attachment{entry.att}); err != nil || !ok {
				t.Fatalf("insert attachment: %v", err)
			}
		}
		f.sendAtt, f.receiveAtt = append(f.sendAtt, source), append(f.receiveAtt, attachment)
	}
	return f
}

func serveFixture(t *testing.T, f *fixture, handler http.Handler) transport.DialOptions {
	t.Helper()
	s, err := transport.Listen(transport.ServerOptions{Identity: f.sender, Trust: f.sendDB, Address: "127.0.0.1", Blob: handler})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return transport.DialOptions{Port: s.Port(), LastKnownIP: netip.MustParseAddr("127.0.0.1")}
}

func receiverOptions(f *fixture, endpoint transport.DialOptions) Options {
	return Options{Identity: f.receiver, DB: f.receiveDB, Resolve: func(context.Context, string) (transport.DialOptions, error) { return endpoint, nil },
		Policy: func() Policy { return Policy{ReceiveDir: f.dir, DeviceType: "desktop", LazyPullThresholdMB: 20} }, DigestTimeout: 500 * time.Millisecond}
}

func digestOf(data []byte) string {
	sum := blake3.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func getBlob(ctx context.Context, client *http.Client, base string, a storage.Attachment) (*http.Response, error) {
	values := url.Values{"transfer_id": {protocol.NewUUIDv7()}, "quick_fingerprint": {a.QuickFingerprint}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/blobs/"+a.AttID+"?"+values.Encode(), nil)
	if err != nil {
		return nil, err
	}
	return client.Do(req)
}

func TestServeStreamAndTrailerThenCachedHeader(t *testing.T) {
	f := newFixture(t, 5<<20+99, 1)
	var trailerSignal protocol.BlobDigest
	signals := make(chan protocol.BlobDigest, 1)
	m := New(f.ctx, Options{Identity: f.sender, DB: f.sendDB, Control: func(_ context.Context, peer, kind string, val any) error {
		if peer == f.receiver.DeviceID && kind == protocol.BLOBDIGEST {
			signals <- val.(protocol.BlobDigest)
		}
		return nil
	}})
	t.Cleanup(m.Close)
	endpoint := serveFixture(t, f, m)
	client, base := transport.HTTPClient(f.receiver, f.sender.DeviceID, endpoint)
	defer client.CloseIdleConnections()
	for i := range 2 {
		res, err := getBlob(f.ctx, client, base, f.sendAtt[0])
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != 200 || res.ProtoMajor != 1 || res.ProtoMinor != 1 {
			res.Body.Close()
			t.Fatalf("blob returned %s %s", res.Proto, res.Status)
		}
		p, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || !bytes.Equal(p, f.data) {
			t.Fatalf("stream bytes differ: %v", err)
		}
		digest := digestOf(p)
		if i == 0 {
			if len(res.TransferEncoding) != 1 || res.TransferEncoding[0] != "chunked" || res.ContentLength != -1 ||
				res.Trailer.Get(digestHeader) != digest || res.Header.Get(sizeHeader) != strconv.Itoa(len(p)) {
				t.Fatalf("missing first-stream chunked trailer: headers=%v trailers=%v", res.Header, res.Trailer)
			}
			select {
			case trailerSignal = <-signals:
			case <-time.After(time.Second):
				t.Fatal("sender did not emit BLOB_DIGEST")
			}
			if trailerSignal.FullBlake3 != digest || trailerSignal.AttID != f.sendAtt[0].AttID || trailerSignal.FileSize != int64(len(p)) || trailerSignal.TransferID == "" {
				t.Fatalf("invalid BLOB_DIGEST: %+v", trailerSignal)
			}
		} else if res.ContentLength != int64(len(p)) || res.Header.Get(digestHeader) != digest || len(res.TransferEncoding) != 0 {
			t.Fatalf("known digest not sent in response headers: %v", res.Header)
		}
	}
}

func TestServePreflightErrors(t *testing.T) {
	f := newFixture(t, 350, 1)
	m := New(f.ctx, Options{Identity: f.sender, DB: f.sendDB})
	t.Cleanup(m.Close)
	client, base := transport.HTTPClient(f.receiver, f.sender.DeviceID, serveFixture(t, f, m))
	defer client.CloseIdleConnections()
	att := f.sendAtt[0]
	missing := att
	missing.AttID = protocol.NewUUIDv7()
	assertBlobError(t, f.ctx, client, base, missing, 404, "ATTACHMENT_NOT_FOUND")
	if err := os.WriteFile(f.source, []byte("modified"), 0o600); err != nil {
		t.Fatal(err)
	}
	res := assertBlobError(t, f.ctx, client, base, att, 409, "SOURCE_MODIFIED")
	if res.Latest == nil || res.Latest.Size != 8 || res.Latest.Mtime == 0 || res.Latest.Quick == att.QuickFingerprint || res.Latest.MIME != att.MIMEType {
		t.Fatalf("409 latest metadata: %+v", res.Latest)
	}
	if err := os.Remove(f.source); err != nil {
		t.Fatal(err)
	}
	assertBlobError(t, f.ctx, client, base, att, 410, "SOURCE_MISSING")
}

func assertBlobError(t *testing.T, ctx context.Context, client *http.Client, base string, a storage.Attachment, status int, code string) blobError {
	t.Helper()
	res, err := getBlob(ctx, client, base, a)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var body blobError
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil || res.StatusCode != status || body.Code != code {
		t.Fatalf("blob error: HTTP %d, %+v, %v", res.StatusCode, body, err)
	}
	return body
}

func TestThreeConcurrentUploadsAndPeerBusy(t *testing.T) {
	f := newFixture(t, 1024, 1)
	entered, release := make(chan struct{}, 3), make(chan struct{})
	var unblock sync.Once
	m := New(f.ctx, Options{Identity: f.sender, DB: f.sendDB, OnProgress: func(a ActiveTransfer) {
		if a.BytesDone == 0 {
			entered <- struct{}{}
			<-release
		}
	}})
	t.Cleanup(m.Close)
	defer unblock.Do(func() { close(release) })
	client, base := transport.HTTPClient(f.receiver, f.sender.DeviceID, serveFixture(t, f, m))
	defer client.CloseIdleConnections()
	status := make(chan error, 3)
	for range 3 {
		go func() {
			res, err := getBlob(f.ctx, client, base, f.sendAtt[0])
			if err == nil {
				if res.StatusCode != http.StatusOK {
					err = errors.New(res.Status)
				}
				_, _ = io.Copy(io.Discard, res.Body)
				res.Body.Close()
			}
			status <- err
		}()
	}
	for range 3 {
		select {
		case <-entered:
		case <-time.After(3 * time.Second):
			t.Fatal("did not reach three parallel uploads")
		}
	}
	if got := len(m.ActiveTransfers()); got != 3 {
		t.Fatalf("active upload count = %d", got)
	}
	assertBlobError(t, f.ctx, client, base, f.sendAtt[0], 503, "PEER_BUSY")
	unblock.Do(func() { close(release) })
	for range 3 {
		if err := <-status; err != nil {
			t.Fatal(err)
		}
	}
}

func TestPullSafetyValveAndControlDigestFallback(t *testing.T) {
	f := newFixture(t, 5<<20+10, 1)
	a := f.receiveAtt[0]
	var requests atomic.Int32
	var m *Manager
	digest := digestOf(f.data)
	endpoint := serveFixture(t, f, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests.Add(1)
		w.Header().Set(sizeHeader, strconv.Itoa(len(f.data)))
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(http.StatusOK)
		if err := http.NewResponseController(w).Flush(); err != nil {
			return
		}
		id := req.URL.Query().Get("transfer_id")
		m.AcceptDigest("foreign-peer", protocol.BlobDigest{TransferID: id, AttID: a.AttID, FullBlake3: digestOf(nil), FileSize: a.FileSize})
		m.AcceptDigest(f.sender.DeviceID, protocol.BlobDigest{TransferID: id, AttID: "wrong-att", FullBlake3: digestOf(nil), FileSize: a.FileSize})
		m.AcceptDigest(f.sender.DeviceID, protocol.BlobDigest{TransferID: id, AttID: a.AttID, FullBlake3: digest, FileSize: a.FileSize})
		_, _ = w.Write(f.data)
	}))
	policy := Policy{ReceiveDir: f.dir, DeviceType: "desktop", MinFreeGB: 1}
	opts := receiverOptions(f, endpoint)
	opts.Policy = func() Policy { return policy }
	opts.FreeSpace = func(string) (uint64, error) { return 1, nil }
	report, results, ack := make(chan string, 1), make(chan error, 2), make(chan protocol.PayloadAck, 1)
	opts.OnSafetyValve = func(id string) { report <- id }
	received := make(chan bool, 2)
	opts.OnResult = func(tr ActiveTransfer, err error) {
		received <- tr.Received
		results <- err
	}
	opts.Control = func(_ context.Context, peer, kind string, data any) error {
		if peer == f.sender.DeviceID && kind == protocol.PAYLOADACKED {
			ack <- data.(protocol.PayloadAck)
		}
		return nil
	}
	m = New(f.ctx, opts)
	t.Cleanup(m.Close)
	if err := m.Queue(f.ctx, f.sender.DeviceID, a.AttID, false); err != nil {
		t.Fatal(err)
	}
	select {
	case id := <-report:
		if id != a.AttID {
			t.Fatalf("wrong valve event: %s", id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no disk safety event")
	}
	if err := waitResult(t, results); err != nil {
		t.Fatal(err)
	}
	stored, err := f.receiveDB.GetAttachment(f.ctx, a.AttID)
	if <-received || err != nil || stored.Local.State != storage.RemoteOnly || stored.Local.PauseReason != SafetyValve || requests.Load() != 0 {
		t.Fatalf("automatic safety skip: %+v, requests=%d, err=%v", stored.Local, requests.Load(), err)
	}
	if err := m.Queue(f.ctx, f.sender.DeviceID, a.AttID, true); err != nil {
		t.Fatal(err)
	}
	if err := waitResult(t, results); err != nil {
		t.Fatal(err)
	}
	stored, err = f.receiveDB.GetAttachment(f.ctx, a.AttID)
	if !<-received || err != nil || stored.Local.State != storage.Ready || stored.Local.PauseReason != "" || stored.FullBlake3 != digest || stored.Local.FileID == "" {
		t.Fatalf("manual download with fallback digest: %+v, %v", stored, err)
	}
	select {
	case a := <-ack:
		if a.FullBlake3 != digest || a.AttID != stored.AttID {
			t.Fatalf("wrong payload ACK: %+v", a)
		}
	default:
		t.Fatal("no payload ACK")
	}
}

func TestPullCancellationCleansPartAndRetriesFromZero(t *testing.T) {
	f := newFixture(t, 5<<20+400, 1)
	started := make(chan struct{}, 1)
	var requests atomic.Int32
	var sawRange atomic.Bool
	endpoint := serveFixture(t, f, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			sawRange.Store(true)
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(f.data)))
		w.Header().Set(digestHeader, digestOf(f.data))
		if requests.Add(1) == 1 {
			_, _ = w.Write(f.data[:ChunkSize])
			<-r.Context().Done()
			return
		}
		_, _ = w.Write(f.data)
	}))
	result := make(chan error, 2)
	opts := receiverOptions(f, endpoint)
	opts.OnProgress = func(a ActiveTransfer) {
		if a.BytesDone > 0 {
			select {
			case started <- struct{}{}:
			default:
			}
		}
	}
	opts.OnResult = func(_ ActiveTransfer, err error) { result <- err }
	m := New(f.ctx, opts)
	t.Cleanup(m.Close)
	att := f.receiveAtt[0]
	if err := m.Queue(f.ctx, f.sender.DeviceID, att.AttID, true); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("no bytes streamed to the .part file")
	}
	m.CancelTransfer(att.AttID)
	if err := waitResult(t, result); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel error: %v", err)
	}
	parts, err := os.ReadDir(filepath.Join(f.dir, ".localink_tmp"))
	if err != nil || len(parts) != 0 || len(m.ActiveTransfers()) != 0 {
		t.Fatalf("stale .part or in-memory state: %v, %v", parts, err)
	}
	if a, _ := f.receiveDB.GetAttachment(f.ctx, att.AttID); a.Local.State != storage.RemoteOnly {
		t.Fatalf("canceled transfer state: %+v", a.Local)
	}
	if err := m.Queue(f.ctx, f.sender.DeviceID, att.AttID, true); err != nil {
		t.Fatal(err)
	}
	if err := waitResult(t, result); err != nil {
		t.Fatal(err)
	}
	a, err := f.receiveDB.GetAttachment(f.ctx, att.AttID)
	if err != nil || a.Local.State != storage.Ready || requests.Load() != 2 || sawRange.Load() {
		t.Fatalf("full-file retry: %+v, requests=%d, range=%v, %v", a.Local, requests.Load(), sawRange.Load(), err)
	}
}

func TestDownloadQueueLimitsThreePerPeer(t *testing.T) {
	f := newFixture(t, 1024, 4)
	entered, release := make(chan struct{}, 4), make(chan struct{})
	var unblock sync.Once
	endpoint := serveFixture(t, f, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		entered <- struct{}{}
		<-release
		w.Header().Set(digestHeader, digestOf(f.data))
		_, _ = w.Write(f.data)
	}))
	results := make(chan error, 4)
	opts := receiverOptions(f, endpoint)
	opts.OnResult = func(_ ActiveTransfer, err error) { results <- err }
	m := New(f.ctx, opts)
	t.Cleanup(m.Close)
	defer unblock.Do(func() { close(release) })
	for _, att := range f.receiveAtt {
		if err := m.Queue(f.ctx, f.sender.DeviceID, att.AttID, true); err != nil {
			t.Fatal(err)
		}
	}
	for range 3 {
		select {
		case <-entered:
		case <-time.After(3 * time.Second):
			t.Fatal("download queue did not fill three slots")
		}
	}
	select {
	case <-entered:
		t.Fatal("a fourth request ran concurrently")
	case <-time.After(50 * time.Millisecond):
	}
	unblock.Do(func() { close(release) })
	for range 4 {
		if err := waitResult(t, results); err != nil {
			t.Fatal(err)
		}
	}
}

func TestShouldAutoPull(t *testing.T) {
	for _, sender := range []string{"desktop", "mobile"} {
		if !ShouldAutoPull(sender, "desktop", 50<<20, 20) || !ShouldAutoPull(sender, "mobile", 20<<20, 20) ||
			ShouldAutoPull(sender, "mobile", (20<<20)+1, 20) {
			t.Fatalf("invalid policy for %s sender", sender)
		}
	}
}

func waitResult(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("transfer did not finish")
		return nil
	}
}
