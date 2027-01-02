package netcode

import (
	"bytes"
	"encoding/hex"
	"math/rand/v2"
	"testing"
)

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func testKey(t testing.TB, b []byte) PrivateKey {
	t.Helper()
	k, err := NewPrivateKey(b)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// sequence returns first, first+1, ... as the vectors' keys are made.
func sequence(first byte) []byte {
	b := make([]byte, keySize)
	for i := range b {
		b[i] = first + byte(i)
	}
	return b
}

// TestNoiseVector runs the handshake of a vector published with
// github.com/flynn/noise (vectors.txt), an independent implementation.
func TestNoiseVector(t *testing.T) {
	psk := [keySize]byte([]byte("!verysecretverysecretverysecret!"))
	initS, respS := testKey(t, sequence(0x00)), testKey(t, sequence(0x01))
	initE, respE := testKey(t, sequence(0x20)), testKey(t, sequence(0x41))

	ih, msg0, err := writeInitiation(nil, initS.ecdh(), initE.ecdh(), respS.ecdh().PublicKey(), &psk, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := unhex(t, "358072d6365880d1aeea329adf9121383851ed21a28e3b75e965d0d2cd166254d090a76917ed86b1ca3f8af8ac5c0803d5b3b290ab95fa415d8bf2f9200a59fc34c54450e0a71f213dbb91f5a5843c28a1b1e94ea7a8c729788b074f894477f7")
	if !bytes.Equal(msg0, want) {
		t.Fatalf("message 0 = %x\nwant %x", msg0, want)
	}
	rh, payload, err := readInitiation(nil, respS.ecdh(), &psk, msg0, func(k PublicKey) bool { return k == initS.Public() })
	if err != nil || len(payload) != 0 {
		t.Fatalf("readInitiation = %x, %v", payload, err)
	}
	msg1, err := rh.writeResponse(respE.ecdh(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want = unhex(t, "64b101b1d0be5a8704bd078f9895001fc03e8e9f9522f188dd128d9846d4846635c80f45db0193be6c76fa63c43b2230")
	if !bytes.Equal(msg1, want) {
		t.Fatalf("message 1 = %x\nwant %x", msg1, want)
	}
	if _, err := ih.readResponse(msg1); err != nil {
		t.Fatal(err)
	}
	i2r, r2i := ih.split()
	if a, b := rh.split(); a != i2r || b != r2i {
		t.Fatal("the two sides derived different keys")
	}
	for _, m := range []struct {
		key           [keySize]byte
		plain, sealed string
	}{
		{i2r, "79656c6c6f777375626d6172696e65", "245e2f9694b825a856dc97709fcc450870d23dd07637b57d21268ad60016e4"},
		{r2i, "7375626d6172696e6579656c6c6f77", "977eb8234bef8ece7a14c771fa5019aae42c0f4655d4e1ffbfdb4a96def193"},
	} {
		s := newSealer(m.key)
		if got := s.seal(nil, 0, unhex(t, m.plain), nil); !bytes.Equal(got, unhex(t, m.sealed)) {
			t.Errorf("transport message = %x, want %s", got, m.sealed)
		}
	}
}

func TestKeysStepTogether(t *testing.T) {
	var key [keySize]byte
	s, o := newSealer(key), newOpener(key)
	s.every, o.every = 8, 8
	header := []byte("header")
	packets := make([][]byte, 64)
	for i := range packets {
		packets[i] = s.seal(nil, uint64(i), []byte{byte(i)}, header)
	}
	open := func(i int) bool {
		plain, ok := o.open(nil, uint64(i), packets[i], header)
		return ok && len(plain) == 1 && plain[0] == byte(i)
	}
	// Reordering within one key to either side works.
	for i := 0; i < len(packets); i += 2 {
		if j := i + 1; !open(j) || !open(i) {
			t.Fatalf("packet %d or %d does not open", i, j)
		}
	}
	if !open(50) {
		t.Error("a packet of the key before does not open")
	}
	if open(40) {
		t.Error("a packet two keys back opened: the old key was kept")
	}
	// A forged counter in the next epoch must not move the keys.
	epoch := o.epoch
	if _, ok := o.open(nil, 64, packets[63], header); ok || o.epoch != epoch {
		t.Error("a forged packet moved the keys")
	}
	if _, ok := o.open(nil, 1000, packets[63], header); ok {
		t.Error("a counter far ahead opened")
	}
	if bytes.Equal(packets[0][:1], []byte{0}) && bytes.Equal(packets[1][:1], []byte{1}) {
		t.Error("packets are not encrypted")
	}
}

func TestReplayWindow(t *testing.T) {
	var w replayWindow
	seen := map[uint64]bool{}
	rng := rand.New(rand.NewPCG(1, 2))
	newest := uint64(0)
	for range 200_000 {
		var c uint64
		switch rng.IntN(20) {
		case 0:
			c = newest + rng.Uint64N(3*ReplayWindow)
		case 1, 2, 3, 4, 5, 6, 7, 8:
			c = newest + rng.Uint64N(4)
		default:
			c = newest - min(newest, rng.Uint64N(ReplayWindow+100))
		}
		want := c != 0 && !seen[c] && (c > newest || newest-c < ReplayWindow)
		if got := w.fresh(c); got != want {
			t.Fatalf("fresh(%d) = %v with newest %d, want %v", c, got, newest, want)
		}
		if want {
			w.mark(c)
			seen[c] = true
			newest = max(newest, c)
		}
	}
}
