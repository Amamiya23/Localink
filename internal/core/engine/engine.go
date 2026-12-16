// Package engine coordinates the Localink core and exposes its UI-facing API.
package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"localink/internal/core/discovery"
	"localink/internal/core/identity"
	"localink/internal/core/mobilebridge"
	"localink/internal/core/pairing"
	"localink/internal/core/protocol"
	"localink/internal/core/storage"
	"localink/internal/core/transfer"
	"localink/internal/core/transport"
	"localink/internal/platform"
)

var ErrNotRunning = errors.New("Localink engine is stopped")

type Options struct {
	Bridge             mobilebridge.Bridge
	UserDataDir        string
	IdentityStore      identity.SecretStore
	ListenAddress      string
	PreferredPort      int
	CandidateIPs       []netip.Addr
	DeviceType         string
	DefaultDisplayName func(context.Context) string
	NetworkInterfaces  func(context.Context) ([]platform.Interface, error)
	DisableDiscovery   bool
	OutboxInterval     time.Duration
}

type Event struct {
	IncomingText string // Only populated for newly stored text from a peer.
	Type         string
	PeerID       string
	MsgID        string
	AttID        string
	Online       bool
	Transfer     transfer.ActiveTransfer
	Err          error
}

const (
	EventNearby       = "nearby_changed"
	EventPairing      = "pairing_changed"
	EventPairRequest  = "pair_request_changed"
	EventDevices      = "devices_changed"
	EventOnline       = "peer_online"
	EventMessages     = "messages_changed"
	EventDelivery     = "delivery_changed"
	EventAttachment   = "attachment_changed"
	EventProgress     = "transfer_progress"
	EventTransferDone = "transfer_done"
	EventSafetyValve  = "safety_valve"
	EventSettings     = "settings_changed"
	EventError        = "error"
)

type Engine struct {
	opts      Options
	lifecycle sync.Mutex
	mu        sync.RWMutex
	run       *runtime

	subMu sync.Mutex
	subs  map[chan Event]struct{}
}

type networkDiscovery interface {
	Close()
	NearbyPeers() []discovery.Advertisement
	Probe()
	ProbeForTrusted()
	Update(discovery.Config)
}

type runtime struct {
	engine      *Engine
	ctx         context.Context
	cancel      context.CancelFunc
	db          *storage.DB
	id          *identity.Identity
	clock       *protocol.HLC
	thumbs      *storage.ThumbCache
	server      *transport.Server
	pair        *pairing.Manager
	ws          *protocol.Manager
	blobs       *transfer.Manager
	discovery   networkDiscovery
	deviceType  string
	userDataDir string
	wg          sync.WaitGroup
	wake        chan struct{}
	wakeVerify  chan struct{}
	verifyMu    sync.Mutex
	verifyIDs   map[string]struct{}

	mu             sync.RWMutex
	settings       map[string]json.RawMessage
	candidates     []netip.Addr
	interfaces     []platform.CandidateIP
	peerCandidates map[string][]netip.Addr
	receiptPeers   map[string]bool
	port           int
	trustMu        sync.Mutex
	settingsMu     sync.Mutex
	sendMu         sync.Mutex
	stagingMu      sync.Mutex
	safMu          sync.Mutex
}

func New(opts Options) *Engine {
	return &Engine{opts: opts, subs: make(map[chan Event]struct{})}
}

func (e *Engine) Start(ctx context.Context) error {
	e.lifecycle.Lock()
	defer e.lifecycle.Unlock()
	if e.run != nil {
		return nil
	}
	dir := e.opts.UserDataDir
	if dir == "" {
		var err error
		dir, err = mygo.App.Path(mygo.PathUserData)
		if err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	store := e.opts.IdentityStore
	if store == nil {
		store = identity.MyGoSecretStore{}
	}
	id, err := identity.LoadOrCreate(store)
	if err != nil {
		return err
	}
	db, err := storage.OpenPath(ctx, filepath.Join(dir, "localink.db"))
	if err != nil {
		return err
	}
	runCtx, cancel := context.WithCancel(ctx)
	r := &runtime{engine: e, ctx: runCtx, cancel: cancel, db: db, id: id, userDataDir: dir,
		clock: protocol.NewHLC(id.DeviceID), wake: make(chan struct{}, 1),
		wakeVerify: make(chan struct{}, 1), verifyIDs: make(map[string]struct{}), peerCandidates: make(map[string][]netip.Addr),
		receiptPeers: make(map[string]bool)}
	if err := r.start(); err != nil {
		return errors.Join(err, r.close())
	}
	e.mu.Lock()
	e.run = r
	e.mu.Unlock()
	go func() {
		<-r.ctx.Done()
		e.lifecycle.Lock()
		defer e.lifecycle.Unlock()
		if e.run == r {
			_ = e.closeRunning(r)
		}
	}()
	return nil
}

func (r *runtime) start() error {
	r.deviceType = r.engine.opts.DeviceType
	if r.deviceType == "" {
		r.deviceType = platform.CurrentDeviceType()
	}
	defaults := make(map[string]json.RawMessage)
	if r.deviceType == "mobile" {
		dir, err := json.Marshal(filepath.Join(r.userDataDir, "downloads"))
		if err != nil {
			return err
		}
		defaults["storage.receive_dir"] = dir
		defaults["storage.thumb_cache_limit_mb"] = json.RawMessage("100")
	}
	if r.engine.opts.DefaultDisplayName != nil {
		// A stored value comes from an explicit rename or a previous initialization.
		defaults["device.display_name"] = json.RawMessage("null")
	}
	var err error
	if r.settings, err = r.db.LoadSettingsWithDefaults(r.ctx, defaults); err != nil {
		return err
	}
	if defaultName := r.engine.opts.DefaultDisplayName; defaultName != nil &&
		strings.TrimSpace(setting[string](r.settings, "device.display_name")) == "" {
		name := strings.TrimSpace(defaultName(r.ctx))
		data, _ := json.Marshal(name)
		if validateSetting("device.display_name", data) == nil {
			if err := r.db.SetSetting(r.ctx, "device.display_name", json.RawMessage(data)); err != nil {
				return err
			}
		} else {
			data, _ = json.Marshal(platform.DefaultDisplayName())
		}
		r.settings["device.display_name"] = data
	}
	if r.deviceType != "desktop" && r.deviceType != "mobile" {
		return errors.New("invalid local device type")
	}
	if r.deviceType == "mobile" {
		if err := r.cleanStagingOrphans(r.ctx); err != nil {
			return err
		}
	}
	if value, err := r.db.LatestHLC(r.ctx); err != nil {
		return err
	} else if value != "" {
		if _, err := r.clock.Receive(value); err != nil {
			return err
		}
	}
	if err := transfer.CleanupOrphanParts(r.policy().ReceiveDir); err != nil {
		return err
	}
	r.thumbs, err = storage.OpenThumbCache(r.userDataDir, megabytes(setting[int64](r.settings, "storage.thumb_cache_limit_mb")))
	if err != nil {
		return err
	}
	if err := r.refreshIPs(); err != nil {
		return err
	}
	trusted, err := r.db.ListDevices(r.ctx, storage.TrustTrusted)
	if err != nil {
		return err
	}
	r.pair = pairing.New(r.id, r.db, r.profile, r.paired, func() {
		r.engine.emit(Event{Type: EventPairRequest})
	})
	r.ws = protocol.NewManager(r.ctx, protocol.Options{Identity: r.id, Resolve: r.endpoint, Hello: r.hello,
		OnFrame: r.control, OnOnline: func(peer string, online bool) {
			r.engine.emit(Event{Type: EventOnline, PeerID: peer, Online: online})
			if online {
				r.mu.Lock()
				r.receiptPeers[peer] = true
				r.mu.Unlock()
				r.wakeOutbox()
			}
		}})
	r.blobs = transfer.New(r.ctx, transfer.Options{Identity: r.id, Bridge: r.engine.opts.Bridge, DB: r.db, Resolve: r.endpoint, Policy: r.policy, Control: r.ws.Send,
		OnProgress: func(a transfer.ActiveTransfer) {
			r.engine.emit(Event{Type: EventProgress, AttID: a.AttID, Transfer: a})
		},
		OnResult: func(a transfer.ActiveTransfer, err error) {
			r.engine.emit(Event{Type: EventTransferDone, AttID: a.AttID, Transfer: a, Err: err})
		},
		OnSafetyValve: func(att string) { r.engine.emit(Event{Type: EventSafetyValve, AttID: att}) }})
	port := r.engine.opts.PreferredPort
	if port == 0 {
		port = setting[int](r.settings, "network.listen_port")
	}
	r.server, err = transport.Listen(transport.ServerOptions{Identity: r.id, Trust: r.db, Address: r.engine.opts.ListenAddress,
		PreferredPort: port, StealthMode: r.stealth, PairingWindowActive: r.pair.Active, Pair: r.pair, WebSocket: r.ws, Blob: r.blobs})
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.port = r.server.Port()
	r.mu.Unlock()
	if !r.engine.opts.DisableDiscovery {
		d, err := discovery.Start(r.ctx, r.discoveryConfig(), r.discoveryChanged)
		if err != nil {
			r.engine.emit(Event{Type: EventError, Err: err})
		} else {
			r.mu.Lock()
			r.discovery = d
			r.mu.Unlock()
			d.Probe()
		}
	}
	for _, peer := range trusted {
		r.ws.EnsurePeer(peer.DeviceID)
	}
	r.wg.Go(r.maintain)
	r.wg.Go(r.verifyLoop)
	return nil
}

func (e *Engine) Close() error {
	e.lifecycle.Lock()
	defer e.lifecycle.Unlock()
	if e.run == nil {
		return nil
	}
	return e.closeRunning(e.run)
}

func (e *Engine) closeRunning(r *runtime) error {
	e.mu.Lock()
	e.run = nil
	e.mu.Unlock()
	return r.close()
}

func (r *runtime) close() error {
	r.cancel()
	if r.discovery != nil {
		r.discovery.Close()
	}
	if r.pair != nil {
		r.pair.Close()
	}
	var err error
	if r.server != nil {
		err = r.server.Close()
	}
	if r.blobs != nil {
		r.blobs.Close()
	}
	if r.ws != nil {
		r.ws.Close()
	}
	r.wg.Wait()
	return errors.Join(err, r.db.Close())
}

func (e *Engine) running() (*runtime, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.run == nil || e.run.ctx.Err() != nil {
		return nil, ErrNotRunning
	}
	return e.run, nil
}

func (e *Engine) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 64)
	e.subMu.Lock()
	e.subs[ch] = struct{}{}
	e.subMu.Unlock()
	return ch, func() {
		e.subMu.Lock()
		defer e.subMu.Unlock()
		if _, ok := e.subs[ch]; ok {
			delete(e.subs, ch)
			close(ch)
		}
	}
}

func (e *Engine) emit(event Event) {
	e.subMu.Lock()
	defer e.subMu.Unlock()
	for ch := range e.subs {
		select {
		case ch <- event:
		default:
		}
	}
}

func (r *runtime) paired(d storage.Device) {
	r.trustMu.Lock()
	defer r.trustMu.Unlock()
	if trusted, _ := r.db.IsTrusted(r.ctx, d.DeviceID); trusted {
		r.blobs.AllowPeer(d.DeviceID)
		r.ws.EnsurePeer(d.DeviceID)
		r.engine.emit(Event{Type: EventDevices, PeerID: d.DeviceID})
		r.engine.emit(Event{Type: EventPairing, PeerID: d.DeviceID})
	}
}

func (r *runtime) profile() pairing.Profile {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return pairing.Profile{DeviceID: r.id.DeviceID, DisplayName: setting[string](r.settings, "device.display_name"),
		DeviceType: r.deviceType, ListenPort: r.port, CandidateIPs: ipsToStrings(r.candidates)}
}

func ipsToStrings(ips []netip.Addr) []string {
	values := make([]string, 0, len(ips))
	for _, ip := range ips {
		values = append(values, ip.String())
	}
	return values
}

func (r *runtime) refreshIPs() error {
	r.mu.RLock()
	physical := setting[bool](r.settings, "network.prefer_physical_nic")
	r.mu.RUnlock()
	var interfaces []platform.CandidateIP
	var err error
	if list := r.engine.opts.NetworkInterfaces; list != nil {
		var entries []platform.Interface
		entries, err = list(r.ctx)
		interfaces = platform.ScoreInterfaces(entries, physical)
	} else {
		interfaces, err = platform.CandidateIPs(physical)
	}
	if err != nil && len(r.engine.opts.CandidateIPs) == 0 {
		return err
	}
	var ips []netip.Addr
	if len(r.engine.opts.CandidateIPs) != 0 {
		ips = slices.Clone(r.engine.opts.CandidateIPs)
	} else if address, err := netip.ParseAddr(r.engine.opts.ListenAddress); err == nil && !address.IsUnspecified() {
		ips = []netip.Addr{address}
	} else {
		for _, nic := range interfaces {
			if !slices.Contains(ips, nic.IP) {
				ips = append(ips, nic.IP)
			}
		}
	}
	r.mu.Lock()
	r.candidates, r.interfaces = ips[:min(16, len(ips))], interfaces
	r.mu.Unlock()
	return nil
}

func (r *runtime) stealth() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return setting[bool](r.settings, "network.stealth_mode")
}

func (r *runtime) discoveryConfig() discovery.Config {
	active := r.pair.Active()
	r.mu.RLock()
	defer r.mu.RUnlock()
	return discovery.Config{Advertisement: discovery.Advertisement{DeviceID: r.id.DeviceID,
		DisplayName: setting[string](r.settings, "device.display_name"), DeviceType: r.deviceType,
		Port: r.port, CandidateIPs: ipsToStrings(r.candidates), Pairable: active}, Interfaces: slices.Clone(r.interfaces),
		Stealth: setting[bool](r.settings, "network.stealth_mode"), AllowTrustedProbe: setting[bool](r.settings, "network.stealth_allow_trusted_probe")}
}

func (r *runtime) discoveryChanged() {
	r.ws.WakeOfflinePeers()
	r.engine.emit(Event{Type: EventNearby})
}

func (r *runtime) updateDiscovery() {
	r.mu.RLock()
	d := r.discovery
	r.mu.RUnlock()
	if d != nil {
		d.Update(r.discoveryConfig())
	}
}

func setting[T any](settings map[string]json.RawMessage, key string) T {
	var value T
	_ = json.Unmarshal(settings[key], &value)
	return value
}

func megabytes(value int64) int64 { return min(max(0, value), (1<<63-1)/(1<<20)) * (1 << 20) }

func (r *runtime) policy() transfer.Policy {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return transfer.Policy{ReceiveDir: setting[string](r.settings, "storage.receive_dir"), DeviceType: r.deviceType,
		LazyPullThresholdMB: setting[int64](r.settings, "mobile.lazy_pull_threshold_mb"),
		MediaSaveToAlbum:    setting[bool](r.settings, "mobile.media_save_to_album"),
		MinFreeGB:           setting[int64](r.settings, "storage.safety_valve_min_free_gb"),
		MaxFileGB:           setting[int64](r.settings, "storage.safety_valve_max_file_gb")}
}
