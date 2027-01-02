package netcode

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"net/netip"
	"time"
)

// Link describes one direction of a simulated connection. The zero Link is
// perfect. Chances are from 0 to 1 and independent for every datagram.
type Link struct {
	Delay  time.Duration // one way
	Jitter time.Duration // up to this much more, evenly spread

	Loss      float64 // chance to vanish
	Duplicate float64 // chance to arrive twice, each with its own delay
	Corrupt   float64 // chance to arrive with one to four bits flipped

	// Reorder is the chance to be held back by up to ReorderDelay more, so
	// that later datagrams overtake. Jitter reorders too when datagrams
	// follow each other closely.
	Reorder      float64
	ReorderDelay time.Duration

	// Bandwidth is in bytes a second, 0 for no limit. Datagrams wait for
	// the ones before them, up to Queue; the next is dropped. Queue 0 means
	// 100 ms.
	Bandwidth int
	Queue     time.Duration
}

func (l Link) validate() error {
	for _, c := range []struct {
		name  string
		value float64
	}{{"Loss", l.Loss}, {"Duplicate", l.Duplicate}, {"Corrupt", l.Corrupt}, {"Reorder", l.Reorder}} {
		if !(c.value >= 0 && c.value <= 1) {
			return fmt.Errorf("netcode: link %s is %v, want 0 to 1", c.name, c.value)
		}
	}
	for _, d := range []struct {
		name  string
		value time.Duration
	}{{"Delay", l.Delay}, {"Jitter", l.Jitter}, {"ReorderDelay", l.ReorderDelay}, {"Queue", l.Queue}} {
		if d.value < 0 || d.value > time.Hour {
			return fmt.Errorf("netcode: link %s is %v, want 0 to 1h", d.name, d.value)
		}
	}
	if l.Bandwidth < 0 {
		return fmt.Errorf("netcode: link Bandwidth is %d, want 0 or more", l.Bandwidth)
	}
	return nil
}

// portBacklog bounds the datagrams under way to one port. More are dropped.
const portBacklog = 1 << 14

// ErrNoRoute is what a simulated Send returns for an address without a port.
var ErrNoRoute = errors.New("netcode: no such address in the simulated network")

// Network is an in-memory network in virtual time. The same seed, links and
// calls give the same arrivals, to the bit. Each direction between two
// addresses draws from its own random sequence, so adding a port does not
// change what happens between the others. It is not safe for concurrent use.
type Network struct {
	seed  uint64
	link  Link
	ports map[netip.AddrPort]*Port
}

// NewNetwork returns a network where every direction behaves like link.
func NewNetwork(seed uint64, link Link) (*Network, error) {
	if err := link.validate(); err != nil {
		return nil, err
	}
	return &Network{seed: seed, link: link, ports: map[netip.AddrPort]*Port{}}, nil
}

// SetLink changes every direction. Datagrams under way are not affected.
func (n *Network) SetLink(link Link) error {
	if err := link.validate(); err != nil {
		return err
	}
	n.link = link
	return nil
}

// Port returns the transport at address and creates it on first use.
func (n *Network) Port(address netip.AddrPort) *Port {
	p := n.ports[address]
	if p == nil {
		p = &Port{net: n, addr: address, routes: map[netip.AddrPort]*route{}}
		n.ports[address] = p
	}
	return p
}

// Port is one address of a Network. It implements Transport.
type Port struct {
	net    *Network
	addr   netip.AddrPort
	routes map[netip.AddrPort]*route // by destination

	queue   []arrival // heap, earliest first
	packets []simPacket
	unused  []int // indexes of packets free for use
	order   uint64
}

// route is the state of one direction.
type route struct {
	rng  *rand.Rand
	busy time.Duration // when the last datagram has left
}

type arrival struct {
	at     time.Duration
	order  uint64 // breaks ties, so the order never depends on the heap
	packet int
}

func (a arrival) before(b arrival) bool {
	return a.at < b.at || a.at == b.at && a.order < b.order
}

type simPacket struct {
	from netip.AddrPort
	n    int
	b    [MaxDatagram]byte
}

// Addr returns the port's address.
func (p *Port) Addr() netip.AddrPort { return p.addr }

func (p *Port) route(to netip.AddrPort) *route {
	r := p.routes[to]
	if r == nil {
		h := fnv.New64a()
		for _, a := range []netip.AddrPort{p.addr, to} {
			ip := a.Addr().As16()
			h.Write(ip[:])
			h.Write(binary.BigEndian.AppendUint16(nil, a.Port()))
		}
		r = &route{rng: rand.New(rand.NewPCG(p.net.seed, h.Sum64()))}
		p.routes[to] = r
	}
	return r
}

// Send implements Transport.
func (p *Port) Send(now time.Duration, to netip.AddrPort, b []byte) error {
	dst := p.net.ports[to]
	if dst == nil {
		return ErrNoRoute
	}
	if len(b) > MaxDatagram {
		return fmt.Errorf("netcode: datagram of %d bytes, the limit is %d", len(b), MaxDatagram)
	}
	link, r := &p.net.link, p.route(to)

	left := now
	if link.Bandwidth > 0 {
		queue := link.Queue
		if queue == 0 {
			queue = 100 * time.Millisecond
		}
		start := max(now, r.busy)
		if start-now > queue {
			return nil
		}
		left = start + time.Duration(len(b))*time.Second/time.Duration(link.Bandwidth)
		r.busy = left
	}
	lost := r.rng.Float64() < link.Loss
	copies := 1
	if r.rng.Float64() < link.Duplicate {
		copies = 2
	}
	for range copies {
		at := left + link.Delay + spread(r.rng, link.Jitter)
		if r.rng.Float64() < link.Reorder {
			at += spread(r.rng, link.ReorderDelay)
		}
		var flips [4]uint32
		flipped := 0
		if r.rng.Float64() < link.Corrupt {
			flipped = 1 + r.rng.IntN(len(flips))
			for i := range flipped {
				flips[i] = r.rng.Uint32()
			}
		}
		if !lost {
			dst.deliver(at, p.addr, b, flips[:flipped])
		}
	}
	return nil
}

func spread(rng *rand.Rand, d time.Duration) time.Duration {
	return time.Duration(rng.Int64N(int64(d) + 1))
}

func (p *Port) deliver(at time.Duration, from netip.AddrPort, b []byte, flips []uint32) {
	if len(p.queue) >= portBacklog {
		return
	}
	var i int
	if last := len(p.unused) - 1; last >= 0 {
		i = p.unused[last]
		p.unused = p.unused[:last]
	} else {
		i = len(p.packets)
		p.packets = append(p.packets, simPacket{})
	}
	s := &p.packets[i]
	s.from, s.n = from, copy(s.b[:], b)
	for _, f := range flips {
		if s.n > 0 {
			bit := f % uint32(s.n*8)
			s.b[bit/8] ^= 1 << (bit % 8)
		}
	}
	p.order++
	p.push(arrival{at, p.order, i})
}

// Receive implements Transport.
func (p *Port) Receive(now time.Duration, b []byte) (int, netip.AddrPort, bool) {
	if len(p.queue) == 0 || p.queue[0].at > now {
		return 0, netip.AddrPort{}, false
	}
	i := p.pop().packet
	s := &p.packets[i]
	n := copy(b, s.b[:s.n])
	p.unused = append(p.unused, i)
	return n, s.from, true
}

// push and pop are container/heap without the boxing, which would allocate.
func (p *Port) push(a arrival) {
	p.queue = append(p.queue, a)
	q := p.queue
	for i := len(q) - 1; i > 0; {
		parent := (i - 1) / 2
		if !q[i].before(q[parent]) {
			break
		}
		q[i], q[parent] = q[parent], q[i]
		i = parent
	}
}

func (p *Port) pop() arrival {
	q := p.queue
	top := q[0]
	last := len(q) - 1
	q[0] = q[last]
	q = q[:last]
	p.queue = q
	for i := 0; ; {
		least := i
		for _, child := range [2]int{2*i + 1, 2*i + 2} {
			if child < len(q) && q[child].before(q[least]) {
				least = child
			}
		}
		if least == i {
			return top
		}
		q[i], q[least] = q[least], q[i]
		i = least
	}
}
