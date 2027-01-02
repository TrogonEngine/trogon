package netcode

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/netip"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// inject hands b to the endpoint as if it came from address.
func inject(e *Endpoint, from netip.AddrPort, b []byte) {
	copy(e.rx[:], b)
	e.handle(from, e.rx[:min(len(b), MTU)])
}

func TestHostilePacketsAreDroppedAndCounted(t *testing.T) {
	p := newPair(t, 1, Link{}, nil).connect()
	other := newPair(t, 2, Link{}, nil).connect()
	var mine, foreign [][]byte
	p.ta.sent = func(_ netip.AddrPort, b []byte) { mine = append(mine, bytes.Clone(b)) }
	other.ta.sent = func(_ netip.AddrPort, b []byte) { foreign = append(foreign, bytes.Clone(b)) }
	for tick := range uint64(5) {
		for _, q := range []*pair{p, other} {
			q.step(func() { q.a.SendCommand(tick, []byte("command")) })
		}
	}
	for range 3 {
		p.step(nil)
	}
	last := mine[len(mine)-1]

	// expect runs f and checks that exactly one counter rose, by n.
	expect := func(what string, n uint64, counter func(*EndpointStats) *uint64, f func()) {
		t.Helper()
		want := p.eb.stats
		*counter(&want) += n
		peer := *p.b
		f()
		if p.eb.stats != want {
			t.Errorf("%s: stats %+v, want %+v", what, p.eb.stats, want)
		}
		if p.b.received != peer.received || p.b.arrived.next != peer.arrived.next || p.b.lastHeard != peer.lastHeard || !p.b.Connected() {
			t.Errorf("%s: the session changed", what)
		}
	}
	replayed := func(s *EndpointStats) *uint64 { return &s.Replayed }
	forged := func(s *EndpointStats) *uint64 { return &s.Forged }
	malformed := func(s *EndpointStats) *uint64 { return &s.Malformed }
	unknown := func(s *EndpointStats) *uint64 { return &s.Unknown }

	expect("replay", uint64(len(mine)), replayed, func() {
		for _, b := range mine {
			inject(p.eb, addrA, b)
		}
	})
	// The rest must fail although the counter is new.
	fresh := bytes.Clone(last)
	binary.BigEndian.PutUint64(fresh[5:], p.a.counter+1)
	expect("changed counter", 1, forged, func() { inject(p.eb, addrA, fresh) })
	p.net.SetLink(Link{Loss: 1})
	p.step(func() { p.a.SendCommand(5, []byte("held back")) })
	held := mine[len(mine)-1]
	expect("truncated", uint64(len(held)-minDataSize), forged, func() {
		for n := minDataSize; n < len(held); n++ {
			inject(p.eb, addrA, held[:n])
		}
	})
	expect("truncated below the smallest", minDataSize, malformed, func() {
		for n := range minDataSize {
			inject(p.eb, addrA, held[:n])
		}
	})
	expect("longer", 1, forged, func() { inject(p.eb, addrA, append(bytes.Clone(held), 0)) })
	expect("bits flipped in counter and contents", uint64(len(held)-5)*8, func(s *EndpointStats) *uint64 { return &s.Forged }, func() {
		for bit := 5 * 8; bit < len(held)*8; bit++ {
			b := bytes.Clone(held)
			b[bit/8] ^= 1 << (bit % 8)
			before := p.eb.stats
			inject(p.eb, addrA, b)
			// A flipped counter may name an old packet. Count it as forged
			// here, so that one sum covers both.
			if p.eb.stats.Replayed > before.Replayed || p.eb.stats.Forged > before.Forged {
				p.eb.stats = before
				p.eb.stats.Forged++
			}
		}
	})
	expect("bits flipped in the index", 32, unknown, func() {
		for bit := 8; bit < 40; bit++ {
			b := bytes.Clone(held)
			b[bit/8] ^= 1 << (bit % 8)
			inject(p.eb, addrA, b)
		}
	})
	expect("from another address", 1, unknown, func() { inject(p.eb, addrC, held) })
	expect("under a foreign key", uint64(len(foreign)), forged, func() {
		for i, b := range foreign {
			b = bytes.Clone(b)
			binary.BigEndian.PutUint32(b[1:], p.b.localIndex)
			binary.BigEndian.PutUint64(b[5:], p.a.counter+uint64(i))
			inject(p.eb, addrA, b)
		}
	})
	expect("own packet reflected", 1, forged, func() {
		var back []byte
		p.tb.sent = func(_ netip.AddrPort, b []byte) { back = bytes.Clone(b) }
		p.eb.now += time.Second
		p.b.sendCore(false)
		p.eb.stats.Sent--
		binary.BigEndian.PutUint32(back[1:], p.b.localIndex)
		binary.BigEndian.PutUint64(back[5:], p.a.counter+9)
		inject(p.eb, addrA, back)
	})
	// And the real one still works.
	inject(p.eb, addrA, held)
	if p.b.arrived.next != 6 {
		t.Error("the packet held back was not accepted in the end")
	}
}

// TestAuthenticatedNonsense gives the receiver payloads sealed with the right
// keys: a hostile peer. The session may end, nothing else.
func TestAuthenticatedNonsense(t *testing.T) {
	u64 := func(vs ...uint64) (b []byte) {
		for _, v := range vs {
			b = binary.BigEndian.AppendUint64(b, v)
		}
		return b
	}
	for _, tt := range []struct {
		name  string
		flags uint8
		body  []byte
	}{
		{"command ack for nothing sent", flagCommandAck, u64(1, 0)},
		{"command ack bits for nothing sent", flagCommandAck, u64(0, 1<<63)},
		{"hash ack for nothing sent", flagHashAck, u64(1)},
		{"bulk ack for nothing sent", flagBulkAck, append(u64(1), 0, 0)},
		{"bulk bits for nothing sent", flagBulkAck | flagBulkBits, append(append(u64(0), 0, 0), u64(0, 0, 0, 0, 0, 0, 0, 1)...)},
		{"bulk credit over the window", flagBulkAck, append(u64(0), 0xff, 0xff)},
		{"bulk bits without ack", flagBulkBits, make([]byte, 64)},
		{"bulk past the limit", flagBulk, append(u64(BulkWindow), 0, 1, 0)},
		{"bulk far away", flagBulk, append(u64(1<<63), 0, 1, 0)},
		{"bulk of nothing", flagBulk, append(u64(0), 0, 0)},
		{"bulk longer than the packet", flagBulk, append(u64(0), 4, 0, 1, 2, 3)},
		{"no commands", flagCommands, append(u64(0), 0)},
		{"command count over what is there", flagCommands, append(u64(0), 100, 0, 0, 1, 7)},
		{"command offset over the window", flagCommands, append(u64(0), 1, CommandWindow, 0, 0)},
		{"command tick near overflow", flagCommands, append(u64(1<<64-1), 1, 5, 0, 0)},
		{"command over the limit", flagCommands, append(append(u64(0), 1, 0, (MaxCommand+1)>>8, (MaxCommand+1)&0xff), make([]byte, MaxCommand+1)...)},
		{"command longer than the packet", flagCommands, append(u64(0), 1, 0, 0, 9, 1, 2)},
		{"command size cut short", flagCommands, append(u64(0), 1, 0, 0)},
		{"hash gap", flagHashes, append(append(u64(3), 1), u64(1, 1)...)},
		{"too many hashes", flagHashes, append(u64(0), 255)},
		{"hashes cut short", flagHashes, append(u64(0), 2, 1)},
		{"bytes left over", 0, []byte{1}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := newPair(t, 1, Link{}, nil).connect()
			p.a.seal(append(p.a.begin(tt.flags), tt.body...))
			p.step(nil)
			if p.b.Err() != ErrProtocol || p.eb.Stats().Malformed != 1 {
				t.Errorf("err = %v, stats %+v", p.b.Err(), p.eb.Stats())
			}
			if p.b.bulkIn.slots != nil {
				t.Error("memory was allocated for it")
			}
		})
	}
	t.Run("ack of a packet never sent", func(t *testing.T) {
		p := newPair(t, 1, Link{}, nil).connect()
		b := p.a.begin(0)
		binary.BigEndian.PutUint64(b[1:], 1000)
		p.a.seal(b)
		p.step(nil)
		if p.b.Err() != ErrProtocol {
			t.Errorf("err = %v", p.b.Err())
		}
	})
}

func TestHandshakeFails(t *testing.T) {
	stranger := testKey(t, sequence(77))
	secret, err := NewSecret(sequence(1))
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name    string
		config  func(a, b *Config)
		dial    func(p *pair) PublicKey
		counter func(EndpointStats) uint64
	}{
		{name: "dialed the wrong identity", dial: func(*pair) PublicKey { return stranger.Public() },
			counter: func(s EndpointStats) uint64 { return s.BadHandshake }},
		{name: "not authorized", config: func(a, b *Config) { b.Authorize = func(k PublicKey) bool { return k == stranger.Public() } },
			counter: func(s EndpointStats) uint64 { return s.Refused }},
		{name: "takes no one", config: func(a, b *Config) { b.Authorize = nil },
			counter: func(s EndpointStats) uint64 { return s.Refused }},
		{name: "no secret", config: func(a, b *Config) { b.Secret = secret },
			counter: func(s EndpointStats) uint64 { return s.BadHandshake }},
		{name: "another protocol", config: func(a, b *Config) { b.Protocol = "test2" },
			counter: func(s EndpointStats) uint64 { return s.BadHandshake }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := newPair(t, 1, Link{Delay: 10 * time.Millisecond}, tt.config)
			key := p.eb.public
			if tt.dial != nil {
				key = tt.dial(p)
			}
			a, err := p.ea.Dial(0, addrB, key)
			if err != nil {
				t.Fatal(err)
			}
			for range 60 * 11 {
				p.step(nil)
				if len(p.eb.peers) != 0 {
					t.Fatal("the answering side kept a session")
				}
			}
			if a.Err() != ErrHandshake {
				t.Errorf("err = %v, want ErrHandshake", a.Err())
			}
			if tt.counter(p.eb.Stats()) == 0 {
				t.Errorf("not counted: %+v", p.eb.Stats())
			}
		})
	}
	t.Run("same secret", func(t *testing.T) {
		newPair(t, 1, Link{}, func(a, b *Config) { a.Secret, b.Secret = secret, secret }).connect()
	})
}

// TestHandshakeIsTamperProof changes every byte of both Noise messages.
func TestHandshakeIsTamperProof(t *testing.T) {
	p := newPair(t, 1, Link{}, nil)
	var fromA, fromB [][]byte
	p.ta.sent = func(_ netip.AddrPort, b []byte) { fromA = append(fromA, bytes.Clone(b)) }
	p.tb.sent = func(_ netip.AddrPort, b []byte) { fromB = append(fromB, bytes.Clone(b)) }
	a, err := p.ea.Dial(0, addrB, p.eb.public)
	if err != nil {
		t.Fatal(err)
	}
	p.ea.Flush(0)
	p.eb.Poll(0)
	p.ea.Poll(0)
	initiation := fromA[1]
	for i := 1; i < len(initiation); i++ {
		b := bytes.Clone(initiation)
		b[i] ^= 0x40
		p.eb.initiations = 0
		inject(p.eb, addrA, b)
		if len(p.eb.peers) != 0 {
			t.Fatalf("initiation accepted with byte %d changed", i)
		}
	}
	p.eb.Poll(0)
	if len(p.eb.peers) != 1 || p.eb.peers[0].state != statePending {
		t.Fatal("no pending session")
	}
	response := fromB[len(fromB)-1]
	for i := 1; i < len(response); i++ {
		b := bytes.Clone(response)
		b[i] ^= 0x40
		inject(p.ea, addrB, b)
		if a.state != stateInit {
			t.Fatalf("response accepted with byte %d changed", i)
		}
	}
	p.ea.Poll(0)
	if !a.Connected() {
		t.Fatal("the real response was not accepted after the changed ones")
	}
}

// TestInitiationReplay records a whole handshake and plays it again.
func TestInitiationReplay(t *testing.T) {
	p := newPair(t, 1, Link{}, nil)
	var sent [][]byte
	p.ta.sent = func(_ netip.AddrPort, b []byte) { sent = append(sent, bytes.Clone(b)) }
	p.connect()
	i := slices.IndexFunc(sent, func(b []byte) bool { return b[0] == kindInitiation })
	initiation := sent[i]

	answers := 0
	p.tb.sent = func(netip.AddrPort, []byte) { answers++ }
	inject(p.eb, addrA, initiation)
	inject(p.eb, addrC, initiation)
	if answers != 0 || len(p.eb.peers) != 1 || !p.b.Connected() {
		t.Error("a replay had an effect on a running session")
	}
	if p.eb.stats.BadCookie != 1 {
		t.Error("a cookie was good for another address")
	}
	// With a cookie of its own the thief still cannot use the message.
	hello := make([]byte, helloSize)
	hello[0], hello[1] = kindHello, wireVersion
	var challenge []byte
	p.tb.sent = func(_ netip.AddrPort, b []byte) { challenge = bytes.Clone(b) }
	inject(p.eb, addrC, hello)
	stolen := bytes.Clone(initiation)
	copy(stolen[1:], challenge[1:])
	inject(p.eb, addrC, stolen)
	if p.eb.stats.BadHandshake != 1 || len(p.eb.peers) != 1 {
		t.Error("an initiation was good with another cookie")
	}
	// After the session has ended the copy is still worth nothing.
	p.b.Close()
	events(p.eb)
	before := p.eb.stats.BadCookie
	inject(p.eb, addrA, initiation)
	if len(p.eb.peers) != 0 || p.eb.stats.BadCookie != before+1 {
		t.Error("a used cookie was good again")
	}
	if _, err := p.eb.Dial(p.now, addrA, p.ea.public); err != nil {
		t.Errorf("dial after a late copy: %v", err)
	}
}

func TestCookieExpires(t *testing.T) {
	for _, late := range []bool{false, true} {
		p := newPair(t, 1, Link{}, nil)
		var initiation []byte
		p.ta.sent = func(_ netip.AddrPort, b []byte) { initiation = bytes.Clone(b) }
		if _, err := p.ea.Dial(0, addrB, p.eb.public); err != nil {
			t.Fatal(err)
		}
		p.ea.Flush(0)
		p.eb.Poll(0)
		p.net.SetLink(Link{Loss: 1})
		p.ea.Poll(0) // sends the initiation, which is lost
		at := cookieLife
		if late {
			at += 2 // the first stamp is 1
		}
		p.eb.Poll(at)
		inject(p.eb, addrA, initiation)
		if got := p.eb.stats.BadCookie == 1 && len(p.eb.peers) == 0; got != late {
			t.Errorf("after %v: refused %v, want %v", at, got, late)
		}
	}
}

func heapBytes() uint64 {
	var m runtime.MemStats
	for range 3 {
		runtime.GC()
	}
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// count is a Transport that receives nothing and adds up what is sent.
type count struct{ packets, bytes int }

func (c *count) Send(_ time.Duration, _ netip.AddrPort, b []byte) error {
	c.packets++
	c.bytes += len(b)
	return nil
}
func (*count) Receive(time.Duration, []byte) (int, netip.AddrPort, bool) {
	return 0, netip.AddrPort{}, false
}

func TestHandshakeFloodKeepsNothing(t *testing.T) {
	out := new(count)
	e, err := NewEndpoint(out, Config{Key: GenerateKey(), Authorize: anyone})
	if err != nil {
		t.Fatal(err)
	}
	hello := make([]byte, helloSize)
	hello[0], hello[1] = kindHello, wireVersion
	initiation := make([]byte, initiationSize)
	initiation[0] = kindInitiation
	data := make([]byte, 100)
	data[0] = kindData
	address := func(i int) netip.AddrPort {
		return netip.AddrPortFrom(netip.AddrFrom4([4]byte{11, byte(i >> 16), byte(i >> 8), byte(i)}), uint16(i%60000+1))
	}
	const flood = 200_000
	before := heapBytes()
	in := 0
	for i := range flood {
		from := address(i)
		for _, b := range [][]byte{hello, initiation, data} {
			binary.BigEndian.PutUint32(b[2:], uint32(i))
			inject(e, from, b)
			in += len(b)
		}
	}
	after := heapBytes()
	if after > before+16<<10 {
		t.Errorf("heap grew from %d to %d bytes over %d addresses", before, after, flood)
	}
	if len(e.peers) != 0 || len(e.index) != 0 {
		t.Error("sessions were kept")
	}
	if out.packets != flood || out.bytes != flood*challengeSize {
		t.Errorf("%d packets of %d bytes in answer to %d hellos", out.packets, out.bytes, flood)
	}
	if e.stats.BadCookie != flood || e.stats.Unknown != flood {
		t.Errorf("stats %+v", e.stats)
	}
	if n := testing.AllocsPerRun(1000, func() {
		inject(e, addrC, hello)
		inject(e, addrC, initiation)
	}); n != 0 {
		t.Errorf("%v allocations for a hello and a false initiation", n)
	}
	runtime.KeepAlive(e)
}

// TestNoAmplification checks the size of every answer to an address that has
// not proved itself.
func TestNoAmplification(t *testing.T) {
	if challengeSize > helloSize || responseSize > initiationSize {
		t.Fatalf("challenge %d for hello %d, response %d for initiation %d", challengeSize, helloSize, responseSize, initiationSize)
	}
	// An initiator that never confirms gets nothing but the response, once
	// for every initiation.
	p := newPair(t, 1, Link{}, nil)
	in, out := 0, 0
	p.ta.sent = func(_ netip.AddrPort, b []byte) { in += len(b) }
	p.tb.sent = func(_ netip.AddrPort, b []byte) { out += len(b) }
	if _, err := p.ea.Dial(0, addrB, p.eb.public); err != nil {
		t.Fatal(err)
	}
	for range 600 {
		p.now += frame
		p.ea.Flush(p.now)
		p.eb.Poll(p.now)
		p.eb.Flush(p.now)
		if p.ea.peers[0].state == stateHello {
			p.ea.Poll(p.now) // take the cookie, nothing after it
		}
	}
	if len(p.eb.peers) != 1 || out == 0 || out > in {
		t.Errorf("%d bytes out for %d in", out, in)
	}
}

func TestPlacesAreLimited(t *testing.T) {
	network, _ := NewNetwork(1, Link{})
	host, err := NewEndpoint(network.Port(addrA), Config{Key: GenerateKey(), Authorize: anyone, MaxPeers: 3})
	if err != nil {
		t.Fatal(err)
	}
	var guests []*Endpoint
	for i := range 6 {
		g, err := NewEndpoint(network.Port(netip.AddrPortFrom(addrB.Addr(), uint16(3000+i))), Config{Key: GenerateKey()})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := g.Dial(0, addrA, host.public); err != nil {
			t.Fatal(err)
		}
		guests = append(guests, g)
	}
	connected := 0
	for f := range 900 {
		now := time.Duration(f) * frame
		host.Poll(now)
		for _, ev := range events(host) {
			if ev.Kind == EventConnected {
				connected++
			}
		}
		host.Flush(now)
		for _, g := range guests {
			g.Poll(now)
			g.Flush(now)
		}
		if len(host.peers) > 3 {
			t.Fatalf("%d sessions, the limit is 3", len(host.peers))
		}
	}
	if connected != 3 || host.stats.Refused == 0 {
		t.Errorf("%d connected, stats %+v", connected, host.stats)
	}
	if _, err := host.Dial(0, addrB, GenerateKey().Public()); err == nil {
		t.Error("dialed past the limit")
	}

	// A caller that takes no events must not let reconnects pile up.
	network2, _ := NewNetwork(1, Link{})
	lazy, _ := NewEndpoint(network2.Port(addrA), Config{Key: GenerateKey(), Authorize: anyone, MaxPeers: 2})
	key := GenerateKey()
	for i := range 20 {
		g, _ := NewEndpoint(network2.Port(netip.AddrPortFrom(addrB.Addr(), uint16(3000+i))), Config{Key: key})
		g.Dial(0, addrA, lazy.public)
		for f := range 20 {
			now := time.Duration(i*20+f) * frame
			g.Poll(now)
			g.Flush(now)
			lazy.Poll(now)
			lazy.Flush(now)
		}
	}
	if len(lazy.peers) > 4 {
		t.Errorf("%d sessions kept, the limit is 4", len(lazy.peers))
	}
}

// TestPeerMemory fills every buffer of many sessions and measures the heap.
func TestPeerMemory(t *testing.T) {
	const n = 8
	network, _ := NewNetwork(1, Link{})
	host, err := NewEndpoint(network.Port(addrA), Config{Key: GenerateKey(), Authorize: anyone})
	if err != nil {
		t.Fatal(err)
	}
	var guests []*Endpoint
	for i := range n {
		g, err := NewEndpoint(network.Port(netip.AddrPortFrom(addrB.Addr(), uint16(3000+i))), Config{Key: GenerateKey()})
		if err != nil {
			t.Fatal(err)
		}
		g.Dial(0, addrA, host.public)
		guests = append(guests, g)
	}
	var now time.Duration
	run := func(work func(p *Peer)) {
		for range 300 {
			now += frame
			for _, e := range append(guests, host) {
				e.Poll(now)
				events(e)
				for _, p := range e.peers {
					work(p)
				}
				e.Flush(now)
			}
		}
	}
	blob := make([]byte, 100_000)
	tick := map[*Peer]uint64{}
	run(func(p *Peer) {
		// Nobody reads, so everything fills up.
		p.SendBulk(blob)
		_ = p.SendState(blob[:MaxState])
		_ = p.SendVoice(blob[:MaxVoice])
		if p.SendCommand(tick[p], blob[:MaxCommand]) == nil {
			p.SendHash(tick[p], 0)
			tick[p]++
		}
	})
	if len(host.peers) != n || host.peers[0].bulkIn.next != BulkWindow {
		t.Fatal("the buffers are not full")
	}
	tick, blob = nil, nil
	with := heapBytes()
	for _, g := range guests {
		g.peers, g.index = nil, nil
	}
	guestsFreed := heapBytes()
	if per := (with - guestsFreed) / n; per > MaxPeerMemory || per < MaxPeerMemory/2 {
		t.Errorf("a peer with full buffers takes %d bytes, MaxPeerMemory is %d", per, MaxPeerMemory)
	} else {
		t.Logf("a peer with full buffers takes %d bytes", per)
	}
	runtime.KeepAlive(guests)
	runtime.KeepAlive(host)
	runtime.KeepAlive(network)
}

func TestNothingPrintsKeys(t *testing.T) {
	p := newPair(t, 1, Link{}, nil)
	raw := randomKey(seeded(1, 1))
	key := testKey(t, raw)
	secret, err := NewSecret(raw)
	if err != nil {
		t.Fatal(err)
	}
	p.connect()
	config := Config{Key: key, Secret: secret}
	p.ea.secret = secret
	js, err := json.Marshal(config.Key)
	if err != nil {
		t.Fatal(err)
	}
	texts := []string{string(js), key.String(), secret.String()}
	for _, v := range []any{key, &key, secret, &secret, config, &config, p.ea, p.a, Event{Peer: p.a}, []any{key, secret},
		// fmt calls no methods on what it finds in unexported fields.
		struct {
			secret Secret
			key    PrivateKey
			config Config
			e      *Endpoint
			p      *Peer
		}{secret, key, config, p.ea, p.a}} {
		for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%x", "%X", "%d", "%q"} {
			texts = append(texts, fmt.Sprintf(verb, v))
		}
	}
	for _, s := range texts {
		for _, k := range [][]byte{raw, p.a.out.next[:], p.a.in.nextKey[:]} {
			for _, form := range []string{
				fmt.Sprintf("%x", k[:6]), fmt.Sprintf("%X", k[:6]), string(k[:6]),
				strings.Trim(fmt.Sprint(k[:6]), "[]"), strings.Trim(fmt.Sprintf("%#v", k[:3]), "[]byte{}"),
			} {
				if strings.Contains(s, form) {
					t.Errorf("%q shows a key", s)
				}
			}
		}
	}
	if s := p.ea.String() + p.a.String() + p.ea.public.String(); !strings.Contains(s, "10.0.0.2:2000") {
		t.Errorf("names say too little: %q", s)
	}
}

func TestKeysRoundTrip(t *testing.T) {
	k := GenerateKey()
	again, err := NewPrivateKey(k.Bytes())
	if err != nil || again.Public() != k.Public() {
		t.Errorf("key changed: %v", err)
	}
	if _, err := NewPrivateKey(make([]byte, 31)); err == nil {
		t.Error("took a short key")
	}
	s := GenerateSecret()
	if again, err := NewSecret(s.Bytes()); err != nil || !again.Equal(s) || s.Equal(Secret{}) {
		t.Errorf("secret changed: %v", err)
	}
	if _, err := NewSecret(nil); err == nil {
		t.Error("took an empty secret")
	}
	if (PrivateKey{}).Bytes() != nil || (PrivateKey{}).Public() != (PublicKey{}) {
		t.Error("the zero key is not empty")
	}
}

func TestConfigErrors(t *testing.T) {
	good := Config{Key: GenerateKey()}
	for _, tt := range []struct {
		want string
		edit func(*Config)
	}{
		{"Key", func(c *Config) { c.Key = PrivateKey{} }},
		{"Protocol", func(c *Config) { c.Protocol = strings.Repeat("x", 256) }},
		{"MaxPeers", func(c *Config) { c.MaxPeers = 257 }},
		{"MaxPeers", func(c *Config) { c.MaxPeers = -1 }},
		{"BulkRate", func(c *Config) { c.BulkRate = -1 }},
		{"Timeout", func(c *Config) { c.Timeout = -1 }},
	} {
		c := good
		tt.edit(&c)
		if _, err := NewEndpoint(new(count), c); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("error %v, want one about %s", err, tt.want)
		}
	}
	if _, err := NewEndpoint(nil, good); err == nil {
		t.Error("took no transport")
	}
	e, err := NewEndpoint(new(count), good)
	if err != nil {
		t.Fatal(err)
	}
	other := GenerateKey().Public()
	if _, err := e.Dial(0, netip.AddrPort{}, other); err == nil {
		t.Error("dialed no address")
	}
	if _, err := e.Dial(0, addrB, good.Key.Public()); err == nil {
		t.Error("dialed itself")
	}
	if _, err := e.Dial(0, addrB, other); err != nil {
		t.Error(err)
	}
	if _, err := e.Dial(0, addrB, other); err != ErrExists {
		t.Errorf("second dial: %v", err)
	}
	e.Close()
	if ev := events(e); len(ev) != 1 || ev[0].Err != ErrClosed {
		t.Errorf("events %v", ev)
	}
	// The zero public key is a low-order point: no session under a known key.
	p, err := e.Dial(0, addrB, PublicKey{})
	if err == nil {
		e.Flush(time.Second)
		b := append([]byte{kindChallenge}, p.nonce[:]...)
		inject(e, addrB, append(b, make([]byte, challengeSize-len(b))...))
		if p.Err() != ErrHandshake {
			t.Errorf("err = %v after dialing a low-order key", p.Err())
		}
	}
	for k, want := range map[EventKind]string{EventConnected: "connected", EventDiverged: "diverged", EventClosed: "closed", 9: "EventKind(9)"} {
		if k.String() != want {
			t.Errorf("%d = %q", k, k)
		}
	}
}

// TestLongSession crosses several key changes with packets lost and late.
func TestLongSession(t *testing.T) {
	p := newPair(t, 1, Link{Delay: 30 * time.Millisecond, Loss: 0.1, Jitter: 40 * time.Millisecond}, nil).connect()
	for _, q := range []*Peer{p.a, p.b} {
		q.out.every, q.in.every = 50, 50
	}
	var got uint64
	for tick := range uint64(1000) {
		p.step(func() {
			if err := p.a.SendCommand(tick, command(0, tick)); err != nil {
				t.Fatal(err)
			}
			for at, data, ok := p.b.RecvCommand(); ok; at, data, ok = p.b.RecvCommand() {
				if !bytes.Equal(data, command(0, at)) {
					t.Fatal("wrong command")
				}
				got++
			}
		})
	}
	if got < 980 || p.a.out.epoch < 15 || p.eb.stats.Forged != 0 {
		t.Errorf("%d ticks over %d keys, stats %+v", got, p.a.out.epoch, p.eb.stats)
	}
	p.a.counter = maxCounter
	p.step(nil)
	if p.a.Err() != ErrExhausted {
		t.Errorf("err = %v at the last counter", p.a.Err())
	}
}
