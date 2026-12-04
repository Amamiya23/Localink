package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"

	"localink/internal/core/discovery"
	"localink/internal/core/pairing"
	"localink/internal/core/protocol"
	"localink/internal/core/storage"
)

func TestNearbyPairRequestEndToEnd(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	a, b := testEngine(t, ctx, "发起设备"), testEngine(t, ctx, "接收设备")
	aID, _ := a.Identity()
	bID, _ := b.Identity()
	ad := discovery.Advertisement{DeviceID: bID.DeviceID, DisplayName: "接收设备", Port: b.Port(),
		CandidateIPs: []string{"127.0.0.2", "127.0.0.1"}}
	events, unsubscribe := b.Subscribe()
	defer unsubscribe()

	configure(t, ctx, b, "network.stealth_mode", true)
	if _, err := a.RequestPair(ctx, ad, nil); !errors.Is(err, pairing.ErrAuthentication) || b.PendingPairRequest() != nil {
		t.Fatalf("stealth request returned %v, pending = %+v", err, b.PendingPairRequest())
	}
	configure(t, ctx, b, "network.stealth_mode", false)

	type outcome struct {
		device storage.Device
		err    error
	}
	request := func(ctx context.Context) (<-chan outcome, <-chan string) {
		result, sas := make(chan outcome, 1), make(chan string, 1)
		go func() {
			d, err := a.RequestPair(ctx, ad, func(code string) { sas <- code })
			result <- outcome{d, err}
		}()
		return result, sas
	}
	changed := func() *pairing.IncomingRequest {
		t.Helper()
		for {
			select {
			case ev := <-events:
				if ev.Type == EventPairRequest {
					return b.PendingPairRequest()
				}
			case <-ctx.Done():
				t.Fatal("missing inbound request event")
			}
		}
	}

	requestCtx, stopRequest := context.WithCancel(ctx)
	defer stopRequest()
	canceled, _ := request(requestCtx)
	pending := changed()
	if pending == nil {
		t.Fatal("first request did not reach the receiver")
	}
	stopRequest()
	if got := <-canceled; !errors.Is(got.err, context.Canceled) {
		t.Fatalf("cancel returned %v", got.err)
	}
	if pending := changed(); pending != nil {
		t.Fatalf("cancellation did not clear pending: %+v", pending)
	}
	if err := b.RespondPairRequest(pending.RequestID, true); !errors.Is(err, pairing.ErrPairNotPending) {
		t.Fatalf("accepted a canceled request: %v", err)
	}
	db := mustRunning(t, b).db
	if err := db.TrustDevice(ctx, storage.Device{
		DeviceID: aID.DeviceID, PublicKeySPKI: aID.PublicKeySPKI, DisplayName: "发起设备", DeviceType: "desktop",
		LastKnownIP: "127.0.0.1", LastKnownPort: a.Port(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetTrustLevel(ctx, aID.DeviceID, storage.TrustBlocked); err != nil {
		t.Fatal(err)
	}

	result, sas := request(ctx)
	pending = changed()
	if pending == nil || pending.DeviceID != aID.DeviceID || pending.DisplayName != "发起设备" ||
		!protocol.IsUUIDv7(pending.RequestID) || !pairing.IsCode(pending.SASCode) {
		t.Fatalf("unexpected pending request: %+v", pending)
	}
	select {
	case code := <-sas:
		if code != pending.SASCode {
			t.Fatalf("SAS mismatch: initiator %q, receiver %q", code, pending.SASCode)
		}
	case <-ctx.Done():
		t.Fatal("SAS was not available before confirmation")
	}
	if err := b.RespondPairRequest(pending.RequestID, true); err != nil {
		t.Fatal(err)
	}
	got := <-result
	if got.err != nil || got.device.DeviceID != bID.DeviceID || got.device.TrustLevel != storage.TrustTrusted {
		t.Fatalf("accepted result: %+v", got)
	}
	if pending := changed(); pending != nil {
		t.Fatalf("accepted request is still pending: %+v", pending)
	}
	await(t, ctx, "new peers online", func() bool { return a.PeerOnline(bID.DeviceID) && b.PeerOnline(aID.DeviceID) })
	for _, direction := range []struct {
		sender, receiver *Engine
		origin, target   string
	}{
		{a, b, aID.DeviceID, bID.DeviceID},
		{b, a, bID.DeviceID, aID.DeviceID},
	} {
		peer, err := mustRunning(t, direction.receiver).db.GetDevice(ctx, direction.origin)
		if err != nil || peer.TrustLevel != storage.TrustTrusted {
			t.Fatalf("persisted trust: %+v, %v", peer, err)
		}
		text := "配对后消息 " + direction.origin
		msg, err := direction.sender.SendText(ctx, direction.target, text)
		if err != nil {
			t.Fatal(err)
		}
		awaitDelivery(t, ctx, direction.sender, direction.target, msg.MsgID, storage.DeliveryPayloadAcked)
		received, err := direction.receiver.ListMessages(ctx, "peer_"+direction.origin, "", 10)
		found := false
		for _, item := range received {
			found = found || item.MsgID == msg.MsgID && item.TextContent == text
		}
		if err != nil || !found {
			t.Fatalf("WSS message missing from conversation: %+v, %v", received, err)
		}
	}
}

func TestFourDigitCodeUsesUniqueDiscoveredDevice(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	a, b := testEngine(t, ctx, "输入验证码"), testEngine(t, ctx, "展示验证码")
	aID, _ := a.Identity()
	bID, _ := b.Identity()
	session, err := b.StartPairingSession()
	if err != nil || !pairing.IsCode(session.Code) {
		t.Fatalf("four-digit code: %q, %v", session.Code, err)
	}
	if _, err := a.PairByCode(ctx, session.Code, "", netip.AddrPort{}); err == nil {
		t.Fatal("code pairing without a discovered device unexpectedly succeeded")
	}

	// Use real discovery ingestion with a loopback advertisement so the test
	// doesn't require a physical multicast interface.
	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	discoveryPort := listener.LocalAddr().(*net.UDPAddr).Port
	_ = listener.Close()
	d, err := discovery.Start(ctx, discovery.Config{Advertisement: discovery.Advertisement{DeviceID: aID.DeviceID}, UDPPort: discoveryPort}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := mustRunning(t, a)
	r.mu.Lock()
	r.discovery = d
	r.mu.Unlock()
	ad := discovery.Advertisement{DeviceID: bID.DeviceID, DisplayName: "展示验证码", DeviceType: "desktop", Port: b.Port(), Pairable: true}
	data, err := json.Marshal(struct {
		Version int    `json:"v"`
		Kind    string `json:"kind"`
		discovery.Advertisement
	}{1, "ANNOUNCE", ad})
	if err != nil {
		t.Fatal(err)
	}
	udp, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: discoveryPort})
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	await(t, ctx, "loopback discovery advertisement", func() bool {
		if _, err := udp.Write(data); err != nil {
			t.Fatal(err)
		}
		for _, found := range a.NearbyPeers() {
			if found.DeviceID == ad.DeviceID && found.Pairable {
				return true
			}
		}
		return false
	})
	paired, err := a.PairByCode(ctx, session.Code, "", netip.AddrPort{})
	if err != nil || paired.DeviceID != bID.DeviceID {
		t.Fatalf("automatic code pairing: %+v, %v", paired, err)
	}
	await(t, ctx, "code-paired WSS online", func() bool { return a.PeerOnline(bID.DeviceID) && b.PeerOnline(aID.DeviceID) })
}

func TestPairableEndpointExcludesTrustedDevicesAndRequiresSelectionForMultiple(t *testing.T) {
	trusted := []storage.Device{{DeviceID: "1234567890abcdef000000000000000000000000000000000000000000000000"}}
	ads := []discovery.Advertisement{
		{DeviceID: "1234567890abcdef", Port: 53318, CandidateIPs: []string{"192.168.1.2"}, Pairable: true},
		{DeviceID: "not-pairable", Port: 53318, CandidateIPs: []string{"192.168.1.3"}},
		{DeviceID: "pairable", Port: 53321, CandidateIPs: []string{"192.168.1.4"}, Pairable: true},
	}
	ep, err := pairableEndpoint(ads, trusted)
	if err != nil || ep.Port != 53321 || len(ep.Candidates) != 1 || ep.Candidates[0].String() != "192.168.1.4" {
		t.Fatalf("expected only the unpaired, pairable device: %+v, %v", ep, err)
	}
	ads[1].Pairable = true
	if _, err := pairableEndpoint(ads, trusted); err == nil {
		t.Fatal("multiple pairable devices must require explicit selection")
	}
}

func TestFourDigitCodeManualAddressTakesPrecedence(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	a, b := testEngine(t, ctx, "输入验证码"), testEngine(t, ctx, "展示验证码")
	bID, _ := b.Identity()
	session, err := b.StartPairingSession()
	if err != nil {
		t.Fatal(err)
	}
	manual := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(b.Port()))
	selected := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.2"), uint16(b.Port()))
	paired, err := a.PairByCode(ctx, session.Code, manual.String(), selected)
	if err != nil || paired.DeviceID != bID.DeviceID {
		t.Fatalf("manual code pairing: %+v, %v", paired, err)
	}
}
