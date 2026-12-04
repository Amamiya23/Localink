package discovery

import (
	"encoding/json"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/miekg/dns"
	"localink/internal/platform"
)

func testAd(id string) Advertisement {
	return Advertisement{DeviceID: strings.Repeat(id, 64), DisplayName: "实验室", DeviceType: "desktop",
		Port: 54120, CandidateIPs: []string{"192.168.5.12", "192.168.5.13"}, Pairable: true}
}

func TestDNSServiceRecordsAndMergedCache(t *testing.T) {
	remote := testAd("a")
	remote.DisplayName = `设备\123" ` + strings.Repeat("端", 40)
	baseRecords := dnsRecords(remote, 120)
	ptr := baseRecords[0].(*dns.PTR)
	txt := baseRecords[2].(*dns.TXT)
	if ptr.Hdr.Name != Service || ptr.Ptr != "localink-aaaaaaaa._localink._tcp.local." || len(txt.Txt) != 5 {
		t.Fatalf("incorrect DNS-SD records: %v", baseRecords)
	}
	a, ttl, ok := parseInstance(ptr, baseRecords)
	if !ok || !a.Pairable || a.DeviceID != remote.DeviceID[:16] || a.Port != 54120 || ttl != 120 ||
		len(a.DisplayName) > 48 || !utf8.ValidString(a.DisplayName) || len(a.CandidateIPs) != 2 {
		t.Fatalf("invalid DNS-SD advertisement: %+v, TTL %d", a, ttl)
	}
	var changes atomic.Int64
	d := &Discovery{config: Config{Advertisement: testAd("b")}, entries: make(map[string]entry), onChange: func() { changes.Add(1) }}
	msg := dns.Msg{MsgHdr: dns.MsgHdr{Response: true}, Compress: true, Answer: baseRecords[:1], Extra: baseRecords[1:]}
	encoded, err := msg.Pack()
	if err != nil {
		t.Fatal(err)
	}
	from := &net.UDPAddr{IP: net.IPv4(192, 168, 5, 12), Port: 53319}
	d.receiveMDNS(encoded, from)
	if peers := d.NearbyPeers(); len(peers) != 1 || peers[0].DeviceID != remote.DeviceID[:16] || peers[0].DisplayName != a.DisplayName {
		t.Fatalf("nearby mDNS result: %+v", peers)
	}
	remote.DisplayName = a.DisplayName
	d.receiveUDP(encodePacket(t, "ANNOUNCE", remote), from)
	if peers := d.NearbyPeers(); len(peers) != 1 || peers[0].DeviceID != remote.DeviceID || changes.Load() != 2 {
		t.Fatalf("channels did not merge or notify: %+v (%d events)", peers, changes.Load())
	}
	d.receiveUDP(encodePacket(t, "ANNOUNCE", remote), from)
	if changes.Load() != 2 {
		t.Fatal("duplicate packet emitted a change")
	}
	msg.Answer = dnsRecords(remote, 0)
	msg.Extra = nil
	encoded, _ = msg.Pack()
	d.receiveMDNS(encoded, from)
	if peers := d.NearbyPeers(); len(peers) != 1 || peers[0].DeviceID != remote.DeviceID {
		t.Fatalf("mDNS goodbye cleared UDP presence: %+v", peers)
	}
	d.expire(time.Now().Add(121 * time.Second))
	if peers := d.NearbyPeers(); len(peers) != 0 || changes.Load() != 3 {
		t.Fatalf("expiration did not clear cache: %+v (%d events)", peers, changes.Load())
	}
}

func TestDiscoveryKeepsAddressesWithTheirAdvertisedPort(t *testing.T) {
	self, remote := testAd("b"), testAd("a")
	d := &Discovery{config: Config{Advertisement: self}, entries: make(map[string]entry)}
	mdns := remote
	mdns.DeviceID = remote.DeviceID[:16]
	expires := time.Now().Add(time.Minute)
	d.store(mdns, expires, true)

	remote.Port++
	remote.CandidateIPs = []string{"192.168.5.20"}
	d.store(remote, expires, false)
	if got := d.NearbyPeers()[0]; got.Port != remote.Port || len(got.CandidateIPs) != 1 || got.CandidateIPs[0] != remote.CandidateIPs[0] {
		t.Fatalf("new UDP endpoint was mixed with stale mDNS records: %+v", got)
	}

	mdns.Port = remote.Port + 1
	d.store(mdns, expires, true)
	if got := d.NearbyPeers()[0]; got.Port != mdns.Port || len(got.CandidateIPs) != 2 || got.CandidateIPs[0] != mdns.CandidateIPs[0] {
		t.Fatalf("new mDNS endpoint was mixed with stale UDP records: %+v", got)
	}
}

func TestDiscoveryOnMulticastInterface(t *testing.T) {
	candidates, err := platform.CandidateIPs(true)
	if err != nil {
		t.Fatal(err)
	}
	var nic platform.CandidateIP
	for _, c := range candidates {
		if iface, err := net.InterfaceByName(c.InterfaceName); err == nil && iface.Flags&net.FlagMulticast != 0 {
			nic = c
			break
		}
	}
	if !nic.IP.IsValid() {
		t.Skip("no active physical multicast IPv4 interface")
	}
	a, b := testAd("4"), testAd("5")
	a.CandidateIPs, b.CandidateIPs = []string{nic.IP.String()}, []string{nic.IP.String()}
	start := func(ad Advertisement) *Discovery {
		t.Helper()
		d, err := Start(t.Context(), Config{Advertisement: ad, Interfaces: []platform.CandidateIP{nic}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(d.Close)
		return d
	}
	d, remote := start(a), start(b)
	if d.mdns == nil || d.udp == nil || remote.mdns == nil || remote.udp == nil {
		t.Fatal("both discovery channels must be available")
	}
	waitForPort := func(port int) {
		t.Helper()
		until := time.Now().Add(2 * time.Second)
		for time.Now().Before(until) {
			for _, peer := range d.NearbyPeers() {
				if peer.DeviceID == b.DeviceID && peer.Port == port {
					return
				}
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("peer port %d not announced on %s: %+v", port, nic.InterfaceName, d.NearbyPeers())
	}
	waitForPort(b.Port)
	b.Port++
	remote.Update(Config{Advertisement: b, Interfaces: []platform.CandidateIP{nic}})
	waitForPort(b.Port)
}

func TestProbeReceiveStealthAndSelfFiltering(t *testing.T) {
	self, peer := testAd("b"), testAd("c")
	d := &Discovery{config: Config{Advertisement: self}, entries: make(map[string]entry), reply: make(chan struct{}, 1)}
	from := &net.UDPAddr{IP: net.IPv4(192, 168, 5, 12)}
	d.receiveUDP(encodePacket(t, "PROBE", self), from)
	d.receiveUDP(encodePacket(t, "ANNOUNCE", self), from)
	if len(d.reply) != 0 || len(d.NearbyPeers()) != 0 {
		t.Fatal("local discovery traffic was accepted")
	}
	d.receiveUDP(encodePacket(t, "PROBE", peer), from)
	if len(d.reply) != 1 {
		t.Fatal("explicit probe did not schedule a reply")
	}
	<-d.reply
	d.config.Stealth, d.config.AllowTrustedProbe = true, true
	d.receiveUDP(encodePacket(t, "PROBE", peer), from)
	if len(d.reply) != 0 {
		t.Fatal("stealth responded to an incoming probe")
	}
	data := encodePacket(t, "ANNOUNCE", peer)
	d.receiveUDP(append(data, make([]byte, 1024)...), from)
	if len(d.NearbyPeers()) != 0 {
		t.Fatal("oversize packet was accepted")
	}
	if got := broadcast(netip.MustParsePrefix("192.168.15.14/20")).String(); got != "192.168.15.255" {
		t.Fatalf("non-/24 broadcast: %s", got)
	}
}

func TestSocketReceiveAndClose(t *testing.T) {
	self, peer := testAd("d"), testAd("e")
	changed := make(chan struct{}, 4)
	var nics []platform.CandidateIP
	if candidates, err := platform.CandidateIPs(true); err == nil {
		for _, c := range candidates {
			if iface, err := net.InterfaceByName(c.InterfaceName); err == nil && iface.Flags&net.FlagMulticast != 0 {
				nics = append(nics, c)
				break
			}
		}
	}
	d, err := Start(t.Context(), Config{Advertisement: self, Interfaces: nics, Stealth: true}, func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	if d.udp == nil {
		t.Fatal("UDP fallback socket is unavailable")
	}
	payload := encodePacket(t, "ANNOUNCE", peer)
	if len(nics) > 0 {
		d.udp.multicast(payload)
	} else {
		conn, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: udpGroup.Port})
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if _, err := conn.Write(payload); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.After(2 * time.Second)
	for {
		found := false
		for _, p := range d.NearbyPeers() {
			if p.DeviceID == peer.DeviceID {
				found = true
				break
			}
		}
		if found {
			break
		}
		select {
		case <-changed:
		case <-deadline:
			t.Fatalf("UDP announcement for %s was not received (peers: %+v)", peer.DeviceID, d.NearbyPeers())
		}
	}
	closed := make(chan struct{})
	go func() { d.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("discovery sockets or timers did not stop")
	}
}

func encodePacket(t *testing.T, kind string, ad Advertisement) []byte {
	t.Helper()
	data, err := json.Marshal(packet{1, kind, ad, time.Now().UnixMilli()})
	if err != nil || len(data) >= 1024 {
		t.Fatalf("invalid UDP discovery encoding: %v", err)
	}
	return data
}
