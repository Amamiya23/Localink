package transport

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"testing"
	"time"
)

func TestDialOrder(t *testing.T) {
	addr := netip.MustParseAddr
	last := addr("10.0.0.5")
	onSubnet := addr("192.168.3.25")
	other := addr("192.168.1.4")
	primary, fallback := dialOrder(DialOptions{
		LastKnownIP: last, LocalIPs: []netip.Addr{addr("192.168.3.15")},
		Candidates: []netip.Addr{other, addr("::ffff:192.168.3.25"), last, {}, onSubnet},
	})
	if !slices.Equal(primary, []netip.Addr{last, onSubnet}) || !slices.Equal(fallback, []netip.Addr{other}) {
		t.Fatalf("primary=%v fallback=%v", primary, fallback)
	}
}

func TestHappyEyeballsRacesAfterTLSStall(t *testing.T) {
	stalledIP := netip.MustParseAddr("127.0.0.1")
	serverIP := netip.MustParseAddr("127.0.0.2")
	port, hello, closed := blackholeTLS(t, stalledIP, 0)
	id := testIdentity(t)
	server := testServer(t, ServerOptions{Identity: id, Address: serverIP.String(), PreferredPort: port})
	if server.Port() != port {
		t.Fatalf("separate loopback addresses should share test port: %d, %d", port, server.Port())
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	config := NewClientTLSConfig(testIdentity(t), id.DeviceID, nil)
	start := time.Now()
	conn, err := DialHappyEyeballs(ctx, config, DialOptions{
		Port: port, LastKnownIP: stalledIP, Candidates: []netip.Addr{serverIP}, LocalIPs: []netip.Addr{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	elapsed := time.Since(start)
	if elapsed < 300*time.Millisecond || conn.RemoteAddr().(*net.TCPAddr).AddrPort().Addr().Unmap() != serverIP {
		t.Fatalf("wrong fallback timing or winner: %s after %v", conn.RemoteAddr(), elapsed)
	}
	select {
	case <-hello:
	default:
		t.Fatal("preferred candidate never received a TLS ClientHello")
	}
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("losing TLS handshake was not canceled")
	}
	t.Logf("fallback completed after %s and canceled the stalled handshake", elapsed)
}

func TestHappyEyeballsErrorClassification(t *testing.T) {
	ip := netip.MustParseAddr("127.0.0.1")
	config := NewClientTLSConfig(testIdentity(t), "", nil)
	t.Run("all refused", func(t *testing.T) {
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := listener.Addr().(*net.TCPAddr).Port
		if err := listener.Close(); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		conn, err := DialHappyEyeballs(ctx, config, DialOptions{
			Port: port, Candidates: []netip.Addr{ip, netip.MustParseAddr("127.0.0.2")}, LocalIPs: []netip.Addr{},
		})
		if !errors.Is(err, ErrConnRefused) || conn != nil {
			t.Fatalf("expected ERR_CONN_REFUSED, got conn=%v, err=%v", conn, err)
		}
	})
	t.Run("all timed out", func(t *testing.T) {
		second := netip.MustParseAddr("127.0.0.2")
		port, _, _ := blackholeTLS(t, ip, 0)
		blackholeTLS(t, second, port)
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		conn, err := DialHappyEyeballs(ctx, config, DialOptions{
			Port: port, Candidates: []netip.Addr{ip, second}, LocalIPs: []netip.Addr{},
			FallbackDelay: 30 * time.Millisecond, AttemptTimeout: 120 * time.Millisecond,
		})
		if !errors.Is(err, ErrAllTimeout) || conn != nil {
			t.Fatalf("expected ERR_ALL_TIMEOUT, got conn=%v, err=%v", conn, err)
		}
	})
	t.Run("pin mismatch", func(t *testing.T) {
		id := testIdentity(t)
		server := testServer(t, ServerOptions{Identity: id, Address: ip.String()})
		config := NewClientTLSConfig(testIdentity(t), testIdentity(t).DeviceID, nil)
		conn, err := DialHappyEyeballs(t.Context(), config, DialOptions{Port: server.Port(), LastKnownIP: ip, LocalIPs: []netip.Addr{}})
		if !errors.Is(err, ErrPeerIDMismatch) || conn != nil {
			t.Fatalf("expected pin mismatch, got conn=%v, err=%v", conn, err)
		}
	})
}

// blackholeTLS accepts a real TCP connection and reads the initial TLS bytes
// without sending any response, so the test controls the handshake stall.
func blackholeTLS(t *testing.T, ip netip.Addr, port int) (int, <-chan struct{}, <-chan struct{}) {
	t.Helper()
	listener, err := net.Listen("tcp4", net.JoinHostPort(ip.String(), strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	hello, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(6 * time.Second))
		var first [1]byte
		if _, err := io.ReadFull(conn, first[:]); err == nil && first[0] == 22 {
			close(hello)
		}
		_, _ = io.Copy(io.Discard, conn)
	}()
	return listener.Addr().(*net.TCPAddr).Port, hello, done
}
