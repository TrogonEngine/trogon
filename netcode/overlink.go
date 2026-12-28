package netcode

import (
	"net/netip"
	"time"
)

// overLink is a transport behind a simulated link.
type overLink struct {
	Transport
	net  *Network
	from *Port
	to   []*Port // one for each address that was sent to
}

// OverLink puts what a transport sends through a [Link] first, drawn from a
// seed. With it on both sides a game over a good line plays as over a bad one.
// It sends when it is asked to receive, so a delay is a few milliseconds longer
// than it says, and what is still under way after the last Poll never leaves:
// go on receiving for the delay after [Endpoint.Close], or the others wait for
// their timeout. It is for tests: it keeps memory for every address.
func OverLink(t Transport, seed uint64, link Link) (Transport, error) {
	n, err := NewNetwork(seed, link)
	if err != nil {
		return nil, err
	}
	return &overLink{Transport: t, net: n, from: n.Port(netip.AddrPort{})}, nil
}

func (o *overLink) Send(now time.Duration, to netip.AddrPort, b []byte) error {
	if o.net.ports[to] == nil {
		o.to = append(o.to, o.net.Port(to))
	}
	return o.from.Send(now, to, b)
}

func (o *overLink) Receive(now time.Duration, b []byte) (int, netip.AddrPort, bool) {
	for _, p := range o.to {
		for n, _, ok := p.Receive(now, b); ok; n, _, ok = p.Receive(now, b) {
			_ = o.Transport.Send(now, p.addr, b[:n]) // lost, as it may be
		}
	}
	return o.Transport.Receive(now, b)
}
