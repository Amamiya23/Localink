package pairing

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptrace"
	"time"

	"localink/internal/core/protocol"
	"localink/internal/core/storage"
	"localink/internal/core/transport"
)

const rejectionCooldown = 15 * time.Second
const requestPath = "/v1/pair/request"

var (
	ErrPairBusy       = errors.New("PAIR_BUSY")
	ErrPairCooldown   = errors.New("PAIR_COOLDOWN")
	ErrPairRejected   = errors.New("pairing request rejected")
	ErrPairTimeout    = errors.New("pairing request timed out")
	ErrPairNotPending = errors.New("pairing request is no longer pending")
)

type IncomingRequest struct {
	RequestID   string
	DeviceID    string
	DisplayName string
	DeviceType  string
	SASCode     string
	ExpiresAt   time.Time
}

type pendingRequest struct {
	IncomingRequest
	decision  chan bool
	done      chan struct{}
	responded bool
	err       error // Published by closing done.
}

type pairRequest struct {
	RequestID string `json:"request_id"`
	Profile
}

type pairResponse struct {
	Accepted    bool   `json:"accepted"`
	Reason      string `json:"reason,omitempty"`
	DeviceID    string `json:"device_id,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	DeviceType  string `json:"device_type,omitempty"`
}

func pairSAS(a, b []byte, requestID string) string {
	if bytes.Compare(a, b) > 0 {
		a, b = b, a
	}
	h := sha256.New()
	h.Write([]byte("localink-pair-sas-v1"))
	h.Write(a)
	h.Write(b)
	h.Write([]byte(requestID))
	return fmt.Sprintf("%04d", binary.BigEndian.Uint32(h.Sum(nil))%10000)
}

func (m *Manager) PendingPairRequest() *IncomingRequest {
	m.incomingMu.Lock()
	defer m.incomingMu.Unlock()
	if m.incoming == nil {
		return nil
	}
	snapshot := m.incoming.IncomingRequest
	return &snapshot
}

func (m *Manager) RespondPairRequest(requestID string, accept bool) error {
	m.incomingMu.Lock()
	pending := m.incoming
	if pending == nil || pending.RequestID != requestID || pending.responded || !m.now().Before(pending.ExpiresAt) {
		m.incomingMu.Unlock()
		return ErrPairNotPending
	}
	pending.responded = true
	pending.decision <- accept
	m.incomingMu.Unlock()
	<-pending.done
	return pending.err
}

func (m *Manager) pairRequestChanged() {
	if m.onRequestChange != nil {
		m.onRequestChange()
	}
}

func (m *Manager) servePairRequest(w http.ResponseWriter, r *http.Request, peer transport.PeerInfo, ip string) {
	var req pairRequest
	if !readJSON(r, &req) || !protocol.IsUUIDv7(req.RequestID) || !validProfile(req.Profile, peer.DeviceID) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	pending, status, code := m.beginPairRequest(req, peer)
	if status != http.StatusOK {
		writePairJSON(w, status, map[string]string{"code": code})
		return
	}
	m.pairRequestChanged()
	res, err := m.waitForPairDecision(r.Context(), req.Profile, peer, ip, pending)
	m.incomingMu.Lock()
	if res.Reason == "rejected" {
		if m.rejectedUntil == nil {
			m.rejectedUntil = make(map[string]time.Time)
		}
		m.rejectedUntil[peer.DeviceID] = m.now().Add(rejectionCooldown)
	}
	m.incoming = nil
	pending.err = err
	close(pending.done)
	m.incomingMu.Unlock()
	m.pairRequestChanged()
	if r.Context().Err() != nil {
		return
	}
	if err != nil && !errors.Is(err, ErrPairTimeout) {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	writePairJSON(w, http.StatusOK, res)
}

func (m *Manager) beginPairRequest(req pairRequest, peer transport.PeerInfo) (*pendingRequest, int, string) {
	m.incomingMu.Lock()
	defer m.incomingMu.Unlock()
	if m.incoming != nil {
		return nil, http.StatusServiceUnavailable, ErrPairBusy.Error()
	}
	now := m.now()
	for id, expires := range m.rejectedUntil {
		if !now.Before(expires) {
			delete(m.rejectedUntil, id)
		}
	}
	if _, coolingDown := m.rejectedUntil[peer.DeviceID]; coolingDown {
		return nil, http.StatusTooManyRequests, ErrPairCooldown.Error()
	}
	m.incoming = &pendingRequest{
		IncomingRequest: IncomingRequest{
			RequestID: req.RequestID, DeviceID: peer.DeviceID, DisplayName: req.DisplayName, DeviceType: req.DeviceType,
			SASCode: pairSAS(m.id.TLSCertificate.Leaf.RawSubjectPublicKeyInfo, peer.SPKI, req.RequestID), ExpiresAt: now.Add(TTL),
		},
		decision: make(chan bool, 1), done: make(chan struct{}),
	}
	return m.incoming, http.StatusOK, ""
}

func (m *Manager) waitForPairDecision(ctx context.Context, profile Profile, peer transport.PeerInfo, ip string, pending *pendingRequest) (pairResponse, error) {
	timer := time.NewTimer(pending.ExpiresAt.Sub(m.now()))
	defer timer.Stop()
	var accept bool
	select {
	case <-ctx.Done():
		return pairResponse{}, ctx.Err()
	case <-timer.C:
		return pairResponse{Reason: "timeout"}, ErrPairTimeout
	case accept = <-pending.decision:
	}
	if err := ctx.Err(); err != nil {
		return pairResponse{}, err
	}
	if !accept {
		return pairResponse{Reason: "rejected"}, nil
	}
	if _, err := m.persist(ctx, peer, profile, ip); err != nil {
		return pairResponse{}, err
	}
	local := m.localResult()
	return pairResponse{Accepted: true, DeviceID: local.DeviceID, DisplayName: local.DisplayName, DeviceType: local.DeviceType}, nil
}

func writePairJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func (m *Manager) RequestPair(ctx context.Context, endpoint transport.DialOptions, onSAS func(string)) (storage.Device, error) {
	// The server owns the 60-second window. Allow time for dialing and delivery
	// of its timeout response.
	ctx, cancel := context.WithTimeout(ctx, TTL+10*time.Second)
	defer cancel()
	client, base := transport.HTTPClientWithResponseTimeout(m.id, "", endpoint, TTL+time.Second)
	defer client.CloseIdleConnections()
	requestID := protocol.NewUUIDv7()
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) {
		if conn, ok := info.Conn.(*tls.Conn); ok && onSAS != nil {
			certs := conn.ConnectionState().PeerCertificates
			if len(certs) > 0 {
				onSAS(pairSAS(m.id.TLSCertificate.Leaf.RawSubjectPublicKeyInfo, certs[0].RawSubjectPublicKeyInfo, requestID))
			}
		}
	}})
	var res pairResponse
	peer, ip, err := postPairing(ctx, client, base+requestPath, pairRequest{requestID, m.profile()}, &res)
	if err != nil {
		return storage.Device{}, err
	}
	if !res.Accepted {
		switch res.Reason {
		case "rejected":
			return storage.Device{}, ErrPairRejected
		case "timeout":
			return storage.Device{}, ErrPairTimeout
		default:
			return storage.Device{}, ErrAuthentication
		}
	}
	p := Profile{DeviceID: res.DeviceID, DisplayName: res.DisplayName, DeviceType: res.DeviceType, ListenPort: endpoint.Port}
	if !validProfile(p, peer.DeviceID) || peer.DeviceID == m.id.DeviceID {
		return storage.Device{}, ErrAuthentication
	}
	return m.persist(ctx, peer, p, ip)
}
