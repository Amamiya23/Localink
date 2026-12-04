package protocol

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"localink/internal/core/identity"
	"localink/internal/core/transport"
)

func TestUUIDv7StrictlyIncreasingAndRFCBits(t *testing.T) {
	var previous string
	for range 5000 {
		id := NewUUIDv7()
		bytes, err := hex.DecodeString(strings.ReplaceAll(id, "-", ""))
		if err != nil || len(bytes) != 16 || bytes[6]>>4 != 7 || bytes[8]>>6 != 2 || id <= previous {
			t.Fatalf("invalid UUIDv7 %q after %q", id, previous)
		}
		previous = id
	}
}

func TestHLCObservesRemoteAndClockRollback(t *testing.T) {
	a, b := NewHLC("a"), NewHLC("b")
	now := time.Now()
	a.now = func() time.Time { return now }
	b.now = func() time.Time { return now.Add(10 * time.Second) }
	x, y := a.Now(), a.Now()
	if x >= y {
		t.Fatalf("local HLC stalled: %q, %q", x, y)
	}
	remote := b.Now()
	merged, err := a.Receive(remote)
	if err != nil || merged <= remote {
		t.Fatalf("remote clock not advanced: %q, %q, %v", remote, merged, err)
	}
	now = now.Add(-time.Minute)
	if got := a.Now(); got <= merged {
		t.Fatalf("wall clock rollback moved HLC backwards: %q", got)
	}
	if _, err := a.Receive("invalid"); err == nil {
		t.Fatal("accepted malformed HLC")
	}
}

func TestExtractURLsAndOTP(t *testing.T) {
	for _, test := range []struct {
		input, otp string
		urls       []string
	}{
		{"验证码为 0123，请阅读 (https://example.com/x(y))。 https://example.com/x(y)", "0123", []string{"https://example.com/x(y)"}},
		{"提取码：B9m2。http://192.168.0.1:8080/index?q=4", "B9m2", []string{"http://192.168.0.1:8080/index?q=4"}},
		{"Your verification code is 998877. ftp://example.com, https:///bad", "998877", nil},
		{"ordinary number 202603 and https://example.org!", "", []string{"https://example.org"}},
	} {
		urls, otp := ExtractURLsAndOTP(test.input)
		if !slices.Equal(urls, test.urls) || otp != test.otp {
			t.Errorf("%q: urls=%v otp=%q", test.input, urls, otp)
		}
	}
}

type testTrust struct{}

func (testTrust) IsTrusted(context.Context, string) (bool, error) { return true, nil }

func testIdentity(t *testing.T) *identity.Identity {
	t.Helper()
	id, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func serveControl(t *testing.T, id *identity.Identity, m http.Handler) int {
	t.Helper()
	s, err := transport.Listen(transport.ServerOptions{Identity: id, Trust: testTrust{}, Address: "127.0.0.1", WebSocket: m})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s.Port()
}

func dialControl(t *testing.T, ctx context.Context, local, remote *identity.Identity, port int) *websocket.Conn {
	t.Helper()
	client, base := transport.HTTPClient(local, remote.DeviceID, transport.DialOptions{Port: port, LastKnownIP: netip.MustParseAddr("127.0.0.1")})
	defer client.CloseIdleConnections()
	c, _, err := websocket.Dial(ctx, "wss"+strings.TrimPrefix(base, "https")+"/v1/ws", &websocket.DialOptions{HTTPClient: client})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

func sendHello(t *testing.T, ctx context.Context, c *websocket.Conn, id string) {
	t.Helper()
	b, err := EncodeFrame(HELLO, Hello{Version: 1, DeviceID: id})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Write(ctx, websocket.MessageText, b); err != nil {
		t.Fatal(err)
	}
}

func waitOnline(t *testing.T, ctx context.Context, m *Manager, peer string) {
	t.Helper()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for !m.PeerOnline(peer) {
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatalf("peer did not become online: %v", ctx.Err())
		}
	}
}

func TestGlareRetainsSmallerDeviceOutboundAndClosesOldWith4001(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	a, b := testIdentity(t), testIdentity(t)
	if a.DeviceID > b.DeviceID {
		a, b = b, a
	}
	am, bm := NewManager(ctx, Options{Identity: a}), NewManager(ctx, Options{Identity: b})
	t.Cleanup(am.Close)
	t.Cleanup(bm.Close)
	aPort, bPort := serveControl(t, a, am), serveControl(t, b, bm)
	loser := dialControl(t, ctx, b, a, aPort)
	if first, err := readFrame(ctx, loser); err != nil || first.Type != HELLO {
		t.Fatalf("first inbound frame: %+v, %v", first, err)
	}
	sendHello(t, ctx, loser, b.DeviceID)
	waitOnline(t, ctx, am, b.DeviceID)

	// This connection was already dialing when the nonpreferred inbound won.
	winner := dialControl(t, ctx, a, b, bPort)
	am.wg.Go(func() {
		am.run(ctx, &Session{PeerID: b.DeviceID, conn: winner, outbound: true, done: make(chan struct{})})
	})
	if _, _, err := loser.Read(ctx); websocket.CloseStatus(err) != DuplicateSession || !strings.Contains(err.Error(), "DUPLICATE_SESSION") {
		t.Fatalf("superseded control session closed with %v", err)
	}
	waitOnline(t, ctx, am, b.DeviceID)
	waitOnline(t, ctx, bm, a.DeviceID)
	am.mu.Lock()
	aOutbound := am.sessions[b.DeviceID].outbound
	am.mu.Unlock()
	bm.mu.Lock()
	bOutbound := bm.sessions[a.DeviceID].outbound
	bm.mu.Unlock()
	if !aOutbound || bOutbound {
		t.Fatal("glare retained the wrong direction")
	}
	duplicate := dialControl(t, ctx, b, a, aPort)
	if _, _, err := duplicate.Read(ctx); websocket.CloseStatus(err) != DuplicateSession {
		t.Fatalf("duplicate inbound closed with %v", err)
	}
}

func TestHeartbeatDisconnectsPeerThatDoesNotPong(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	a, b := testIdentity(t), testIdentity(t)
	offline := make(chan struct{}, 1)
	m := NewManager(ctx, Options{Identity: a, Idle: 25 * time.Millisecond, PongTimeout: 20 * time.Millisecond,
		OnOnline: func(_ string, online bool) {
			if !online {
				offline <- struct{}{}
			}
		}})
	t.Cleanup(m.Close)
	port := serveControl(t, a, m)
	c := dialControl(t, ctx, b, a, port)
	if first, err := readFrame(ctx, c); err != nil || first.Type != HELLO {
		t.Fatalf("HELLO: %+v, %v", first, err)
	}
	sendHello(t, ctx, c, b.DeviceID)
	if ping, err := readFrame(ctx, c); err != nil || ping.Type != PING || string(ping.Payload) != "{}" {
		t.Fatalf("PING: %+v, %v", ping, err)
	}
	select {
	case <-offline:
	case <-ctx.Done():
		t.Fatal("missing PONG did not close the connection")
	}
	if m.PeerOnline(b.DeviceID) {
		t.Fatal("timed-out peer remains online")
	}
}

func TestWireMessageOmitsConversationAndEnforcesFrameLimit(t *testing.T) {
	wire, err := EncodeFrame(MSGPUSH, Message{MsgID: NewUUIDv7(), Attachments: []Attachment{{AttID: NewUUIDv7(), Thumb: []byte{1, 2, 3}}}})
	if err != nil || strings.Contains(string(wire), "conv_id") {
		t.Fatalf("invalid wire message: %s, %v", wire, err)
	}
	var f Frame
	if err := json.Unmarshal(wire, &f); err != nil || f.Type != MSGPUSH || f.ReqID == "" || f.TS <= 0 || !strings.Contains(string(f.Payload), `"thumbnail":"AQID"`) {
		t.Fatalf("wrong frame envelope: %+v, %v", f, err)
	}
	if _, err := EncodeFrame(MSGPUSH, Message{TextContent: strings.Repeat("a", MaxFrameBytes)}); err == nil {
		t.Fatal("oversized control frame was accepted")
	}
}
