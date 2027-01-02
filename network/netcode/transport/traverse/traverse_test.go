package traverse_test

import (
	"bytes"
	"net/netip"
	"testing"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/transport/traverse"
)

var (
	serverAddr = netip.MustParseAddrPort("198.51.100.1:3478")
	secret     = []byte("sixteen or more bytes of secret")
	roomA      = traverse.Room{'a'}
	roomB      = traverse.Room{'b'}
	wall       = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
)

// lab is a network with an introducer.
type lab struct {
	t      *testing.T
	net    *netcode.Network
	server *traverse.Server
	now    time.Duration
	nats   int
}

func newLab(t *testing.T, relay bool) *lab {
	t.Helper()
	n, err := netcode.NewNetwork(3, netcode.Link{Delay: 20 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	s, err := traverse.NewServer(n.Port(serverAddr), traverse.ServerConfig{Secret: secret, Relay: relay, Wall: func() time.Time { return wall }})
	if err != nil {
		t.Fatal(err)
	}
	return &lab{t: t, net: n, server: s}
}

func (l *lab) token(room traverse.Room) traverse.Token {
	l.t.Helper()
	tok, err := traverse.IssueToken(secret, room, wall.Add(time.Hour))
	if err != nil {
		l.t.Fatal(err)
	}
	return tok
}

// nat returns a new NAT with its own public address.
func (l *lab) nat(symmetric bool) *traverse.NAT {
	l.nats++
	return traverse.NewNAT(l.net, netip.AddrFrom4([4]byte{203, 0, 113, byte(l.nats)}), symmetric)
}

// peer is a client and what it received.
type peer struct {
	c    *traverse.Client
	key  netcode.PublicKey
	got  [][]byte
	from []netip.AddrPort
}

func (l *lab) client(inner netcode.Transport, tok traverse.Token) *peer {
	l.t.Helper()
	key := netcode.GenerateKey().Public()
	c, err := traverse.NewClient(inner, traverse.ClientConfig{Server: serverAddr, Token: tok, Key: key})
	if err != nil {
		l.t.Fatal(err)
	}
	return &peer{c: c, key: key}
}

// run passes time; the server has nobody to pass datagrams to.
func (l *lab) run(d time.Duration, peers ...*peer) {
	var b [netcode.MaxDatagram]byte
	for until := l.now + d; l.now < until; l.now += 5 * time.Millisecond {
		for n, from, ok := l.server.Receive(l.now, b[:]); ok; n, from, ok = l.server.Receive(l.now, b[:]) {
			_, _ = n, from
		}
		for _, p := range peers {
			for n, from, ok := p.c.Receive(l.now, b[:]); ok; n, from, ok = p.c.Receive(l.now, b[:]) {
				p.got, p.from = append(p.got, bytes.Clone(b[:n])), append(p.from, from)
			}
		}
	}
}

func TestRegister(t *testing.T) {
	l := newLab(t, false)
	nat := l.nat(false)
	a, b := l.client(nat.Host(), l.token(roomA)), l.client(l.nat(false).Host(), l.token(roomA))
	l.run(time.Second, a, b)
	pa, ok := a.c.Public()
	if !ok || pa.Addr() != netip.MustParseAddr("203.0.113.1") || pa.Port() == 0 {
		t.Fatalf("a is at %v, %v", pa, ok)
	}
	if got, ok := b.c.Peer(a.key); !ok || got != pa || len(b.c.Members()) != 1 {
		t.Fatalf("b finds a at %v, %v", got, ok)
	}
	if l.server.Members() != 2 || l.server.Stats().Registered != 2 {
		t.Errorf("%d members, %+v", l.server.Members(), l.server.Stats())
	}
	// A client that goes silent is forgotten, and the others hear of it.
	l.run(40*time.Second, b)
	if _, ok := b.c.Peer(a.key); ok || l.server.Members() != 1 {
		t.Error("a is still a member")
	}
}

// lossy loses the datagrams a transport sends for which drop returns true.
type lossy struct {
	netcode.Transport
	drop func(to netip.AddrPort, b []byte) bool
}

func (l lossy) Send(now time.Duration, to netip.AddrPort, b []byte) error {
	if l.drop(to, b) {
		return nil
	}
	return l.Transport.Send(now, to, b)
}

// A client that lost the list of members gets it with its next renewal.
func TestLostMemberList(t *testing.T) {
	l := newLab(t, false)
	lost := 0
	server, err := traverse.NewServer(lossy{l.net.Port(serverAddr), func(_ netip.AddrPort, b []byte) bool {
		if l.now < time.Second && b[0] == 0xa3 { // the list of members
			lost++
			return true
		}
		return false
	}}, traverse.ServerConfig{Secret: secret, Wall: func() time.Time { return wall }})
	if err != nil {
		t.Fatal(err)
	}
	l.server = server
	a, b := l.client(l.nat(false).Host(), l.token(roomA)), l.client(l.nat(false).Host(), l.token(roomA))
	l.run(time.Second, a, b)
	if _, ok := a.c.Public(); !ok || lost == 0 || len(a.c.Members()) != 0 {
		t.Fatalf("registered %v, lost %d lists, a sees %d members", ok, lost, len(a.c.Members()))
	}
	l.run(traverse.DefaultRefresh, a, b)
	if _, ok := a.c.Peer(b.key); !ok {
		t.Error("a does not find b")
	}
	if _, ok := b.c.Peer(a.key); !ok {
		t.Error("b does not find a")
	}
}

// A client at an address that registers for another room leaves the first,
// and its members hear of it at once.
func TestRegisterAnotherRoom(t *testing.T) {
	l := newLab(t, false)
	host := l.nat(false).Host()
	a, b := l.client(host, l.token(roomA)), l.client(l.nat(false).Host(), l.token(roomA))
	l.run(time.Second, a, b)
	if len(b.c.Members()) != 1 {
		t.Fatalf("b sees %d members", len(b.c.Members()))
	}
	// Another client on the same socket, so at the same address, for room B.
	other := l.client(host, l.token(roomB))
	l.run(time.Second, b, other)
	if _, ok := other.c.Public(); !ok || l.server.Members() != 2 {
		t.Fatalf("not registered: %d members", l.server.Members())
	}
	if _, ok := b.c.Peer(a.key); ok || len(b.c.Members()) != 0 {
		t.Errorf("b still sees %d members of room A", len(b.c.Members()))
	}
}

func TestTokens(t *testing.T) {
	l := newLab(t, true)
	forged, _ := traverse.IssueToken([]byte("another secret of sixteen bytes"), roomA, wall.Add(time.Hour))
	expired, _ := traverse.IssueToken(secret, roomA, wall.Add(-time.Second))
	if _, err := traverse.IssueToken(secret[:8], roomA, wall); err == nil {
		t.Error("a short secret")
	}
	bad := []*peer{l.client(l.nat(false).Host(), forged), l.client(l.nat(false).Host(), expired)}
	a := l.client(l.nat(false).Host(), l.token(roomA))
	other := l.client(l.nat(false).Host(), l.token(roomB))
	l.run(2*time.Second, append(bad, a, other)...)
	for i, p := range bad {
		if _, ok := p.c.Public(); ok {
			t.Errorf("bad token %d registered", i)
		}
	}
	if l.server.Stats().BadToken == 0 || l.server.Members() != 2 {
		t.Errorf("%+v", l.server.Stats())
	}
	if _, ok := other.c.Peer(a.key); ok || len(a.c.Members()) != 0 {
		t.Error("a room sees another")
	}
	// Room B cannot relay into room A, even with the address.
	pa, _ := a.c.Public()
	_ = other.c.Send(l.now, pa, []byte{1, 2, 3})
	l.run(time.Second, a, other)
	if len(a.got) != 0 {
		t.Error("a datagram crossed the NAT from a stranger")
	}
}

// A stranger gets no answer larger than its datagram, and nothing but a
// challenge; the answers to all strangers are bounded.
func TestStrangers(t *testing.T) {
	l := newLab(t, true)
	attacker := l.net.Port(netip.MustParseAddrPort("192.0.2.66:999"))
	sent, answered := 0, 0
	tok := l.token(roomA)
	for i := range 20000 {
		var d []byte
		switch i % 4 {
		case 0: // a registration without cookie
			d = append(append(append([]byte{0xa0}, make([]byte, 8+8+16)...), tok[:]...), make([]byte, 32)...)
		case 1: // a relay without registration
			d = append([]byte{0xa7, 0, 0, 0, 1}, make([]byte, 1000)...)
		case 2:
			d = []byte{0xa4, 0, 0, 0, 1}
		case 3:
			d = []byte{0xa0, 1}
		}
		_ = attacker.Send(l.now, serverAddr, d)
		sent += len(d)
		if i%100 == 0 {
			l.run(5 * time.Millisecond)
			for n, _, ok := attacker.Receive(l.now+time.Second, make([]byte, netcode.MaxDatagram)); ok; n, _, ok = attacker.Receive(l.now+time.Second, make([]byte, netcode.MaxDatagram)) {
				answered += n
				if n > 105 {
					t.Fatalf("an answer of %d bytes", n)
				}
			}
		}
	}
	st := l.server.Stats()
	if l.server.Members() != 0 || st.Strangers == 0 || st.Throttled == 0 || answered > sent/4 {
		t.Errorf("answered %d bytes of %d: %+v", answered, sent, st)
	}
}

// send gives a game datagram to the other's address until it arrives.
func (l *lab) send(from, to *peer, d time.Duration) bool {
	addr, ok := from.c.Peer(to.key)
	if !ok {
		l.t.Fatal("no address of the other")
	}
	want, _ := to.c.Peer(from.key)
	for until := l.now + d; l.now < until; {
		_ = from.c.Send(l.now, addr, []byte{1, 2, 3})
		_ = to.c.Send(l.now, want, []byte{4, 5, 6}) // both sides talk, as sessions do
		l.run(50*time.Millisecond, from, to)
		for i, g := range to.got {
			if bytes.Equal(g, []byte{1, 2, 3}) && to.from[i] == want {
				return true
			}
		}
	}
	return false
}

func TestPunch(t *testing.T) {
	for _, tt := range []struct {
		name        string
		symmetric   [2]bool
		relay, gets bool
		route       traverse.Route
	}{
		{"cone", [2]bool{false, false}, false, true, traverse.Direct},
		{"cone and symmetric", [2]bool{false, true}, true, true, traverse.Relayed},
		{"symmetric", [2]bool{true, true}, true, true, traverse.Relayed},
		{"symmetric without relay", [2]bool{true, true}, false, false, traverse.Relayed},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l := newLab(t, tt.relay)
			a, b := l.client(l.nat(tt.symmetric[0]).Host(), l.token(roomA)), l.client(l.nat(tt.symmetric[1]).Host(), l.token(roomA))
			l.run(time.Second, a, b)
			if got := l.send(a, b, 5*time.Second); got != tt.gets {
				t.Fatalf("arrived: %v; stats %+v", got, l.server.Stats())
			}
			pb, _ := a.c.Peer(b.key)
			if r := a.c.Route(pb); r != tt.route {
				t.Errorf("route %v", r)
			}
			if tt.route == traverse.Relayed && tt.relay && l.server.Stats().Relayed == 0 {
				t.Error("nothing relayed")
			}
		})
	}
}

// losing loses the first datagrams of one kind that a transport sends.
type losing struct {
	netcode.Transport
	kind byte
	left int
}

func (l *losing) Send(now time.Duration, to netip.AddrPort, b []byte) error {
	if l.left > 0 && b[0] == l.kind {
		l.left--
		return nil
	}
	return l.Transport.Send(now, to, b)
}

// A lost request for an introduction is repeated: two players behind cone
// NATs still reach each other directly, although only one of them asks.
func TestLostIntroduction(t *testing.T) {
	for _, relay := range []bool{false, true} {
		l := newLab(t, relay)
		link := &losing{l.nat(false).Host(), 0xa4, 1}
		a, b := l.client(link, l.token(roomA)), l.client(l.nat(false).Host(), l.token(roomA))
		l.run(time.Second, a, b)
		pb, ok := a.c.Peer(b.key)
		if !ok {
			t.Fatal("a does not find b")
		}
		for range 60 { // 3 s, longer than PunchTimeout
			_ = a.c.Send(l.now, pb, []byte{1})
			l.run(50*time.Millisecond, a, b)
		}
		if link.left != 0 {
			t.Fatal("no request was lost")
		}
		if r := a.c.Route(pb); r != traverse.Direct || len(b.got) == 0 {
			t.Errorf("relay %v: route %v, %d datagrams arrived", relay, r, len(b.got))
		}
	}
}

// Without a relay, a way that failed to open, or that the NATs have closed
// since, is opened again: a player who lost the connection comes back. Only
// one player sends, as one who dials does.
func TestReopen(t *testing.T) {
	for _, tt := range []struct {
		name string
		lose func(l *lab, cut *bool, nats []*traverse.NAT, talk func(time.Duration))
	}{
		{"never opened", func(l *lab, cut *bool, _ []*traverse.NAT, talk func(time.Duration)) {
			*cut = true
			talk(3 * time.Second) // longer than PunchTimeout
			*cut = false
		}},
		{"closed", func(l *lab, _ *bool, nats []*traverse.NAT, talk func(time.Duration)) {
			talk(3 * time.Second)
			for _, n := range nats {
				n.Forget()
			}
		}},
		{"closed on one side", func(l *lab, _ *bool, nats []*traverse.NAT, talk func(time.Duration)) {
			talk(3 * time.Second)
			nats[0].Forget() // a is heard, and hears nothing
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l := newLab(t, false)
			cut := false
			nats := []*traverse.NAT{l.nat(false), l.nat(false)}
			link := func(n *traverse.NAT) netcode.Transport {
				return lossy{n.Host(), func(to netip.AddrPort, _ []byte) bool { return cut && to != serverAddr }}
			}
			a, b := l.client(link(nats[0]), l.token(roomA)), l.client(link(nats[1]), l.token(roomA))
			l.run(time.Second, a, b)
			pa, _ := b.c.Peer(a.key)
			pb, ok := a.c.Peer(b.key)
			if !ok {
				t.Fatal("a does not find b")
			}
			talk := func(d time.Duration) {
				for until := l.now + d; l.now < until; {
					_ = a.c.Send(l.now, pb, []byte{1})
					l.run(50*time.Millisecond, a, b)
				}
			}
			tt.lose(l, &cut, nats, talk)
			a.got, b.got = nil, nil
			talk(15 * time.Second)
			if r := a.c.Route(pb); r != traverse.Direct || len(b.got) == 0 {
				t.Fatalf("route %v, %d datagrams arrived", r, len(b.got))
			}
			_ = b.c.Send(l.now, pa, []byte{2})
			l.run(100*time.Millisecond, a, b)
			if len(a.got) == 0 {
				t.Error("no answer arrived")
			}
		})
	}
}

// A way that had to be relayed, and was silent for a while, is relayed again
// at once: a player who dials several others in turn gives each less time than
// PunchTimeout. It still becomes direct when the NATs let it.
func TestRelayAfterSilence(t *testing.T) {
	for _, symmetric := range []bool{true, false} {
		l := newLab(t, true)
		cut := !symmetric
		inner := lossy{l.nat(symmetric).Host(), func(to netip.AddrPort, _ []byte) bool { return cut && to != serverAddr }}
		a, b := l.client(inner, l.token(roomA)), l.client(l.nat(false).Host(), l.token(roomA))
		l.run(time.Second, a, b)
		pa, _ := b.c.Peer(a.key)
		pb, ok := a.c.Peer(b.key)
		if !ok {
			t.Fatal("a does not find b")
		}
		_ = a.c.Send(l.now, pb, []byte{1})
		l.run(12*time.Second, a, b)
		cut, a.got, b.got = false, nil, nil
		_ = a.c.Send(l.now, pb, []byte{2})
		l.run(100*time.Millisecond, a, b)
		_ = b.c.Send(l.now, pa, []byte{3})
		l.run(100*time.Millisecond, a, b)
		if len(a.got) != 1 || len(b.got) != 1 {
			t.Fatalf("symmetric %v: %d and %d datagrams arrived", symmetric, len(a.got), len(b.got))
		}
		l.run(traverse.DefaultPunchTimeout, a, b)
		want := traverse.Direct
		if symmetric {
			want = traverse.Relayed
		}
		if r, s := a.c.Route(pb), b.c.Route(pa); r != want || s != want {
			t.Errorf("symmetric %v: routes %v and %v", symmetric, r, s)
		}
	}
}

// Relayed game traffic, at the rate a session sends, is held to the relay's
// byte budget only. It leaves the control budget for the registrations and
// introductions the member still has to send: here A introduces itself to a
// newcomer while it relays to B.
func TestRelaySparesControl(t *testing.T) {
	l := newLab(t, true)
	a, b := l.client(l.nat(true).Host(), l.token(roomA)), l.client(l.nat(true).Host(), l.token(roomA))
	l.run(time.Second, a, b)
	if !l.send(a, b, 5*time.Second) {
		t.Fatal("no relay")
	}
	pa, _ := b.c.Peer(a.key)
	pb, _ := a.c.Peer(b.key)
	before := l.server.Stats()
	var c *peer
	for i := range 600 { // 6 s at 100 datagrams a second each way
		if i == 300 {
			c = l.client(l.nat(false).Host(), l.token(roomA))
		}
		_ = a.c.Send(l.now, pb, make([]byte, 100))
		_ = b.c.Send(l.now, pa, make([]byte, 100))
		if c == nil {
			l.run(10*time.Millisecond, a, b)
			continue
		}
		if pc, ok := a.c.Peer(c.key); i >= 400 && ok {
			_ = a.c.Send(l.now, pc, []byte{7}) // the first introduces the newcomer
		}
		l.run(10*time.Millisecond, a, b, c)
	}
	after := l.server.Stats()
	if after.Throttled != before.Throttled || after.Relayed-before.Relayed < 1000 || after.Registered != before.Registered+1 {
		t.Errorf("before %+v, after %+v", before, after)
	}
}

func TestRelayLimits(t *testing.T) {
	l := newLab(t, true)
	a, b := l.client(l.nat(true).Host(), l.token(roomA)), l.client(l.nat(true).Host(), l.token(roomA))
	l.run(time.Second, a, b)
	if !l.send(a, b, 5*time.Second) {
		t.Fatal("no relay")
	}
	pb, _ := a.c.Peer(b.key)
	if a.c.Send(l.now, pb, make([]byte, netcode.MTU+1)) == nil {
		t.Error("sent over MTU")
	}
	// A member that relays more than its rate is cut short.
	before := l.server.Stats().Throttled
	for range 2000 {
		_ = a.c.Send(l.now, pb, make([]byte, netcode.MTU))
	}
	l.run(100*time.Millisecond, a, b)
	if l.server.Stats().Throttled == before || len(b.got) > 400 {
		t.Errorf("%d arrived, %+v", len(b.got), l.server.Stats())
	}
}

// A client that many others visited remembers only those who are there, and
// those who just left. Its Poll allocates nothing.
func TestRoutesOfGuestsWhoLeft(t *testing.T) {
	l := newLab(t, false)
	host := l.client(l.nat(false).Host(), l.token(roomA))
	l.run(time.Second, host)
	const guests = 12
	for range guests {
		g := l.client(l.nat(false).Host(), l.token(roomA))
		l.run(time.Second, host, g)
		to, ok := g.c.Peer(host.key)
		if !ok {
			t.Fatal("the guest does not find the host")
		}
		if err := g.c.Send(l.now, to, []byte{1}); err != nil {
			t.Fatal(err)
		}
		l.run(time.Second, host, g)
		if at, _ := host.c.Peer(g.key); host.c.Route(at) != traverse.Direct {
			t.Fatal("no way to the guest")
		}
		l.run(20*time.Second, host)
	}
	if n := host.c.Routes(); n > 3 {
		t.Errorf("%d routes after %d guests came and went", n, guests)
	}
	if n := testing.AllocsPerRun(100, func() { host.c.Poll(l.now) }); n != 0 {
		t.Errorf("Poll allocates %g times", n)
	}
}
