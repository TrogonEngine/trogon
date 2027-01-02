package relay

import (
	"bytes"
	"context"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// maxOpening is how many new peers may wait for the server at once.
const maxOpening = 64

// allocation is a TURN allocation whose WriteTo does not wait for the server.
// A client asks it to admit each new IP address before the first datagram
// goes there: for a round trip, or for seconds when the server is silent. A
// goroutine of its own does that; what else is sent there meanwhile is lost.
type allocation struct {
	net.PacketConn
	tasks *core.TaskGroup

	mu      sync.Mutex
	peers   map[netip.Addr]bool // whether the server has admitted it, or is asked
	opening int
}

func newAllocation(conn net.PacketConn) *allocation {
	return &allocation{
		PacketConn: conn,
		tasks:      core.NewTaskGroup(context.Background(), "relay", nil),
		peers:      map[netip.Addr]bool{},
	}
}

func (a *allocation) WriteTo(b []byte, to net.Addr) (int, error) {
	udp, ok := to.(*net.UDPAddr)
	if !ok {
		return a.PacketConn.WriteTo(b, to)
	}
	ip := udp.AddrPort().Addr().Unmap()
	a.mu.Lock()
	admitted, asked := a.peers[ip]
	open := !asked && a.opening < maxOpening
	if open {
		a.peers[ip] = false
		a.opening++
	}
	a.mu.Unlock()
	switch {
	case admitted:
		return a.PacketConn.WriteTo(b, to)
	case !open:
		return len(b), nil
	}
	b = bytes.Clone(b)
	err := a.tasks.Go("admit", func(context.Context) error {
		_, err := a.PacketConn.WriteTo(b, to)
		a.mu.Lock()
		defer a.mu.Unlock()
		a.opening--
		if err != nil {
			delete(a.peers, ip) // the next datagram asks again
		} else {
			a.peers[ip] = true
		}
		return nil
	})
	if err != nil {
		return 0, net.ErrClosed
	}
	return len(b), nil
}

// wait returns when nothing is sent any more. The client has to be closed.
func (a *allocation) wait() error { return a.tasks.Shutdown(time.Second) }
