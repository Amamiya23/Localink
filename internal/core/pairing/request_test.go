package pairing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"localink/internal/core/protocol"
	"localink/internal/core/transport"
)

func TestPairSAS(t *testing.T) {
	a, b := []byte{12, 34}, []byte{56, 78}
	const requestID = "0193f154-b1c1-7000-baaa-123456789abc"
	if got := pairSAS(a, b, requestID); got != "1669" || pairSAS(b, a, requestID) != got {
		t.Fatalf("SAS = %q, reverse = %q", got, pairSAS(b, a, requestID))
	}
}

func TestPairRequestRejectionCooldownAndBusy(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	host, requester, other := newPairManager(t), newPairManager(t), newPairManager(t)
	start := time.Now()
	var elapsed atomic.Int64
	host.now = func() time.Time { return start.Add(time.Duration(elapsed.Load())) }
	changes := make(chan struct{}, 8)
	host.onRequestChange = func() { changes <- struct{}{} }
	addr := servePairing(t, host)
	endpoint := transport.DialOptions{Port: int(addr.Port()), LastKnownIP: addr.Addr()}

	startRequest := func(client *Manager) <-chan error {
		result := make(chan error, 1)
		go func() { _, err := client.RequestPair(ctx, endpoint, nil); result <- err }()
		return result
	}
	nextChange := func() {
		t.Helper()
		select {
		case <-changes:
		case <-ctx.Done():
			t.Fatal("missing pairing request change")
		}
	}
	first := startRequest(requester)
	nextChange()
	pending := host.PendingPairRequest()
	if pending == nil || pending.DeviceID != requester.id.DeviceID || !pending.ExpiresAt.Equal(start.Add(TTL)) {
		t.Fatalf("unexpected pending request: %+v", pending)
	}
	assertPairStatus(t, ctx, other, endpoint, other.profile(), http.StatusServiceUnavailable, "PAIR_BUSY")
	if err := host.RespondPairRequest(pending.RequestID, false); err != nil {
		t.Fatal(err)
	}
	if err := <-first; !errors.Is(err, ErrPairRejected) {
		t.Fatalf("rejected request returned %v", err)
	}
	nextChange()
	if host.PendingPairRequest() != nil {
		t.Fatal("rejected request is still pending")
	}
	elapsed.Store(int64(rejectionCooldown - time.Millisecond))
	assertPairStatus(t, ctx, requester, endpoint, requester.profile(), http.StatusTooManyRequests, "PAIR_COOLDOWN")
	if _, err := requester.RequestPair(ctx, endpoint, nil); !errors.Is(err, ErrPairCooldown) {
		t.Fatalf("cooldown returned %v", err)
	}
	forged := requester.profile()
	forged.DeviceID = other.id.DeviceID
	assertPairStatus(t, ctx, requester, endpoint, forged, http.StatusBadRequest, "")

	elapsed.Store(int64(rejectionCooldown))
	retry := startRequest(requester)
	nextChange()
	pending = host.PendingPairRequest()
	if pending == nil {
		t.Fatal("request did not enter pending after cooldown")
	}
	if err := host.RespondPairRequest(pending.RequestID, false); err != nil {
		t.Fatal(err)
	}
	if err := <-retry; !errors.Is(err, ErrPairRejected) {
		t.Fatalf("retry returned %v", err)
	}
}

func assertPairStatus(t *testing.T, ctx context.Context, peer *Manager, endpoint transport.DialOptions, profile Profile, status int, code string) {
	t.Helper()
	client, base := transport.HTTPClient(peer.id, "", endpoint)
	defer client.CloseIdleConnections()
	data, err := json.Marshal(pairRequest{protocol.NewUUIDv7(), profile})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+requestPath, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != status {
		t.Fatalf("HTTP %d, want %d", response.StatusCode, status)
	}
	if code != "" {
		var body map[string]string
		if err := json.NewDecoder(response.Body).Decode(&body); err != nil || body["code"] != code {
			t.Fatalf("response body = %v, %v; want %s", body, err, code)
		}
	}
}

func TestPairRequestTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	host, requester := newPairManager(t), newPairManager(t)
	start := time.Now()
	var elapsed atomic.Int64
	host.now = func() time.Time { return start.Add(time.Duration(elapsed.Load())) }
	host.onRequestChange = func() { elapsed.Store(int64(TTL)) }
	addr := servePairing(t, host)
	endpoint := transport.DialOptions{Port: int(addr.Port()), LastKnownIP: addr.Addr()}
	if _, err := requester.RequestPair(ctx, endpoint, nil); !errors.Is(err, ErrPairTimeout) {
		t.Fatalf("timed-out request returned %v", err)
	}
	if host.PendingPairRequest() != nil {
		t.Fatal("timed-out request is still pending")
	}
}
