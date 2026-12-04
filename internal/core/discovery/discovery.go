package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"net"
	"net/netip"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/miekg/dns"
	"golang.org/x/net/ipv4"

	"localink/internal/platform"
)

const Service = "_localink._tcp.local."

var (
	udpGroup  = net.UDPAddr{IP: net.IPv4(239, 255, 76, 75), Port: 53319}
	mdnsGroup = net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}
)

type Advertisement struct {
	DeviceID     string   `json:"device_id"`
	DisplayName  string   `json:"display_name"`
	DeviceType   string   `json:"device_type"`
	Port         int      `json:"port"`
	CandidateIPs []string `json:"candidate_ips"`
	Pairable     bool     `json:"pairable"`
}

type packet struct {
	Version int    `json:"v"`
	Kind    string `json:"kind"`
	Advertisement
	Timestamp int64 `json:"ts_ms"`
}

type entry struct {
	udp, mdns           Advertisement
	udpUntil, mdnsUntil time.Time
	latestMDNS          bool
}

type Config struct {
	Advertisement
	Interfaces        []platform.CandidateIP
	Stealth           bool
	AllowTrustedProbe bool
	// UDPPort overrides the LAN discovery port for isolated deployments.
	// Zero uses the protocol's standard port.
	UDPPort int
}

type socket struct {
	conn       *net.UDPConn
	ip         *ipv4.PacketConn
	group      *net.UDPAddr
	interfaces map[string]*net.Interface
}

type Discovery struct {
	mu       sync.Mutex
	config   Config
	entries  map[string]entry
	onChange func()
	udp      *socket
	mdns     *socket
	reply    chan struct{}
	cancel   context.CancelFunc
	stopped  bool
	wg       sync.WaitGroup
}

func Start(ctx context.Context, config Config, onChange func()) (*Discovery, error) {
	if !validID(config.DeviceID, 64) {
		return nil, errors.New("discovery requires a full device ID")
	}
	ctx, cancel := context.WithCancel(ctx)
	d := &Discovery{config: config, entries: make(map[string]entry), onChange: onChange, reply: make(chan struct{}, 1), cancel: cancel}
	var udpErr, mdnsErr error
	group := udpGroup
	if config.UDPPort != 0 {
		group.Port = config.UDPPort
	}
	d.udp, udpErr = openSocket(ctx, &group)
	d.mdns, mdnsErr = openSocket(ctx, &mdnsGroup)
	if d.udp == nil && d.mdns == nil {
		cancel()
		return nil, errors.Join(udpErr, mdnsErr)
	}
	for _, s := range []*socket{d.udp, d.mdns} {
		if s != nil {
			s.join(config.Interfaces)
			d.wg.Go(func() { d.read(s) })
		}
	}
	d.wg.Go(func() { d.maintain(ctx) })
	d.mu.Lock()
	d.announce()
	d.mu.Unlock()
	context.AfterFunc(ctx, d.stop)
	return d, nil
}

func openSocket(ctx context.Context, group *net.UDPAddr) (*socket, error) {
	config := net.ListenConfig{Control: socketOptions}
	listener, err := config.ListenPacket(ctx, "udp4", ":"+strconv.Itoa(group.Port))
	if err != nil {
		return nil, err
	}
	conn := listener.(*net.UDPConn)
	s := &socket{conn, ipv4.NewPacketConn(conn), group, make(map[string]*net.Interface)}
	if group.Port == mdnsGroup.Port {
		_ = s.ip.SetMulticastTTL(255)
		_ = s.ip.SetTTL(255)
	}
	return s, nil
}

func (s *socket) join(candidates []platform.CandidateIP) {
	wanted := make(map[string]int)
	for _, candidate := range candidates {
		if candidate.Multicast && candidate.InterfaceIndex > 0 {
			wanted[candidate.InterfaceName] = candidate.InterfaceIndex
		}
	}
	for name, iface := range s.interfaces {
		if wanted[name] != iface.Index {
			_ = s.ip.LeaveGroup(iface, s.group)
			delete(s.interfaces, name)
		}
	}
	for name, index := range wanted {
		if s.interfaces[name] != nil {
			continue
		}
		iface := &net.Interface{Name: name, Index: index}
		if s.ip.JoinGroup(iface, s.group) == nil {
			s.interfaces[name] = iface
		}
	}
}

// Close stops reads, timers and pending replies, and withdraws the DNS-SD records.
func (d *Discovery) Close() {
	d.stop()
	d.cancel()
	d.wg.Wait()
}

func (d *Discovery) stop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped {
		return
	}
	d.stopped = true
	d.advertise(0)
	d.config.Stealth = true
	for _, s := range []*socket{d.udp, d.mdns} {
		if s != nil {
			_ = s.conn.Close()
		}
	}
}

func (d *Discovery) Update(config Config) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped || reflect.DeepEqual(d.config, config) {
		return
	}
	if config.Stealth || !slices.Equal(d.config.Interfaces, config.Interfaces) {
		d.advertise(0)
	}
	d.config = config
	for _, s := range []*socket{d.udp, d.mdns} {
		if s != nil {
			s.join(config.Interfaces)
		}
	}
	d.announce()
}

// announce publishes the current endpoint on both discovery channels.
func (d *Discovery) announce() {
	if !d.config.Stealth {
		d.advertise(120)
		d.sendUDP("ANNOUNCE")
	}
}

func (d *Discovery) Probe() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.config.Stealth {
		return
	}
	d.sendUDP("PROBE")
	if d.mdns != nil {
		q := &dns.Msg{Question: []dns.Question{{Name: Service, Qtype: dns.TypePTR, Qclass: dns.ClassINET}}}
		if data, err := q.Pack(); err == nil {
			d.mdns.multicast(data)
		}
	}
}

func (d *Discovery) ProbeForTrusted() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.config.Stealth && d.config.AllowTrustedProbe {
		d.sendUDP("PROBE")
	}
}

func (s *socket) multicast(data []byte) {
	for _, iface := range s.interfaces {
		if s.ip.SetMulticastInterface(iface) == nil {
			_, _ = s.conn.WriteToUDP(data, s.group)
		}
	}
}

func (d *Discovery) sendUDP(kind string) {
	if d.udp == nil {
		return
	}
	p := packet{1, kind, d.config.Advertisement, time.Now().UnixMilli()}
	p.DisplayName = truncate(p.DisplayName, 48)
	p.CandidateIPs = p.CandidateIPs[:min(len(p.CandidateIPs), 16)]
	data, err := json.Marshal(p)
	if err != nil || len(data) >= 1024 {
		return
	}
	d.udp.multicast(data)
	seen := make(map[netip.Addr]bool)
	for _, candidate := range d.config.Interfaces {
		if candidate.Virtual || !candidate.Prefix.IsValid() || candidate.Prefix.Bits() > 30 {
			continue
		}
		ip := broadcast(candidate.Prefix)
		if !seen[ip] {
			seen[ip] = true
			_, _ = d.udp.conn.WriteToUDP(data, &net.UDPAddr{IP: ip.AsSlice(), Port: d.udp.group.Port})
		}
	}
}

func broadcast(prefix netip.Prefix) netip.Addr {
	b := prefix.Masked().Addr().As4()
	for bit := prefix.Bits(); bit < 32; bit++ {
		b[bit/8] |= 1 << (7 - bit%8)
	}
	return netip.AddrFrom4(b)
}

func validID(id string, length int) bool {
	if len(id) != length {
		return false
	}
	for _, c := range []byte(id) {
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f') {
			return false
		}
	}
	return true
}

func validAd(a Advertisement) bool {
	return a.Port > 0 && a.Port <= 65535 && len(a.DisplayName) <= 48 && utf8.ValidString(a.DisplayName) &&
		(a.DeviceType == "desktop" || a.DeviceType == "mobile")
}

func truncate(s string, length int) string {
	if len(s) <= length {
		return s
	}
	for !utf8.RuneStart(s[length]) {
		length--
	}
	return s[:length]
}

func (d *Discovery) read(s *socket) {
	buf := make([]byte, 4096)
	for {
		n, from, err := s.conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if s == d.udp {
			d.receiveUDP(buf[:n], from)
		} else {
			d.receiveMDNS(buf[:n], from)
		}
	}
}

func (d *Discovery) receiveUDP(data []byte, from *net.UDPAddr) {
	var p packet
	if len(data) >= 1024 || json.Unmarshal(data, &p) != nil || p.Version != 1 || !validID(p.DeviceID, 64) || !validAd(p.Advertisement) {
		return
	}
	d.mu.Lock()
	self, stealth := d.config.DeviceID, d.config.Stealth
	d.mu.Unlock()
	if p.DeviceID == self {
		return
	}
	switch p.Kind {
	case "PROBE":
		if !stealth {
			select {
			case d.reply <- struct{}{}:
			default:
			}
		}
	case "ANNOUNCE":
		ips := []string{from.IP.String()}
		for _, s := range p.CandidateIPs {
			if ip, err := netip.ParseAddr(s); err == nil && ip.Is4() && !ip.IsUnspecified() && !ip.IsMulticast() && !slices.Contains(ips, s) {
				ips = append(ips, s)
			}
		}
		p.CandidateIPs = ips
		d.store(p.Advertisement, time.Now().Add(120*time.Second), false)
	}
}

func (d *Discovery) maintain(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			d.expire(time.Now())
		case <-d.reply:
			timer := time.NewTimer(time.Duration(rand.IntN(151)) * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			d.mu.Lock()
			if !d.config.Stealth {
				d.sendUDP("ANNOUNCE")
			}
			d.mu.Unlock()
		}
	}
}

func (e entry) current(now time.Time) Advertisement {
	if now.Before(e.mdnsUntil) {
		ad := e.mdns
		if now.Before(e.udpUntil) {
			if e.udp.Port != ad.Port {
				// Each address belongs to the listener port in its advertisement.
				if e.latestMDNS {
					return ad
				}
				return e.udp
			}
			ad.DeviceID = e.udp.DeviceID
			ad.CandidateIPs = slices.Clone(e.udp.CandidateIPs)
			for _, ip := range e.mdns.CandidateIPs {
				if !slices.Contains(ad.CandidateIPs, ip) {
					ad.CandidateIPs = append(ad.CandidateIPs, ip)
				}
			}
		}
		return ad
	}
	if now.Before(e.udpUntil) {
		return e.udp
	}
	return Advertisement{}
}

func (d *Discovery) store(a Advertisement, expires time.Time, mdns bool) {
	d.mu.Lock()
	key := a.DeviceID[:16]
	if key == d.config.DeviceID[:16] {
		d.mu.Unlock()
		return
	}
	now := time.Now()
	e := d.entries[key]
	previous := e.current(now)
	if mdns {
		e.mdns, e.mdnsUntil = a, expires
	} else {
		e.udp, e.udpUntil = a, expires
	}
	if now.Before(expires) {
		e.latestMDNS = mdns
	}
	d.entries[key] = e
	changed := !reflect.DeepEqual(previous, e.current(now))
	d.mu.Unlock()
	if changed && d.onChange != nil {
		d.onChange()
	}
}

func (d *Discovery) expire(now time.Time) {
	d.mu.Lock()
	changed := false
	for key, e := range d.entries {
		if !e.udpUntil.IsZero() && !now.Before(e.udpUntil) {
			e.udp, e.udpUntil = Advertisement{}, time.Time{}
			changed = true
		}
		if !e.mdnsUntil.IsZero() && !now.Before(e.mdnsUntil) {
			e.mdns, e.mdnsUntil = Advertisement{}, time.Time{}
			changed = true
		}
		if e.udpUntil.IsZero() && e.mdnsUntil.IsZero() {
			delete(d.entries, key)
		} else {
			d.entries[key] = e
		}
	}
	d.mu.Unlock()
	if changed && d.onChange != nil {
		d.onChange()
	}
}

func (d *Discovery) NearbyPeers() []Advertisement {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	peers := make([]Advertisement, 0, len(d.entries))
	for _, e := range d.entries {
		if a := e.current(now); a.DeviceID != "" {
			a.CandidateIPs = slices.Clone(a.CandidateIPs)
			peers = append(peers, a)
		}
	}
	slices.SortFunc(peers, func(a, b Advertisement) int { return slices.Compare([]byte(a.DeviceID), []byte(b.DeviceID)) })
	return peers
}
