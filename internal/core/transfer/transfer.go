package transfer

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"localink/internal/core/identity"
	"localink/internal/core/mobilebridge"
	"localink/internal/core/protocol"
	"localink/internal/core/storage"
	"localink/internal/core/transport"
	"localink/internal/platform"
)

const (
	ChunkSize    = 4 * 1024 * 1024
	MaxPerPeer   = 3
	SafetyValve  = "SAFETY_VALVE"
	digestHeader = "X-Localink-Blake3"
	sizeHeader   = "X-Localink-File-Size"
)

const (
	Send    = "send"
	Receive = "receive"
)

type ActiveTransfer struct {
	TransferID, AttID, MsgID, PeerDeviceID string
	Direction, FileName                    string
	BytesDone, TotalBytes, SpeedBPS        int64
	StartedAt                              time.Time
	Received                               bool // Verified and saved, unlike a skipped or paused pull.
}

type Policy struct {
	ReceiveDir           string
	DeviceType           string
	LazyPullThresholdMB  int64
	MediaSaveToAlbum     bool
	MinFreeGB, MaxFileGB int64
}

func ShouldAutoPull(_, receiver string, fileSize, lazyPullThresholdMB int64) bool {
	return receiver == "desktop" || lazyPullThresholdMB == 0 || fileSize <= limitBytes(lazyPullThresholdMB, 1<<20)
}

func limitBytes(n, scale int64) int64 {
	return min(max(0, n), (1<<63-1)/scale) * scale
}

type Options struct {
	Identity      *identity.Identity
	Bridge        mobilebridge.Bridge
	DB            *storage.DB
	Resolve       func(context.Context, string) (transport.DialOptions, error)
	Policy        func() Policy
	FreeSpace     func(string) (uint64, error)
	Control       func(context.Context, string, string, any) error
	OnProgress    func(ActiveTransfer)
	OnResult      func(ActiveTransfer, error)
	OnSafetyValve func(string)
	DigestTimeout time.Duration
}

type active struct {
	ActiveTransfer
	mobile     bool
	cancel     context.CancelFunc
	digest     chan protocol.BlobDigest
	lastReport time.Time
}

type download struct {
	peer, att string
	manual    bool
}

type transferKey struct {
	peer, transfer, direction string
}

type Manager struct {
	opts            Options
	ctx             context.Context
	cancel          context.CancelFunc
	mu              sync.Mutex
	closed          bool
	active          map[transferKey]*active
	blocked         map[string]bool
	queued          map[string][]download
	pending         map[string]bool
	running         map[string]int
	clients         map[string]peerHTTP
	wg              sync.WaitGroup
	mobileMu        sync.Mutex
	mobileTransfers int
}

type peerHTTP struct {
	options transport.DialOptions
	client  *http.Client
	base    string
}

func New(ctx context.Context, opts Options) *Manager {
	ctx, cancel := context.WithCancel(ctx)
	if opts.FreeSpace == nil {
		opts.FreeSpace = platform.FreeSpaceBytes
	}
	if opts.DigestTimeout <= 0 {
		opts.DigestTimeout = 10 * time.Second
	}
	return &Manager{opts: opts, ctx: ctx, cancel: cancel, active: make(map[transferKey]*active), blocked: make(map[string]bool),
		queued: make(map[string][]download), pending: make(map[string]bool), running: make(map[string]int), clients: make(map[string]peerHTTP)}
}

func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	m.cancel()
	for _, a := range m.active {
		a.cancel()
	}
	for _, c := range m.clients {
		c.client.CloseIdleConnections()
	}
	m.mu.Unlock()
	m.wg.Wait()
}

func (m *Manager) ActiveTransfers() []ActiveTransfer {
	m.mu.Lock()
	defer m.mu.Unlock()
	transfers := make([]ActiveTransfer, 0, len(m.active))
	for _, a := range m.active {
		transfers = append(transfers, a.ActiveTransfer)
	}
	return transfers
}

func (m *Manager) CancelTransfer(attID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.active {
		if a.AttID == attID {
			a.cancel()
		}
	}
	for peer, items := range m.queued {
		for i, item := range items {
			if item.att == attID {
				m.queued[peer] = append(items[:i], items[i+1:]...)
				delete(m.pending, attID)
				return
			}
		}
	}
}

func (m *Manager) AllowPeer(peer string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.blocked, peer)
}

func (m *Manager) DisconnectPeer(peer string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.blocked[peer] = true
	for key, a := range m.active {
		if key.peer == peer {
			a.cancel()
		}
	}
	for _, d := range m.queued[peer] {
		delete(m.pending, d.att)
	}
	delete(m.queued, peer)
	if c, ok := m.clients[peer]; ok {
		c.client.CloseIdleConnections()
		delete(m.clients, peer)
	}
}

func (m *Manager) progress(a *active, size int) {
	m.mu.Lock()
	a.BytesDone += int64(size)
	now := time.Now()
	a.SpeedBPS = int64(float64(a.BytesDone) / max(now.Sub(a.StartedAt).Seconds(), 0.001))
	notify := now.Sub(a.lastReport) >= 200*time.Millisecond || a.BytesDone == a.TotalBytes
	if notify {
		a.lastReport = now
	}
	snapshot := a.ActiveTransfer
	m.mu.Unlock()
	if notify && m.opts.OnProgress != nil {
		m.opts.OnProgress(snapshot)
	}
	if notify && a.mobile {
		m.mobileProgress(snapshot)
	}
}

func (m *Manager) remove(key transferKey, a *active, err error) {
	a.cancel()
	m.mu.Lock()
	delete(m.active, key)
	if key.direction == Receive {
		delete(m.pending, a.AttID)
		m.running[key.peer]--
		if m.running[key.peer] == 0 {
			delete(m.running, key.peer)
		}
		m.schedule(key.peer)
	}
	snapshot := a.ActiveTransfer
	m.mu.Unlock()
	if errors.Is(err, errSafetyValve) {
		if m.opts.OnSafetyValve != nil {
			m.opts.OnSafetyValve(a.AttID)
		}
		err = nil
	}
	if m.opts.OnResult != nil {
		m.opts.OnResult(snapshot, err)
	}
}

func (m *Manager) AcceptDigest(peer string, d protocol.BlobDigest) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if a := m.active[transferKey{peer, d.TransferID, Receive}]; a != nil && d.AttID == a.AttID && d.FileSize == a.TotalBytes {
		select {
		case a.digest <- d:
		default:
		}
	}
}

func CleanupOrphanParts(dir string) error {
	dir = filepath.Join(dir, ".localink_tmp")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, item := range entries {
		if !item.IsDir() && filepath.Ext(item.Name()) == ".part" {
			if err := os.Remove(filepath.Join(dir, item.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}
