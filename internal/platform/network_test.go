package platform

import (
	"net"
	"net/netip"
	"slices"
	"testing"
)

func TestScoreInterfaces(t *testing.T) {
	iface := func(name string, flags net.Flags, prefixes ...string) Interface {
		i := Interface{Name: name, Flags: flags}
		for _, prefix := range prefixes {
			i.Prefixes = append(i.Prefixes, netip.MustParsePrefix(prefix))
		}
		return i
	}
	entries := []Interface{
		iface("Docker Desktop", net.FlagUp, "172.19.0.1/16"),
		iface("Corporate VPN", net.FlagUp, "10.1.0.1/16"),
		iface("vEthernet (WSL)", net.FlagUp, "172.23.192.1/20"),
		iface("vEthernet (Default Switch)", net.FlagUp, "172.25.192.1/20"),
		iface("wg0", net.FlagUp, "10.2.0.1/24"),
		iface("Meta", net.FlagUp, "198.18.0.1/16"),
		iface("Public Ethernet", net.FlagUp, "203.0.113.5/24"),
		iface("Wi-Fi", net.FlagUp, "192.168.1.10/24", "fe80::22/64"),
		iface("iPhone USB", net.FlagUp, "172.20.10.9/28"),
		iface("Android hotspot consumer", net.FlagUp, "192.168.43.2/24"),
		iface("Ethernet", net.FlagUp, "10.0.0.3/8"),
		iface("loopback", net.FlagUp|net.FlagLoopback, "127.0.0.1/8"),
		iface("Inactive Wi-Fi", 0, "192.168.2.2/24"),
	}
	all := ScoreInterfaces(entries, false)
	var names []string
	var scores []int
	for _, candidate := range all {
		names = append(names, candidate.InterfaceName)
		scores = append(scores, candidate.Score)
		if candidate.Virtual != (candidate.Score == -100) || !candidate.Prefix.Contains(candidate.IP) {
			t.Fatalf("bad subnet or virtual flag: %+v", candidate)
		}
	}
	wantNames := []string{"Wi-Fi", "Ethernet", "iPhone USB", "Android hotspot consumer", "Public Ethernet", "Docker Desktop", "Corporate VPN", "vEthernet (WSL)", "vEthernet (Default Switch)", "wg0", "Meta"}
	if !slices.Equal(names, wantNames) || !slices.Equal(scores, []int{100, 100, 60, 60, 30, -100, -100, -100, -100, -100, -100}) {
		t.Fatalf("scores %v for %v", scores, names)
	}
	if got := ScoreInterfaces(entries, true); !slices.Equal(got, all[:5]) {
		t.Fatalf("physical candidates = %+v", got)
	}
	if all[0].Prefix.String() != "192.168.1.0/24" {
		t.Fatalf("unmasked network: %s", all[0].Prefix)
	}
}

func TestSameSlash24(t *testing.T) {
	for _, test := range []struct {
		a, b string
		want bool
	}{
		{"192.168.1.12", "192.168.1.215", true},
		{"192.168.1.12", "192.168.2.12", false},
		{"::ffff:192.168.1.12", "192.168.1.5", true},
		{"fd00::1", "fd00::2", false},
	} {
		if got := SameSlash24(netip.MustParseAddr(test.a), netip.MustParseAddr(test.b)); got != test.want {
			t.Errorf("SameSlash24(%s, %s) = %t", test.a, test.b, got)
		}
	}
}
