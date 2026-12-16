package netcode

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
)

// PublicKey names a peer. It is an X25519 public key and no secret. Who shows
// one holds its private key, but two keys need not mean two players: anyone can
// make more.
type PublicKey [keySize]byte

// String returns the key in hexadecimal.
func (k PublicKey) String() string { return hex.EncodeToString(k[:]) }

// parsePublic reads a public key as X25519 writes it. The curve functions also
// take numbers that are not reduced, which would give one key several names.
func parsePublic(b []byte) (*ecdh.PublicKey, error) {
	if len(b) == keySize && !canonical([keySize]byte(b)) {
		return nil, errors.New("public key is not in its canonical form")
	}
	return ecdh.X25519().NewPublicKey(b)
}

// canonical reports whether the little-endian number k is below 2^255-19.
func canonical(k [keySize]byte) bool {
	if k[31] != 0x7f {
		return k[31] < 0x7f
	}
	for _, b := range k[1:31] {
		if b != 0xff {
			return true
		}
	}
	return k[0] < 0xed
}

func (k PublicKey) less(other PublicKey) bool { return bytes.Compare(k[:], other[:]) < 0 }

// PrivateKey proves a peer's identity. Every way of printing it through fmt
// hides the key.
type PrivateKey struct{ get func() *ecdh.PrivateKey }

// fmt cannot call the methods of a value in an unexported field of another
// package. It prints what is inside, and for some verbs follows pointers too.
// Of a function it shows no more than the address, so the keys are in one.

func wrapKey(k *ecdh.PrivateKey) PrivateKey {
	return PrivateKey{func() *ecdh.PrivateKey { return k }}
}

func (k PrivateKey) ecdh() *ecdh.PrivateKey {
	if k.get == nil {
		return nil
	}
	return k.get()
}

// GenerateKey returns a new random identity.
func GenerateKey() PrivateKey {
	k, err := NewPrivateKey(randomKey(rand.Reader))
	if err != nil {
		panic(err) // any 32 bytes are an X25519 key
	}
	return k
}

// NewPrivateKey restores an identity from the 32 bytes Bytes returned.
func NewPrivateKey(b []byte) (PrivateKey, error) {
	k, err := ecdh.X25519().NewPrivateKey(b)
	if err != nil {
		return PrivateKey{}, fmt.Errorf("netcode: private key: want %d bytes, got %d", keySize, len(b))
	}
	return wrapKey(k), nil
}

// Bytes returns the secret key for storage.
func (k PrivateKey) Bytes() []byte {
	if k.get == nil {
		return nil
	}
	return k.get().Bytes()
}

// Public returns the identity others know the peer by.
func (k PrivateKey) Public() PublicKey {
	if k.get == nil {
		return PublicKey{}
	}
	return PublicKey(k.get().PublicKey().Bytes())
}

// String does not show the key.
func (k PrivateKey) String() string { return "netcode.PrivateKey(hidden)" }

// Format does not show the key, whatever the verb.
func (k PrivateKey) Format(s fmt.State, _ rune) { io.WriteString(s, k.String()) }

// Secret is a key shared by everyone who may join, such as the one in an
// invitation. It must be random: a password is not a Secret. The zero
// Secret means none. Every way of printing it through fmt hides it.
type Secret struct{ get func() [keySize]byte }

func wrapSecret(b [keySize]byte) Secret {
	return Secret{func() [keySize]byte { return b }}
}

// GenerateSecret returns a new random secret.
func GenerateSecret() Secret { return wrapSecret([keySize]byte(randomKey(rand.Reader))) }

// NewSecret restores a secret from the 32 bytes Bytes returned.
func NewSecret(b []byte) (Secret, error) {
	if len(b) != keySize {
		return Secret{}, fmt.Errorf("netcode: secret: want %d bytes, got %d", keySize, len(b))
	}
	return wrapSecret([keySize]byte(b)), nil
}

func (s Secret) key() (k [keySize]byte) {
	if s.get != nil {
		k = s.get()
	}
	return k
}

// Bytes returns the secret for storage.
func (s Secret) Bytes() []byte {
	k := s.key()
	return k[:]
}

// Equal compares two secrets in constant time.
func (s Secret) Equal(other Secret) bool {
	a, b := s.key(), other.key()
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}

// String does not show the secret.
func (s Secret) String() string { return "netcode.Secret(hidden)" }

// Format does not show the secret, whatever the verb.
func (s Secret) Format(f fmt.State, _ rune) { io.WriteString(f, s.String()) }

// randomKey reads 32 bytes. Only tests pass anything but rand.Reader.
func randomKey(r io.Reader) []byte {
	b := make([]byte, keySize)
	if _, err := io.ReadFull(r, b); err != nil {
		panic(errors.Join(errors.New("netcode: no randomness"), err))
	}
	return b
}
