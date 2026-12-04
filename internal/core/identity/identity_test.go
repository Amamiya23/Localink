package identity

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"strings"
	"testing"
	"time"
)

func TestIdentityCertificate(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	id, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	cert := id.TLSCertificate.Leaf
	_, ed25519Key := cert.PublicKey.(ed25519.PublicKey)
	if !ed25519Key || cert.SerialNumber.Sign() != 1 || cert.SerialNumber.BitLen() != 128 {
		t.Fatalf("unexpected key or serial: %T, %v", cert.PublicKey, cert.SerialNumber)
	}
	start := cert.NotBefore.Add(24 * time.Hour)
	if start.Before(now) || start.After(time.Now()) || !cert.NotAfter.Equal(start.AddDate(20, 0, 0)) {
		t.Fatalf("unexpected validity period: %s to %s", cert.NotBefore, cert.NotAfter)
	}
	if len(cert.IPAddresses) != 0 || len(cert.DNSNames) != 0 || cert.KeyUsage != x509.KeyUsageDigitalSignature ||
		len(cert.ExtKeyUsage) != 2 || cert.ExtKeyUsage[0] != x509.ExtKeyUsageServerAuth || cert.ExtKeyUsage[1] != x509.ExtKeyUsageClientAuth {
		t.Fatalf("unexpected SAN or usage: IP %v, DNS %v, KU %v, EKU %v", cert.IPAddresses, cert.DNSNames, cert.KeyUsage, cert.ExtKeyUsage)
	}
	if err := cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	if id.DeviceID != hex.EncodeToString(sum[:]) || cert.Subject.CommonName != "localink-"+id.DeviceID[:12] {
		t.Fatal("device ID or certificate CN does not match SPKI")
	}
	gotID, spki, err := SPKIDeviceIDFromDER(cert.Raw)
	if err != nil || gotID != id.DeviceID || !bytes.Equal(spki, cert.RawSubjectPublicKeyInfo) {
		t.Fatalf("SPKI from DER: %s, %v", gotID, err)
	}
	if got := ShortFingerprint("a1b2c3d4e5f67890abcdef"); got != "A1B2-C3D4-E5F6-7890" {
		t.Fatalf("short fingerprint = %q", got)
	}
	if _, _, err := SPKIDeviceIDFromDER([]byte("invalid")); err == nil {
		t.Fatal("accepted invalid DER")
	}
}

func TestIdentityLoadOrCreate(t *testing.T) {
	var store MemorySecretStore
	first, err := LoadOrCreate(&store)
	if err != nil {
		t.Fatal(err)
	}
	second, err := LoadOrCreate(&store)
	if err != nil || second.DeviceID != first.DeviceID || !bytes.Equal(second.TLSCertificate.Leaf.Raw, first.TLSCertificate.Leaf.Raw) {
		t.Fatalf("load persisted identity: %v", err)
	}
	value, _, err := store.Get(IdentitySecretKey)
	if err != nil {
		t.Fatal(err)
	}
	_, originalCertificate := pem.Decode(value)
	other, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	otherValue, err := encodeIdentity(other)
	if err != nil {
		t.Fatal(err)
	}
	otherKey, _ := pem.Decode(otherValue)
	mismatched := append(pem.EncodeToMemory(otherKey), originalCertificate...)
	if err := store.Set(IdentitySecretKey, mismatched); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreate(&store); err == nil || !strings.Contains(err.Error(), "SPKI does not match") {
		t.Fatalf("mismatched private key and certificate: %v", err)
	}
	mismatched[0] = 'x'
	saved, _, err := store.Get(IdentitySecretKey)
	if err != nil || saved[0] == 'x' {
		t.Fatalf("store overwrote or aliased the existing identity: %v", err)
	}
}
