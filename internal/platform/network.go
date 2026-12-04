package platform

import (
	"net"
	"net/netip"
	"slices"
	"strings"
)

type Interface struct {
	Name     string
	Index    int
	Flags    net.Flags
	Prefixes []netip.Prefix
}

type CandidateIP struct {
	InterfaceName  string
	InterfaceIndex int
	Multicast      bool
	IP             netip.Addr
	Prefix         netip.Prefix
	Score          int
	Virtual        bool
}

func CandidateIPs(preferPhysicalNIC bool) ([]CandidateIP, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var entries []Interface
	for _, iface := range interfaces {
		if !activeInterface(iface.Flags) || (preferPhysicalNIC && virtualInterface(strings.ToLower(iface.Name))) {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			return nil, err
		}
		entry := Interface{Name: iface.Name, Index: iface.Index, Flags: iface.Flags}
		for _, address := range addrs {
			if prefix, err := netip.ParsePrefix(address.String()); err == nil {
				entry.Prefixes = append(entry.Prefixes, prefix)
			}
		}
		entries = append(entries, entry)
	}
	return ScoreInterfaces(entries, preferPhysicalNIC), nil
}

func activeInterface(flags net.Flags) bool {
	return flags&net.FlagUp != 0 && flags&net.FlagLoopback == 0
}

func ScoreInterfaces(interfaces []Interface, preferPhysicalNIC bool) []CandidateIP {
	var candidates []CandidateIP
	for _, iface := range interfaces {
		if !activeInterface(iface.Flags) {
			continue
		}
		name := strings.ToLower(iface.Name)
		virtual := virtualInterface(name)
		if virtual && preferPhysicalNIC {
			continue
		}
		for _, prefix := range iface.Prefixes {
			ip := prefix.Addr().Unmap()
			if !ip.Is4() || ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() {
				continue
			}
			isVirtual := virtual || fakeIPNetwork.Contains(ip)
			if isVirtual && preferPhysicalNIC {
				continue
			}
			bits := prefix.Bits()
			if prefix.Addr().Is4In6() {
				bits -= 96
			}
			network := netip.PrefixFrom(ip, bits).Masked()
			if !network.IsValid() {
				continue
			}
			score := 30
			switch {
			case isVirtual:
				score = -100
			case tethered(name, ip):
				score = 60
			case ip.IsPrivate():
				score = 100
			}
			candidates = append(candidates, CandidateIP{
				InterfaceName: iface.Name, InterfaceIndex: iface.Index, Multicast: iface.Flags&net.FlagMulticast != 0,
				IP: ip, Prefix: network, Score: score, Virtual: isVirtual,
			})
		}
	}
	slices.SortStableFunc(candidates, func(a, b CandidateIP) int { return b.Score - a.Score })
	return candidates
}

var fakeIPNetwork = netip.MustParsePrefix("198.18.0.0/15") // RFC 2544 / proxy TUN fake-IP

func virtualInterface(name string) bool {
	for _, marker := range []string{"utun", "tun", "tap", "wg", "br-"} {
		if strings.HasPrefix(name, marker) {
			return true
		}
	}
	for _, marker := range []string{"tailscale", "wireguard", "wintun", "vpn", "tap-", "docker", "veth", "wsl", "vbox", "virtualbox", "vmnet", "vmware", "hyper-v", "virbr", "loopback", "zerotier", "clash", "mihomo", "sing-box", "singbox"} {
		if strings.Contains(name, marker) {
			return true
		}
	}
	return false
}

var tetherNetworks = []netip.Prefix{
	netip.MustParsePrefix("172.20.10.0/28"),   // iOS Personal Hotspot
	netip.MustParsePrefix("192.168.42.0/24"),  // Android USB tethering
	netip.MustParsePrefix("192.168.43.0/24"),  // Android Wi-Fi hotspot
	netip.MustParsePrefix("192.168.137.0/24"), // Windows connection sharing
}

func tethered(name string, ip netip.Addr) bool {
	for _, marker := range []string{"rndis", "tether", "hotspot", "iphone usb"} {
		if strings.Contains(name, marker) {
			return true
		}
	}
	for _, network := range tetherNetworks {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

func SameSlash24(a, b netip.Addr) bool {
	a, b = a.Unmap(), b.Unmap()
	return a.Is4() && b.Is4() && netip.PrefixFrom(a, 24).Contains(b)
}
