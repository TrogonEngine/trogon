package replicate

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/bits"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/network/netcode"
)

const (
	// DefaultBytesPerSend is about 80 kB a second for each player at 20 sends
	// a second.
	DefaultBytesPerSend = 4096

	hideAt     = 1.25 // times the radius: nothing flickers at the edge
	maxFlight  = 256  // states not answered yet
	maxWaiting = 8    // commands, before the oldest are skipped
	keepQueued = 2
	watchQueue = 60 // calls of NextCommand, before one that always waits is skipped
	overhead   = netcode.MTU - netcode.MaxState
	unknown    = math.MaxUint32 // a version nothing has
)

// ServerConfig describes a [Server].
type ServerConfig struct {
	Store  world.Store
	Layout *Layout
	// Radius is how far a player sees from the place given to
	// [Client.SetView]. With 0 everyone sees everything.
	Radius float32
	// BytesPerSend limits what one Send sends to one player,
	// DefaultBytesPerSend when 0. It is at least one full packet.
	BytesPerSend int
	// Visible, if not nil, can hide an entity in reach from a player, such as
	// one behind a wall or of another team. What is on or in a hidden entity
	// is hidden too. It is not asked about the player's own, nor about what
	// that is on. It runs once a Send for each player and entity in reach,
	// and for the parents of those.
	Visible func(c *Client, e world.Entity) bool
}

// Options say how an entity travels.
type Options struct {
	// Owner is the player whose entity this is, or nil. An owner always sees
	// it, and gets the components that are OwnerOnly.
	Owner *Client
	// Always shows it to everyone at any distance, such as the score.
	Always bool
	// Priority is its share when not everything fits, 1 when 0. Something the
	// player predicts needs more than the rest of what the player owns.
	Priority float32
	// Scene means that the players load it with their scene. When it is
	// destroyed, or loses a component, they all learn so, even those who come
	// later.
	Scene bool
}

// Server sends a world to its players. Its methods must be called from the
// goroutine that runs the endpoint and the world.
type Server struct {
	cfg      ServerConfig
	entities []*entity // in the order of Track
	byID     map[uuid.UUID]*entity
	clients  []*Client
	lastNet  uint32
	sends    uint64
	lastTick uint64
	scratch  []byte
	err      error

	cells  map[cellKey][]*entity // those that only players near them see
	shared []*entity             // those that every player sees
	ended  []*entity             // those that are gone and that players must hear of
}

type entity struct {
	id      uuid.UUID
	net     uint32 // its number in the states
	opt     Options
	handle  world.Entity
	gone    bool
	placed  bool
	at      mgl32.Vec3
	parent  *entity // the tracked one it is relative to, or nil
	encoded uint64  // the Send that filled values
	values  []value

	inCell bool
	cell   cellKey
	slot   int // its place in the cell

	asked   uint64 // the Send in which Visible was asked for asker
	asker   *Client
	visible bool // its answer
}

// value is a component as it was at the last Send that needed it.
type value struct {
	version uint32 // changes with every change; 0: the entity never had it
	present bool
	tooBig  bool // reported
	bytes   []byte
}

// Client is a player of a [Server].
type Client struct {
	server *Server
	peer   *netcode.Peer
	err    error

	seeing bool
	eye    mgl32.Vec3

	ghosts map[uint32]*ghost
	order  []*ghost
	due    []*ghost

	seq     uint64 // of the last state
	flight  []sent // in the order of seq
	spare   [][]item
	items   []item // of the state being written
	buf     []byte
	start   int // where the records begin
	left    int // bytes this Send may still use
	dropped uint64
	crowded bool // the last Send had room for the player's own only

	waiting []command
	free    [][]byte
	applied uint64 // one more than the tick of the last command
	calls   int    // of NextCommand, since the queue was last judged
	least   int    // the fewest commands that waited in one of them

	own     []*entity // the player's entities, as of the Send counted
	counted uint64
}

type command struct {
	tick  uint64
	bytes []byte
}

// ghost is what a player knows of an entity.
type ghost struct {
	e       *entity
	owned   bool
	turn    uint32 // counts the changes of owned
	known   bool   // the player has it, with the right owner
	told    bool   // that is under way
	sent    bool   // anything ever was
	leaving bool
	done    bool    // the player knows that it is gone
	hiding  bool    // the player may know that it is leaving
	there   bool    // the player has it, and where it is
	shown   uint64  // the last Send in which the player should see it
	near    float32 // then, for it or what is on it
	written uint64  // the last Send that told all of it
	waiting bool    // for its parent, or for what is on it
	urgency float32
	late    bool     // an earlier Send had no room for its news
	acked   []uint32 // the version of each component the player has
	latest  []uint32 // the version last sent
	next    int      // the component that the next Send starts with

	// The player must have the parent of whatever the player sees, because the
	// place is relative to it. So a parent comes first and leaves last.
	placedIn uint64 // the last state that said where it is
	on       []ride // its parents, as far as the player may know
	riders   int    // how many rides of others this is
	freed    int    // how many of them end in the state freedIn
	freedIn  uint64
}

// ride is a parent that a player was told of.
type ride struct {
	parent  *entity
	version uint32 // of the component that said so
}

// sent is a state that was not answered yet.
type sent struct {
	seq   uint64
	items []item
}

// item is something a state said.
type item struct {
	g       *ghost
	kind    uint8
	value   bool // a component; otherwise that the entity is there, or left
	placed  bool // it says where the entity is
	index   uint8
	version uint32
	turn    uint32 // of the ghost
}

// NewServer returns a server without players.
func NewServer(config ServerConfig) (*Server, error) {
	switch {
	case config.Store == nil || config.Layout == nil:
		return nil, errors.New("replicate: a server needs a Store and a Layout")
	case !(config.Radius >= 0):
		return nil, errors.New("replicate: Radius must not be negative")
	case config.BytesPerSend < 0:
		return nil, errors.New("replicate: BytesPerSend must not be negative")
	}
	if config.BytesPerSend == 0 {
		config.BytesPerSend = DefaultBytesPerSend
	}
	config.BytesPerSend = max(config.BytesPerSend, netcode.MTU)
	return &Server{cfg: config, byID: map[uuid.UUID]*entity{}, cells: map[cellKey][]*entity{}}, nil
}

// Track starts to show an entity to the players, or changes its options, such
// as the owner of a vehicle. It ends by itself when the entity is destroyed.
// Players who see it also get its parent if that is tracked. One that is not
// has to be in the scene of the players, or they see the entity at a wrong
// place.
func (s *Server) Track(e world.Entity, options Options) error {
	id := s.cfg.Store.ID(e)
	if id == (uuid.UUID{}) {
		return errors.New("replicate: Track of an entity that does not exist")
	}
	if o := options.Owner; o != nil && o.server != s {
		return errors.New("replicate: the owner is no player of this server")
	}
	if options.Priority == 0 {
		options.Priority = 1
	}
	if !(options.Priority > 0) {
		return errors.New("replicate: Priority must be positive")
	}
	if t := s.byID[id]; t != nil && !t.gone {
		t.opt, t.handle = options, e
		return nil
	}
	s.lastNet++
	t := &entity{id: id, net: s.lastNet, opt: options, handle: e, values: make([]value, len(s.cfg.Layout.types))}
	if old := s.byID[id]; old != nil { // the ID came back
		s.entities = slices.DeleteFunc(s.entities, func(x *entity) bool { return x == old })
	}
	s.entities = append(s.entities, t)
	s.byID[id] = t
	return nil
}

// Untrack hides an entity from the players. It stays in the world.
func (s *Server) Untrack(e world.Entity) {
	if t := s.byID[s.cfg.Store.ID(e)]; t != nil && !t.gone {
		s.forget(t)
	}
}

func (s *Server) forget(t *entity) {
	delete(s.byID, t.id)
	s.takeOut(t)
	s.entities = slices.DeleteFunc(s.entities, func(x *entity) bool { return x == t })
	for _, c := range s.clients {
		if g := c.ghosts[t.net]; g != nil {
			g.leave()
		}
	}
}

func (g *ghost) leave() {
	if !g.leaving {
		g.leaving, g.told = true, false
	}
}

// Add starts to show the world to a player whose session is up. From then on
// the server reads the peer's states and commands.
func (s *Server) Add(peer *netcode.Peer) *Client {
	c := &Client{server: s, peer: peer, ghosts: map[uint32]*ghost{}, buf: make([]byte, 0, netcode.MaxState)}
	s.clients = append(s.clients, c)
	return c
}

// Remove forgets a player who left. The entities of the player stay, without
// an owner.
func (s *Server) Remove(c *Client) {
	s.clients = slices.DeleteFunc(s.clients, func(x *Client) bool { return x == c })
	for _, t := range s.entities {
		if t.opt.Owner == c {
			t.opt.Owner = nil
		}
	}
}

// Clients returns the players, in the order of Add. Do not change the slice.
func (s *Server) Clients() []*Client { return s.clients }

// Peer returns the player's session.
func (c *Client) Peer() *netcode.Peer { return c.peer }

// Err returns why the server stopped to show the world to the player, or nil:
// ErrLayout or ErrMalformed. The session is closed then.
func (c *Client) Err() error { return c.err }

// SetView says where the player looks from, in the space of
// world.global_transform. Without it a player sees only what is always shown.
func (c *Client) SetView(at mgl32.Vec3) { c.eye, c.seeing = at, true }

// Skipped returns how many commands were skipped because the player's program
// sent them faster than the server took them.
func (c *Client) Skipped() uint64 { return c.dropped }

// Receive takes what has arrived. Call it after the endpoint's Poll.
func (s *Server) Receive() {
	for _, c := range s.clients {
		c.receive()
	}
}

func (c *Client) receive() {
	if c.err != nil {
		return
	}
	for len(c.waiting) < netcode.CommandWindow {
		tick, b, ok := c.peer.RecvCommand()
		if !ok {
			break
		}
		var room []byte
		if n := len(c.free); n > 0 {
			room, c.free = c.free[n-1], c.free[:n-1]
		}
		c.waiting = append(c.waiting, command{tick, append(room[:0], b...)})
	}
	for {
		b, ok := c.peer.RecvState()
		if !ok {
			return
		}
		r := reader{b: b}
		print, newest, have := r.print(), r.number(), r.take(8)
		switch {
		case r.bad || len(r.b) != 0 || newest > c.seq:
			c.fail(ErrMalformed)
			return
		case print != c.server.cfg.Layout.print:
			c.fail(ErrLayout)
			return
		}
		c.answer(newest, binary.BigEndian.Uint64(have))
	}
}

func (c *Client) fail(err error) {
	c.err = err
	c.peer.Close()
}

// NextCommand returns the player's next command, for the server to call once
// a tick. Without one it returns false: the player's connection is late, and
// the server may let the player go on as before. When commands pile up the
// oldest are skipped, so a program that sends them too fast gains nothing. If
// some always wait, as after a short gap in the connection, one in about 60 is
// skipped until the player's actions are on time again. So a command should say
// what the player holds, not only what was pressed in that tick. The bytes are
// valid until the next call.
func (c *Client) NextCommand() (tick uint64, b []byte, ok bool) {
	n := 1
	if c.calls == 0 || len(c.waiting) < c.least {
		c.least = len(c.waiting)
	}
	c.calls++
	switch {
	case len(c.waiting) > maxWaiting:
		n = len(c.waiting) - keepQueued
		c.calls = 0
	case c.calls == watchQueue:
		// What waited all the time makes up for no late command.
		if c.least > keepQueued {
			n = 2
		}
		c.calls = 0
	}
	c.dropped += uint64(n - 1)
	if len(c.waiting) == 0 {
		return 0, nil, false
	}
	next := c.waiting[n-1]
	for _, w := range c.waiting[:n] {
		c.free = append(c.free, w.bytes)
	}
	c.waiting = slices.Delete(c.waiting, 0, n)
	c.applied = next.tick + 1
	return next.tick, next.bytes, true
}

// answer resolves every state up to newest. The player takes no state that is
// older than its newest, so one without its bit is lost for good.
func (c *Client) answer(newest, have uint64) {
	n := 0
	for ; n < len(c.flight) && c.flight[n].seq <= newest; n++ {
		age := newest - c.flight[n].seq
		c.resolve(c.flight[n].items, age < haveBits && have>>age&1 != 0, age < haveBits)
		c.spare = append(c.spare, c.flight[n].items[:0])
	}
	c.flight = slices.Delete(c.flight, 0, n)
}

// resolve learns that a state arrived or was lost, or, with sure unset, that
// nobody will tell.
func (c *Client) resolve(items []item, arrived, sure bool) {
	for _, it := range items {
		g := it.g
		g.there = g.there || arrived && it.placed
		switch {
		case it.kind <= recordShow && it.turn != g.turn:
			// All of it was sent again when the owner changed.
		case it.value && arrived:
			g.acked[it.index] = it.version
		case it.value:
			if g.latest[it.index] == it.version {
				g.latest[it.index] = unknown
			}
			if !sure {
				g.acked[it.index] = unknown
			}
		case it.kind == recordShow:
			if !g.leaving {
				g.known = g.known || arrived
				g.told = g.known
			}
		case arrived && (it.kind == recordGone || !g.e.gone):
			g.done = true
		default:
			g.told = false
		}
	}
}

// Send tells every player what changed, after the tick with this number. Call
// it every few ticks, such as 20 times a second, before the endpoint's Flush.
// It returns an error if a component is too large to travel, once for each; the
// rest is sent all the same.
func (s *Server) Send(tick uint64) error {
	s.sends++
	s.err = nil
	interval := uint64(1)
	if tick > s.lastTick && s.sends > 1 {
		interval = tick - s.lastTick
	}
	s.lastTick = tick
	s.look()
	for _, c := range s.clients {
		if c.err == nil && c.peer.Connected() {
			c.send(tick, interval)
		}
	}
	return s.err
}

// look finds where the entities are, and which are gone.
func (s *Server) look() {
	store := s.cfg.Store
	for i := 0; i < len(s.entities); i++ {
		t := s.entities[i]
		if t.gone {
			continue
		}
		if !store.Alive(t.handle) {
			t.gone = true
			if !t.opt.Scene {
				s.forget(t)
				i--
				continue
			}
			for _, c := range s.clients {
				// A player who knows that it is out of sight does not know
				// this yet.
				if g := c.ghosts[t.net]; g != nil {
					g.done, g.told = false, false
				}
			}
			continue
		}
		t.placed = false
		if g, ok := store.Get(t.handle, globalTransform).(*world.GlobalTransform); ok && g != nil {
			t.at, t.placed = g.Position, true
		}
	}
	s.link()
	s.sort()
}

// link finds the parents. In a circle one is left out, so that every way up
// ends.
func (s *Server) link() {
	l := s.cfg.Layout
	if l.parent < 0 {
		return
	}
	for _, t := range s.entities {
		if !t.gone {
			t.parent = nil
		}
	}
	id := l.types[l.parent].ID()
	for _, t := range s.entities {
		if t.gone {
			continue
		}
		p, ok := s.cfg.Store.Get(t.handle, id).(*world.Parent)
		if !ok || p == nil {
			continue
		}
		up := s.byID[p.Entity]
		if up == nil || up.gone {
			continue
		}
		for q := up; q != nil; q = q.parent {
			if q == t {
				up = nil
			}
		}
		t.parent = up
	}
}

var globalTransform = world.GlobalTransform{}.Schema().ID

// encode brings the values of an entity up to date, once for each Send.
func (s *Server) encode(t *entity) {
	if t.encoded == s.sends {
		return
	}
	t.encoded = s.sends
	for i, ct := range s.cfg.Layout.types {
		v := &t.values[i]
		p := s.cfg.Store.Get(t.handle, ct.ID())
		if p == nil {
			// The players' scene may have what this one has lost.
			if v.present || v.version == 0 && t.opt.Scene {
				v.present = false
				v.version++
			}
			continue
		}
		s.scratch = ct.AppendState(p, s.scratch[:0], fields)
		if len(s.scratch) > MaxComponent {
			if !v.tooBig {
				v.tooBig = true
				s.err = errors.Join(s.err, fmt.Errorf("replicate: %s of entity %v has %d bytes, at most %d travel", ct.Name(), t.id, len(s.scratch), MaxComponent))
			}
			continue
		}
		v.tooBig = false
		if !v.present || !bytes.Equal(v.bytes, s.scratch) {
			v.present = true
			v.version++
			v.bytes = append(v.bytes[:0], s.scratch...)
		}
	}
}

// reach returns how near an entity is: 1 at the player and 0 at the radius.
func (c *Client) reach(t *entity) float32 {
	r := c.server.cfg.Radius
	if t.opt.Owner == c || t.opt.Always || r == 0 {
		return 1
	}
	if !c.seeing || !t.placed {
		return -1
	}
	return 1 - t.at.Sub(c.eye).Len()/r
}

func (c *Client) visible(t *entity) bool {
	s := c.server
	if s.cfg.Visible == nil || t.opt.Owner == c {
		return true
	}
	if t.asked != s.sends || t.asker != c {
		t.asked, t.asker, t.visible = s.sends, c, s.cfg.Visible(c, t.handle)
	}
	return t.visible
}

// allowed reports whether the player may see an entity in reach. One on
// something hidden has no place to be shown at. The player's own is shown all
// the same, with what it is on.
func (c *Client) allowed(t *entity) bool {
	if t.opt.Owner == c {
		return true
	}
	for ; t != nil; t = t.parent {
		if !c.visible(t) {
			return false
		}
	}
	return true
}

// show notes that the player should see an entity in this Send.
func (c *Client) show(t *entity, near float32) {
	g := c.ghosts[t.net]
	if g == nil {
		g = c.meet(t)
	}
	if g.leaving {
		if g.hiding {
			return // it comes back once the player knows that it left
		}
		g.leaving, g.told = false, g.known
	}
	if g.shown != c.server.sends {
		g.shown, g.near = c.server.sends, near
	}
	g.near = max(g.near, near)
}

// want is the version of a component the player should have.
func (g *ghost) want(l *Layout, i int) uint32 {
	if l.ownerOnly[i] && !g.owned {
		return 0
	}
	return g.e.values[i].version
}

// lacks reports whether a component has to be sent. The owner's are sent until
// they arrived, so that the last command and its outcome come together.
func (g *ghost) lacks(l *Layout, i int) bool {
	if w := g.want(l, i); g.owned {
		return g.acked[i] != w
	} else {
		return g.latest[i] != w
	}
}

// own gives the entity to the player or takes it away. The components travel
// again, because an owner's program may have others: a predicted place, or one
// that it has not shown yet.
func (g *ghost) own(owned bool) {
	g.owned, g.known, g.told = owned, false, false
	g.turn++
	for i, v := range g.e.values {
		if v.version != 0 {
			g.acked[i], g.latest[i] = unknown, unknown
		}
	}
}

func (c *Client) send(tick, interval uint64) {
	s := c.server
	l := s.cfg.Layout
	for _, t := range s.ended {
		if c.ghosts[t.net] == nil {
			c.meet(t).leave()
		}
	}
	c.around(func(t *entity) {
		near := c.reach(t)
		if !(near >= 1-hideAt) { // also a place that is not a number
			return
		}
		if near < 0 {
			if g := c.ghosts[t.net]; g == nil || g.leaving {
				return
			}
		}
		if c.allowed(t) {
			for up := t; up != nil; up = up.parent {
				c.show(up, near)
			}
		}
	})

	leaving := false
	c.due = c.due[:0]
	keep := c.order[:0]
	for _, g := range c.order {
		t := g.e
		g.waiting = false
		if t.gone || g.shown != s.sends {
			g.leave()
		}
		if g.leaving {
			scene := t.gone && t.opt.Scene
			if !scene && (g.done || !g.sent) {
				delete(c.ghosts, t.net)
				continue
			}
			keep = append(keep, g)
			if !g.done && !g.told {
				c.due = append(c.due, g)
				leaving = true
			}
			continue
		}
		keep = append(keep, g)
		s.encode(t)
		if owned := t.opt.Owner == c; owned != g.owned {
			g.own(owned)
		}
		due := !g.told
		for i := 0; i < len(l.types) && !due; i++ {
			due = g.lacks(l, i)
		}
		if !due {
			g.urgency = 0
			continue
		}
		g.late = g.urgency > 0
		g.urgency = min(g.urgency+float32(t.opt.Priority*(.1+max(g.near, 0))), math.MaxFloat32/2)
		c.due = append(c.due, g)
	}
	clear(c.order[len(keep):])
	c.order = keep
	if leaving && l.parent >= 0 {
		c.countRiders()
	}

	slices.SortFunc(c.due, func(a, b *ghost) int {
		if a.leaving && b.leaving && a.riders != b.riders {
			return a.riders - b.riders
		}
		return cmp.Or(cmp.Compare(a.class(), b.class()), cmp.Compare(b.urgency, a.urgency), cmp.Compare(a.e.net, b.e.net))
	})
	c.left = s.cfg.BytesPerSend
	c.begin(tick, interval, c.applied)
	c.writeDue(tick, interval)
	if len(c.items) > 0 || c.left == s.cfg.BytesPerSend {
		c.end() // the first goes even if it is empty: it tells the time
	}
}

// countRiders finds what keeps the player's entities from leaving: others that
// the player may still see on them.
func (c *Client) countRiders() {
	at := c.server.cfg.Layout.parent
	for _, g := range c.order {
		g.riders = 0
	}
	for _, g := range c.order {
		if !g.sent || g.done {
			continue
		}
		version := g.e.values[at].version
		if g.acked[at] == version && g.e.parent != nil { // it may be tracked only since then
			g.board(g.e.parent, version)
		}
		g.settle(at)
		if !g.leaving {
			// A parent that ended leaves it as a root here too.
			g.on = slices.DeleteFunc(g.on, func(r ride) bool { return r.version == version && r.parent != g.e.parent })
		}
		for _, r := range g.on {
			if p := c.ghosts[r.parent.net]; p != nil {
				p.riders++
			}
		}
	}
}

// settle forgets the parents before the one that the player is known to have.
func (g *ghost) settle(at int) {
	if known := g.acked[at]; known != unknown {
		g.on = slices.DeleteFunc(g.on, func(r ride) bool { return r.version < known })
	}
}

// board notes a parent that the player is told of.
func (g *ghost) board(parent *entity, version uint32) {
	if r := (ride{parent, version}); !slices.Contains(g.on, r) {
		g.on = append(g.on, r)
	}
}

// class is the order in which a Send takes what is due.
func (g *ghost) class() int {
	switch {
	case g.leaving:
		return 0
	case g.owned:
		return 1
	}
	return 2
}

// writeDue fills the Send. The player's own come before the others, but take
// no more than half while others wait.
func (c *Client) writeDue(tick, interval uint64) {
	budget := c.server.cfg.BytesPerSend
	n := 0
	for n < len(c.due) && c.due[n].leaving {
		n++
	}
	m := n
	for m < len(c.due) && c.due[m].owned {
		m++
	}
	leaving, own, others := c.due[:n], c.due[n:m], c.due[m:]
	_, ok := c.writeSome(leaving, budget, tick, interval)
	if ok && !c.crowded {
		n, ok = c.writeSome(own, (c.spent()+budget)/2, tick, interval)
		own = own[n:]
	}
	n = 0
	if ok {
		n, ok = c.writeSome(others, budget, tick, interval)
	}
	if ok {
		c.writeSome(own, budget, tick, interval)
	}
	// What is too large for the room beside the player's own goes first in
	// every second Send.
	c.crowded = !c.crowded && n == 0 && len(others) > 0
}

// spent is how much of the budget this Send has used.
func (c *Client) spent() int { return c.server.cfg.BytesPerSend - c.left + len(c.buf) }

// writeSome writes entities until the Send has used limit bytes, and returns
// how many. It reports false when the budget is used up.
func (c *Client) writeSome(due []*ghost, limit int, tick, interval uint64) (int, bool) {
	for i, g := range due {
		if c.spent() >= limit {
			return i, true
		}
		if !c.write(g, tick, interval) {
			return i, false
		}
		if !g.waiting {
			g.urgency = 0
		}
	}
	return len(due), true
}

func (c *Client) meet(t *entity) *ghost {
	n := len(c.server.cfg.Layout.types)
	versions := make([]uint32, 2*n)
	g := &ghost{e: t, owned: t.opt.Owner == c, acked: versions[:n], latest: versions[n:]}
	c.ghosts[t.net] = g
	c.order = append(c.order, g)
	return g
}

func (c *Client) begin(tick, interval, applied uint64) {
	c.seq++
	b := binary.BigEndian.AppendUint32(c.buf[:0], c.server.cfg.Layout.print)
	b = binary.AppendUvarint(b, c.seq)
	b = binary.AppendUvarint(b, tick)
	b = binary.AppendUvarint(b, interval)
	c.buf = binary.AppendUvarint(b, applied)
	c.start = len(c.buf)
	if n := len(c.spare); n > 0 {
		c.items, c.spare = c.spare[n-1], c.spare[:n-1]
	} else {
		c.items = nil
	}
}

func (c *Client) end() {
	c.left -= len(c.buf) + overhead
	if len(c.flight) == maxFlight {
		c.resolve(c.flight[0].items, false, false)
		c.spare = append(c.spare, c.flight[0].items[:0])
		c.flight = slices.Delete(c.flight, 0, 1)
	}
	c.flight = append(c.flight, sent{c.seq, c.items})
	c.items = nil
	_ = c.peer.SendState(c.buf) // a session that just ended needs none
}

// room makes sure that n more bytes fit, in a new state if need be. It reports
// false when the budget is used up.
func (c *Client) room(n int, tick, interval uint64) bool {
	if len(c.buf)+n <= min(netcode.MaxState, c.left-overhead) {
		return true
	}
	if len(c.buf) == c.start || c.left-len(c.buf)-overhead < netcode.MTU {
		return false
	}
	c.end()
	c.begin(tick, interval, 0)
	return true
}

// write tells the player all that is due of one entity, unless it is waiting
// for another. It reports false when the rest has to wait for the next Send.
func (c *Client) write(g *ghost, tick, interval uint64) bool {
	l := c.server.cfg.Layout
	if g.written == c.server.sends {
		return true // something on it needed it earlier
	}
	if g.leaving {
		if !c.room(recordHead, tick, interval) {
			return false
		}
		if g.riders > 0 && (g.freedIn != c.seq || g.freed != g.riders) {
			g.waiting = true
			return true
		}
		for _, r := range g.on {
			if p := c.ghosts[r.parent.net]; p != nil {
				if p.freedIn != c.seq {
					p.freedIn, p.freed = c.seq, 0
				}
				p.freed++
			}
		}
		kind := uint8(recordHide)
		if g.e.gone {
			kind = recordGone
		}
		c.head(g, kind)
		c.items = append(c.items, item{g: g, kind: kind})
		g.sent, g.told, g.hiding = true, true, true
		return true
	}
	var parent *ghost
	if g.e.parent != nil {
		if parent = c.ghosts[g.e.parent.net]; parent == nil {
			g.waiting = true // it left just now, and comes back with the next Send
			return true
		}
	}
	if parent != nil && !parent.told && !parent.leaving && !c.write(parent, tick, interval) {
		return false
	}
	due := g.pending(l)
	// An entity whose news fit into one state come together, so that nobody
	// sees it half made.
	whole := recordHead + maskSize + g.size(l, due)
	if parent != nil && (parent.leaving || !parent.there) {
		// Only in one state can the two not arrive apart.
		if parent.leaving || parent.placedIn != c.seq || len(c.buf)+whole > min(netcode.MaxState, c.left-overhead) {
			g.waiting = true
			return true
		}
	}
	if whole <= netcode.MaxState-stateHead && !c.room(whole, tick, interval) {
		return false
	}
	// Otherwise a Send goes on where the last one had no more room, or what
	// changes all the time would keep out something large for good.
	from := g.next
	if !g.known {
		from = 0
	}
	for due != 0 || !g.told {
		now, next := g.fit(l, due, from, min(netcode.MaxState, c.left-overhead)-len(c.buf)-recordHead-maskSize)
		if now == 0 && !c.room(recordHead+maskSize+g.size(l, g.unit(l, due, next)), tick, interval) {
			g.next = next
			return false
		}
		if now != 0 || due == 0 {
			c.record(g, now)
			due &^= now
		}
		from = next
	}
	g.next, g.written = 0, c.server.sends
	return true
}

// pending has a bit for each component that has to be sent.
func (g *ghost) pending(l *Layout) (mask uint64) {
	for i := range l.types {
		if g.lacks(l, i) {
			mask |= 1 << i
		}
	}
	// Any earlier state may be lost. So nothing appears without its place, and
	// the place and the parent it is relative to travel together until the
	// player has both.
	if place := l.placement(); mask&place != 0 || !g.there {
		for ; place != 0; place &= place - 1 {
			if i := bits.TrailingZeros64(place); g.acked[i] != g.want(l, i) {
				mask |= 1 << i
			}
		}
	}
	return mask
}

// size is the most that these components take in a record.
func (g *ghost) size(l *Layout, mask uint64) (n int) {
	for ; mask != 0; mask &= mask - 1 {
		i := bits.TrailingZeros64(mask)
		n += valueHead
		if v := &g.e.values[i]; v.present && g.want(l, i) != 0 {
			n += len(v.bytes)
		}
	}
	return n
}

// unit returns the components of due that go into the same record as number i:
// a place means nothing without the parent that it is relative to.
func (g *ghost) unit(l *Layout, due uint64, i int) uint64 {
	if i == l.transform || i == l.parent {
		return due & l.placement()
	}
	return due & (1 << i)
}

// fit picks what goes into the next record of at most room bytes, from number
// from on and around. The second result is the first one without room.
func (g *ghost) fit(l *Layout, due uint64, from, room int) (now uint64, next int) {
	for k := range l.types {
		i := (from + k) % len(l.types)
		unit := g.unit(l, due&^now, i)
		if unit == 0 {
			continue
		}
		n := g.size(l, unit)
		if n > room {
			return now, i
		}
		now |= unit
		room -= n
	}
	return now, 0
}

// record writes one record with these components. There is room for it.
func (c *Client) record(g *ghost, mask uint64) {
	l := c.server.cfg.Layout
	kind := uint8(recordUpdate)
	if !g.known {
		kind = recordShow
	}
	c.head(g, kind)
	if kind == recordShow {
		// Without a transform it is nowhere, and that is all there is to say.
		nowhere := l.transform < 0 || !g.e.values[l.transform].present
		if nowhere {
			g.placedIn = c.seq
		}
		c.items = append(c.items, item{g: g, kind: kind, turn: g.turn, placed: nowhere})
		g.told = true
	}
	if p := g.e.parent; p != nil && mask>>l.parent&1 != 0 {
		g.settle(l.parent)
		g.board(p, g.want(l, l.parent))
	}
	g.sent = true
	c.buf = binary.AppendUvarint(c.buf, mask)
	for ; mask != 0; mask &= mask - 1 {
		i := bits.TrailingZeros64(mask)
		version := g.want(l, i)
		if v := &g.e.values[i]; v.present && version != 0 {
			c.buf = binary.AppendUvarint(c.buf, uint64(len(v.bytes))+1)
			c.buf = append(c.buf, v.bytes...)
		} else {
			c.buf = append(c.buf, 0)
		}
		g.latest[i] = version
		if i == l.transform {
			g.placedIn = c.seq
		}
		c.items = append(c.items, item{g: g, value: true, index: uint8(i), version: version, turn: g.turn, placed: i == l.transform})
	}
}

func (c *Client) head(g *ghost, kind uint8) {
	late := uint64(0)
	if g.late {
		late = 1
	}
	c.buf = binary.AppendUvarint(c.buf, uint64(g.e.net)<<3|late<<2|uint64(kind))
	if kind == recordUpdate {
		return
	}
	c.buf = append(c.buf, g.e.id[:]...)
	owned := byte(0)
	if g.owned {
		owned = 1
	}
	c.buf = append(c.buf, owned)
}
