package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"localink/internal/core/discovery"
	"localink/internal/core/identity"
	"localink/internal/core/pairing"
	"localink/internal/core/protocol"
	"localink/internal/core/storage"
	"localink/internal/core/transport"
	"localink/internal/platform"
)

type foregroundDiscovery struct {
	networkDiscovery
	config discovery.Config
	probes []string
}

func (d *foregroundDiscovery) Update(config discovery.Config) { d.config = config }
func (d *foregroundDiscovery) Probe()                         { d.probes = append(d.probes, "public") }
func (d *foregroundDiscovery) ProbeForTrusted()               { d.probes = append(d.probes, "trusted") }

func TestOnForegroundRefreshesNetworkAndWakesRetry(t *testing.T) {
	ctx := t.Context()
	lan := netip.MustParsePrefix("192.168.7.24/24")
	e := New(Options{NetworkInterfaces: func(context.Context) ([]platform.Interface, error) {
		return []platform.Interface{{Name: "wlan0", Index: 7, Flags: net.FlagUp | net.FlagMulticast,
			Prefixes: []netip.Prefix{lan}}}, nil
	}})
	id, err := identity.LoadOrCreate(&identity.MemorySecretStore{})
	if err != nil {
		t.Fatal(err)
	}
	db, err := storage.OpenPath(ctx, filepath.Join(t.TempDir(), "localink.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	dial := make(chan string, 4)
	ws := protocol.NewManager(ctx, protocol.Options{Identity: id, Backoff: []time.Duration{time.Hour},
		Resolve: func(_ context.Context, peer string) (transport.DialOptions, error) {
			dial <- peer
			return transport.DialOptions{}, errors.New("peer is offline")
		}})
	t.Cleanup(ws.Close)
	discovery := &foregroundDiscovery{}
	r := &runtime{engine: e, ctx: ctx, id: id, db: db, ws: ws, discovery: discovery,
		wake: make(chan struct{}, 1), settings: make(map[string]json.RawMessage),
		candidates: []netip.Addr{netip.MustParseAddr("192.168.1.14")}}
	r.pair = pairing.New(id, db, r.profile, nil, nil)
	t.Cleanup(r.pair.Close)
	e.run = r
	peer := trustMobileTestPeer(t, r)
	ws.EnsurePeer(peer)
	waitForDial := func(t *testing.T) {
		t.Helper()
		select {
		case got := <-dial:
			if got != peer {
				t.Fatalf("redialed %q, want %q", got, peer)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("offline worker remained in backoff")
		}
	}
	waitForDial(t)

	for _, tc := range []struct {
		name, stealth, allow string
		probes               []string
	}{
		{"visible", "false", "false", []string{"public"}},
		{"stealth", "true", "false", nil},
		{"stealth with trusted probe", "true", "true", []string{"trusted"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r.settings["network.stealth_mode"] = json.RawMessage(tc.stealth)
			r.settings["network.stealth_allow_trusted_probe"] = json.RawMessage(tc.allow)
			discovery.probes = nil
			if err := e.OnForeground(); err != nil {
				t.Fatal(err)
			}
			if ips := e.CandidateIPs(); !slices.Equal(ips, []netip.Addr{lan.Addr()}) {
				t.Fatalf("candidate IPs = %v", ips)
			}
			if !slices.Equal(discovery.config.CandidateIPs, []string{lan.Addr().String()}) ||
				len(discovery.config.Interfaces) != 1 || discovery.config.Interfaces[0].InterfaceIndex != 7 {
				t.Fatalf("discovery got stale network config: %+v", discovery.config)
			}
			if !slices.Equal(discovery.probes, tc.probes) {
				t.Fatalf("probes = %v, want %v", discovery.probes, tc.probes)
			}
			select {
			case <-r.wake:
			default:
				t.Fatal("outbox was not woken")
			}
			waitForDial(t)
		})
	}
	r.discoveryChanged()
	waitForDial(t)
	ws.EnsurePeer(peer)
	waitForDial(t)
}

func TestDefaultDeviceNamePreservesExplicitRename(t *testing.T) {
	lookups := 0
	e := New(Options{UserDataDir: t.TempDir(), IdentityStore: &identity.MemorySecretStore{}, DeviceType: "mobile",
		ListenAddress: "127.0.0.1", DisableDiscovery: true, DefaultDisplayName: func(context.Context) string {
			lookups++
			return "Pixel 9"
		}})
	t.Cleanup(func() { _ = e.Close() })
	startAndCheck := func(want string) {
		t.Helper()
		if err := e.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		if profile, err := e.LocalProfile(); err != nil || profile.DisplayName != want {
			t.Fatalf("profile = %+v, err = %v, want %q", profile, err, want)
		}
	}
	startAndCheck("Pixel 9")
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	startAndCheck("Pixel 9")
	configure(t, t.Context(), e, "device.display_name", "localhost")
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	startAndCheck("localhost")
	if lookups != 1 {
		t.Fatalf("read system name %d times", lookups)
	}
}
