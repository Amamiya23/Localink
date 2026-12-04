package pairing

import (
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"localink/internal/core/transport"
)

func IsCode(code string) bool {
	if len(code) != 4 {
		return false
	}
	for _, c := range code {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func displayCode(ip netip.Addr, port int, code string) string {
	if !ip.Is4() {
		return code
	}
	host := fmt.Sprintf(".%d", ip.As4()[3])
	if port != transport.DefaultPort {
		host += ":" + strconv.Itoa(port)
	}
	return host + " · " + code
}

func ParseShortCode(input string, localIP netip.Addr, known netip.AddrPort) (netip.AddrPort, string, error) {
	input = strings.TrimSpace(input)
	if known.IsValid() && known.Port() != 0 && IsCode(input) {
		return known, input, nil
	}
	host, code, ok := strings.Cut(input, "·")
	code = strings.TrimSpace(code)
	if !ok || !IsCode(code) {
		return netip.AddrPort{}, "", errors.New("invalid four-digit pairing code")
	}
	addr, err := ParseAddress(host, localIP)
	return addr, code, err
}

// ParseAddress accepts an IP with an optional port or a local IPv4 suffix.
func ParseAddress(input string, localIP netip.Addr) (netip.AddrPort, error) {
	host := strings.TrimSpace(input)
	if addr, err := netip.ParseAddrPort(host); err == nil {
		return pairingAddress(addr.Addr(), addr.Port())
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return pairingAddress(ip, transport.DefaultPort)
	}
	host, portText, hasPort := strings.Cut(host, ":")
	port := uint64(transport.DefaultPort)
	if hasPort {
		var err error
		port, err = strconv.ParseUint(portText, 10, 16)
		if err != nil || port == 0 {
			return netip.AddrPort{}, errors.New("invalid pairing port")
		}
	}
	ip, err := netip.ParseAddr(host)
	if err != nil && localIP.Is4() {
		parts := strings.Split(strings.TrimPrefix(host, "."), ".")
		if len(parts) == 1 || len(parts) == 2 {
			local := strings.Split(localIP.String(), ".")
			ip, err = netip.ParseAddr(strings.Join(append(local[:4-len(parts)], parts...), "."))
		}
	}
	return pairingAddress(ip, uint16(port))
}

func pairingAddress(ip netip.Addr, port uint16) (netip.AddrPort, error) {
	if !ip.IsValid() || ip.IsUnspecified() || ip.IsMulticast() || port == 0 {
		return netip.AddrPort{}, errors.New("invalid pairing address")
	}
	return netip.AddrPortFrom(ip, port), nil
}
