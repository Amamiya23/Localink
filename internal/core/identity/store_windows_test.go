package identity

import (
	"bytes"
	"crypto/rand"
	"testing"

	"github.com/egoist/mygo"
)

func TestWindowsCredentialManager(t *testing.T) {
	store := MyGoSecretStore{}
	key := "localink.test.poc2." + rand.Text()
	t.Cleanup(func() {
		if err := store.Delete(key); err != nil {
			t.Errorf("delete test credential: %v", err)
		}
	})
	id, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	value, err := encodeIdentity(id)
	if err != nil || len(value) > mygo.MaxSecretSize {
		t.Fatalf("encode credential (%d bytes): %v", len(value), err)
	}
	if err := store.Set(key, value); err != nil {
		t.Fatal(err)
	}
	got, exists, err := store.Get(key)
	if err != nil || !exists || !bytes.Equal(got, value) {
		t.Fatalf("read credential: exists=%v, error=%v", exists, err)
	}
	loaded, err := decodeIdentity(got)
	if err != nil || loaded.DeviceID != id.DeviceID {
		t.Fatalf("decode credential: %v", err)
	}
	if err := store.Delete(key); err != nil {
		t.Fatal(err)
	}
	if _, exists, err := store.Get(key); err != nil || exists {
		t.Fatalf("read deleted credential: exists=%v, error=%v", exists, err)
	}
	t.Logf("Windows Credential Manager round-tripped the %d-byte identity", len(value))
}
