package pairing

import (
	"bytes"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"slices"

	"filippo.io/edwards25519"
)

var (
	maskA = fixedPoint("d048032c6ea0b6d697ddc2e86bda85a33adac920f1bf18e1b0c6d166a5cecdaf")
	maskB = fixedPoint("d3bfb518f44f3430f29d0c92af503865a1ed3281dc69b35dd868ba85f886c4ab")
)

func fixedPoint(encoded string) *edwards25519.Point {
	b, _ := hex.DecodeString(encoded)
	p, err := new(edwards25519.Point).SetBytes(b)
	if err != nil {
		panic(err)
	}
	return p
}

type spake struct {
	client    bool
	password  *edwards25519.Scalar
	ephemeral *edwards25519.Scalar
	message   []byte
}

func startSPAKE(code string, client bool) *spake {
	h := sha512.Sum512([]byte("Localink SPAKE2 v1\x00" + code))
	w, _ := edwards25519.NewScalar().SetUniformBytes(h[:])
	var b [32]byte
	var x *edwards25519.Scalar
	for x == nil {
		rand.Read(b[:])
		b[31] &= 0x1f
		x, _ = edwards25519.NewScalar().SetCanonicalBytes(b[:])
		if x != nil && x.Equal(edwards25519.NewScalar()) == 1 {
			x = nil
		}
	}
	mask := maskB
	if client {
		mask = maskA
	}
	p := new(edwards25519.Point).ScalarBaseMult(x)
	p.Add(p, new(edwards25519.Point).ScalarMult(w, mask))
	return &spake{client, w, x, p.Bytes()}
}

// confirmations implements the RFC 9382 transcript and key schedule. The
// application binds the TLS public keys and its session ID as associated data.
func (s *spake) confirmations(other, clientSPKI, serverSPKI []byte, session string) ([]byte, []byte, error) {
	point, err := new(edwards25519.Point).SetBytes(other)
	if err != nil || !bytes.Equal(point.Bytes(), other) {
		return nil, nil, errors.New("invalid SPAKE2 point")
	}
	if new(edwards25519.Point).MultByCofactor(point).Equal(edwards25519.NewIdentityPoint()) == 1 {
		return nil, nil, errors.New("invalid SPAKE2 point order")
	}
	a, b, mask := other, s.message, maskA
	if s.client {
		a, b, mask = s.message, other, maskB
	}
	point.Subtract(point, new(edwards25519.Point).ScalarMult(s.password, mask))
	point.MultByCofactor(point)
	if point.Equal(edwards25519.NewIdentityPoint()) == 1 {
		return nil, nil, errors.New("invalid SPAKE2 shared point")
	}
	shared := point.ScalarMult(s.ephemeral, point).Bytes()
	w := s.password.Bytes()
	slices.Reverse(w) // The transcript encodes the password scalar big-endian.
	var transcript []byte
	for _, field := range [][]byte{clientSPKI, serverSPKI, a, b, shared, w} {
		transcript = binary.LittleEndian.AppendUint64(transcript, uint64(len(field)))
		transcript = append(transcript, field...)
	}
	if bytes.Compare(clientSPKI, serverSPKI) > 0 {
		clientSPKI, serverSPKI = serverSPKI, clientSPKI
	}
	info := append([]byte("ConfirmationKeys"), clientSPKI...)
	info = append(info, serverSPKI...)
	info = append(info, session...)
	h := sha256.Sum256(transcript)
	keys, err := hkdf.Key(sha256.New, h[16:], nil, string(info), 32)
	if err != nil {
		return nil, nil, err
	}
	confirm := func(key []byte) []byte {
		mac := hmac.New(sha256.New, key)
		mac.Write(transcript)
		return mac.Sum(nil)
	}
	return confirm(keys[:16]), confirm(keys[16:]), nil
}
