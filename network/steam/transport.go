package steam

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/steam/internal/steamlib"
)

// TransportConfig sets up a [Transport].
type TransportConfig struct {
	// Channel separates several transports of a game. Both ends use the same.
	Channel int
	// Accept says whether to take messages from a player that this end has
	// not sent anything to. Nil refuses all, which suits an end that dials. A
	// host accepts the members of its lobby. It is called on Steam's thread
	// and may call the methods of the client.
	Accept func(ID) bool
}

// Transport carries the datagrams of a [netcode.Endpoint] between players
// through Steam, which finds a direct way or relays them, and does not show
// the players' addresses to each other. Peers have the address that [Address]
// makes of their Steam ID.
type Transport struct {
	session *Session
	cfg     TransportConfig

	mu       sync.Mutex
	closed   bool
	out, in  []packet
	flushing bool // a flush is on its way to the thread
	polled   time.Duration
	peers    []ID
}

type packet struct {
	peer ID
	data []byte
}

var _ netcode.Transport = (*Transport)(nil)

const (
	maxPackets = 4096 // waiting in one direction
	// Unreliable, without waiting for more to send, and starting over after
	// a lost connection, as netcode notices those itself.
	sendFlags = 1 | 32
	steamPort = 1
)

var (
	errAddress = errors.New("steam: the address is not one of a Steam ID")
	errFull    = errors.New("steam: too many messages are waiting")
)

// addressPrefix starts the addresses that stand for Steam IDs. It is in the
// range for private networks, so it is never a real address on the internet.
func addressPrefix() [8]byte { return [8]byte{0xfd, 'S', 'T', 'E', 'A', 'M'} }

// Address returns the address of a player or server, for [netcode.Endpoint.Dial].
func Address(id ID) netip.AddrPort {
	prefix := addressPrefix()
	return netip.AddrPortFrom(netip.AddrFrom16([16]byte(binary.BigEndian.AppendUint64(prefix[:], uint64(id)))), steamPort)
}

// AddressID returns the Steam ID of an address, as in [netcode.Peer.Addr]. Steam has
// checked it, so it says who a peer is.
func AddressID(a netip.AddrPort) (ID, bool) {
	b := a.Addr().As16()
	if prefix := addressPrefix(); !a.Addr().Is6() || a.Port() != steamPort || [8]byte(b[:8]) != prefix {
		return 0, false
	}
	id := ID(binary.BigEndian.Uint64(b[8:]))
	return id, id != 0
}

// Transport opens a transport. Steam's relays take a few seconds to be ready,
// so call it early if the player is going to play online.
func (s *Session) Transport(cfg TransportConfig) (*Transport, error) {
	t := &Transport{session: s, cfg: cfg, polled: -1}
	if err := s.tell("NetworkingUtils.InitRelayNetworkAccess"); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.ContainsFunc(s.transports, func(o *Transport) bool { return o.cfg.Channel == cfg.Channel }) {
		return nil, fmt.Errorf("steam: channel %d is in use", cfg.Channel)
	}
	s.transports = append(s.transports, t)
	return t, nil
}

// RelayReady reports whether Steam's relays can be used.
func (s *Session) RelayReady() bool {
	return get(s, func() bool { return s.lib.Call("NetworkingUtils.GetRelayNetworkStatus", nil).Int() == 100 })
}

// Send implements [netcode.Transport]. It does not wait for Steam.
func (t *Transport) Send(_ time.Duration, to netip.AddrPort, b []byte) error {
	peer, ok := AddressID(to)
	if !ok {
		return errAddress
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return ErrUnavailable
	}
	if len(t.out) >= maxPackets {
		return errFull
	}
	t.out = append(t.out, packet{peer, slices.Clone(b)})
	return t.wake()
}

// wake makes the thread send and receive. t.mu is held.
func (t *Transport) wake() error {
	if t.flushing {
		return nil
	}
	err := t.session.thread.Post(t.flush)
	t.flushing = err == nil
	return err
}

// flush runs on the thread.
func (t *Transport) flush() {
	t.mu.Lock()
	out := t.out
	t.out, t.flushing = nil, false
	for _, p := range out {
		if !slices.Contains(t.peers, p.peer) {
			t.peers = append(t.peers, p.peer)
		}
	}
	t.mu.Unlock()
	if t.session.ended {
		return
	}
	for _, p := range out {
		// A failure is a lost datagram, which netcode sends again.
		t.session.lib.Call("NetworkingMessages.SendMessageToUser", steamlib.Identity(uint64(p.peer)), p.data, uint32(len(p.data)), sendFlags, t.cfg.Channel)
	}
	t.receive()
}

// receive runs on the thread, with the callbacks and after sending.
func (t *Transport) receive() {
	for range maxPackets / 64 {
		if n := t.session.lib.Receive(t.cfg.Channel, func(from uint64, data []byte) {
			t.mu.Lock()
			defer t.mu.Unlock()
			if !t.closed && len(data) <= netcode.MTU && len(t.in) < maxPackets {
				t.in = append(t.in, packet{ID(from), data})
			}
		}); n < 64 {
			return
		}
	}
}

// Receive implements [netcode.Transport]. Messages arrive with each frame and
// between them when something is sent or received.
func (t *Transport) Receive(now time.Duration, b []byte) (int, netip.AddrPort, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.in) == 0 {
		if !t.closed && now != t.polled {
			t.polled = now
			_ = t.wake()
		}
		return 0, netip.AddrPort{}, false
	}
	p := t.in[0]
	t.in = t.in[1:]
	return copy(b, p.data), Address(p.peer), true
}

// Close sends what is waiting and ends the connections of the transport.
func (t *Transport) Close() error {
	t.mu.Lock()
	t.closed, t.in = true, nil
	t.mu.Unlock()
	s := t.session
	s.mu.Lock()
	s.transports = slices.DeleteFunc(slices.Clone(s.transports), func(o *Transport) bool { return o == t })
	s.mu.Unlock()
	return s.do(func() {
		t.flush() // the last datagrams say goodbye to the peers
		t.mu.Lock()
		peers := t.peers
		t.mu.Unlock()
		for _, p := range peers {
			s.lib.Call("NetworkingMessages.CloseChannelWithUser", steamlib.Identity(uint64(p)), t.cfg.Channel)
		}
	})
}

// sessionRequest answers a player who has sent something for the first time.
func (s *Session) sessionRequest(peer ID) {
	s.mu.Lock()
	transports := s.transports
	s.mu.Unlock()
	for _, t := range transports {
		if peer != 0 && t.cfg.Accept != nil && t.cfg.Accept(peer) {
			t.mu.Lock()
			if !slices.Contains(t.peers, peer) {
				t.peers = append(t.peers, peer)
			}
			t.mu.Unlock()
			s.lib.Call("NetworkingMessages.AcceptSessionWithUser", steamlib.Identity(uint64(peer)))
			return
		}
	}
}
