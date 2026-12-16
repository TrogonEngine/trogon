package netcode

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/binary"
	"errors"
)

// This file is the Noise Protocol Framework, revision 34, cut down to one
// handshake: Noise_IKpsk1_25519_AESGCM_SHA256. Function names follow the
// specification. noise_test.go checks it against a published vector.

// noiseName is exactly 32 bytes, so it is the initial hash as it stands.
const noiseName = "Noise_IKpsk1_25519_AESGCM_SHA256"

const (
	keySize = 32
	tagSize = 16

	// noisePayload is the payload of both handshake messages: the index by
	// which the sender wants the session's packets addressed.
	noisePayload = 4
	// e, encrypted s, encrypted payload.
	initiationNoiseSize = keySize + keySize + tagSize + noisePayload + tagSize
	// e, encrypted payload.
	responseNoiseSize = keySize + noisePayload + tagSize
)

var (
	errHandshakeAuth = errors.New("netcode: handshake message does not authenticate")
	errRefused       = errors.New("netcode: identity refused")
)

// newAEAD returns AES-256-GCM under key.
func newAEAD(key *[keySize]byte) cipher.AEAD {
	block, err := aes.NewCipher(key[:])
	if err != nil {
		panic(err) // the key size is fixed
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		panic(err) // AES has the block size GCM wants
	}
	return aead
}

// putNonce writes the Noise AESGCM nonce: 32 zero bits, then n big-endian.
func putNonce(dst *[12]byte, n uint64) {
	binary.BigEndian.PutUint64(dst[4:], n)
}

// handshake is the symmetric state plus the keys one side holds. It is a
// value: work on a copy and a message that fails leaves the original as it
// was.
type handshake struct {
	ck, h, k [keySize]byte
	n        uint64

	s, e   *ecdh.PrivateKey
	rs, re *ecdh.PublicKey
}

func (hs *handshake) initialize(prologue []byte, responder *ecdh.PublicKey) {
	copy(hs.h[:], noiseName)
	hs.ck = hs.h
	hs.mixHash(prologue)
	hs.mixHash(responder.Bytes())
}

func (hs *handshake) mixHash(data []byte) {
	d := sha256.New()
	d.Write(hs.h[:])
	d.Write(data)
	d.Sum(hs.h[:0])
}

// kdf is the Noise HKDF: RFC 5869 with the chaining key as salt and no info.
func (hs *handshake) kdf(ikm []byte, n int) []byte {
	out, err := hkdf.Key(sha256.New, ikm, hs.ck[:], "", n*keySize)
	if err != nil {
		panic(err) // n is 2 or 3, far below the limit
	}
	return out
}

func (hs *handshake) mixKey(ikm []byte) {
	out := hs.kdf(ikm, 2)
	copy(hs.ck[:], out)
	copy(hs.k[:], out[keySize:])
	hs.n = 0
}

func (hs *handshake) mixKeyAndHash(ikm []byte) {
	out := hs.kdf(ikm, 3)
	copy(hs.ck[:], out)
	hs.mixHash(out[keySize : 2*keySize])
	copy(hs.k[:], out[2*keySize:])
	hs.n = 0
}

// mixDH mixes one Diffie-Hellman result. ECDH refuses the all-zero result
// of a low-order public key.
func (hs *handshake) mixDH(priv *ecdh.PrivateKey, pub *ecdh.PublicKey) error {
	shared, err := priv.ECDH(pub)
	if err != nil {
		return errHandshakeAuth
	}
	hs.mixKey(shared)
	return nil
}

// mixEphemeral is the "e" token of a handshake with a pre-shared key.
func (hs *handshake) mixEphemeral(pub []byte) {
	hs.mixHash(pub)
	hs.mixKey(pub)
}

func (hs *handshake) encryptAndHash(dst, plain []byte) []byte {
	var nonce [12]byte
	putNonce(&nonce, hs.n)
	hs.n++
	start := len(dst)
	dst = newAEAD(&hs.k).Seal(dst, nonce[:], plain, hs.h[:])
	hs.mixHash(dst[start:])
	return dst
}

func (hs *handshake) decryptAndHash(sealed []byte) ([]byte, error) {
	var nonce [12]byte
	putNonce(&nonce, hs.n)
	hs.n++
	plain, err := newAEAD(&hs.k).Open(nil, nonce[:], sealed, hs.h[:])
	if err != nil {
		return nil, errHandshakeAuth
	}
	hs.mixHash(sealed)
	return plain, nil
}

// split returns the two transport keys: the initiator's sending key first.
func (hs *handshake) split() (i2r, r2i [keySize]byte) {
	out := hs.kdf(nil, 2)
	copy(i2r[:], out)
	copy(r2i[:], out[keySize:])
	return i2r, r2i
}

// writeInitiation writes the first message: e, es, s, ss, psk.
func writeInitiation(prologue []byte, s, e *ecdh.PrivateKey, rs *ecdh.PublicKey, psk *[keySize]byte, payload []byte) (handshake, []byte, error) {
	hs := handshake{s: s, e: e, rs: rs}
	hs.initialize(prologue, rs)
	pub := e.PublicKey().Bytes()
	msg := append(make([]byte, 0, initiationNoiseSize), pub...)
	hs.mixEphemeral(pub)
	if err := hs.mixDH(e, rs); err != nil {
		return handshake{}, nil, err
	}
	msg = hs.encryptAndHash(msg, s.PublicKey().Bytes())
	if err := hs.mixDH(s, rs); err != nil {
		return handshake{}, nil, err
	}
	hs.mixKeyAndHash(psk[:])
	return hs, hs.encryptAndHash(msg, payload), nil
}

// readInitiation checks the first message. It asks allow about the
// initiator's identity as soon as it is known. An identity that is allowed
// is still unproven until readInitiation returns without an error.
func readInitiation(prologue []byte, s *ecdh.PrivateKey, psk *[keySize]byte, msg []byte, allow func(PublicKey) bool) (handshake, []byte, error) {
	const sealedKey = keySize + tagSize
	if len(msg) < keySize+sealedKey+tagSize {
		return handshake{}, nil, errHandshakeAuth
	}
	hs := handshake{s: s}
	hs.initialize(prologue, s.PublicKey())
	var err error
	if hs.re, err = parsePublic(msg[:keySize]); err != nil {
		return handshake{}, nil, errHandshakeAuth
	}
	hs.mixEphemeral(msg[:keySize])
	if err := hs.mixDH(s, hs.re); err != nil {
		return handshake{}, nil, err
	}
	static, err := hs.decryptAndHash(msg[keySize : keySize+sealedKey])
	if err != nil {
		return handshake{}, nil, err
	}
	if hs.rs, err = parsePublic(static); err != nil {
		return handshake{}, nil, errHandshakeAuth
	}
	if !allow(PublicKey(static)) {
		return handshake{}, nil, errRefused
	}
	if err := hs.mixDH(s, hs.rs); err != nil {
		return handshake{}, nil, err
	}
	hs.mixKeyAndHash(psk[:])
	payload, err := hs.decryptAndHash(msg[keySize+sealedKey:])
	if err != nil {
		return handshake{}, nil, err
	}
	return hs, payload, nil
}

// writeResponse writes the second message: e, ee, se.
func (hs *handshake) writeResponse(e *ecdh.PrivateKey, payload []byte) ([]byte, error) {
	hs.e = e
	pub := e.PublicKey().Bytes()
	msg := append(make([]byte, 0, responseNoiseSize), pub...)
	hs.mixEphemeral(pub)
	if err := hs.mixDH(e, hs.re); err != nil {
		return nil, err
	}
	if err := hs.mixDH(e, hs.rs); err != nil {
		return nil, err
	}
	return hs.encryptAndHash(msg, payload), nil
}

// readResponse checks the second message.
func (hs *handshake) readResponse(msg []byte) ([]byte, error) {
	if len(msg) < keySize+tagSize {
		return nil, errHandshakeAuth
	}
	var err error
	if hs.re, err = parsePublic(msg[:keySize]); err != nil {
		return nil, errHandshakeAuth
	}
	hs.mixEphemeral(msg[:keySize])
	if err := hs.mixDH(hs.e, hs.re); err != nil {
		return nil, err
	}
	if err := hs.mixDH(hs.s, hs.re); err != nil {
		return nil, err
	}
	return hs.decryptAndHash(msg[keySize:])
}

// rekey is the Noise REKEY function: a one-way step to the next key.
func rekey(key *[keySize]byte) (next [keySize]byte) {
	var nonce [12]byte
	putNonce(&nonce, 1<<64-1)
	var zeros [keySize]byte
	copy(next[:], newAEAD(key).Seal(nil, nonce[:], zeros[:], nil))
	return next
}

// PacketsPerKey is how many packets one key encrypts before both sides step
// to the next one. It is a factor of eight below the 2^23 packets RFC 9001
// allows for AES-GCM.
const PacketsPerKey = 1 << 20

// maxCounter ends a session long before a packet counter could wrap.
const maxCounter = 1 << 62

// sealer encrypts the packets of one direction. The nonce is the packet
// counter, and the key is the counter's epoch, counter/every.
type sealer struct {
	aead  cipher.AEAD
	next  [keySize]byte
	epoch uint64
	every uint64
	nonce [12]byte
}

func newSealer(key [keySize]byte) sealer {
	return sealer{aead: newAEAD(&key), next: rekey(&key), every: PacketsPerKey}
}

// seal appends the encrypted packet to dst. Counters must increase from one
// call to the next.
func (s *sealer) seal(dst []byte, counter uint64, plain, header []byte) []byte {
	for s.epoch < counter/s.every {
		s.aead = newAEAD(&s.next)
		s.next = rekey(&s.next)
		s.epoch++
	}
	putNonce(&s.nonce, counter)
	return s.aead.Seal(dst, s.nonce[:], plain, header)
}

// opener decrypts the packets of one direction. It keeps the key before the
// current one for late packets and the one after it for the step.
type opener struct {
	prev, cur, next cipher.AEAD
	nextKey         [keySize]byte
	epoch           uint64
	every           uint64
	nonce           [12]byte
}

func newOpener(key [keySize]byte) opener {
	o := opener{cur: newAEAD(&key), nextKey: rekey(&key), every: PacketsPerKey}
	o.next = newAEAD(&o.nextKey)
	return o
}

// open appends the decrypted packet to dst. ok is false when the packet
// does not authenticate or its key is out of reach; then nothing changed.
func (o *opener) open(dst []byte, counter uint64, sealed, header []byte) (plain []byte, ok bool) {
	var aead cipher.AEAD
	epoch := counter / o.every
	switch {
	case epoch == o.epoch:
		aead = o.cur
	case epoch == o.epoch+1:
		aead = o.next
	case epoch+1 == o.epoch:
		aead = o.prev
	default:
		return nil, false
	}
	putNonce(&o.nonce, counter)
	plain, err := aead.Open(dst, o.nonce[:], sealed, header)
	if err != nil {
		return nil, false
	}
	if epoch > o.epoch {
		o.prev, o.cur = o.cur, o.next
		o.nextKey = rekey(&o.nextKey)
		o.next = newAEAD(&o.nextKey)
		o.epoch = epoch
	}
	return plain, true
}

// ReplayWindow is how many packets behind the newest one a late packet may
// be and still count. At full bulk speed it is about half a second.
const ReplayWindow = 1024

// replayWindow remembers which counters have arrived: a ring of bits, one
// word longer than the window so a partly cleared word never matters.
type replayWindow struct {
	newest uint64
	bits   [ReplayWindow/64 + 1]uint64
}

// fresh reports whether counter is new and not too old. Counters start at 1.
func (w *replayWindow) fresh(counter uint64) bool {
	if counter > w.newest {
		return true
	}
	if counter == 0 || w.newest-counter >= ReplayWindow {
		return false
	}
	return w.bits[counter/64%uint64(len(w.bits))]&(1<<(counter%64)) == 0
}

// mark records counter, which fresh accepted.
func (w *replayWindow) mark(counter uint64) {
	if counter > w.newest {
		from, to := w.newest/64, counter/64
		for i := range min(to-from, uint64(len(w.bits))) {
			w.bits[(to-i)%uint64(len(w.bits))] = 0
		}
		w.newest = counter
	}
	w.bits[counter/64%uint64(len(w.bits))] |= 1 << (counter % 64)
}
