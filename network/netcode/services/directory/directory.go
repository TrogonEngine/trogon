// Package directory lists running game servers for compatible clients.
// A trusted host registers its servers in process and serves the read-only
// directory over HTTP. Browsing never contacts a listed game.
package directory

import (
	"cmp"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/online"
)

const (
	// Lease is the lifetime of a registration after the last successful update.
	Lease = 30 * time.Second
	// MaxServers bounds a single complete response for both host and client.
	MaxServers = 4096
)

var (
	ErrCapacity  = errors.New("directory: invalid size or full directory")
	ErrServer    = errors.New("directory: invalid game server details")
	ErrDuplicate = errors.New("directory: address already registered")
	ErrExpired   = errors.New("directory: registration expired or closed")
)

// Server is a public listing. Addr is the game's advertised UDP address and
// Key is the server's public identity. Player counts exclude the dedicated
// server. The game still decides who may join.
type Server struct {
	Name, Region      string
	Addr              netip.AddrPort
	Key               netcode.PublicKey
	Match             online.Match
	Players, Capacity int
}

// Filter requires exact build, rules and content identifiers, including zeros.
// An empty Region includes every region. OpenOnly hides full games.
type Filter struct {
	Match    online.Match
	Region   string
	OpenOnly bool
}

func (f Filter) includes(s Server) bool {
	return f.Match == s.Match && (f.Region == "" || f.Region == s.Region) &&
		(!f.OpenOnly || s.Players < s.Capacity)
}

func validLabel(s string, limit int) bool {
	return len(s) <= limit && utf8.ValidString(s) && strings.TrimSpace(s) == s &&
		strings.IndexFunc(s, unicode.IsControl) < 0
}

func (s Server) valid() bool {
	ip := s.Addr.Addr()
	return s.Addr.Port() > 0 && ip.Zone() == "" && (ip.IsGlobalUnicast() || ip.IsLoopback()) &&
		s.Key != (netcode.PublicKey{}) && s.Name != "" &&
		validLabel(s.Name, 96) && validLabel(s.Region, 64) &&
		s.Players >= 0 && s.Players <= s.Capacity && s.Capacity >= 1 &&
		online.MaxCommand(s.Capacity+1) > 0
}

// Directory is a set of game servers with leases advanced by the host.
// Construct it with New. Its methods and registrations are safe to use
// concurrently.
type Directory struct {
	mu      sync.RWMutex
	limit   int
	servers map[netip.AddrPort]*Registration
}

// New creates a directory with space for 1 to MaxServers registrations.
func New(maxServers int) (*Directory, error) {
	if maxServers < 1 || maxServers > MaxServers {
		return nil, ErrCapacity
	}
	return &Directory{limit: maxServers, servers: make(map[netip.AddrPort]*Registration)}, nil
}

// Registration controls one listing and cannot change a later registration
// at the same address. Keep the returned pointer until the game stops.
type Registration struct {
	dir    *Directory
	server Server
	left   time.Duration
}

// Register advertises a running server. Use a concrete unicast address or a
// loopback address for local games. Each game has its own address and port.
func (d *Directory) Register(s Server) (*Registration, error) {
	s.Addr = netip.AddrPortFrom(s.Addr.Addr().Unmap(), s.Addr.Port())
	if !s.valid() {
		return nil, ErrServer
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.servers[s.Addr] != nil {
		return nil, ErrDuplicate
	}
	if len(d.servers) >= d.limit {
		return nil, ErrCapacity
	}
	s.Name, s.Region = strings.Clone(s.Name), strings.Clone(s.Region)
	r := &Registration{dir: d, server: s, left: Lease}
	d.servers[s.Addr] = r
	return r, nil
}

// Update records the current player count and renews the lease. Invalid
// counts preserve the previous count and leave the lease unchanged.
func (r *Registration) Update(players int) error {
	d := r.dir
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.servers[r.server.Addr] != r {
		return ErrExpired
	}
	if players < 0 || players > r.server.Capacity {
		return ErrServer
	}
	r.server.Players = players
	r.left = Lease
	return nil
}

// Close withdraws the listing. Closing it again or after expiry is harmless.
func (r *Registration) Close() error {
	d := r.dir
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.servers[r.server.Addr] == r {
		delete(d.servers, r.server.Addr)
	}
	return nil
}

// Advance ages all registrations by elapsed and returns the number removed.
// Call it on a host timer. Nonpositive durations do nothing.
func (d *Directory) Advance(elapsed time.Duration) int {
	if elapsed <= 0 {
		return 0
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	before := len(d.servers)
	for addr, r := range d.servers {
		r.left -= elapsed
		if r.left <= 0 {
			delete(d.servers, addr)
		}
	}
	return before - len(d.servers)
}

// List returns a snapshot in region, name and numeric address order.
func (d *Directory) List(f Filter) []Server {
	d.mu.RLock()
	servers := make([]Server, 0)
	for _, r := range d.servers {
		if f.includes(r.server) {
			servers = append(servers, r.server)
		}
	}
	d.mu.RUnlock()
	sortServers(servers)
	return servers
}

func sortServers(servers []Server) {
	slices.SortFunc(servers, func(a, b Server) int {
		return cmp.Or(cmp.Compare(a.Region, b.Region), cmp.Compare(a.Name, b.Name), a.Addr.Compare(b.Addr))
	})
}
