package traverse

import (
	"net/netip"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
)

// NAT is a router in a [netcode.Network] for tests: the hosts behind it send
// from its public address, and it lets in only datagrams from an address a
// host has sent to through the same mapping. A cone NAT keeps one mapping for
// each host, so hole punching works through it; a symmetric one takes a new
// mapping, with a new port, for each destination, so it does not.
type NAT struct {
	net       *netcode.Network
	public    netip.Addr
	symmetric bool
	port      uint16
	hosts     []*inside
}

// NewNAT returns a NAT with a public address in the network.
func NewNAT(n *netcode.Network, public netip.Addr, symmetric bool) *NAT {
	return &NAT{net: n, public: public, symmetric: symmetric, port: 40000}
}

// Host returns the transport of a new host behind the NAT.
func (n *NAT) Host() netcode.Transport {
	h := &inside{nat: n, maps: map[netip.AddrPort]*mapping{}}
	n.hosts = append(n.hosts, h)
	return h
}

// Forget closes the NAT to every address, as a router does after a silence.
// Each is let in again once a host sends to it. The mappings stay.
func (n *NAT) Forget() {
	for _, h := range n.hosts {
		for _, m := range h.maps {
			clear(m.allowed)
		}
	}
}

type inside struct {
	nat   *NAT
	maps  map[netip.AddrPort]*mapping // by destination when symmetric, else one under the zero address
	order []*mapping
}

type mapping struct {
	port    *netcode.Port
	allowed map[netip.AddrPort]bool
}

func (h *inside) Send(now time.Duration, to netip.AddrPort, b []byte) error {
	key := netip.AddrPort{}
	if h.nat.symmetric {
		key = to
	}
	m := h.maps[key]
	if m == nil {
		h.nat.port++
		m = &mapping{port: h.nat.net.Port(netip.AddrPortFrom(h.nat.public, h.nat.port)), allowed: map[netip.AddrPort]bool{}}
		h.maps[key] = m
		h.order = append(h.order, m)
	}
	m.allowed[to] = true
	return m.port.Send(now, to, b)
}

func (h *inside) Receive(now time.Duration, b []byte) (int, netip.AddrPort, bool) {
	for _, m := range h.order {
		for {
			n, from, ok := m.port.Receive(now, b)
			if !ok {
				break
			}
			if m.allowed[from] {
				return n, from, true
			}
		}
	}
	return 0, netip.AddrPort{}, false
}
