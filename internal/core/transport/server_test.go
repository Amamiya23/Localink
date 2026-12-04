package transport

import (
	"bufio"
	"bytes"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"localink/internal/core/identity"
	"localink/internal/core/storage"
)

func testIdentity(t *testing.T) *identity.Identity {
	t.Helper()
	id, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func testTrustDB(t *testing.T, peer *identity.Identity) *storage.DB {
	t.Helper()
	db, err := storage.OpenPath(t.Context(), filepath.Join(t.TempDir(), "trust.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	err = db.UpsertDevice(t.Context(), storage.Device{
		DeviceID: peer.DeviceID, DisplayName: "Test peer", DeviceType: "desktop",
		PublicKeySPKI: peer.TLSCertificate.Leaf.RawSubjectPublicKeyInfo, TrustLevel: storage.TrustTrusted,
	})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func testServer(t *testing.T, opts ServerOptions) *Server {
	t.Helper()
	server, err := Listen(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := server.Close(); err != nil {
			t.Error(err)
		}
	})
	return server
}

func testHTTPClient(t *testing.T, config *tls.Config) *http.Client {
	t.Helper()
	transport := &http.Transport{TLSClientConfig: config}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport, Timeout: 4 * time.Second}
}

func TestTwoLocalServersMTLS(t *testing.T) {
	a, b, stranger := testIdentity(t), testIdentity(t), testIdentity(t)
	trustA, trustB := testTrustDB(t, b), testTrustDB(t, a)
	var stealth, pairing atomic.Bool
	stealth.Store(true)
	serverA := testServer(t, ServerOptions{
		Identity: a, Trust: trustA, Address: "127.0.0.1", StealthMode: stealth.Load, PairingWindowActive: pairing.Load,
		Pair: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			peer, err := PeerFromRequest(r)
			if err != nil || peer.DeviceID != stranger.DeviceID || !bytes.Equal(peer.SPKI, stranger.TLSCertificate.Leaf.RawSubjectPublicKeyInfo) {
				http.Error(w, "unexpected pairing peer", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}),
		WebSocket: http.HandlerFunc(upgradeTestWebSocket),
		Blob:      http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("blob")) }),
	})
	serverB := testServer(t, ServerOptions{Identity: b, Trust: trustB, Address: "127.0.0.1", PreferredPort: serverA.Port()})
	if serverA.Port() == 0 || serverB.Port() == 0 || serverA.Port() == serverB.Port() {
		t.Fatalf("occupied preferred port did not fall back: A=%d B=%d", serverA.Port(), serverB.Port())
	}
	addrA := net.JoinHostPort("127.0.0.1", strconv.Itoa(serverA.Port()))
	urlA := "https://" + addrA
	urlB := "https://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(serverB.Port()))
	observedSPKI := make(chan PeerInfo, 2)
	configB := NewClientTLSConfig(b, a.DeviceID, func(id string, spki []byte) {
		select {
		case observedSPKI <- PeerInfo{id, spki}:
		default:
		}
	})
	clientB := testHTTPClient(t, configB)
	clientA := testHTTPClient(t, NewClientTLSConfig(a, b.DeviceID, nil))
	for _, probe := range []struct {
		client *http.Client
		url    string
	}{{clientB, urlA}, {clientA, urlB}} {
		resp, err := probe.client.Get(probe.url + "/v1/health")
		if err != nil {
			t.Fatal(err)
		}
		var result struct{ OK bool }
		decodeErr := json.NewDecoder(resp.Body).Decode(&result)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || decodeErr != nil || !result.OK || resp.TLS.Version != tls.VersionTLS13 {
			t.Fatalf("trusted health %s: status=%d result=%+v err=%v TLS=%x", probe.url, resp.StatusCode, result, decodeErr, resp.TLS.Version)
		}
	}
	select {
	case observed := <-observedSPKI:
		if observed.DeviceID != a.DeviceID || !bytes.Equal(observed.SPKI, a.TLSCertificate.Leaf.RawSubjectPublicKeyInfo) {
			t.Fatal("pin callback received wrong identity")
		}
	default:
		t.Fatal("handshake did not call SPKI callback")
	}
	resp, err := clientB.Get(urlA + "/v1/blobs/test")
	if err != nil {
		t.Fatal(err)
	}
	blob, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK || string(blob) != "blob" {
		t.Fatalf("trusted blob: status=%d, body=%q, err=%v", resp.StatusCode, blob, err)
	}
	verifyWebSocketUpgrade(t, addrA, NewClientTLSConfig(b, a.DeviceID, nil))
	wrongPin := testHTTPClient(t, NewClientTLSConfig(b, stranger.DeviceID, nil))
	if response, err := wrongPin.Get(urlA + "/v1/health"); !errors.Is(err, ErrPeerIDMismatch) || response != nil {
		t.Fatalf("wrong pin must fail in TLS: response=%v, err=%v", response, err)
	}
	noCert := NewClientTLSConfig(b, a.DeviceID, nil)
	noCert.Certificates = nil
	if response, err := testHTTPClient(t, noCert).Get(urlA + "/v1/health"); err == nil || response != nil {
		t.Fatalf("server allowed TLS without a client certificate: response=%v, err=%v", response, err)
	}
	oldTLS := NewClientTLSConfig(b, a.DeviceID, nil)
	oldTLS.MinVersion, oldTLS.MaxVersion = tls.VersionTLS12, tls.VersionTLS12
	if response, err := testHTTPClient(t, oldTLS).Get(urlA + "/v1/health"); err == nil || response != nil {
		t.Fatalf("server allowed TLS 1.2: response=%v, err=%v", response, err)
	}
	clientStranger := testHTTPClient(t, NewClientTLSConfig(stranger, a.DeviceID, nil))
	assertProtectedRoutes(t, clientStranger, urlA)
	if err := trustA.SetTrustLevel(t.Context(), b.DeviceID, storage.TrustBlocked); err != nil {
		t.Fatal(err)
	}
	assertProtectedRoutes(t, clientB, urlA)
	paired, err := clientStranger.Post(urlA+"/v1/pair/qr", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	assertForbidden(t, paired, "PAIRING_WINDOW_CLOSED")
	pairing.Store(true)
	paired, err = clientStranger.Post(urlA+"/v1/pair/qr", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	paired.Body.Close()
	if paired.StatusCode != http.StatusNoContent {
		t.Fatalf("active pairing window returned %d", paired.StatusCode)
	}
}

func assertProtectedRoutes(t *testing.T, client *http.Client, base string) {
	t.Helper()
	for _, path := range []string{"/v1/health", "/v1/ws", "/v1/blobs/test"} {
		resp, err := client.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		assertForbidden(t, resp, "UNTRUSTED_PEER")
	}
}

func assertForbidden(t *testing.T, resp *http.Response, code string) {
	t.Helper()
	defer resp.Body.Close()
	var detail struct{ Code, Message string }
	err := json.NewDecoder(resp.Body).Decode(&detail)
	if resp.StatusCode != http.StatusForbidden || err != nil || detail.Code != code || detail.Message == "" || !resp.Close {
		t.Fatalf("%s: status=%d, close=%v, detail=%+v, err=%v", resp.Request.URL.Path, resp.StatusCode, resp.Close, detail, err)
	}
}

func upgradeTestWebSocket(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Upgrade") != "websocket" || r.Header.Get("Sec-WebSocket-Version") != "13" {
		http.Error(w, "expected WebSocket upgrade", http.StatusBadRequest)
		return
	}
	conn, buffers, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	key := r.Header.Get("Sec-WebSocket-Key")
	accept := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	_, _ = fmt.Fprintf(buffers, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n",
		base64.StdEncoding.EncodeToString(accept[:]))
	_ = buffers.Flush()
}

func verifyWebSocketUpgrade(t *testing.T, address string, config *tls.Config) {
	t.Helper()
	conn, err := dialTLS(t.Context(), config, address)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		t.Fatal(err)
	}
	const key = "dGhlIHNhbXBsZSBub25jZQ=="
	if _, err := fmt.Fprintf(conn, "GET /v1/ws HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: %s\r\n\r\n", address, key); err != nil {
		t.Fatal(err)
	}
	response, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil || response.StatusCode != http.StatusSwitchingProtocols || response.Header.Get("Sec-WebSocket-Accept") != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Fatalf("WSS upgrade on shared listener: response=%v, err=%v", response, err)
	}
	response.Body.Close()
}
