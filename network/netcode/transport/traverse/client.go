package traverse

import (
	"cmp"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net/netip"
	"slices"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
)

// Defaults of a [ClientConfig].
const (
	DefaultPunchTimeout = 2 * time.Second
	DefaultRefresh      = 10 * time.Second

	retry      = 500 * time.Millisecond // between requests to the server that went unanswered
	probeEvery = 100 * time.Millisecond
	reopen     = 10 * time.Second // of silence, after which a way is opened again
)

// ClientConfig describes a client of an introducer.
type ClientConfig struct {
	// Server is the introducer's address. Required: no public server is
	// built in.
	Server netip.AddrPort
	// Token admits the client to a room. Required.
	Token Token
	// Key is the client's netcode identity, by which the others find it.
	Key netcode.PublicKey
	// PunchTimeout is how long two clients try to reach each other before
	// they relay, DefaultPunchTimeout when 0.
	PunchTimeout time.Duration
	// Refresh is how often the client renews its registration,
	// DefaultRefresh when 0. It has to be well within the server's
	// MemberLife, and it keeps the NAT's mapping to the server open.
	Refresh time.Duration
}

// Route is the way datagrams to an address take.
type Route uint8

// The routes. Unknown is that of an address of no member: it is sent to
// directly.
const (
	Unknown  Route = iota
	Punching       // both try to open the way; sent to directly, or through a relay that served before
	Direct         // the other's datagrams have come straight
	Relayed        // through the server
)

func (r Route) String() string {
	if r > Relayed {
		return "invalid"
	}
	return [...]string{"unknown", "punching", "direct", "relayed"}[r]
}

type route struct {
	to    netip.AddrPort
	state Route
	since time.Duration
	relay bool          // to relay while Punching
	probe time.Duration // when the last probe went out
	asks  bool          // whether this client asked for the introduction
	asked time.Duration // when it last did
	heard time.Duration // when the other's last datagram came, or since
}

// restart opens the way again. Where only the relay was left, that carries the
// datagrams meanwhile: one who dials for less than PunchTimeout would never
// get through otherwise.
func (r *route) restart(now time.Duration) {
	*r = route{to: r.to, state: Punching, relay: r.state == Relayed, since: now, heard: now, probe: now - probeEvery}
}

// stale reports whether the way was silent for so long that a NAT may have
// closed it. In a session both sides send, so silence means it is lost.
func (r *route) stale(now time.Duration) bool { return r.state != Punching && now-r.heard >= reopen }

// Client is a transport through which a session reaches the members of its
// room, directly or through the server's relay. It is not safe for concurrent
// use.
type Client struct {
	inner netcode.Transport
	cfg   ClientConfig

	nonce      [8]byte
	stamp      [8]byte
	cookie     [cookieSize]byte
	registered bool
	public     netip.AddrPort
	id         uint32
	asked      time.Duration // the last registration
	members    []Member
	routes     []*route // by address

	buf [netcode.MaxDatagram]byte
	out [netcode.MaxDatagram]byte
}

// NewClient returns a client that talks through inner. It registers when it
// is first used.
func NewClient(inner netcode.Transport, cfg ClientConfig) (*Client, error) {
	switch {
	case inner == nil:
		return nil, errors.New("traverse: no transport")
	case !cfg.Server.IsValid() || cfg.Server.Port() == 0:
		return nil, errors.New("traverse: no server address")
	case cfg.PunchTimeout < 0 || cfg.Refresh < 0:
		return nil, errors.New("traverse: a negative time")
	}
	cfg.Server = netip.AddrPortFrom(cfg.Server.Addr().Unmap(), cfg.Server.Port())
	cfg.PunchTimeout = cmp.Or(cfg.PunchTimeout, DefaultPunchTimeout)
	cfg.Refresh = cmp.Or(cfg.Refresh, DefaultRefresh)
	c := &Client{inner: inner, cfg: cfg, asked: -retry}
	_, _ = rand.Read(c.nonce[:]) // never fails
	return c, nil
}

// Public returns the client's address as the server sees it, once it is
// registered.
func (c *Client) Public() (netip.AddrPort, bool) { return c.public, c.registered }

// Members returns the other clients of the room, as the server last said.
func (c *Client) Members() []Member {
	return slices.DeleteFunc(slices.Clone(c.members), func(m Member) bool { return m.id == c.id })
}

// Peer returns the address at which to dial the member with a key.
func (c *Client) Peer(key netcode.PublicKey) (netip.AddrPort, bool) {
	for _, m := range c.members {
		if m.Key == key && m.id != c.id {
			return m.Addr, true
		}
	}
	return netip.AddrPort{}, false
}

// Route returns the way to an address.
func (c *Client) Route(to netip.AddrPort) Route {
	if r := c.route(to); r != nil {
		return r.state
	}
	return Unknown
}

// Poll registers, renews, asks for introductions and probes. Send and Receive call it; a client that
// does neither for a while calls it itself.
func (c *Client) Poll(now time.Duration) {
	if wait := c.cfg.Refresh; !c.registered && now-c.asked >= retry || c.registered && now-c.asked >= wait {
		c.asked = now
		out := append(c.out[:0], ctlRegister)
		out = append(append(append(out, c.nonce[:]...), c.stamp[:]...), c.cookie[:]...)
		out = append(append(out, c.cfg.Token[:]...), c.cfg.Key[:]...)
		_ = c.inner.Send(now, c.cfg.Server, out)
	}
	for _, r := range c.routes {
		if r.state != Punching {
			continue
		}
		if now-r.since >= c.cfg.PunchTimeout {
			r.state = Relayed
			continue
		}
		if m, ok := c.member(r.to); ok && r.asks && now-r.asked >= retry {
			r.asked = now
			_ = c.inner.Send(now, c.cfg.Server, binary.BigEndian.AppendUint32(append(c.out[:0], ctlIntroduce), m.id))
		}
		if now-r.probe >= probeEvery {
			r.probe = now
			c.probe(now, r.to)
		}
	}
}

func (c *Client) probe(now time.Duration, to netip.AddrPort) {
	_ = c.inner.Send(now, to, append(append(c.out[:0], ctlProbe), c.cfg.Key[:]...))
}

func (c *Client) find(to netip.AddrPort) (int, bool) {
	return slices.BinarySearchFunc(c.routes, to, func(r *route, to netip.AddrPort) int { return r.to.Compare(to) })
}

func (c *Client) route(to netip.AddrPort) *route {
	if i, ok := c.find(to); ok {
		return c.routes[i]
	}
	return nil
}

// prune forgets the ways to those who left. A session may go on with one who is
// no longer a member, so a way in use stays.
func (c *Client) prune(now time.Duration) {
	c.routes = slices.DeleteFunc(c.routes, func(r *route) bool {
		_, here := c.member(r.to)
		return !here && now-r.heard >= reopen
	})
}

func (c *Client) member(addr netip.AddrPort) (Member, bool) {
	for _, m := range c.members {
		if m.Addr == addr && m.id != c.id {
			return m, true
		}
	}
	return Member{}, false
}

// punch starts to open the way to a member.
func (c *Client) punch(now time.Duration, m Member) *route {
	i, ok := c.find(m.Addr)
	if !ok {
		r := &route{to: m.Addr}
		r.restart(now)
		c.routes = slices.Insert(c.routes, i, r)
	}
	return c.routes[i]
}

// Send implements netcode.Transport.
func (c *Client) Send(now time.Duration, to netip.AddrPort, b []byte) error {
	c.Poll(now)
	m, ok := c.member(to)
	if !ok || to == c.cfg.Server {
		return c.inner.Send(now, to, b)
	}
	r := c.route(to)
	if r == nil || r.stale(now) {
		r = c.punch(now, m)
		r.restart(now)
		r.asks, r.asked = true, now-retry
		c.Poll(now) // asks for the introduction, and sends the first probe
	}
	if r.state == Relayed || r.state == Punching && r.relay {
		if len(b) > netcode.MTU {
			return errors.New("traverse: a datagram over MTU")
		}
		out := binary.BigEndian.AppendUint32(append(c.out[:0], ctlRelay), m.id)
		return c.inner.Send(now, c.cfg.Server, append(out, b...))
	}
	return c.inner.Send(now, to, b)
}

// Receive implements netcode.Transport. It handles the control datagrams that
// have arrived by now, and returns the first other one.
func (c *Client) Receive(now time.Duration, b []byte) (int, netip.AddrPort, bool) {
	c.Poll(now)
	for {
		n, from, ok := c.inner.Receive(now, c.buf[:])
		if !ok {
			return 0, netip.AddrPort{}, false
		}
		from = netip.AddrPortFrom(from.Addr().Unmap(), from.Port())
		d := c.buf[:n]
		if !control(d) {
			if r := c.route(from); r != nil {
				r.heard = now
				if r.state == Punching {
					r.state = Direct // it came straight: the way is open
				}
			}
			return copy(b, d), from, true
		}
		if from == c.cfg.Server {
			if n, from, ok := c.fromServer(now, d, b); ok {
				return n, from, true
			}
			continue
		}
		if d[0] == ctlProbe && n == probeSize {
			if m, ok := c.member(from); ok && m.Key == netcode.PublicKey(d[1:]) {
				r := c.punch(now, m)
				r.heard = now
				if r.state != Direct {
					// Answer, in case the other has not heard us yet.
					c.probe(now, from)
					r.state = Direct
				}
			}
		}
	}
}

// fromServer takes a control datagram of the server. It returns a relayed
// game datagram, if it is one.
func (c *Client) fromServer(now time.Duration, d, b []byte) (int, netip.AddrPort, bool) {
	switch {
	case d[0] == ctlChallenge && len(d) == challengeSize && [8]byte(d[1:9]) == c.nonce:
		copy(c.stamp[:], d[9:17])
		copy(c.cookie[:], d[17:])
		c.asked = -retry
		c.registered = false
		c.Poll(now)
	case d[0] == ctlRegistered && len(d) == registeredSize && [8]byte(d[1:9]) == c.nonce:
		c.public, c.id, c.registered = readAddr(d[9:]), binary.BigEndian.Uint32(d[9+addrSize:]), true
	case d[0] == ctlMembers && len(d) >= 2 && len(d) == 2+int(d[1])*memberSize:
		c.members = c.members[:0]
		for i := range int(d[1]) {
			c.members = append(c.members, readMember(d[2+i*memberSize:]))
		}
		c.prune(now)
	case d[0] == ctlPunch && len(d) == punchSize:
		m := readMember(d[1:])
		if mine, ok := c.member(m.Addr); ok && mine.Key == m.Key {
			r := c.punch(now, m)
			switch {
			case r.stale(now):
				r.restart(now) // so does the other
			case r.state == Direct:
				c.probe(now, m.Addr) // the other does not hear us
			}
			c.Poll(now)
		}
	case d[0] == ctlRelayed && len(d) > relayHead:
		id := binary.BigEndian.Uint32(d[1:])
		i := slices.IndexFunc(c.members, func(m Member) bool { return m.id == id })
		if i < 0 {
			return 0, netip.AddrPort{}, false
		}
		m := c.members[i]
		// The other relays: so does this one, unless the way is open. It may
		// still open.
		r := c.punch(now, m)
		r.heard, r.relay = now, true
		return copy(b, d[relayHead:]), m.Addr, true
	}
	return 0, netip.AddrPort{}, false
}
