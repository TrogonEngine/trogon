package server

import (
	"errors"
	"net/netip"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/online"
	"github.com/trogonengine/trogon/network/netcode/services/directory"
)

// Listing describes the public details of a dedicated game. The operator
// serves Directory over HTTP and calls its Advance once per host timer, even
// when several games share it. Listing never changes player authorization.
type Listing struct {
	Directory    *directory.Directory
	Name, Region string
	// Advertise overrides the UDP listen address. Set a concrete IP when
	// listening on all interfaces. A zero port uses the bound socket port.
	Advertise netip.AddrPort
}

type advertisement struct {
	dir   *directory.Directory
	entry directory.Server
	reg   *directory.Registration
	next  time.Duration
}

const heartbeat = directory.Lease / 3

func (l Listing) register(bound netip.AddrPort, key netcode.PublicKey, match online.Match, capacity int) (*advertisement, error) {
	if l.Directory == nil {
		return nil, errors.New("no directory")
	}
	addr := l.Advertise
	if addr == (netip.AddrPort{}) {
		addr = bound
	} else if addr.Port() == 0 {
		addr = netip.AddrPortFrom(addr.Addr(), bound.Port())
	}
	entry := directory.Server{Name: l.Name, Region: l.Region, Addr: addr, Key: key, Match: match, Capacity: capacity}
	reg, err := l.Directory.Register(entry)
	if err != nil {
		return nil, err
	}
	return &advertisement{dir: l.Directory, entry: entry, reg: reg, next: heartbeat}, nil
}

func (a *advertisement) refresh(now time.Duration, players int) error {
	if now < a.next && players == a.entry.Players {
		return nil
	}
	a.next = now + heartbeat
	a.entry.Players = players
	if a.reg != nil {
		if err := a.reg.Update(players); !errors.Is(err, directory.ErrExpired) {
			return err
		}
	}
	// A long pause may have expired this listing. Register afresh without
	// disturbing a different server that has claimed the address meanwhile.
	var err error
	a.reg, err = a.dir.Register(a.entry)
	return err
}

func (a *advertisement) close() {
	if a.reg != nil {
		_ = a.reg.Close()
	}
}
