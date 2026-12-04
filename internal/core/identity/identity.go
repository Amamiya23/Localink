package identity

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"math/big"
	"strings"
	"time"
)

type Identity struct {
	DeviceID       string
	TLSCertificate tls.Certificate
}

func Generate() (*Identity, error) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	spki, err := x509.MarshalPKIXPublicKey(public)
	if err != nil {
		return nil, err
	}
	var serial [16]byte
	if _, err := rand.Read(serial[:]); err != nil {
		return nil, err
	}
	serial[0] |= 0x80
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: new(big.Int).SetBytes(serial[:]),
		Subject:      pkix.Name{CommonName: "localink-" + deviceIDFromSPKI(spki)[:12]},
		NotBefore:    now.Add(-24 * time.Hour),
		NotAfter:     now.AddDate(20, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, public, private)
	if err != nil {
		return nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	return newIdentity(cert, private), nil
}

func newIdentity(cert *x509.Certificate, private ed25519.PrivateKey) *Identity {
	return &Identity{
		DeviceID: SPKIDeviceID(cert),
		TLSCertificate: tls.Certificate{
			Certificate: [][]byte{cert.Raw},
			PrivateKey:  private,
			Leaf:        cert,
		},
	}
}

func ShortFingerprint(deviceID string) string {
	if len(deviceID) < 16 {
		return ""
	}
	short := strings.ToUpper(deviceID[:16])
	return short[:4] + "-" + short[4:8] + "-" + short[8:12] + "-" + short[12:16]
}

func SPKIDeviceID(cert *x509.Certificate) string {
	return deviceIDFromSPKI(cert.RawSubjectPublicKeyInfo)
}

func SPKIDeviceIDFromDER(rawCert []byte) (string, []byte, error) {
	cert, err := x509.ParseCertificate(rawCert)
	if err != nil {
		return "", nil, err
	}
	return SPKIDeviceID(cert), cert.RawSubjectPublicKeyInfo, nil
}

func deviceIDFromSPKI(spki []byte) string {
	digest := sha256.Sum256(spki)
	return hex.EncodeToString(digest[:])
}
