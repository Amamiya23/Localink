package discovery

import (
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/miekg/dns"
)

const cacheFlush = 1 << 15

func dnsRecords(ad Advertisement, ttl uint32) []dns.RR {
	instance := "localink-" + ad.DeviceID[:8] + "." + Service
	host := "localink-" + ad.DeviceID[:16] + ".local."
	shared := dns.RR_Header{Name: Service, Rrtype: dns.TypePTR, Class: dns.ClassINET, Ttl: ttl}
	header := func(name string, kind uint16) dns.RR_Header {
		return dns.RR_Header{Name: name, Rrtype: kind, Class: dns.ClassINET | cacheFlush, Ttl: ttl}
	}
	pair := "0"
	if ad.Pairable {
		pair = "1"
	}
	answers := []dns.RR{
		&dns.PTR{Hdr: shared, Ptr: instance},
		&dns.SRV{Hdr: header(instance, dns.TypeSRV), Port: uint16(ad.Port), Target: host},
		&dns.TXT{Hdr: header(instance, dns.TypeTXT), Txt: []string{"v=1", "id=" + ad.DeviceID[:16],
			"name=" + strings.ReplaceAll(truncate(ad.DisplayName, 48), `\`, `\\`), "type=" + ad.DeviceType, "pair=" + pair}},
	}
	for _, value := range ad.CandidateIPs {
		if ip, err := netip.ParseAddr(value); err == nil && ip.Is4() {
			answers = append(answers, &dns.A{Hdr: header(host, dns.TypeA), A: ip.AsSlice()})
		}
	}
	return answers
}

func (d *Discovery) advertise(ttl uint32) {
	if d.mdns == nil || d.config.Stealth {
		return
	}
	m := dns.Msg{MsgHdr: dns.MsgHdr{Response: true, Authoritative: true}, Compress: true,
		Answer: dnsRecords(d.config.Advertisement, ttl)}
	if data, err := m.Pack(); err == nil {
		d.mdns.multicast(data)
	}
}

func (d *Discovery) receiveMDNS(data []byte, from *net.UDPAddr) {
	var message dns.Msg
	if message.Unpack(data) != nil || message.Opcode != dns.OpcodeQuery {
		return
	}
	if !message.Response {
		d.answerMDNS(message, from)
		return
	}
	records := append(message.Answer, message.Extra...)
	for _, record := range records {
		ptr, ok := record.(*dns.PTR)
		if !ok || !strings.EqualFold(ptr.Hdr.Name, Service) {
			continue
		}
		ad, ttl, ok := parseInstance(ptr, records)
		if ok {
			d.store(ad, time.Now().Add(time.Duration(ttl)*time.Second), true)
		}
	}
}

func (d *Discovery) answerMDNS(q dns.Msg, from *net.UDPAddr) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.config.Stealth {
		return
	}
	ad := d.config.Advertisement
	instance := "localink-" + ad.DeviceID[:8] + "." + Service
	host := "localink-" + ad.DeviceID[:16] + ".local."
	for _, question := range q.Question {
		name := strings.ToLower(question.Name)
		if (question.Qclass&^cacheFlush) != dns.ClassINET || (name != Service && name != instance && name != host) {
			continue
		}
		if question.Qclass&cacheFlush != 0 || from.Port != mdnsGroup.Port {
			res := dns.Msg{MsgHdr: dns.MsgHdr{Response: true, Authoritative: true}, Compress: true, Answer: dnsRecords(ad, 120)}
			if from.Port != mdnsGroup.Port {
				res.Id, res.Question = q.Id, q.Question
				for _, rr := range res.Answer {
					rr.Header().Class &= ^uint16(cacheFlush)
					rr.Header().Ttl = 10
				}
			}
			if data, err := res.Pack(); err == nil {
				_, _ = d.mdns.conn.WriteToUDP(data, from)
			}
		} else {
			d.advertise(120)
		}
		return
	}
}

func parseInstance(ptr *dns.PTR, records []dns.RR) (Advertisement, uint32, bool) {
	var txt *dns.TXT
	var srv *dns.SRV
	for _, rr := range records {
		if !strings.EqualFold(rr.Header().Name, ptr.Ptr) {
			continue
		}
		switch rr := rr.(type) {
		case *dns.TXT:
			txt = rr
		case *dns.SRV:
			srv = rr
		}
	}
	if txt == nil || srv == nil {
		return Advertisement{}, 0, false
	}
	var ad Advertisement
	ad.Port = int(srv.Port)
	var version string
	size := 0
	for _, encoded := range txt.Txt {
		field := txtBytes(encoded)
		size += len(field) + 1
		key, val, _ := strings.Cut(field, "=")
		switch key {
		case "v":
			version = val
		case "id":
			ad.DeviceID = val
		case "name":
			ad.DisplayName = val
		case "type":
			ad.DeviceType = val
		case "pair":
			ad.Pairable = val == "1"
		}
	}
	if size >= 512 || version != "1" || !validID(ad.DeviceID, 16) || !validAd(ad) ||
		!strings.EqualFold(ptr.Ptr, "localink-"+ad.DeviceID[:8]+"."+Service) {
		return Advertisement{}, 0, false
	}
	ttl := min(ptr.Hdr.Ttl, txt.Hdr.Ttl, srv.Hdr.Ttl, 120)
	for _, rr := range records {
		if a, ok := rr.(*dns.A); ok && strings.EqualFold(a.Hdr.Name, srv.Target) && !a.A.IsUnspecified() && !a.A.IsMulticast() {
			if ip := a.A.String(); !slices.Contains(ad.CandidateIPs, ip) {
				ad.CandidateIPs = append(ad.CandidateIPs, ip)
				ttl = min(ttl, a.Hdr.Ttl)
			}
		}
	}
	return ad, ttl, len(ad.CandidateIPs) > 0
}

// miekg/dns represents TXT bytes in DNS presentation format after unpacking.
func txtBytes(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			if i+3 <= len(s) {
				if n, err := strconv.ParseUint(s[i:i+3], 10, 8); err == nil {
					out.WriteByte(byte(n))
					i += 2
					continue
				}
			}
		}
		out.WriteByte(s[i])
	}
	return out.String()
}
