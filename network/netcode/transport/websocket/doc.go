// Package websocket carries a game's datagrams over WebSocket, so that a game
// in a browser can join a server. Browsers cannot send UDP.
//
// A [Server] is an http.Handler and a [netcode.Transport] at once. It stands
// before the server's UDP transport, so that players in browsers and others
// meet in one game:
//
//	ws := websocket.NewServer(udp, websocket.Config{})
//	http.Handle("/play", ws)
//	endpoint, err := netcode.NewEndpoint(ws, config)
//
// A [Client] is the player's transport, in a browser and in other programs
// too, such as one on a network that lets no UDP through:
//
//	c, err := websocket.Dial("wss://example.com/play")
//	endpoint, err := netcode.NewEndpoint(c, config)
//	peer, err := endpoint.Dial(0, websocket.ServerAddr(), serverKey)
//
// The session is the same as over UDP, encrypted from end to end and with the
// server's key checked, also without TLS. A page that came over https may open
// only wss addresses, though, so there the HTTP server needs a certificate.
//
// A connection is for a session: dial with the endpoint right after opening it.
// The server closes one that has no session after ten seconds, and sooner when
// it has no place left for others.
//
// WebSocket runs over TCP, which repeats what was lost before it hands over
// anything newer. After a loss everything waits for about one round trip, so
// prefer UDP where there is a choice.
package websocket

import (
	"errors"
	"net/netip"
	"sync"

	"github.com/trogonengine/trogon/network/netcode"
)

const (
	inboxSize = 512
	// maxWaiting is how many bytes may wait for a slow connection. More are
	// dropped, as a network would.
	maxWaiting = 128 << 10
)

var (
	// ErrClosed means a connection that this side closed.
	ErrClosed = errors.New("websocket: closed")
	// ErrWaiting means a datagram dropped because the connection is not open
	// yet, or too slow.
	ErrWaiting = errors.New("websocket: the connection is not ready")
)

// ServerAddr is the address under which a [Client] reaches its server,
// whatever that is called on the network.
func ServerAddr() netip.AddrPort { return address(0) }

// address returns the address of a connection. It is from 100::/64, which
// RFC 6666 sets aside for addresses that lead nowhere, so no datagram of a
// real network comes from it.
func address(n uint64) netip.AddrPort {
	b := [16]byte{0: 1}
	for i := range 8 {
		b[15-i] = byte(n >> (8 * i))
	}
	return netip.AddrPortFrom(netip.AddrFrom16(b), 1)
}

func isConnection(a netip.AddrPort) bool {
	b := a.Addr().As16()
	return a.Addr().Is6() && [8]byte(b[:8]) == [8]byte{0: 1}
}

// inbox holds what has arrived until the game asks for it.
type inbox struct {
	mu      sync.Mutex
	ring    [inboxSize]packet
	first   int
	size    int
	dropped uint64
}

type packet struct {
	n    int
	from netip.AddrPort
	b    [netcode.MaxDatagram]byte
}

func (q *inbox) put(from netip.AddrPort, b []byte) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.size == len(q.ring) || len(b) > netcode.MaxDatagram {
		q.dropped++
		return
	}
	p := &q.ring[(q.first+q.size)%len(q.ring)]
	p.n, p.from = copy(p.b[:], b), from
	q.size++
}

func (q *inbox) take(b []byte) (int, netip.AddrPort, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.size == 0 {
		return 0, netip.AddrPort{}, false
	}
	p := &q.ring[q.first]
	q.first, q.size = (q.first+1)%len(q.ring), q.size-1
	return copy(b, p.b[:p.n]), p.from, true
}

func (q *inbox) lost() uint64 {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.dropped
}
