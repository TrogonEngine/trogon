// Package lobby groups authenticated players before launching an online game.
// A Directory lives in a trusted host process. The host supplies the player's
// identity, drives expiry with Advance, and distributes the final roster.
package lobby

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/online"
)

// Lease is the time a member can be silent before the host frees its seat.
const Lease = 30 * time.Second

var (
	ErrCapacity      = errors.New("lobby: no room available")
	ErrQueue         = errors.New("lobby: invalid region or player limits")
	ErrPlayer        = errors.New("lobby: missing player identity")
	ErrAlreadyJoined = errors.New("lobby: player already in a room")
	ErrNoRoom        = errors.New("lobby: room no longer exists")
	ErrFull          = errors.New("lobby: room full")
	ErrNotMember     = errors.New("lobby: player is not in this room")
	ErrNotOwner      = errors.New("lobby: only the owner may start")
	ErrNotReady      = errors.New("lobby: too few players or a member is not ready")
	ErrServerPlayer  = errors.New("lobby: dedicated server is also a player")
)

// Queue selects the rooms shown together and eligible for automatic matching.
// All fields compare exactly. Region is optional and at most 64 UTF-8 bytes.
// Player counts include a player host and exclude a dedicated server. Reserve
// one extra slot for a possible dedicated server when sizing game commands.
type Queue struct {
	Match                  online.Match
	Region                 string
	MinPlayers, MaxPlayers int
}

// Member is a human player. A roster change clears all ready votes.
type Member struct {
	Key   netcode.PublicKey
	Ready bool
}

// Room is a snapshot. Members are in join order, with the owner first.
// Use an ID only with the directory that issued it.
type Room struct {
	ID      uint64
	Queue   Queue
	Members []Member
}

func (r Room) snapshot() Room {
	r.Members = slices.Clone(r.Members)
	return r
}

// Roster is the result of a successful start. Keys is the ordered roster for
// online.Config.Keys. For a dedicated server use Keys[1:] as server.Config.Players.
type Roster struct {
	Match online.Match
	Keys  []netcode.PublicKey
}

// Directory is a bounded in-memory collection of waiting rooms. Create it
// with New. All operations are safe for concurrent use. A player can hold a
// seat in only one waiting room at a time.
type Directory struct {
	mu       sync.RWMutex
	maxRooms int
	lastID   uint64
	rooms    map[uint64]*Room
	leases   map[netcode.PublicKey]time.Duration
}

// New creates a directory that holds at most maxRooms waiting rooms.
func New(maxRooms int) (*Directory, error) {
	if maxRooms < 1 {
		return nil, ErrCapacity
	}
	return &Directory{
		maxRooms: maxRooms,
		rooms:    make(map[uint64]*Room),
		leases:   make(map[netcode.PublicKey]time.Duration),
	}, nil
}

// Room returns the current membership, even if the room is full.
func (d *Directory) Room(id uint64) (Room, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if r := d.rooms[id]; r != nil {
		return r.snapshot(), nil
	}
	return Room{}, ErrNoRoom
}

// List returns open rooms for q in the same order as FindOrCreate.
// Do not expose members' public keys to an anonymous browser.
func (d *Directory) List(q Queue) []Room {
	d.mu.RLock()
	defer d.mu.RUnlock()
	var rooms []Room
	for _, r := range d.rooms {
		if r.available(q) {
			rooms = append(rooms, r.snapshot())
		}
	}
	slices.SortFunc(rooms, compareRooms)
	return rooms
}

func (r *Room) available(q Queue) bool {
	return r.Queue == q && len(r.Members) < q.MaxPlayers
}

// Fill existing groups first, and resolve ties by creation order.
func compareRooms(a, b Room) int {
	return cmp.Or(cmp.Compare(len(b.Members), len(a.Members)), cmp.Compare(a.ID, b.ID))
}

// Create opens a new room owned by player.
func (d *Directory) Create(player netcode.PublicKey, q Queue) (Room, error) {
	return d.place(player, q, false)
}

// FindOrCreate atomically joins the fullest compatible open room (oldest
// first on ties) or creates one if none is open.
func (d *Directory) FindOrCreate(player netcode.PublicKey, q Queue) (Room, error) {
	return d.place(player, q, true)
}

func validQueue(q Queue) bool {
	return q.MinPlayers >= 1 && q.MaxPlayers >= q.MinPlayers && online.MaxCommand(q.MaxPlayers+1) > 0 &&
		len(q.Region) <= 64 && utf8.ValidString(q.Region)
}

func (d *Directory) place(player netcode.PublicKey, q Queue, search bool) (Room, error) {
	if !validQueue(q) {
		return Room{}, ErrQueue
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.canEnter(player); err != nil {
		return Room{}, err
	}
	if search {
		var best *Room
		for _, r := range d.rooms {
			if r.available(q) && (best == nil || compareRooms(*r, *best) < 0) {
				best = r
			}
		}
		if best != nil {
			return d.add(best, player), nil
		}
	}
	if len(d.rooms) >= d.maxRooms || d.lastID == ^uint64(0) {
		return Room{}, ErrCapacity
	}
	d.lastID++
	q.Region = strings.Clone(q.Region)
	r := &Room{ID: d.lastID, Queue: q}
	d.rooms[r.ID] = r
	return d.add(r, player), nil
}

// Join enters a selected room. A mismatched game version returns
// online.ErrMatchMismatch before reserving a seat.
func (d *Directory) Join(id uint64, player netcode.PublicKey, match online.Match) (Room, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	r := d.rooms[id]
	switch {
	case r == nil:
		return Room{}, ErrNoRoom
	case r.Queue.Match != match:
		return Room{}, online.ErrMatchMismatch
	}
	if err := d.canEnter(player); err != nil {
		return Room{}, err
	}
	if len(r.Members) == r.Queue.MaxPlayers {
		return Room{}, ErrFull
	}
	return d.add(r, player), nil
}

func (d *Directory) canEnter(player netcode.PublicKey) error {
	if player == (netcode.PublicKey{}) {
		return ErrPlayer
	}
	if _, found := d.leases[player]; found {
		return ErrAlreadyJoined
	}
	return nil
}

func (d *Directory) add(r *Room, player netcode.PublicKey) Room {
	d.leases[player] = Lease
	r.Members = append(r.Members, Member{Key: player})
	r.resetVotes()
	return r.snapshot()
}

func (r *Room) resetVotes() {
	for i := range r.Members {
		r.Members[i].Ready = false
	}
}

func (d *Directory) member(id uint64, player netcode.PublicKey) (*Room, int, error) {
	r := d.rooms[id]
	if r == nil {
		return nil, 0, ErrNoRoom
	}
	for i, m := range r.Members {
		if m.Key == player {
			return r, i, nil
		}
	}
	return nil, 0, ErrNotMember
}

// SetReady records the player's vote for the current group and renews its lease.
func (d *Directory) SetReady(id uint64, player netcode.PublicKey, ready bool) (Room, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	r, i, err := d.member(id, player)
	if err != nil {
		return Room{}, err
	}
	r.Members[i].Ready = ready
	d.leases[player] = Lease
	return r.snapshot(), nil
}

// Heartbeat renews one member's lease without changing its vote.
func (d *Directory) Heartbeat(id uint64, player netcode.PublicKey) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, _, err := d.member(id, player); err != nil {
		return err
	}
	d.leases[player] = Lease
	return nil
}

// Leave releases a seat. The next member takes over if the owner leaves.
// The last member to leave closes the room.
func (d *Directory) Leave(id uint64, player netcode.PublicKey) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	r, i, err := d.member(id, player)
	if err != nil {
		return err
	}
	delete(d.leases, player)
	r.Members = slices.Delete(r.Members, i, i+1)
	d.changed(r)
	return nil
}

func (d *Directory) changed(r *Room) {
	if len(r.Members) == 0 {
		delete(d.rooms, r.ID)
		return
	}
	r.resetVotes()
}

// Advance ages all leases by elapsed and returns the number of seats freed.
// Call it once per directory from a host timer. Nonpositive durations do nothing.
func (d *Directory) Advance(elapsed time.Duration) int {
	if elapsed <= 0 {
		return 0
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for key := range d.leases {
		d.leases[key] -= elapsed
	}
	return d.expire()
}

// expire frees the seats without time left and returns how many.
func (d *Directory) expire() int {
	before := len(d.leases)
	for _, r := range d.rooms {
		n := len(r.Members)
		r.Members = slices.DeleteFunc(r.Members, func(m Member) bool {
			if d.leases[m.Key] > 0 {
				return false
			}
			delete(d.leases, m.Key)
			return true
		})
		if len(r.Members) != n {
			d.changed(r)
		}
	}
	return before - len(d.leases)
}

// Start consumes a room and releases its seats if the owner calls with enough
// players and every member is ready. A zero server key makes the owner host.
// Otherwise the dedicated server takes slot zero and players start at one.
// The caller owns the roster and handles game startup or retry.
func (d *Directory) Start(id uint64, owner, server netcode.PublicKey) (Roster, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	r := d.rooms[id]
	switch {
	case r == nil:
		return Roster{}, ErrNoRoom
	case r.Members[0].Key != owner:
		return Roster{}, ErrNotOwner
	case len(r.Members) < r.Queue.MinPlayers:
		return Roster{}, ErrNotReady
	}
	keys := make([]netcode.PublicKey, 0, len(r.Members)+1)
	if server != (netcode.PublicKey{}) {
		keys = append(keys, server)
	}
	for _, m := range r.Members {
		if m.Key == server {
			return Roster{}, ErrServerPlayer
		}
		if !m.Ready {
			return Roster{}, ErrNotReady
		}
		keys = append(keys, m.Key)
	}
	delete(d.rooms, id)
	for _, m := range r.Members {
		delete(d.leases, m.Key)
	}
	return Roster{Match: r.Queue.Match, Keys: keys}, nil
}
