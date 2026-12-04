package protocol

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"localink/internal/core/identity"
	"localink/internal/core/transport"
)

var ErrOffline = errors.New("peer control session is offline")

type Options struct {
	Identity    *identity.Identity
	Resolve     func(context.Context, string) (transport.DialOptions, error)
	Hello       func(context.Context, string) (Hello, error)
	OnFrame     func(context.Context, *Session, Frame) error
	OnOnline    func(string, bool)
	Idle        time.Duration
	PongTimeout time.Duration
	Backoff     []time.Duration
}

type Manager struct {
	opts     Options
	ctx      context.Context
	cancel   context.CancelFunc
	mu       sync.Mutex
	closed   bool
	sessions map[string]*Session
	workers  map[string]*peerWorker
	blocked  map[string]bool
	wg       sync.WaitGroup
}

type peerWorker struct {
	cancel context.CancelFunc
	wake   chan struct{}
}

type Session struct {
	PeerID   string
	RemoteIP string
	conn     *websocket.Conn
	outbound bool
	done     chan struct{}
	cancel   context.CancelFunc
	ready    bool // guarded by Manager.mu
}

func NewManager(ctx context.Context, opts Options) *Manager {
	if opts.Idle <= 0 {
		opts.Idle = 25 * time.Second
	}
	if opts.PongTimeout <= 0 {
		opts.PongTimeout = 10 * time.Second
	}
	if len(opts.Backoff) == 0 {
		opts.Backoff = []time.Duration{500 * time.Millisecond, time.Second, 2 * time.Second, 5 * time.Second, 15 * time.Second}
	}
	ctx, cancel := context.WithCancel(ctx)
	return &Manager{opts: opts, ctx: ctx, cancel: cancel, sessions: make(map[string]*Session),
		workers: make(map[string]*peerWorker), blocked: make(map[string]bool)}
}

func (m *Manager) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	peer, err := transport.PeerFromRequest(r)
	if err != nil || peer.DeviceID == m.opts.Identity.DeviceID {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	m.mu.Lock()
	if m.closed || m.blocked[peer.DeviceID] {
		m.mu.Unlock()
		w.WriteHeader(http.StatusForbidden)
		return
	}
	m.wg.Add(1)
	m.mu.Unlock()
	defer m.wg.Done()
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	m.run(m.ctx, &Session{PeerID: peer.DeviceID, RemoteIP: ip, conn: conn, done: make(chan struct{})})
}

func (m *Manager) EnsurePeer(peerID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || peerID == m.opts.Identity.DeviceID || m.opts.Resolve == nil {
		return
	}
	if worker := m.workers[peerID]; worker != nil {
		m.wakeOfflinePeer(peerID, worker)
		return
	}
	delete(m.blocked, peerID)
	ctx, cancel := context.WithCancel(m.ctx)
	worker := &peerWorker{cancel: cancel, wake: make(chan struct{}, 1)}
	m.workers[peerID] = worker
	m.wg.Go(func() {
		defer cancel()
		m.reconnect(ctx, peerID, worker.wake)
		m.mu.Lock()
		if m.workers[peerID] == worker {
			delete(m.workers, peerID)
		}
		m.mu.Unlock()
	})
}

// WakeOfflinePeers interrupts the retry delay without replacing active sessions.
func (m *Manager) WakeOfflinePeers() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for peerID, worker := range m.workers {
		m.wakeOfflinePeer(peerID, worker)
	}
}

// wakeOfflinePeer runs with mu held.
func (m *Manager) wakeOfflinePeer(peerID string, worker *peerWorker) {
	if m.sessions[peerID] == nil {
		select {
		case worker.wake <- struct{}{}:
		default:
		}
	}
}

func (m *Manager) reconnect(ctx context.Context, peerID string, wake <-chan struct{}) {
	step := 0
	for ctx.Err() == nil {
		m.mu.Lock()
		current := m.sessions[peerID]
		m.mu.Unlock()
		if current != nil {
			select {
			case <-ctx.Done():
				return
			case <-current.done:
			}
			m.mu.Lock()
			if current.ready {
				step = 0
			}
			m.mu.Unlock()
		}
		if current == nil {
			endpoint, err := m.opts.Resolve(ctx, peerID)
			if err == nil {
				client, base := transport.HTTPClient(m.opts.Identity, peerID, endpoint)
				var ip string
				dialCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
				dialCtx = httptrace.WithClientTrace(dialCtx, &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) {
					ip, _, _ = net.SplitHostPort(info.Conn.RemoteAddr().String())
				}})
				conn, _, err := websocket.Dial(dialCtx, "wss"+strings.TrimPrefix(base, "https")+"/v1/ws", &websocket.DialOptions{HTTPClient: client})
				cancel()
				client.CloseIdleConnections()
				if err == nil && m.run(ctx, &Session{PeerID: peerID, RemoteIP: ip, conn: conn, outbound: true, done: make(chan struct{})}) {
					step = 0
				}
			}
		}
		timer := time.NewTimer(m.opts.Backoff[step])
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-wake:
			timer.Stop()
			step = 0
			continue
		case <-timer.C:
		}
		step = min(step+1, len(m.opts.Backoff)-1)
	}
}

func (m *Manager) register(s *Session) (old *Session, accepted, forbidden bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.blocked[s.PeerID] {
		return nil, false, true
	}
	old = m.sessions[s.PeerID]
	preferred := s.outbound == (m.opts.Identity.DeviceID < s.PeerID)
	if old != nil && (old.outbound == s.outbound || !preferred) {
		return nil, false, false
	}
	m.sessions[s.PeerID] = s
	return old, true, false
}

func (m *Manager) run(ctx context.Context, s *Session) (wasReady bool) {
	ctx, s.cancel = context.WithCancel(ctx)
	defer s.cancel()
	defer close(s.done)
	defer s.conn.CloseNow()
	old, accepted, forbidden := m.register(s)
	if !accepted {
		if !forbidden {
			_ = s.conn.Close(DuplicateSession, "DUPLICATE_SESSION")
		}
		return false
	}
	defer func() {
		m.mu.Lock()
		current := m.sessions[s.PeerID] == s
		if current {
			delete(m.sessions, s.PeerID)
		}
		m.mu.Unlock()
		if current && wasReady && m.opts.OnOnline != nil {
			m.opts.OnOnline(s.PeerID, false)
		}
	}()
	if old != nil {
		// The superseded reader observes the close and exits while the winner handshakes.
		m.wg.Go(func() { _ = old.conn.Close(DuplicateSession, "DUPLICATE_SESSION") })
	}
	s.conn.SetReadLimit(MaxFrameBytes)
	hel := Hello{Version: 1, DeviceID: m.opts.Identity.DeviceID}
	var err error
	if m.opts.Hello != nil {
		hel, err = m.opts.Hello(ctx, s.PeerID)
	}
	if err != nil || s.Send(ctx, HELLO, hel) != nil {
		return false
	}
	readCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	first, err := readFrame(readCtx, s.conn)
	cancel()
	var remote Hello
	if err != nil || first.Type != HELLO || json.Unmarshal(first.Payload, &remote) != nil || remote.Version != 1 || remote.DeviceID != s.PeerID {
		return false
	}
	m.mu.Lock()
	if m.sessions[s.PeerID] != s {
		m.mu.Unlock()
		return false
	}
	s.ready = true
	m.mu.Unlock()
	if m.opts.OnFrame != nil && m.opts.OnFrame(ctx, s, first) != nil {
		return true
	}
	if m.opts.OnOnline != nil {
		m.opts.OnOnline(s.PeerID, true)
	}
	m.listen(ctx, s)
	return true
}

func readFrame(ctx context.Context, conn *websocket.Conn) (Frame, error) {
	var f Frame
	kind, data, err := conn.Read(ctx)
	if err != nil {
		return f, err
	}
	if kind != websocket.MessageText || json.Unmarshal(data, &f) != nil || f.Type == "" || f.ReqID == "" || len(f.Payload) == 0 {
		return f, errors.New("invalid control frame")
	}
	return f, nil
}

func (m *Manager) listen(ctx context.Context, s *Session) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	frames := make(chan Frame)
	go func() {
		defer close(done)
		defer close(frames)
		for {
			f, err := readFrame(ctx, s.conn)
			if err != nil {
				return
			}
			select {
			case frames <- f:
			case <-ctx.Done():
				return
			}
		}
	}()
	defer func() { cancel(); <-done }()
	timer := time.NewTimer(m.opts.Idle)
	defer timer.Stop()
	waiting := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if waiting || s.Send(ctx, PING, nil) != nil {
				return
			}
			waiting = true
			timer.Reset(m.opts.PongTimeout)
		case f, ok := <-frames:
			if !ok || f.Type == HELLO {
				return
			}
			if f.Type == PONG {
				waiting = false
			}
			if !waiting {
				timer.Reset(m.opts.Idle)
			}
			switch f.Type {
			case PING:
				if s.Send(ctx, PONG, nil) != nil {
					return
				}
			case PONG:
			default:
				if m.opts.OnFrame != nil {
					if err := m.opts.OnFrame(ctx, s, f); err != nil && f.Type != ERROR {
						if s.Send(ctx, ERROR, SignalError{f.ReqID, "INVALID_PAYLOAD", "Control message could not be applied"}) != nil {
							return
						}
					}
				}
			}
		}
	}
}

func (s *Session) Send(ctx context.Context, kind string, value any) error {
	data, err := EncodeFrame(kind, value)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return s.conn.Write(ctx, websocket.MessageText, data)
}

func (m *Manager) Send(ctx context.Context, peerID, kind string, value any) error {
	m.mu.Lock()
	s := m.sessions[peerID]
	ready := s != nil && s.ready
	m.mu.Unlock()
	if !ready {
		return ErrOffline
	}
	return s.Send(ctx, kind, value)
}

func (m *Manager) PeerOnline(peerID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.sessions[peerID]
	return s != nil && s.ready
}

func (m *Manager) DisconnectPeer(peerID string) {
	m.mu.Lock()
	m.blocked[peerID] = true
	s := m.sessions[peerID]
	delete(m.sessions, peerID)
	if worker := m.workers[peerID]; worker != nil {
		worker.cancel()
		delete(m.workers, peerID)
	}
	m.mu.Unlock()
	if s != nil {
		s.cancel()
		_ = s.conn.CloseNow()
		if m.opts.OnOnline != nil {
			m.opts.OnOnline(peerID, false)
		}
	}
}

func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	m.cancel()
	for _, session := range m.sessions {
		_ = session.conn.CloseNow()
	}
	m.mu.Unlock()
	m.wg.Wait()
}
