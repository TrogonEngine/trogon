package netcode

import (
	"bytes"
	"encoding/binary"
	"math/rand/v2"
	"net/netip"
	"testing"
	"time"
)

// mutual is a pair whose sides authorize each other, with the endpoints also
// sorted by key: less decides who has precedence when both dial.
func mutual(t testing.TB, seed uint64, link Link) (p *pair, smaller, larger *Endpoint) {
	p = newPair(t, seed, link, func(a, _ *Config) { a.Authorize = anyone })
	p.net.Port(addrC) // exists and never answers
	if p.ea.public.less(p.eb.public) {
		return p, p.ea, p.eb
	}
	return p, p.eb, p.ea
}

func (p *pair) addr(e *Endpoint) netip.AddrPort {
	if e == p.ea {
		return addrA
	}
	return addrB
}

// live returns the session of e that is up.
func live(e *Endpoint) *Peer {
	for _, p := range e.peers {
		if p.state == stateLive {
			return p
		}
	}
	return nil
}

// joined reports whether both sides hold the same session.
func (p *pair) joined() bool {
	a, b := live(p.ea), live(p.eb)
	return a != nil && b != nil && a.localIndex == b.remoteIndex && b.localIndex == a.remoteIndex
}

// TestBothDialOneGetsThrough: one side has an address of the other that does
// not work. The attempt in the good direction has to be enough.
func TestBothDialOneGetsThrough(t *testing.T) {
	for _, wrongIsSmaller := range []bool{true, false} {
		p, wrong, right := mutual(t, 6, Link{Delay: 40 * time.Millisecond})
		if !wrongIsSmaller {
			wrong, right = right, wrong
		}
		d, err := wrong.Dial(0, addrC, right.public)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := right.Dial(0, p.addr(wrong), wrong.public); err != nil {
			t.Fatal(err)
		}
		for p.now < time.Second {
			p.step(nil)
		}
		if !p.joined() {
			t.Errorf("wrong side smaller %v: not connected after 1 s", wrongIsSmaller)
		}
		if d.Err() != ErrReplaced {
			t.Errorf("the dial that got nowhere: %v", d.Err())
		}
	}
}

// TestPrecedenceEnds: the smaller key gets cookies but never a response, so
// its attempt has precedence at first and must give it up.
func TestPrecedenceEnds(t *testing.T) {
	p, smaller, larger := mutual(t, 6, Link{Delay: 40 * time.Millisecond})
	larger.authorize = func(k PublicKey) bool { return k != smaller.public }
	if _, err := smaller.Dial(0, p.addr(larger), larger.public); err != nil {
		t.Fatal(err)
	}
	if _, err := larger.Dial(0, p.addr(smaller), smaller.public); err != nil {
		t.Fatal(err)
	}
	for p.now < initPatience+time.Second {
		p.step(nil)
	}
	if !p.joined() {
		t.Error("not connected after the smaller key's time was over")
	}
}

// TestBothDialAlwaysJoin dials from both sides at random times over bad links.
// Both must end up with one and the same session, and keep it.
func TestBothDialAlwaysJoin(t *testing.T) {
	for seed := range uint64(400) {
		rng := rand.New(rand.NewPCG(seed, 1))
		p, _, _ := mutual(t, seed, Link{
			Delay: time.Duration(rng.IntN(300)) * time.Millisecond, Jitter: time.Duration(rng.IntN(200)) * time.Millisecond,
			Loss: 0.3 * rng.Float64(), Duplicate: 0.2, Reorder: 0.2, ReorderDelay: time.Duration(rng.IntN(1000)) * time.Millisecond,
		})
		start := [2]time.Duration{time.Duration(rng.IntN(4000)) * time.Millisecond, time.Duration(rng.IntN(4000)) * time.Millisecond}
		// A third of the runs has one wrong address.
		to := [2]netip.AddrPort{addrB, addrA}
		if n := rng.IntN(6); n < 2 {
			to[n] = addrC
		}
		for p.now < 60*time.Second {
			for i, e := range [2]*Endpoint{p.ea, p.eb} {
				if p.now >= start[i] && live(e) == nil {
					e.Dial(p.now, to[i], [2]PublicKey{p.eb.public, p.ea.public}[i]) // again when it failed
				}
			}
			p.step(nil)
			events(p.ea)
			events(p.eb)
			if p.now > 40*time.Second && !p.joined() {
				t.Fatalf("seed %d: not in one session at %v", seed, p.now)
			}
		}
		if len(p.ea.peers) != 1 || len(p.eb.peers) != 1 {
			t.Fatalf("seed %d: %d and %d sessions", seed, len(p.ea.peers), len(p.eb.peers))
		}
	}
}

// TestCopyDoesNotDisturbDial plays an initiation again while its receiver
// dials the same player.
func TestCopyDoesNotDisturbDial(t *testing.T) {
	for seed := range uint64(8) { // both orders of the keys
		p, _, _ := mutual(t, seed, Link{})
		var initiation []byte
		p.ta.sent = func(_ netip.AddrPort, b []byte) {
			if b[0] == kindInitiation {
				initiation = bytes.Clone(b)
			}
		}
		p.connect()
		p.a.Close()
		for range 5 {
			p.step(nil)
		}
		events(p.ea)
		events(p.eb)
		d, err := p.eb.Dial(p.now, addrA, p.ea.public)
		if err != nil {
			t.Fatal(err)
		}
		for range 30 {
			inject(p.eb, addrA, initiation)
			p.step(nil)
		}
		if !d.Connected() || !p.joined() || len(p.eb.peers) != 1 {
			t.Errorf("seed %d: dial %v, %d sessions", seed, d.Err(), len(p.eb.peers))
		}
	}
}

// lossy loses the datagrams that lose picks.
type lossy struct {
	Transport
	lose func(b []byte) bool
}

func (l *lossy) Send(now time.Duration, to netip.AddrPort, b []byte) error {
	if l.lose(b) {
		return nil
	}
	return l.Transport.Send(now, to, b)
}

// TestLateInitiation: a dialer whose responses got lost starts over, and then
// its first initiation arrives again.
func TestLateInitiation(t *testing.T) {
	p := newPair(t, 6, Link{}, nil)
	var initiations [][]byte
	p.ta.sent = func(_ netip.AddrPort, b []byte) {
		if b[0] == kindInitiation && (len(initiations) == 0 || !bytes.Equal(initiations[len(initiations)-1], b)) {
			initiations = append(initiations, bytes.Clone(b))
		}
	}
	a, err := p.ea.Dial(0, addrB, p.eb.public)
	if err != nil {
		t.Fatal(err)
	}
	losing := true
	p.eb.transport = &lossy{p.tb, func(b []byte) bool { return losing && b[0] == kindResponse }}
	for len(initiations) < 2 {
		if p.now > 2*initPatience {
			t.Fatal("the dialer did not start over")
		}
		p.now += frame
		p.ea.Poll(p.now)
		p.ea.Flush(p.now)
		if len(initiations) < 2 {
			p.eb.Poll(p.now)
		}
	}
	losing = false
	p.eb.Poll(p.now)
	inject(p.eb, addrA, initiations[0])
	for end := p.now + 15*time.Second; p.now < end; {
		p.step(nil)
	}
	if !a.Connected() || !p.joined() {
		t.Errorf("the late initiation broke the session: %v", a.Err())
	}
}

// TestRestartedPlayer: neither side's clock or memory has to survive a restart.
func TestRestartedPlayer(t *testing.T) {
	p := newPair(t, 1, Link{Delay: 20 * time.Millisecond}, nil)
	p.now = time.Hour
	p.connect()
	// The player starts again, and its time at 0.
	ea, err := newEndpoint(p.net.Port(addrA), Config{Key: wrapKey(p.ea.key), Protocol: "test"}, seeded(1, 3))
	if err != nil {
		t.Fatal(err)
	}
	a, err := ea.Dial(0, addrB, p.eb.public)
	if err != nil {
		t.Fatal(err)
	}
	for now := time.Duration(0); now < time.Second; now += frame {
		// The network runs on the host's time; show the player's it as its own.
		ea.transport = shifted{p.net.Port(addrA), p.now}
		p.eb.Poll(p.now + now)
		p.eb.Flush(p.now + now)
		ea.Poll(now)
		ea.Flush(now)
	}
	if !a.Connected() {
		t.Error("the player did not get back in")
	}
	// The host starts again, and its time at 0.
	p = newPair(t, 1, Link{Delay: 20 * time.Millisecond}, nil)
	p.connect()
	p.a.Close()
	if p.eb, err = newEndpoint(p.tb, Config{Key: wrapKey(p.eb.key), Protocol: "test", Authorize: anyone}, seeded(1, 4)); err != nil {
		t.Fatal(err)
	}
	p.b = nil
	p.ea.NextEvent()
	p.connect()
}

// shifted is a transport whose time is by later than its caller's.
type shifted struct {
	Transport
	by time.Duration
}

func (s shifted) Send(now time.Duration, to netip.AddrPort, b []byte) error {
	return s.Transport.Send(now+s.by, to, b)
}

func (s shifted) Receive(now time.Duration, b []byte) (int, netip.AddrPort, bool) {
	return s.Transport.Receive(now+s.by, b)
}

func TestUsedCookies(t *testing.T) {
	e, err := NewEndpoint(new(count), Config{Key: GenerateKey(), MaxPeers: 2})
	if err != nil {
		t.Fatal(err)
	}
	// Against a model that forgets nothing: a used or older cookie is never
	// accepted, however many identities there are.
	rng := rand.New(rand.NewPCG(1, 1))
	newest := map[PublicKey]uint64{}
	accepted := 0
	for i := range uint64(20_000) {
		key := PublicKey{byte(rng.IntN(40))}
		stamp := i + 100 - rng.Uint64N(60)
		if e.use(key, stamp) {
			accepted++
			if stamp <= newest[key] {
				t.Fatalf("stamp %d accepted after %d", stamp, newest[key])
			}
			newest[key] = stamp
		}
	}
	if accepted < 1000 {
		t.Errorf("only %d of 20000 accepted", accepted)
	}
	if len(e.used) != 2*usedPerPeer || cap(e.used) != 2*usedPerPeer {
		t.Errorf("%d stamps kept in %d places", len(e.used), cap(e.used))
	}
	// A newer cookie is always good.
	if !e.use(PublicKey{200}, 1<<40) || e.use(PublicKey{200}, 1<<40) {
		t.Error("a new cookie is good once")
	}
	// Two cookies of one moment differ.
	hello := make([]byte, helloSize)
	hello[0], hello[1] = kindHello, wireVersion
	e.authorize = anyone
	var stamps [2]uint64
	for i := range stamps {
		inject(e, addrA, hello)
		stamps[i] = binary.BigEndian.Uint64(e.greeting[9:])
	}
	if stamps[0] >= stamps[1] {
		t.Errorf("stamps %d", stamps)
	}
}

// TestSecondSessionTakesNoPlace: a player who sets up a new session beside the
// old one still counts once.
func TestSecondSessionTakesNoPlace(t *testing.T) {
	network, _ := NewNetwork(1, Link{})
	host, err := NewEndpoint(network.Port(addrA), Config{Key: GenerateKey(), Authorize: anyone, MaxPeers: 2})
	if err != nil {
		t.Fatal(err)
	}
	guest := func(key PrivateKey, port uint16) *Endpoint {
		g, err := NewEndpoint(network.Port(netip.AddrPortFrom(addrB.Addr(), port)), Config{Key: key})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := g.Dial(0, addrA, host.public); err != nil {
			t.Fatal(err)
		}
		return g
	}
	var now time.Duration
	run := func(frames int, guests ...*Endpoint) {
		for range frames {
			now += frame
			for _, e := range append(guests, host) {
				e.Poll(now)
				e.Flush(now)
			}
			events(host)
		}
	}
	key := GenerateKey()
	first := guest(key, 1)
	run(20, first)
	again := guest(key, 2)
	for range 4 { // up to the host's answer, which it does not read
		now += frame
		if again.peers[0].state == stateHello {
			again.Poll(now)
			again.Flush(now)
		}
		run(1, first)
	}
	if len(host.peers) != 2 || host.pending(key.Public()) == nil || live(host) == nil {
		t.Fatal("want a live and a pending session")
	}
	second := guest(GenerateKey(), 3)
	run(30, first, second)
	if !second.peers[0].Connected() {
		t.Errorf("the second player found no place: %+v", host.Stats())
	}
	third := guest(GenerateKey(), 4)
	run(30, first, second, third)
	if third.peers[0].Connected() {
		t.Error("a third player got in")
	}
}

func TestForgedResponsesAreThrottled(t *testing.T) {
	p := newPair(t, 1, Link{}, nil)
	a, err := p.ea.Dial(0, addrB, p.eb.public)
	if err != nil {
		t.Fatal(err)
	}
	p.ea.Flush(0)
	p.eb.Poll(0)
	p.ea.Poll(0)
	forged := make([]byte, responseSize)
	forged[0], forged[5] = kindResponse, 9
	binary.BigEndian.PutUint32(forged[1:], a.localIndex)
	flood := func() {
		for range 500 {
			if err := p.net.Port(addrB).Send(p.now, addrA, forged); err != nil {
				t.Fatal(err)
			}
		}
	}
	flood()
	p.ea.Poll(0)
	if s := p.ea.Stats(); s.BadHandshake != handshakesPerPoll || s.Throttled != 500-handshakesPerPoll {
		t.Errorf("stats %+v", s)
	}
	for range 60 {
		p.step(nil)
	}
	if !a.Connected() {
		t.Error("the real response did not get through after the flood")
	}
}

// TestKeysHaveOneForm: X25519 takes numbers that are not reduced, and ignores
// the top bit. Neither may give an identity a second name.
func TestKeysHaveOneForm(t *testing.T) {
	le := func(first, last byte) (k PublicKey) { // first, 0xff..., last
		for i := range k {
			k[i] = 0xff
		}
		k[0], k[31] = first, last
		return k
	}
	for _, tt := range []struct {
		key PublicKey
		ok  bool
	}{
		{le(0xec, 0x7f), true}, // 2^255-20, the largest
		{le(0xed, 0x7f), false},
		{le(0xff, 0x7f), false},
		{le(0xff, 0x7e), true},
		{le(0, 0xff), false},
		{PublicKey{9}, true},
		{PublicKey{0: 9, 31: 0x80}, false},
	} {
		if canonical(tt.key) != tt.ok {
			t.Errorf("canonical(%v) = %v", tt.key, !tt.ok)
		}
	}

	p := newPair(t, 1, Link{}, nil).connect()
	alias := p.ea.public
	alias[31] |= 0x80
	if _, err := p.eb.Dial(p.now, addrC, alias); err == nil {
		t.Error("dialed a second name of a key")
	}
	p.eb.authorize = func(k PublicKey) bool {
		t.Errorf("asked about %v", k)
		return true
	}
	// An initiation that is right in all but the form of the static key.
	cookie := make([]byte, cookieSize)
	binary.BigEndian.PutUint64(cookie[8:], p.eb.issued)
	copy(cookie[16:], p.eb.cookie(addrC, cookie[:16]))
	e := GenerateKey().ecdh()
	hs := handshake{s: p.ea.key, e: e, rs: p.eb.key.PublicKey()}
	hs.initialize(p.eb.prologue(cookie), hs.rs)
	msg := bytes.Clone(e.PublicKey().Bytes())
	hs.mixEphemeral(msg)
	if err := hs.mixDH(e, hs.rs); err != nil {
		t.Fatal(err)
	}
	msg = hs.encryptAndHash(msg, alias[:])
	if err := hs.mixDH(hs.s, hs.rs); err != nil {
		t.Fatal(err)
	}
	hs.mixKeyAndHash(p.eb.secret.Bytes())
	msg = hs.encryptAndHash(msg, []byte{0, 0, 0, 9})
	before := p.eb.stats.BadHandshake
	inject(p.eb, addrC, append(append([]byte{kindInitiation}, cookie...), msg...))
	if len(p.eb.peers) != 1 || p.eb.stats.BadHandshake != before+1 {
		t.Errorf("%d sessions, stats %+v", len(p.eb.peers), p.eb.stats)
	}
}
