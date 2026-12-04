package identity

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"sync"

	"github.com/egoist/mygo"
)

const IdentitySecretKey = "localink.identity.v1"

type SecretStore interface {
	Get(key string) ([]byte, bool, error)
	Set(key string, value []byte) error
	Delete(key string) error
}

type MyGoSecretStore struct{}

func (MyGoSecretStore) Get(key string) ([]byte, bool, error) {
	value, err := mygo.Secrets.Get(key)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return nil, false, nil
	}
	return value, err == nil, err
}

func (MyGoSecretStore) Set(key string, value []byte) error {
	return mygo.Secrets.Set(key, value)
}

func (MyGoSecretStore) Delete(key string) error {
	return mygo.Secrets.Delete(key)
}

// MemorySecretStore copies values on both reads and writes. Its zero value is usable.
type MemorySecretStore struct {
	mu     sync.RWMutex
	values map[string][]byte
}

func (s *MemorySecretStore) Get(key string) ([]byte, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	value, ok := s.values[key]
	return bytes.Clone(value), ok, nil
}

func (s *MemorySecretStore) Set(key string, value []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.values == nil {
		s.values = make(map[string][]byte)
	}
	s.values[key] = bytes.Clone(value)
	return nil
}

func (s *MemorySecretStore) Delete(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.values, key)
	return nil
}

// Serialize first-run creation in this process. Individual Secrets calls are
// thread-safe, but a Get followed by Set is not an atomic store operation.
var loadIdentityMu sync.Mutex

func LoadOrCreate(store SecretStore) (*Identity, error) {
	loadIdentityMu.Lock()
	defer loadIdentityMu.Unlock()
	value, exists, err := store.Get(IdentitySecretKey)
	if err != nil {
		return nil, fmt.Errorf("read device identity: %w", err)
	}
	if exists {
		id, err := decodeIdentity(value)
		if err != nil {
			return nil, fmt.Errorf("load device identity: %w", err)
		}
		return id, nil
	}
	id, err := Generate()
	if err != nil {
		return nil, fmt.Errorf("generate device identity: %w", err)
	}
	value, err = encodeIdentity(id)
	if err != nil {
		return nil, fmt.Errorf("encode device identity: %w", err)
	}
	if err := store.Set(IdentitySecretKey, value); err != nil {
		return nil, fmt.Errorf("save device identity: %w", err)
	}
	return id, nil
}

func encodeIdentity(id *Identity) ([]byte, error) {
	key, err := x509.MarshalPKCS8PrivateKey(id.TLSCertificate.PrivateKey)
	if err != nil {
		return nil, err
	}
	var value bytes.Buffer
	if err := pem.Encode(&value, &pem.Block{Type: "PRIVATE KEY", Bytes: key}); err != nil {
		return nil, err
	}
	if err := pem.Encode(&value, &pem.Block{Type: "CERTIFICATE", Bytes: id.TLSCertificate.Leaf.Raw}); err != nil {
		return nil, err
	}
	return value.Bytes(), nil
}

func decodeIdentity(value []byte) (*Identity, error) {
	keyBlock, rest := pem.Decode(value)
	certBlock, trailing := pem.Decode(rest)
	if keyBlock == nil || keyBlock.Type != "PRIVATE KEY" || certBlock == nil || certBlock.Type != "CERTIFICATE" || len(bytes.TrimSpace(trailing)) != 0 {
		return nil, errors.New("expected a PKCS#8 private key and an X.509 certificate in PEM")
	}
	key, err := x509.ParsePKCS8PrivateKey(keyBlock.Bytes)
	if err != nil {
		return nil, err
	}
	private, ok := key.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("expected an Ed25519 private key")
	}
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return nil, err
	}
	spki, err := x509.MarshalPKIXPublicKey(private.Public())
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(cert.RawSubjectPublicKeyInfo, spki) {
		return nil, errors.New("certificate SPKI does not match the private key")
	}
	if err := cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature); err != nil {
		return nil, fmt.Errorf("invalid self-signature: %w", err)
	}
	return newIdentity(cert, private), nil
}
