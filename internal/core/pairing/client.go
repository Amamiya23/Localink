package pairing

import (
	"bytes"
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"time"

	"localink/internal/core/identity"
	"localink/internal/core/storage"
	"localink/internal/core/transport"
)

func (m *Manager) PairByQR(ctx context.Context, uri string) (storage.Device, error) {
	endpoint, pin, token, err := parseQR(uri)
	if err != nil || pin == m.id.DeviceID {
		return storage.Device{}, errors.Join(err, errors.New("invalid QR pairing target"))
	}
	client, base := transport.HTTPClient(m.id, pin, endpoint)
	defer client.CloseIdleConnections()
	var res result
	peer, ip, err := post(ctx, client, base+"/v1/pair/qr", qrRequest{m.profile(), token}, &res)
	if err != nil {
		return storage.Device{}, err
	}
	p := Profile{DeviceID: res.DeviceID, DisplayName: res.DisplayName, DeviceType: res.DeviceType, ListenPort: endpoint.Port}
	if !res.OK || !validProfile(p, peer.DeviceID) {
		return storage.Device{}, ErrAuthentication
	}
	return m.persist(ctx, peer, p, ip)
}

func (m *Manager) PairByShortCode(ctx context.Context, addr netip.AddrPort, code string) (storage.Device, error) {
	if !addr.IsValid() || addr.Port() == 0 {
		return storage.Device{}, errors.New("invalid short-code pairing target")
	}
	return m.PairByCode(ctx, transport.DialOptions{Port: int(addr.Port()), LastKnownIP: addr.Addr()}, code)
}

func (m *Manager) PairByCode(ctx context.Context, endpoint transport.DialOptions, code string) (storage.Device, error) {
	if !IsCode(code) {
		return storage.Device{}, errors.New("invalid four-digit pairing code")
	}
	client, base := transport.HTTPClient(m.id, "", endpoint)
	defer client.CloseIdleConnections()
	p := m.profile()
	spake := startSPAKE(code, true)
	req := spakeInit{p.DeviceID, p.DisplayName, p.DeviceType, p.ListenPort, p.CandidateIPs, spake.message}
	var res spakeResponse
	peer, ip, err := post(ctx, client, base+"/v1/pair/spake2/init", req, &res)
	if err != nil {
		return storage.Device{}, err
	}
	p = Profile{DeviceID: res.DeviceID, DisplayName: res.DisplayName, DeviceType: res.DeviceType, ListenPort: endpoint.Port}
	if !validProfile(p, peer.DeviceID) || peer.DeviceID == m.id.DeviceID || !validToken(res.SessionID) {
		return storage.Device{}, ErrAuthentication
	}
	a, b, err := spake.confirmations(res.Message, m.id.TLSCertificate.Leaf.RawSubjectPublicKeyInfo, peer.SPKI, res.SessionID)
	if err != nil {
		return storage.Device{}, ErrAuthentication
	}
	// The second TLS connection is pinned to the authenticated transcript.
	finishClient, finishBase := transport.HTTPClient(m.id, peer.DeviceID, endpoint)
	defer finishClient.CloseIdleConnections()
	if !hmac.Equal(b, res.Confirm) {
		// Report a failed attempt without disclosing a confirmation for the guessed password.
		_, _, _ = post(ctx, finishClient, finishBase+"/v1/pair/spake2/finish", spakeFinish{res.SessionID, make([]byte, 32)}, new(result))
		return storage.Device{}, ErrAuthentication
	}
	var acknowledged result
	_, _, err = post(ctx, finishClient, finishBase+"/v1/pair/spake2/finish", spakeFinish{res.SessionID, a}, &acknowledged)
	if err != nil {
		return storage.Device{}, err
	}
	if !acknowledged.OK {
		return storage.Device{}, ErrAuthentication
	}
	return m.persist(ctx, peer, p, ip)
}

func post(ctx context.Context, client *http.Client, address string, payload, dst any) (transport.PeerInfo, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return postPairing(ctx, client, address, payload, dst)
}

func postPairing(ctx context.Context, client *http.Client, address string, payload, dst any) (transport.PeerInfo, string, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return transport.PeerInfo{}, "", err
	}
	var ip string
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) {
		ip, _, _ = net.SplitHostPort(info.Conn.RemoteAddr().String())
	}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return transport.PeerInfo{}, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return transport.PeerInfo{}, "", err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusForbidden {
		return transport.PeerInfo{}, "", ErrAuthentication
	}
	if res.StatusCode == http.StatusServiceUnavailable || res.StatusCode == http.StatusTooManyRequests {
		var rejection struct {
			Code string `json:"code"`
		}
		if json.NewDecoder(io.LimitReader(res.Body, 16*1024)).Decode(&rejection) == nil {
			switch {
			case res.StatusCode == http.StatusServiceUnavailable && rejection.Code == ErrPairBusy.Error():
				return transport.PeerInfo{}, "", ErrPairBusy
			case res.StatusCode == http.StatusTooManyRequests && rejection.Code == ErrPairCooldown.Error():
				return transport.PeerInfo{}, "", ErrPairCooldown
			}
		}
	}
	if res.StatusCode != http.StatusOK || res.TLS == nil || len(res.TLS.PeerCertificates) == 0 {
		return transport.PeerInfo{}, "", fmt.Errorf("pairing request returned HTTP %d", res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 16*1024)).Decode(dst); err != nil {
		return transport.PeerInfo{}, "", err
	}
	cert := res.TLS.PeerCertificates[0]
	return transport.PeerInfo{DeviceID: identity.SPKIDeviceID(cert), SPKI: cert.RawSubjectPublicKeyInfo}, ip, nil
}
