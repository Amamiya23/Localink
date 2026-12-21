package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"localink/internal/core/discovery"
	"localink/internal/core/identity"
	"localink/internal/core/pairing"
	"localink/internal/core/protocol"
	"localink/internal/core/storage"
	"localink/internal/core/transport"
)

type DeviceIdentity struct {
	DeviceID, Fingerprint string
	PublicKeySPKI         []byte
}

func (e *Engine) Identity() (DeviceIdentity, error) {
	r, err := e.running()
	if err != nil {
		return DeviceIdentity{}, err
	}
	return DeviceIdentity{r.id.DeviceID, identity.ShortFingerprint(r.id.DeviceID), bytes.Clone(r.id.TLSCertificate.Leaf.RawSubjectPublicKeyInfo)}, nil
}

func (e *Engine) LocalProfile() (pairing.Profile, error) {
	r, err := e.running()
	if err != nil {
		return pairing.Profile{}, err
	}
	return r.profile(), nil
}

func (e *Engine) Port() int {
	p, _ := e.LocalProfile()
	return p.ListenPort
}

func (e *Engine) CandidateIPs() []netip.Addr {
	r, err := e.running()
	if err != nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Clone(r.candidates)
}

func (e *Engine) Settings() (map[string]json.RawMessage, error) {
	r, err := e.running()
	if err != nil {
		return nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	settings := make(map[string]json.RawMessage, len(r.settings))
	for key, value := range r.settings {
		settings[key] = bytes.Clone(value)
	}
	return settings, nil
}

func (e *Engine) SetSetting(ctx context.Context, key string, value any) error {
	r, err := e.running()
	if err != nil {
		return err
	}
	r.settingsMu.Lock()
	defer r.settingsMu.Unlock()
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err := validateSetting(key, data); err != nil {
		return err
	}
	if err := r.db.SetSetting(ctx, key, json.RawMessage(data)); err != nil {
		return err
	}
	r.mu.Lock()
	r.settings[key] = data
	r.mu.Unlock()
	e.emit(Event{Type: EventSettings})
	switch key {
	case "device.display_name":
		r.updateDiscovery()
		return r.broadcastProfile(ctx)
	case "network.stealth_mode", "network.stealth_allow_trusted_probe":
		r.updateDiscovery()
	case "network.prefer_physical_nic":
		return e.TriggerProbe()
	case "storage.thumb_cache_limit_mb":
		var limit int64
		_ = json.Unmarshal(data, &limit)
		return r.thumbs.Resize(megabytes(limit))
	}
	return nil
}

func validateSetting(key string, data json.RawMessage) error {
	invalid := errors.New("invalid value for " + key)
	switch key {
	case "desktop.sidebar_material":
		var material string
		if json.Unmarshal(data, &material) != nil || (material != "system" && material != "mica" && material != "acrylic" && material != "solid") {
			return invalid
		}
	case "device.display_name", "storage.receive_dir", "ui.theme":
		var s string
		if json.Unmarshal(data, &s) != nil || strings.TrimSpace(s) == "" || strings.ContainsRune(s, 0) {
			return invalid
		}
		if key == "device.display_name" && (len(s) > 255 || !utf8.ValidString(s)) ||
			key == "ui.theme" && s != "system" && s != "light" && s != "dark" {
			return invalid
		}
	case "mobile.dock_material":
		var material string
		if json.Unmarshal(data, &material) != nil || (material != "liquid" && material != "frosted") {
			return invalid
		}
	case "storage.thumb_cache_limit_mb", "storage.safety_valve_min_free_gb", "storage.safety_valve_max_file_gb", "mobile.lazy_pull_threshold_mb", "network.listen_port":
		var n int64
		if bytes.Equal(data, []byte("null")) || json.Unmarshal(data, &n) != nil || n < 0 || key == "network.listen_port" && (n < 1 || n > 65535) {
			return invalid
		}
	case "desktop.launch_at_login", "desktop.close_to_tray", "desktop.auto_check_updates",
		"mobile.auto_check_updates", "mobile.media_save_to_album", "network.stealth_mode",
		"network.stealth_allow_trusted_probe", "network.prefer_physical_nic":
		if !bytes.Equal(data, []byte("true")) && !bytes.Equal(data, []byte("false")) {
			return invalid
		}
	}
	return nil
}

func (e *Engine) StartPairingSession() (pairing.Session, error) { return e.RefreshPairingSession() }

func (e *Engine) RefreshPairingSession() (pairing.Session, error) {
	r, err := e.running()
	if err != nil {
		return pairing.Session{}, err
	}
	session, err := r.pair.Refresh()
	if err == nil {
		r.updateDiscovery()
		e.emit(Event{Type: EventPairing})
		r.mu.RLock()
		d := r.discovery
		r.mu.RUnlock()
		if d != nil {
			d.Probe()
		}
	}
	return session, err
}

func (e *Engine) PairingSession() (pairing.Session, error) {
	r, err := e.running()
	if err != nil {
		return pairing.Session{}, err
	}
	return r.pair.Session()
}

func (e *Engine) ClosePairingSession() {
	if r, err := e.running(); err == nil {
		r.pair.Close()
		r.updateDiscovery()
		e.emit(Event{Type: EventPairing})
	}
}

func (e *Engine) PairByQR(ctx context.Context, uri string) (storage.Device, error) {
	r, err := e.running()
	if err != nil {
		return storage.Device{}, err
	}
	return r.pair.PairByQR(ctx, uri)
}

// PairByShortCode also accepts a four-digit code with a known nearby endpoint.
func (e *Engine) PairByShortCode(ctx context.Context, code string, known ...netip.AddrPort) (storage.Device, error) {
	var endpoint netip.AddrPort
	if len(known) > 0 {
		endpoint = known[0]
	}
	return e.PairByCode(ctx, code, "", endpoint)
}

func (e *Engine) PairByCode(ctx context.Context, input, manualAddr string, selectedTarget netip.AddrPort) (storage.Device, error) {
	r, err := e.running()
	if err != nil {
		return storage.Device{}, err
	}
	input = strings.TrimSpace(input)
	if strings.HasPrefix(input, "localink://pair?") {
		return r.pair.PairByQR(ctx, input)
	}
	localIPs := e.CandidateIPs()
	var local netip.Addr
	for _, ip := range localIPs {
		if ip.Is4() {
			local = ip
			break
		}
	}
	if !pairing.IsCode(input) {
		addr, code, err := pairing.ParseShortCode(input, local, netip.AddrPort{})
		if err != nil {
			return storage.Device{}, err
		}
		return r.pair.PairByShortCode(ctx, addr, code)
	}
	if strings.TrimSpace(manualAddr) != "" {
		addr, err := pairing.ParseAddress(manualAddr, local)
		if err != nil {
			return storage.Device{}, err
		}
		return r.pair.PairByShortCode(ctx, addr, input)
	}
	if selectedTarget.IsValid() {
		return r.pair.PairByShortCode(ctx, selectedTarget, input)
	}
	trusted, err := r.db.ListDevices(ctx, storage.TrustTrusted)
	if err != nil {
		return storage.Device{}, err
	}
	endpoint, err := pairableEndpoint(e.NearbyPeers(), trusted)
	if err != nil {
		return storage.Device{}, err
	}
	endpoint.LocalIPs = localIPs
	return r.pair.PairByCode(ctx, endpoint, input)
}

func pairableEndpoint(nearby []discovery.Advertisement, trusted []storage.Device) (transport.DialOptions, error) {
	var endpoint transport.DialOptions
	for _, ad := range nearby {
		if !ad.Pairable || slices.ContainsFunc(trusted, func(d storage.Device) bool {
			return d.DeviceID == ad.DeviceID || len(ad.DeviceID) == 16 && strings.HasPrefix(d.DeviceID, ad.DeviceID)
		}) {
			continue
		}
		if endpoint.Port != 0 {
			return transport.DialOptions{}, errors.New("发现多台待配对设备，请先在上方点击选择目标设备")
		}
		endpoint = transport.DialOptions{Port: ad.Port, Candidates: parseIPs(ad.CandidateIPs)}
	}
	if endpoint.Port == 0 {
		return transport.DialOptions{}, errors.New("未发现开启配对码的附近设备，可点选设备或展开手动输入 IP")
	}
	return endpoint, nil
}

func (e *Engine) RequestPair(ctx context.Context, ad discovery.Advertisement, onSAS func(string)) (storage.Device, error) {
	r, err := e.running()
	if err != nil {
		return storage.Device{}, err
	}
	return r.pair.RequestPair(ctx, transport.DialOptions{
		Port: ad.Port, Candidates: parseIPs(ad.CandidateIPs), LocalIPs: e.CandidateIPs(),
	}, onSAS)
}

func (e *Engine) PendingPairRequest() *pairing.IncomingRequest {
	r, err := e.running()
	if err != nil {
		return nil
	}
	return r.pair.PendingPairRequest()
}

func (e *Engine) RespondPairRequest(requestID string, accept bool) error {
	r, err := e.running()
	if err != nil {
		return err
	}
	return r.pair.RespondPairRequest(requestID, accept)
}

func (e *Engine) NearbyPeers() []discovery.Advertisement {
	r, err := e.running()
	if err != nil {
		return nil
	}
	r.mu.RLock()
	d := r.discovery
	r.mu.RUnlock()
	if d == nil {
		return nil
	}
	return d.NearbyPeers()
}

func (e *Engine) TriggerProbe() error {
	r, err := e.running()
	if err != nil {
		return err
	}
	changed, err := r.refreshNetwork()
	if err != nil {
		return err
	}
	r.probe(false)
	r.ws.WakeOfflinePeers()
	if changed {
		return r.broadcastProfile(r.ctx)
	}
	return nil
}

// OnForeground refreshes the network after a mobile app returns from the background.
func (e *Engine) OnForeground() error {
	r, err := e.running()
	if err != nil {
		return err
	}
	changed, err := r.refreshNetwork()
	r.probe(true)
	r.ws.WakeOfflinePeers()
	r.wakeOutbox()
	if changed {
		return r.broadcastProfile(r.ctx)
	}
	return err
}

func (r *runtime) refreshNetwork() (bool, error) {
	before := r.profile().CandidateIPs
	if err := r.refreshIPs(); err != nil {
		return false, err
	}
	r.updateDiscovery()
	return !slices.Equal(before, r.profile().CandidateIPs), nil
}

func (r *runtime) probe(foreground bool) {
	r.mu.RLock()
	d := r.discovery
	stealth := setting[bool](r.settings, "network.stealth_mode")
	allowTrusted := setting[bool](r.settings, "network.stealth_allow_trusted_probe")
	r.mu.RUnlock()
	if d == nil {
		return
	}
	if foreground && stealth {
		if allowTrusted {
			d.ProbeForTrusted()
		}
	} else {
		d.Probe()
	}
}

func (e *Engine) ListTrustedDevices(ctx context.Context) ([]storage.Device, error) {
	r, err := e.running()
	if err != nil {
		return nil, err
	}
	return r.db.ListDevices(ctx, storage.TrustTrusted)
}

func (e *Engine) ListConversations(ctx context.Context) ([]storage.ConversationSummary, error) {
	r, err := e.running()
	if err != nil {
		return nil, err
	}
	conversations, err := r.db.ListConversations(ctx)
	return slices.DeleteFunc(conversations, func(c storage.ConversationSummary) bool { return c.PeerTrustLevel != storage.TrustTrusted }), err
}

func (e *Engine) PeerOnline(peer string) bool {
	r, err := e.running()
	return err == nil && r.ws.PeerOnline(peer)
}

func (e *Engine) RenameDevice(ctx context.Context, peer, name string) error {
	r, err := e.running()
	if err != nil {
		return err
	}
	if name != "" && (strings.TrimSpace(name) == "" || len(name) > 255 || !utf8.ValidString(name) || strings.ContainsRune(name, 0)) {
		return errors.New("invalid device display name")
	}
	if err := r.db.SetDeviceAlias(ctx, peer, name); err != nil {
		return err
	}
	e.emit(Event{Type: EventDevices, PeerID: peer})
	return nil
}

func (e *Engine) UnpairDevice(ctx context.Context, peer string) error {
	r, err := e.running()
	if err != nil {
		return err
	}
	r.trustMu.Lock()
	defer r.trustMu.Unlock()
	if err := r.db.SetTrustLevel(ctx, peer, storage.TrustBlocked); err != nil {
		return err
	}
	r.ws.DisconnectPeer(peer)
	r.blobs.DisconnectPeer(peer)
	r.mu.Lock()
	delete(r.peerCandidates, peer)
	delete(r.receiptPeers, peer)
	r.mu.Unlock()
	e.emit(Event{Type: EventDevices, PeerID: peer})
	return nil
}

func (r *runtime) broadcastProfile(ctx context.Context) error {
	peers, err := r.db.ListDevices(ctx, storage.TrustTrusted)
	if err != nil {
		return err
	}
	p := r.profile()
	for _, peer := range peers {
		if r.ws.PeerOnline(peer.DeviceID) {
			_ = r.ws.Send(ctx, peer.DeviceID, protocol.DEVICEUPDATE,
				protocol.DeviceUpdate{DisplayName: p.DisplayName, CandidateIPs: p.CandidateIPs, ListenPort: p.ListenPort})
		}
	}
	return nil
}

func (r *runtime) endpoint(ctx context.Context, peer string) (transport.DialOptions, error) {
	device, err := r.db.GetDevice(ctx, peer)
	if err != nil {
		return transport.DialOptions{}, err
	}
	if device.TrustLevel != storage.TrustTrusted {
		return transport.DialOptions{}, errors.New("device is not trusted")
	}
	ip, _ := netip.ParseAddr(device.LastKnownIP)
	r.mu.RLock()
	endpoint := transport.DialOptions{LastKnownIP: ip, Port: device.LastKnownPort,
		Candidates: slices.Clone(r.peerCandidates[peer]), LocalIPs: slices.Clone(r.candidates)}
	d := r.discovery
	r.mu.RUnlock()
	if d != nil {
		for _, ad := range d.NearbyPeers() {
			if ad.DeviceID != peer && !(len(ad.DeviceID) == 16 && strings.HasPrefix(peer, ad.DeviceID)) {
				continue
			}
			for _, ip := range parseIPs(ad.CandidateIPs) {
				if endpoint.Port == 0 || endpoint.Port == ad.Port {
					endpoint.Port = ad.Port
					if !slices.Contains(endpoint.Candidates, ip) {
						endpoint.Candidates = append(endpoint.Candidates, ip)
					}
				} else {
					endpoint.Alternate = append(endpoint.Alternate, netip.AddrPortFrom(ip, uint16(ad.Port)))
				}
			}
			break
		}
	}
	return endpoint, nil
}

func parseIPs(values []string) []netip.Addr {
	var ips []netip.Addr
	for _, value := range values[:min(len(values), 16)] {
		if ip, err := netip.ParseAddr(value); err == nil && !ip.IsUnspecified() && !ip.IsMulticast() && !slices.Contains(ips, ip) {
			ips = append(ips, ip)
		}
	}
	return ips
}

func (r *runtime) seenPeer(ctx context.Context, s *protocol.Session, update protocol.DeviceUpdate) error {
	if update.ListenPort < 1 || update.ListenPort > 65535 || len(update.DisplayName) > 255 || strings.ContainsRune(update.DisplayName, 0) || len(update.CandidateIPs) > 32 {
		return errors.New("invalid peer profile")
	}
	if err := r.db.UpdateEndpoint(ctx, s.PeerID, s.RemoteIP, update.ListenPort, time.Now().UnixMilli()); err != nil {
		return err
	}
	if update.DisplayName != "" {
		if err := r.db.RenameDevice(ctx, s.PeerID, update.DisplayName); err != nil {
			return err
		}
	}
	if update.CandidateIPs != nil {
		r.mu.Lock()
		r.peerCandidates[s.PeerID] = parseIPs(update.CandidateIPs)
		r.mu.Unlock()
	}
	r.engine.emit(Event{Type: EventDevices, PeerID: s.PeerID})
	return nil
}
