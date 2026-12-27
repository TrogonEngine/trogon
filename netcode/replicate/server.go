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

	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/netcode"
)

const (
	// DefaultBytesPerSend is about 80 kB a second for each player at 20 sends
	// a second.
	DefaultBytesPerSend = 4096

	hideAt     = 1.25 // times the radius: nothing flickers at the edge
	maxFlight  = 256  // states not answered yet
	maxWaiting = 8    // commands, before the oldest are skipped
	keepQueued = 2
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
	// one behind a wall or of another team. It is not asked about the
	// player's own. It runs for each player and entity in reach.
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
}

type entity struct {
	id      uuid.UUID
	net     uint32 // its number in the states
	opt     Options
	handle  world.Entity
	gone    bool
	placed  bool
	at      mgl32.Vec3
	encoded uint64 // the Send that filled values
	values  []value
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
	done    bool // the player knows that it is gone
	urgency float32
	late    bool     // an earlier Send had no room for its news
	acked   []uint32 // the version of each component the player has
	latest  []uint32 // the version last sent
	next    int      // the component that the next Send starts with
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
	return &Server{cfg: config, byID: map[uuid.UUID]*entity{}}, nil
}

// Track starts to show an entity to the players, or changes its options, such
// as the owner of a vehicle. It ends by itself when the entity is destroyed.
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
// oldest are skipped, so a program that sends them too fast gains nothing. The
// bytes are valid until the next call.
func (c *Client) NextCommand() (tick uint64, b []byte, ok bool) {
	n := 1
	if len(c.waiting) > maxWaiting {
		n = len(c.waiting) - keepQueued
		c.dropped += uint64(n - 1)
	}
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
	f := c.server.cfg.Visible
	return f == nil || t.opt.Owner == c || f(c, t.handle)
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
	for _, t := range s.entities {
		if t.gone {
			if c.ghosts[t.net] == nil {
				c.meet(t).leave()
			}
			continue
		}
		if c.reach(t) >= 0 && c.ghosts[t.net] == nil && c.visible(t) {
			c.meet(t)
		}
	}

	c.due = c.due[:0]
	keep := c.order[:0]
	for _, g := range c.order {
		t := g.e
		near := float32(0)
		if t.gone {
			g.leave()
		} else if !g.leaving {
			if near = c.reach(t); near < 1-hideAt || !c.visible(t) {
				g.leave()
			}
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
		g.urgency = min(g.urgency+float32(t.opt.Priority*(.1+max(near, 0))), math.MaxFloat32/2)
		c.due = append(c.due, g)
	}
	clear(c.order[len(keep):])
	c.order = keep

	slices.SortFunc(c.due, func(a, b *ghost) int {
		return cmp.Or(cmp.Compare(a.class(), b.class()), cmp.Compare(b.urgency, a.urgency), cmp.Compare(a.e.net, b.e.net))
	})
	c.left = s.cfg.BytesPerSend
	c.begin(tick, interval, c.applied)
	c.writeDue(tick, interval)
	if len(c.items) > 0 || c.left == s.cfg.BytesPerSend {
		c.end() // the first goes even if it is empty: it tells the time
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
		g.urgency = 0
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

// write tells the player all that is due of one entity. It reports false when
// the rest has to wait for the next Send.
func (c *Client) write(g *ghost, tick, interval uint64) bool {
	l := c.server.cfg.Layout
	if g.leaving {
		if !c.room(recordHead, tick, interval) {
			return false
		}
		kind := uint8(recordHide)
		if g.e.gone {
			kind = recordGone
		}
		c.head(g, kind)
		c.items = append(c.items, item{g: g, kind: kind})
		g.sent, g.told = true, true
		return true
	}
	due := g.pending(l)
	// An entity whose news fit into one state come together, so that nobody
	// sees it half made.
	whole := recordHead + maskSize + g.size(l, due)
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
	g.next = 0
	return true
}

// pending has a bit for each component that has to be sent.
func (g *ghost) pending(l *Layout) (mask uint64) {
	for i := range l.types {
		if g.lacks(l, i) {
			mask |= 1 << i
		}
	}
	// A place never travels without the parent it is relative to while the
	// state with that parent may be lost.
	if p := l.parent; p >= 0 && l.transform >= 0 && mask>>l.transform&1 != 0 && g.acked[p] != g.want(l, p) {
		mask |= 1 << p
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
		c.items = append(c.items, item{g: g, kind: kind, turn: g.turn})
		g.told = true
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
		c.items = append(c.items, item{g: g, value: true, index: uint8(i), version: version, turn: g.turn})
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
