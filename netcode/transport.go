package netcode

import (
	"net/netip"
	"time"
)

// Transport carries datagrams. It may lose, repeat, reorder, delay or
// damage them. An Endpoint calls it from one goroutine.
//
// Time is the caller's: a transport that simulates a link uses now, one on a
// real network ignores it.
type Transport interface {
	// Send hands over one datagram of at most MTU bytes. It does not keep
	// b. An error means the datagram is lost, nothing more.
	Send(now time.Duration, to netip.AddrPort, b []byte) error
	// Receive copies the next datagram that has arrived by now into b, which
	// has room for MTU bytes. ok is false when there is none. It does not
	// block.
	Receive(now time.Duration, b []byte) (n int, from netip.AddrPort, ok bool)
}
