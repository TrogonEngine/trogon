package netcode

import (
	"encoding/binary"
	"math/rand/v2"
	"net/netip"
	"testing"
	"time"
)

const frame = time.Second / 60

var (
	addrA = netip.MustParseAddrPort("10.0.0.1:1000")
	addrB = netip.MustParseAddrPort("10.0.0.2:2000")
	addrC = netip.MustParseAddrPort("10.0.0.3:3000")
)

// tap is a Transport that shows every datagram sent through it.
type tap struct {
	Transport
	sent func(to netip.AddrPort, b []byte)
}

func (t *tap) Send(now time.Duration, to netip.AddrPort, b []byte) error {
	if t.sent != nil {
		t.sent(to, b)
	}
	return t.Transport.Send(now, to, b)
}

// pair is two endpoints on a simulated link in virtual time. a dials b.
type pair struct {
	t      testing.TB
	now    time.Duration
	net    *Network
	ta, tb *tap
	ea, eb *Endpoint
	a, b   *Peer // each side's session with the other
}

func seeded(seed uint64, who byte) *rand.ChaCha8 {
	var s [32]byte
	binary.LittleEndian.PutUint64(s[:], seed)
	s[31] = who
	return rand.NewChaCha8(s)
}

func anyone(PublicKey) bool { return true }

func newPair(t testing.TB, seed uint64, link Link, config func(a, b *Config)) *pair {
	t.Helper()
	network, err := NewNetwork(seed, link)
	if err != nil {
		t.Fatal(err)
	}
	p := &pair{t: t, net: network}
	ra, rb := seeded(seed, 1), seeded(seed, 2)
	ca := Config{Key: testKey(t, randomKey(ra)), Protocol: "test"}
	cb := Config{Key: testKey(t, randomKey(rb)), Protocol: "test", Authorize: anyone}
	if config != nil {
		config(&ca, &cb)
	}
	p.ta, p.tb = &tap{Transport: network.Port(addrA)}, &tap{Transport: network.Port(addrB)}
	if p.ea, err = newEndpoint(p.ta, ca, ra); err != nil {
		t.Fatal(err)
	}
	if p.eb, err = newEndpoint(p.tb, cb, rb); err != nil {
		t.Fatal(err)
	}
	return p
}

// step runs one frame on both sides, with work between Poll and Flush.
func (p *pair) step(work func()) {
	p.now += frame
	p.ea.Poll(p.now)
	p.eb.Poll(p.now)
	if work != nil {
		work()
	}
	p.ea.Flush(p.now)
	p.eb.Flush(p.now)
}

// connect dials and runs until both sides are up.
func (p *pair) connect() *pair {
	p.t.Helper()
	var err error
	if p.a, err = p.ea.Dial(p.now, addrB, p.eb.public); err != nil {
		p.t.Fatal(err)
	}
	for range 1200 {
		p.step(nil)
		for e, ok := p.eb.NextEvent(); ok; e, ok = p.eb.NextEvent() {
			if e.Kind == EventConnected {
				p.b = e.Peer
			}
		}
		for e, ok := p.ea.NextEvent(); ok; e, ok = p.ea.NextEvent() {
			if e.Kind == EventClosed {
				p.t.Fatalf("dial failed: %v", e.Err)
			}
		}
		if p.b != nil && p.a.Connected() {
			return p
		}
	}
	p.t.Fatal("no connection")
	return nil
}

func events(e *Endpoint) []Event {
	var out []Event
	for ev, ok := e.NextEvent(); ok; ev, ok = e.NextEvent() {
		out = append(out, ev)
	}
	return out
}

// command is the made-up command of one side and tick: 0 to 40 bytes that
// depend on both.
func command(side byte, tick uint64) []byte {
	rng := rand.New(rand.NewPCG(uint64(side), tick))
	b := make([]byte, rng.IntN(41))
	for i := range b {
		b[i] = byte(rng.Uint32())
	}
	return b
}
