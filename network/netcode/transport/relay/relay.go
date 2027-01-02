// Package relay attaches standard STUN discovery and UDP TURN allocations
// to netcode.UDP. The game's signaling service exchanges the returned
// endpoints. This is separate from traverse's room and token protocol.
package relay

import (
	"errors"
	"net"
	"net/netip"
	"sync"

	"github.com/trogonengine/trogon/network/netcode"
)

// Client is the subset of a TURN client used to set up relayed play.
// Pion turn.Client satisfies it directly.
type Client interface {
	Listen() error
	Allocate() (net.PacketConn, error)
	Close()
}

// Config selects a STUN server and optionally a TURN allocator. NewClient
// receives the same socket after STUN discovery. Configure credentials
// inside the callback. The returned client must not be listening yet.
type Config struct {
	STUN      string
	NewClient func(net.PacketConn) (Client, error)
}

// Endpoint owns the socket and any associated TURN allocation. Mapped is
// the STUN server's observation of the underlying client socket. When using
// TURN, advertise UDP.Addr() instead.
type Endpoint struct {
	*netcode.UDP
	Mapped netip.AddrPort
	close  func() error
}

func (e *Endpoint) Close() error { return e.close() }

// Open discovers the mapped address on the same socket used for play.
// With NewClient configured it returns a bidirectional relayed transport.
// Its Send never waits for the TURN server: until that has admitted a new
// peer, only the first datagram to it is kept.
func Open(cfg Config) (*Endpoint, error) {
	if cfg.STUN == "" {
		return nil, errors.New("relay: missing STUN server")
	}
	server, err := net.ResolveUDPAddr("udp", cfg.STUN)
	if err != nil {
		return nil, err
	}
	network, local := "udp4", "0.0.0.0:0"
	if server.IP.To4() == nil {
		network, local = "udp6", "[::]:0"
	}
	socket, err := net.ListenPacket(network, local)
	if err != nil {
		return nil, err
	}
	mapped, err := discover(socket, server)
	if err != nil {
		socket.Close()
		return nil, err
	}
	if cfg.NewClient == nil {
		u := netcode.NewUDP(socket)
		return &Endpoint{u, mapped, sync.OnceValue(u.Close)}, nil
	}
	client, err := cfg.NewClient(socket)
	if err != nil {
		socket.Close()
		return nil, err
	}
	fail := func(err error) (*Endpoint, error) { client.Close(); socket.Close(); return nil, err }
	if err = client.Listen(); err != nil {
		return fail(err)
	}
	conn, err := client.Allocate()
	if err != nil {
		return fail(err)
	}
	relay := newAllocation(conn)
	u := netcode.NewUDP(relay)
	return &Endpoint{u, mapped, sync.OnceValue(func() error {
		err := u.Close()
		client.Close()
		socket.Close()
		return errors.Join(err, relay.wait())
	})}, nil
}
