package traverse

import (
	"cmp"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"net/netip"
	"slices"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
)

// Defaults and limits of a [ServerConfig].
const (
	DefaultMaxRooms   = 1024
	DefaultMemberLife = 30 * time.Second
	DefaultRate       = 50        // control datagrams a second from one address
	DefaultRelayRate  = 256 << 10 // relayed bytes a second from one member

	cookieLife = 30 * time.Second
	// strangerRate bounds the answers to addresses that are no members, all
	// together, a second.
	strangerRate = 2000
)

// ServerConfig describes an introducer.
type ServerConfig struct {
	// Secret signs the tokens, at least 16 bytes. Required.
	Secret []byte
	// Relay lets members of one room relay datagrams to each other through
	// the server. Off, members that cannot punch through cannot talk.
	Relay bool
	// MaxRooms bounds the rooms, DefaultMaxRooms when 0. A room has at most
	// MaxMembers.
	MaxRooms int
	// MemberLife is how long a member stays without a word, DefaultMemberLife
	// when 0. Clients refresh their registration more often.
	MemberLife time.Duration
	// Rate is the control datagrams a second one address may send,
	// DefaultRate when 0. RelayRate is the relayed bytes a second of one
	// member, DefaultRelayRate when 0.
	Rate, RelayRate int
	// Wall tells the time for the expiry of tokens. Nil is time.Now.
	Wall func() time.Time
}

// ServerStats counts control datagrams. All but Registered and Relayed were
// dropped or refused.
type ServerStats struct {
	Registered, Relayed uint64
	Malformed           uint64 // too short, too long, or of no known kind
	BadCookie           uint64 // a registration without a cookie of the address
	BadToken            uint64 // forged or expired
	Full                uint64 // no room for the room or the member
	Throttled           uint64 // over a rate
	Strangers           uint64 // from an address that is no member, where it has to be
	NoRelay             uint64 // relaying is off, or the other is in no common room
}

// Server introduces the clients of a room to each other and relays for them.
// It passes datagrams that are not its own through to the caller, so a game
// server's Endpoint can share its transport. It is not safe for concurrent
// use.
type Server struct {
	inner   netcode.Transport
	cfg     ServerConfig
	cookies hash.Hash
	stats   ServerStats

	members  map[netip.AddrPort]*member
	byID     map[uint32]*member
	rooms    map[Room][]*member
	nextID   uint32
	limits   map[netip.AddrPort]*bucket // of members' addresses
	stranger bucket
	swept    time.Duration

	buf [netcode.MaxDatagram]byte
	out [netcode.MaxDatagram]byte
}

type member struct {
	Member
	room  Room
	seen  time.Duration
	relay bucket
}

// NewServer returns an introducer that talks through inner.
func NewServer(inner netcode.Transport, cfg ServerConfig) (*Server, error) {
	switch {
	case inner == nil:
		return nil, errors.New("traverse: no transport")
	case len(cfg.Secret) < minSecret:
		return nil, fmt.Errorf("traverse: a secret of %d bytes, want %d or more", len(cfg.Secret), minSecret)
	case cfg.MaxRooms < 0 || cfg.MemberLife < 0 || cfg.Rate < 0 || cfg.RelayRate < 0:
		return nil, errors.New("traverse: a negative limit")
	}
	cfg.Secret = slices.Clone(cfg.Secret)
	cfg.MaxRooms = cmp.Or(cfg.MaxRooms, DefaultMaxRooms)
	cfg.MemberLife = cmp.Or(cfg.MemberLife, DefaultMemberLife)
	cfg.Rate = cmp.Or(cfg.Rate, DefaultRate)
	cfg.RelayRate = cmp.Or(cfg.RelayRate, DefaultRelayRate)
	if cfg.Wall == nil {
		cfg.Wall = time.Now
	}
	key := make([]byte, 32)
	_, _ = rand.Read(key) // never fails
	return &Server{
		inner: inner, cfg: cfg, cookies: hmac.New(sha256.New, key),
		members: map[netip.AddrPort]*member{}, byID: map[uint32]*member{}, rooms: map[Room][]*member{},
		limits: map[netip.AddrPort]*bucket{}, stranger: bucket{tokens: strangerRate},
	}, nil
}

// Stats returns the counters.
func (s *Server) Stats() ServerStats { return s.stats }

// Members returns how many clients are registered.
func (s *Server) Members() int { return len(s.members) }

// Send implements netcode.Transport.
func (s *Server) Send(now time.Duration, to netip.AddrPort, b []byte) error {
	return s.inner.Send(now, to, b)
}

// Receive implements netcode.Transport. It handles the control datagrams that
// have arrived by now, and returns the first other one.
func (s *Server) Receive(now time.Duration, b []byte) (int, netip.AddrPort, bool) {
	s.sweep(now)
	for {
		n, from, ok := s.inner.Receive(now, s.buf[:])
		if !ok {
			return 0, netip.AddrPort{}, false
		}
		from = netip.AddrPortFrom(from.Addr().Unmap(), from.Port())
		if !control(s.buf[:n]) {
			return copy(b, s.buf[:n]), from, true
		}
		s.handle(now, from, s.buf[:n])
	}
}

func (s *Server) handle(now time.Duration, from netip.AddrPort, b []byte) {
	m := s.members[from]
	if m == nil {
		// Strangers share a budget, and may only register.
		if !s.stranger.take(now, 1, strangerRate, strangerRate) {
			s.stats.Throttled++
			return
		}
		if b[0] != ctlRegister {
			s.stats.Strangers++
			return
		}
	} else {
		// Relayed datagrams have their own budget, of bytes, in relay; they
		// must not use up the control budget the member's registrations and
		// introductions need.
		if b[0] != ctlRelay && !s.limits[from].take(now, 1, float64(s.cfg.Rate), float64(s.cfg.Rate)) {
			s.stats.Throttled++
			return
		}
		m.seen = now
	}
	switch b[0] {
	case ctlRegister:
		s.register(now, from, b)
	case ctlIntroduce:
		s.introduce(now, m, b)
	case ctlRelay:
		s.relay(now, m, b)
	default:
		s.stats.Malformed++
	}
}

func (s *Server) cookie(from netip.AddrPort, nonce, stamp []byte) []byte {
	s.cookies.Reset()
	s.cookies.Write(appendAddr(nil, from))
	s.cookies.Write(nonce)
	s.cookies.Write(stamp)
	return s.cookies.Sum(nil)[:cookieSize]
}

// register answers a registration: with a cookie, or with the address.
func (s *Server) register(now time.Duration, from netip.AddrPort, b []byte) {
	if len(b) != registerSize {
		s.stats.Malformed++
		return
	}
	nonce, stamp, cookie := b[1:9], b[9:17], b[17:17+cookieSize]
	token := Token(b[17+cookieSize : 17+cookieSize+TokenSize])
	key := netcode.PublicKey(b[17+cookieSize+TokenSize:])
	at := time.Duration(binary.BigEndian.Uint64(stamp)) * time.Millisecond
	if !hmac.Equal(cookie, s.cookie(from, nonce, stamp)) || at > now || now-at > cookieLife {
		if s.members[from] == nil && cookie[0]|cookie[1]|cookie[2] != 0 {
			s.stats.BadCookie++
		}
		out := append(s.out[:0], ctlChallenge)
		out = append(out, nonce...)
		out = binary.BigEndian.AppendUint64(out, uint64(now/time.Millisecond))
		out = append(out, s.cookie(from, nonce, out[9:17])...)
		_ = s.inner.Send(now, from, out)
		return
	}
	room, err := token.check(s.cfg.Secret, s.cfg.Wall())
	if err != nil {
		s.stats.BadToken++
		return
	}
	m := s.members[from]
	if m != nil && (m.room != room || m.Key != key) {
		s.leave(m) // another client at the address
		if m.room != room {
			// Its old room hears of it now, even if the new room is full;
			// sweep no longer sees it.
			defer s.announce(now, m.room)
		}
		m = nil
	}
	if m != nil {
		// The last list may have been lost.
		defer s.list(now, room, m)
	} else {
		members := s.rooms[room]
		if i := slices.IndexFunc(members, func(o *member) bool { return o.Key == key }); i >= 0 {
			s.leave(members[i]) // the same client from a new address
			members = s.rooms[room]
		}
		if len(members) >= MaxMembers || members == nil && len(s.rooms) >= s.cfg.MaxRooms {
			s.stats.Full++
			return
		}
		s.nextID++
		m = &member{Member: Member{Key: key, Addr: from, id: s.nextID}, room: room, seen: now,
			relay: bucket{tokens: float64(s.cfg.RelayRate), at: now}}
		s.members[from], s.byID[m.id] = m, m
		s.rooms[room] = append(members, m)
		s.limits[from] = &bucket{tokens: float64(s.cfg.Rate), at: now}
		s.stats.Registered++
		defer s.announce(now, room)
	}
	m.seen = now
	out := append(s.out[:0], ctlRegistered)
	out = append(out, nonce...)
	out = appendAddr(out, from)
	out = binary.BigEndian.AppendUint32(out, m.id)
	_ = s.inner.Send(now, from, out)
}

// announce sends the room's members to each of them.
func (s *Server) announce(now time.Duration, room Room) {
	s.list(now, room, s.rooms[room]...)
}

// list sends the room's members to some of them.
func (s *Server) list(now time.Duration, room Room, to ...*member) {
	members := s.rooms[room]
	out := append(s.out[:0], ctlMembers, byte(len(members)))
	for _, m := range members {
		out = m.appendTo(out)
	}
	for _, m := range to {
		_ = s.inner.Send(now, m.Addr, out)
	}
}

func (s *Server) leave(m *member) {
	delete(s.members, m.Addr)
	delete(s.byID, m.id)
	delete(s.limits, m.Addr)
	rest := slices.DeleteFunc(s.rooms[m.room], func(o *member) bool { return o == m })
	if len(rest) == 0 {
		delete(s.rooms, m.room)
	} else {
		s.rooms[m.room] = rest
	}
}

// sweep forgets members that fell silent, once a second.
func (s *Server) sweep(now time.Duration) {
	if now-s.swept < time.Second {
		return
	}
	s.swept = now
	var changed []Room
	for _, m := range s.members {
		if now-m.seen > s.cfg.MemberLife {
			s.leave(m)
			changed = append(changed, m.room)
		}
	}
	slices.SortFunc(changed, func(a, b Room) int { return slices.Compare(a[:], b[:]) })
	for _, r := range slices.Compact(changed) {
		s.announce(now, r)
	}
}

// introduce tells two members of a room to punch through to each other.
func (s *Server) introduce(now time.Duration, m *member, b []byte) {
	if len(b) != 5 {
		s.stats.Malformed++
		return
	}
	o := s.byID[binary.BigEndian.Uint32(b[1:])]
	if o == nil || o.room != m.room || o == m {
		s.stats.NoRelay++
		return
	}
	for _, p := range [][2]*member{{m, o}, {o, m}} {
		out := p[1].appendTo(append(s.out[:0], ctlPunch))
		_ = s.inner.Send(now, p[0].Addr, out)
	}
}

// relay passes a datagram on to another member of the room.
func (s *Server) relay(now time.Duration, m *member, b []byte) {
	switch {
	case len(b) < relayHead+1 || len(b) > relayHead+netcode.MTU:
		s.stats.Malformed++
		return
	case !s.cfg.Relay:
		s.stats.NoRelay++
		return
	}
	o := s.byID[binary.BigEndian.Uint32(b[1:])]
	switch {
	case o == nil || o.room != m.room || o == m:
		s.stats.NoRelay++
	case !m.relay.take(now, float64(len(b)), float64(s.cfg.RelayRate), float64(s.cfg.RelayRate)):
		s.stats.Throttled++
	default:
		out := append(s.out[:0], ctlRelayed)
		out = binary.BigEndian.AppendUint32(out, m.id)
		out = append(out, b[relayHead:]...)
		_ = s.inner.Send(now, o.Addr, out)
		s.stats.Relayed++
	}
}
