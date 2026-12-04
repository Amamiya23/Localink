package transport

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"

	"localink/internal/core/identity"
)

var (
	ErrPeerIDMismatch = errors.New("peer SPKI pin mismatch")
	ErrNoPeerCert     = errors.New("peer certificate required")
)

type PeerInfo struct {
	DeviceID string
	SPKI     []byte
}

func NewServerTLSConfig(id *identity.Identity) *tls.Config {
	return &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{id.TLSCertificate},
		ClientAuth:   tls.RequireAnyClientCert,
		NextProtos:   []string{"http/1.1"},
	}
}

// NewClientTLSConfig uses a pinned identity for paired devices and QR pairing.
// Short-code pairing passes an empty pin and binds the captured SPKI in SPAKE2.
// The callback may run concurrently when the configuration is used for racing dials.
func NewClientTLSConfig(id *identity.Identity, expectedPeerID string, onPeerSPKI func(deviceID string, spki []byte)) *tls.Config {
	return &tls.Config{
		MinVersion:             tls.VersionTLS13,
		Certificates:           []tls.Certificate{id.TLSCertificate},
		InsecureSkipVerify:     true, // VerifyPeerCertificate authenticates by SPKI instead of hostname and CA.
		SessionTicketsDisabled: true, // The pin callback must run on every handshake.
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return ErrNoPeerCert
			}
			deviceID, spki, err := identity.SPKIDeviceIDFromDER(rawCerts[0])
			if err != nil {
				return fmt.Errorf("parse peer certificate: %w", err)
			}
			if expectedPeerID != "" && deviceID != expectedPeerID {
				return fmt.Errorf("%w: expected %s, got %s", ErrPeerIDMismatch, expectedPeerID, deviceID)
			}
			if onPeerSPKI != nil {
				onPeerSPKI(deviceID, bytes.Clone(spki))
			}
			return nil
		},
	}
}

func PeerFromRequest(r *http.Request) (PeerInfo, error) {
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		return PeerInfo{}, ErrNoPeerCert
	}
	cert := r.TLS.PeerCertificates[0]
	return PeerInfo{DeviceID: identity.SPKIDeviceID(cert), SPKI: bytes.Clone(cert.RawSubjectPublicKeyInfo)}, nil
}
