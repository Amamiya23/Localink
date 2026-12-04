package pairing

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"net/netip"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"localink/internal/core/identity"
	"localink/internal/core/storage"
	"localink/internal/core/transport"
)

func newPairManager(t *testing.T) *Manager {
	t.Helper()
	id, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	db, err := storage.OpenPath(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return New(id, db, func() Profile {
		return Profile{id.DeviceID, "测试设备", "desktop", transport.DefaultPort, []string{"127.0.0.1"}}
	}, nil, nil)
}

func servePairing(t *testing.T, host *Manager) netip.AddrPort {
	t.Helper()
	s, err := transport.Listen(transport.ServerOptions{Identity: host.id, Trust: host.db, Address: "127.0.0.1", Pair: host})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	profile := host.profile()
	profile.ListenPort = s.Port()
	host.profile = func() Profile { return profile }
	return netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(s.Port()))
}

func TestPairingQRPNG(t *testing.T) {
	host := newPairManager(t)
	profile := host.profile()
	profile.DisplayName = strings.Repeat("设备名", 28) + "长"
	for last := byte(240); last < 255; last++ {
		profile.CandidateIPs = append(profile.CandidateIPs, netip.AddrFrom4([4]byte{192, 168, 100, last}).String())
	}
	host.profile = func() Profile { return profile }
	session, err := host.Refresh()
	if err != nil {
		t.Fatal(err)
	}
	uri, err := url.Parse(session.QRURI)
	if err != nil {
		t.Fatal(err)
	}
	if name := uri.Query().Get("name"); name != profile.DisplayName {
		t.Fatalf("QR name length = %d, want %d", len(name), len(profile.DisplayName))
	}
	img, err := png.Decode(bytes.NewReader(session.QRPNG))
	if err != nil {
		t.Fatal(err)
	}
	const size, margin = 512, 8
	if b := img.Bounds(); b.Dx() != size || b.Dy() != size {
		t.Fatalf("QR bounds = %v, want %d×%d", b, size, size)
	}
	black := 0
	for y := range size {
		for x := range size {
			r, g, b, a := img.At(x, y).RGBA()
			if r != g || g != b || a != 0xffff || (r != 0 && r != 0xffff) {
				t.Fatalf("QR pixel (%d, %d) is not opaque black or white", x, y)
			}
			if r == 0 {
				if x < margin || x >= size-margin || y < margin || y >= size-margin {
					t.Fatalf("black QR pixel (%d, %d) in quiet zone", x, y)
				}
				black++
			}
		}
	}
	if black == 0 {
		t.Fatal("QR PNG contains no black modules")
	}
}

func TestQRSingleUseAnd60SecondExpiry(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	client, host := newPairManager(t), newPairManager(t)
	servePairing(t, host)
	var elapsed atomic.Int64
	start := time.Now()
	host.now = func() time.Time { return start.Add(time.Duration(elapsed.Load())) }
	old, err := host.Refresh()
	if err != nil || old.RemainingSeconds != 60 {
		t.Fatalf("refresh: %v, %v", old.RemainingSeconds, err)
	}
	elapsed.Store(int64(60 * time.Second))
	if _, err := client.PairByQR(ctx, old.QRURI); !errors.Is(err, ErrAuthentication) {
		t.Fatalf("expired token was accepted: %v", err)
	}
	current, err := host.Refresh()
	if err != nil || current.QRURI == old.QRURI {
		t.Fatalf("refresh did not mint a new QR token: %v", err)
	}
	workers := make(chan error, 2)
	for range 2 {
		go func() { _, err := client.PairByQR(ctx, current.QRURI); workers <- err }()
	}
	accepted := 0
	for range 2 {
		switch err := <-workers; {
		case err == nil:
			accepted++
		case errors.Is(err, ErrAuthentication):
		default:
			t.Fatal(err)
		}
	}
	if accepted != 1 {
		t.Fatalf("token accepted %d times", accepted)
	}
	if trusted, err := host.db.IsTrusted(ctx, client.id.DeviceID); err != nil || !trusted {
		t.Fatalf("host did not persist trust: %v", err)
	}
	if _, err := host.db.GetConversation(ctx, "peer_"+client.id.DeviceID); err != nil {
		t.Fatal(err)
	}
}

func TestSPAKE2PairingAndFiveWrongCodes(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	client, host := newPairManager(t), newPairManager(t)
	addr := servePairing(t, host)
	session, err := host.Refresh()
	if err != nil {
		t.Fatal(err)
	}
	_, oldCode, err := ParseShortCode(session.ShortCode, addr.Addr(), netip.AddrPort{})
	if err != nil {
		t.Fatal(err)
	}
	wrong := "0000"
	if oldCode == wrong {
		wrong = "0001"
	}
	for i := range maxAttempts {
		if _, err := client.PairByShortCode(ctx, addr, wrong); !errors.Is(err, ErrAuthentication) {
			t.Fatalf("attempt %d returned %v", i+1, err)
		}
		current, err := host.Session()
		if err != nil || (i < maxAttempts-1) != (current.ShortCode == session.ShortCode) {
			t.Fatalf("session after %d failures changed unexpectedly: %v", i+1, err)
		}
	}
	if _, err := client.PairByShortCode(ctx, addr, oldCode); !errors.Is(err, ErrAuthentication) {
		t.Fatalf("retired code was accepted: %v", err)
	}
	current, err := host.Session()
	if err != nil {
		t.Fatal(err)
	}
	if current.QRURI != session.QRURI || !current.ExpiresAt.Equal(session.ExpiresAt) {
		t.Fatal("short-code rotation changed the QR token or extended the window")
	}
	_, code, _ := ParseShortCode(current.ShortCode, addr.Addr(), netip.AddrPort{})
	paired, err := client.PairByShortCode(ctx, addr, code)
	if err != nil || paired.DeviceID != host.id.DeviceID || !bytes.Equal(paired.PublicKeySPKI, host.id.TLSCertificate.Leaf.RawSubjectPublicKeyInfo) {
		t.Fatalf("SPAKE2 pairing: %v, %v", paired.DeviceID, err)
	}
}

func TestSPAKE2BindsTLSKeysAndSession(t *testing.T) {
	a, b := startSPAKE("0052", true), startSPAKE("0052", false)
	clientSPKI, serverSPKI, nextSPKI := []byte("client SPKI"), []byte("server SPKI"), []byte("other TLS SPKI")
	session := token128()
	aA, aB, err := a.confirmations(b.message, clientSPKI, serverSPKI, session)
	if err != nil {
		t.Fatal(err)
	}
	bA, bB, err := b.confirmations(a.message, clientSPKI, serverSPKI, session)
	if err != nil || !bytes.Equal(aA, bA) || !bytes.Equal(aB, bB) || bytes.Equal(aA, aB) {
		t.Fatalf("confirmation keys do not agree or are not directional: %v", err)
	}
	for _, test := range []struct {
		client, server []byte
		session        string
	}{{nextSPKI, serverSPKI, session}, {clientSPKI, nextSPKI, session}, {clientSPKI, serverSPKI, token128()}, {serverSPKI, clientSPKI, session}} {
		badA, badB, err := b.confirmations(a.message, test.client, test.server, test.session)
		if err != nil || bytes.Equal(aA, badA) || bytes.Equal(aB, badB) {
			t.Fatalf("SPKI or session substitution survived: %v", err)
		}
	}
	if _, _, err := a.confirmations(make([]byte, 32), clientSPKI, serverSPKI, session); err == nil {
		t.Fatal("accepted a small-order SPAKE2 point")
	}
}

func TestSPAKE2AbandonedInitsAreCharged(t *testing.T) {
	host, client := newPairManager(t), newPairManager(t)
	start := time.Now()
	now := start
	host.now = func() time.Time { return now }
	_, _ = host.Refresh()
	old := host.code
	peer := transport.PeerInfo{DeviceID: client.id.DeviceID, SPKI: client.id.TLSCertificate.Leaf.RawSubjectPublicKeyInfo}
	for range maxAttempts {
		a := startSPAKE("1234", true)
		if _, err := host.begin(peer, client.profile(), "127.0.0.1", a.message); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := host.begin(peer, client.profile(), "127.0.0.1", startSPAKE("1235", true).message); !errors.Is(err, ErrAuthentication) {
		t.Fatalf("sixth init returned %v", err)
	}
	now = start.Add(attemptTTL)
	if !host.Active() || host.code == old {
		t.Fatal("abandoned attempts did not invalidate the code")
	}
	now = now.Add(TTL)
	if host.Active() {
		t.Fatal("short code eligible after 60 seconds")
	}
}

func TestParseShortCode(t *testing.T) {
	local := netip.MustParseAddr("192.168.55.45")
	for input, want := range map[string]string{
		".105 · 8492": "192.168.55.105:53318", ".105:54120 · 8492": "192.168.55.105:54120",
		"1.105 · 8492": "192.168.1.105:53318", "192.168.1.105:54120 · 8492": "192.168.1.105:54120", "8492": "192.168.1.105:54120",
	} {
		var known netip.AddrPort
		if !strings.Contains(input, "·") {
			known = netip.MustParseAddrPort(want)
		}
		if got, code, err := ParseShortCode(input, local, known); err != nil || got.String() != want || code != "8492" {
			t.Errorf("%q = %v, %q, %v", input, got, code, err)
		}
	}
	for _, input := range []string{".256 · 1234", ".105:65536 · 1234", ".105 · 123", ".105 · １２３４", "1234"} {
		if _, _, err := ParseShortCode(input, local, netip.AddrPort{}); err == nil {
			t.Errorf("accepted invalid short code %q", input)
		}
	}
}
