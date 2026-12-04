package pairing

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/skip2/go-qrcode"

	"localink/internal/core/identity"
	"localink/internal/core/storage"
	"localink/internal/core/transport"
)

const TTL = 60 * time.Second
const attemptTTL = 5 * time.Second
const maxAttempts = 5

var ErrAuthentication = errors.New("pairing authentication failed")

type Profile struct {
	DeviceID     string   `json:"device_id"`
	DisplayName  string   `json:"display_name"`
	DeviceType   string   `json:"device_type"`
	ListenPort   int      `json:"listen_port,omitempty"`
	CandidateIPs []string `json:"candidate_ips,omitempty"`
}

type Session struct {
	QRURI            string
	QRPNG            []byte
	Code             string
	ShortCode        string
	ExpiresAt        time.Time
	RemainingSeconds int
}

type attempt struct {
	peer    transport.PeerInfo
	profile Profile
	ip      string
	confirm []byte
	expires time.Time
}

type Manager struct {
	id       *identity.Identity
	db       *storage.DB
	profile  func() Profile
	onPaired func(storage.Device)
	now      func() time.Time

	mu       sync.Mutex
	token    string
	code     string
	expires  time.Time
	issued   int
	revision uint64
	attempts map[string]attempt

	incomingMu      sync.Mutex
	incoming        *pendingRequest
	rejectedUntil   map[string]time.Time
	onRequestChange func()
}

func New(id *identity.Identity, db *storage.DB, profile func() Profile, onPaired func(storage.Device), onRequestChange func()) *Manager {
	return &Manager{id: id, db: db, profile: profile, onPaired: onPaired, now: time.Now, onRequestChange: onRequestChange}
}

func token128() string {
	var data [16]byte
	rand.Read(data[:])
	return base64.RawURLEncoding.EncodeToString(data[:])
}

func (m *Manager) rotate(now time.Time) {
	m.token, m.expires = token128(), now.Add(TTL)
	m.rotateCode()
}

func (m *Manager) rotateCode() {
	previous := m.code
	for m.code == previous {
		n, _ := rand.Int(rand.Reader, big.NewInt(10000))
		m.code = fmt.Sprintf("%04d", n.Int64())
	}
	m.issued = 0
	m.attempts = make(map[string]attempt)
	m.revision++
}

func (m *Manager) prune(now time.Time) bool {
	if !now.Before(m.expires) {
		if !m.expires.IsZero() {
			m.token, m.code, m.expires = "", "", time.Time{}
			m.revision++
		}
		m.attempts = nil
		return false
	}
	for id, pending := range m.attempts {
		if !now.Before(pending.expires) {
			delete(m.attempts, id)
		}
	}
	if m.issued == maxAttempts && len(m.attempts) == 0 {
		// A remote attempt cannot extend the explicitly opened window or
		// invalidate the independently issued QR token.
		m.rotateCode()
	}
	return m.token != "" || m.code != ""
}

func (m *Manager) Refresh() (Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if len(qrCandidates(m.profile())) == 0 {
		return Session{}, errors.New("no local IP address available for pairing")
	}
	m.rotate(now)
	return m.snapshot(now)
}

func (m *Manager) Session() (Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if !m.prune(now) {
		return Session{}, nil
	}
	return m.snapshot(now)
}

func (m *Manager) snapshot(now time.Time) (Session, error) {
	p := m.profile()
	ips := qrCandidates(p)
	s := Session{ExpiresAt: m.expires, RemainingSeconds: int((m.expires.Sub(now) + time.Second - 1) / time.Second)}
	if m.code != "" {
		s.Code = m.code
		var ip netip.Addr
		for _, v := range ips {
			ip, _ = netip.ParseAddr(v)
			if ip.Is4() {
				break
			}
		}
		s.ShortCode = displayCode(ip, p.ListenPort, m.code)
	}
	if m.token != "" && len(ips) > 0 {
		prefix := fmt.Sprintf("localink://pair?v=1&ips=%s&port=%d&fp=%s&token=%s&name=",
			strings.Join(ips, ","), p.ListenPort, m.id.DeviceID, m.token)
		var err error
		s.QRURI, s.QRPNG, err = encodeQR(prefix, p.DisplayName)
		if err != nil {
			return Session{}, err
		}
	}
	return s, nil
}

func encodeQR(prefix, name string) (string, []byte, error) {
	uri := prefix + url.QueryEscape(name)
	code, err := qrcode.New(uri, qrcode.Low)
	if err != nil {
		return "", nil, fmt.Errorf("encode pairing QR: %w", err)
	}
	png, err := code.PNG(512)
	return uri, png, err
}

func qrCandidates(p Profile) []string {
	var values []string
	for _, candidate := range p.CandidateIPs {
		if ip, err := netip.ParseAddr(candidate); err == nil && ip.Is4() && !ip.IsUnspecified() && !ip.IsMulticast() && !slices.Contains(values, ip.String()) {
			values = append(values, ip.String())
		}
	}
	return values[:min(len(values), 16)]
}

func (m *Manager) Active() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.prune(m.now())
}

func (m *Manager) Revision() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prune(m.now())
	return m.revision
}

func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.token, m.code, m.expires, m.attempts = "", "", time.Time{}, nil
	m.revision++
}

type qrRequest struct {
	Profile
	Token string `json:"token"`
}

type result struct {
	OK          bool   `json:"ok,omitempty"`
	DeviceID    string `json:"device_id"`
	DisplayName string `json:"display_name"`
	DeviceType  string `json:"device_type"`
}

type spakeInit struct {
	ClientID     string   `json:"client_id"`
	DisplayName  string   `json:"display_name"`
	DeviceType   string   `json:"device_type"`
	ListenPort   int      `json:"listen_port"`
	CandidateIPs []string `json:"candidate_ips"`
	Message      []byte   `json:"spake_msg_a"`
}

type spakeResponse struct {
	result
	SessionID string `json:"session_id"`
	Message   []byte `json:"spake_msg_b"`
	Confirm   []byte `json:"confirm_b"`
}

type spakeFinish struct {
	SessionID string `json:"session_id"`
	Confirm   []byte `json:"confirm_a"`
}

func validProfile(p Profile, expected string) bool {
	return p.DeviceID == expected && len(p.DisplayName) <= 255 && (p.DeviceType == "desktop" || p.DeviceType == "mobile") &&
		p.ListenPort > 0 && p.ListenPort <= 65535 && len(p.CandidateIPs) <= 32
}

func (m *Manager) localResult() result {
	p := m.profile()
	return result{OK: true, DeviceID: m.id.DeviceID, DisplayName: p.DisplayName, DeviceType: p.DeviceType}
}

func (m *Manager) persist(ctx context.Context, peer transport.PeerInfo, p Profile, ip string) (storage.Device, error) {
	now := m.now().UnixMilli()
	d := storage.Device{DeviceID: peer.DeviceID, PublicKeySPKI: peer.SPKI, DisplayName: p.DisplayName,
		DeviceType: p.DeviceType, LastKnownIP: ip, LastKnownPort: p.ListenPort, TrustLevel: storage.TrustTrusted,
		LastSeenAt: now, CreatedAt: now}
	if err := m.db.TrustDevice(ctx, d); err != nil {
		return storage.Device{}, err
	}
	if m.onPaired != nil {
		m.onPaired(d)
	}
	return d, nil
}

func readJSON(r *http.Request, dst any) bool {
	const maxBody = 16 * 1024
	b, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	return err == nil && len(b) <= maxBody && json.Unmarshal(b, dst) == nil
}

func (m *Manager) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	peer, err := transport.PeerFromRequest(r)
	if err != nil || peer.DeviceID == m.id.DeviceID || r.Method != http.MethodPost {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	var response any
	switch r.URL.Path {
	case requestPath:
		m.servePairRequest(w, r, peer, ip)
		return
	case "/v1/pair/qr":
		var req qrRequest
		if !readJSON(r, &req) || !validProfile(req.Profile, peer.DeviceID) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		ok := m.prune(m.now()) && m.token != "" && hmac.Equal([]byte(req.Token), []byte(m.token))
		if ok {
			m.token = ""
			m.revision++
		}
		m.mu.Unlock()
		if !ok {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, err = m.persist(r.Context(), peer, req.Profile, ip)
		response = m.localResult()
	case "/v1/pair/spake2/init":
		var req spakeInit
		if !readJSON(r, &req) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		p := Profile{req.ClientID, req.DisplayName, req.DeviceType, req.ListenPort, req.CandidateIPs}
		if !validProfile(p, peer.DeviceID) || len(req.Message) != 32 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		response, err = m.begin(peer, p, ip, req.Message)
	case "/v1/pair/spake2/finish":
		var req spakeFinish
		if !readJSON(r, &req) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		err = m.finish(r.Context(), peer, req)
		response = map[string]bool{"ok": true}
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		if errors.Is(err, ErrAuthentication) {
			w.WriteHeader(http.StatusForbidden)
		} else {
			w.WriteHeader(http.StatusInternalServerError)
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response)
}

func (m *Manager) begin(peer transport.PeerInfo, p Profile, ip string, message []byte) (spakeResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if !m.prune(now) || m.code == "" || m.issued >= maxAttempts {
		return spakeResponse{}, ErrAuthentication
	}
	sid := token128()
	spake := startSPAKE(m.code, false)
	a, b, err := spake.confirmations(message, peer.SPKI, m.id.TLSCertificate.Leaf.RawSubjectPublicKeyInfo, sid)
	if err != nil {
		return spakeResponse{}, ErrAuthentication
	}
	// ConfirmB gives the initiator one online guess even if it never sends Finish.
	m.issued++
	m.attempts[sid] = attempt{peer, p, ip, a, now.Add(attemptTTL)}
	res := m.localResult()
	res.OK = false
	return spakeResponse{res, sid, spake.message, b}, nil
}

func (m *Manager) finish(ctx context.Context, peer transport.PeerInfo, req spakeFinish) error {
	m.mu.Lock()
	now := m.now()
	m.prune(now)
	pending, exists := m.attempts[req.SessionID]
	if !exists || pending.peer.DeviceID != peer.DeviceID {
		m.mu.Unlock()
		return ErrAuthentication
	}
	delete(m.attempts, req.SessionID)
	ok := hmac.Equal(req.Confirm, pending.confirm)
	if ok {
		m.code, m.issued = "", 0
		clear(m.attempts)
		m.revision++
	} else {
		m.prune(now)
	}
	m.mu.Unlock()
	if !ok {
		return ErrAuthentication
	}
	_, err := m.persist(ctx, peer, pending.profile, pending.ip)
	return err
}

func validToken(s string) bool {
	b, err := base64.RawURLEncoding.Strict().DecodeString(s)
	return err == nil && len(s) == 22 && len(b) == 16
}

func parseQR(raw string) (transport.DialOptions, string, string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "localink" || u.Host != "pair" || u.Path != "" || u.User != nil || u.Fragment != "" {
		return transport.DialOptions{}, "", "", errors.New("invalid Localink QR URI")
	}
	q, err := url.ParseQuery(u.RawQuery)
	port, portErr := strconv.ParseUint(q.Get("port"), 10, 16)
	pin, token := q.Get("fp"), q.Get("token")
	b, pinErr := hex.DecodeString(pin)
	if err != nil || q.Get("v") != "1" || portErr != nil || port == 0 || pinErr != nil || len(b) != 32 || pin != strings.ToLower(pin) || !validToken(token) {
		return transport.DialOptions{}, "", "", errors.New("invalid Localink QR fields")
	}
	endpoint := transport.DialOptions{Port: int(port)}
	for _, item := range strings.Split(q.Get("ips"), ",") {
		ip, err := netip.ParseAddr(item)
		if err != nil || ip.IsUnspecified() || ip.IsMulticast() || len(endpoint.Candidates) >= 32 {
			return transport.DialOptions{}, "", "", errors.New("invalid Localink QR candidate IPs")
		}
		endpoint.Candidates = append(endpoint.Candidates, ip)
	}
	return endpoint, pin, token, nil
}
