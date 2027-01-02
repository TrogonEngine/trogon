// Package online plays a [rollback.Session] over [netcode]: a host and its
// guests, who may join late, leave, and come back.
//
// A guest sends its commands to the host. The host sends back each tick with
// the commands of all players once it has decided them. A guest that connects
// gets the ticks it lacks on the bulk channel, and simulates them without
// drawing until it has caught up. For older gaps the host can first send a
// confirmed snapshot. Games without a snapshot codec return ErrHistoryExpired
// to a guest whose missing commands have left the retention window.
//
// Everyone sends state hashes of confirmed ticks, and [Game.Tick] fails with
// a [DivergedError] once they differ.
//
// With [Config].Migrate the guests go on when the host leaves: see
// [Migration].
package online

import (
	"crypto/rand"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/rollback"
)

// ErrOtherGame means the host plays another game than the one this guest was
// in. The guest has to start again with a new world.
var ErrOtherGame = errors.New("online: the host plays another game now")

// DivergedError says after which tick two players were in different states
// for the first time, of those whose hashes were compared.
type DivergedError struct {
	Player int
	netcode.Divergence
}

func (e *DivergedError) Error() string {
	return fmt.Sprintf("online: the state of player %d differs after tick %d: %016x here, %016x there", e.Player, e.Tick, e.Local, e.Remote)
}

// Config describes a [Game].
type Config struct {
	// Match identifies the simulation build, rules and playable content.
	// All participants must agree. Zero values are compared literally.
	Match Match
	// AllowJoin is an optional host-side roster check for new connections
	// and reconnects. Keys and endpoint authorization are still required.
	AllowJoin func(player int) bool
	Session   *rollback.Session
	Endpoint  *netcode.Endpoint
	// Keys lists one distinct public key per player, host first. New copies
	// the slice. The host endpoint must authorize the guests.
	Keys []netcode.PublicKey
	// Local is which of them is here, as in [rollback.Config].
	Local int
	// Host is the address of the host, for a guest.
	Host netip.AddrPort
	// CatchUp is the most ticks a guest that is behind simulates in one
	// frame of [Game.Driver], however many ticks are due, or in one call of
	// [Game.Tick]. 0 is 60.
	CatchUp int

	// HistoryTicks bounds the host's command ring. Zero uses DefaultHistoryTicks.
	// The minimum is netcode.CommandWindow and the maximum is 1<<20.
	HistoryTicks int
	// SnapshotInterval optionally captures more often than HistoryTicks.
	// The session rounds it down to a multiple of the checkpoint interval.
	SnapshotInterval uint64
	// SaveSnapshot on the host and LoadSnapshot on each guest enable joins
	// beyond the history window. With Migrate every player needs both, as
	// each may become the host. Save is side-effect free and may run on
	// predicted ticks. Load validates and restores all game state including
	// pending events and commands. Its input is borrowed for the call.
	SaveSnapshot func() ([]byte, error)
	LoadSnapshot func([]byte) error

	// OnHash, if not nil, is called with the state hashes of confirmed ticks,
	// in order.
	OnHash func(rollback.Hash)

	// Migrate, if not nil, lets the guests choose a new host when the host
	// leaves. Every player needs the same one, and every endpoint has to
	// authorize the others.
	Migrate *Migration
}

const (
	idSize = 16
	// game, last known tick, match identifiers, host epoch and leader, last
	// confirmed hash
	helloSize = idSize + 8 + 24 + 8 + 1 + 16
	// game, player, kind, first and last tick, snapshot size, host epoch,
	// leader and first tick
	welcomeSize = idSize + 1 + 1 + 8 + 8 + 4 + 8 + 1 + 8

	redial    = time.Second
	readAhead = 64 << 10

	// A guest runs so far ahead of the host that its commands arrive this
	// many ticks before the host needs them.
	marginMin, marginMax = 1, 3
	marginZero           = 128 // how a margin of 0 is sent
	marginWindow         = 30  // frames over which the host takes the lowest
)

// Game is the part of one player. Install [Game.Driver], or call Tick once for
// each tick that is due from a driver of your own.
type Game struct {
	cfg     Config
	players int
	id      [idSize]byte // of the game; a guest has it from the host
	guests  []guest      // of the host, by player
	start   uint64       // first tick after the initial input delay
	history commandHistory

	// Of a guest.
	peer     *netcode.Peer
	dialed   time.Duration // or last heard from, until it is welcomed
	welcomed bool
	backlog  uint64 // the bulk channel has the ticks up to this one
	in       []byte // of the bulk channel, not used yet
	held     []byte // a tick the session had no room for
	heldTick uint64
	sent     uint64        // the last command that was sent in this session
	steps    int           // to make or, below 0, to leave out
	settle   time.Duration // when the last steps show at the host
	steady   int           // frames after that until steps may change again

	now      time.Duration // of this tick
	commands [][]byte
	buf      []byte

	// Of host migration; see migrate.go.
	leader    int             // the host as far as this one knows
	epoch     epoch           // of the host
	lineage   []epoch         // the hosts so far, oldest first
	hashes    []rollback.Hash // of the last confirmed ticks, a ring
	candidate int             // a guest without host dials this one next
	waiting   bool            // a candidate told this guest to wait
	pending   bool            // this guest waits for enough others to take over
	pendingAt time.Duration   // since when
	unhashed  bool            // the hashes of ticks it was handed are to come
	out       []byte          // of a guest, for the bulk channel
	quorate   bool            // the host had a quorum
	lonely    time.Duration   // since when the host lacks one, or -1
	err       error           // the game cannot go on
}

// guest is how far the host is with one.
type guest struct {
	peer     *netcode.Peer
	in       []byte // its hello
	out      []byte // for the bulk channel
	next     uint64 // the tick to send next, 0 until accepted
	rejected bool   // only send the rejection on this connection
	newest   uint64 // the last tick that came, 0 before the first
	margins  [marginWindow]int8

	// Of a guest that waits for this one to become the host.
	hello   hello
	since   time.Duration // dismissed
	voted   bool          // its hello came, and it waits
	pulling bool          // it sends the ticks this one lacks
	pulled  []byte        // of them, not used yet
	started bool          // to use them
}

// New joins a session to its endpoint. All commands of one tick have to fit a
// message, so [MaxCommand] limits their size.
func New(cfg Config) (*Game, error) {
	g := &Game{cfg: cfg, players: len(cfg.Keys)}
	switch {
	case cfg.Session == nil || cfg.Endpoint == nil:
		return nil, errors.New("online: a game needs a session and an endpoint")
	case g.players < 1 || MaxCommand(g.players) < 1:
		return nil, fmt.Errorf("online: %d players are too many", g.players)
	case cfg.Local < 0 || cfg.Local >= g.players:
		return nil, fmt.Errorf("online: player %d of %d is not there", cfg.Local, g.players)
	case cfg.Session.Players() != g.players || cfg.Session.Local() != cfg.Local:
		return nil, fmt.Errorf("online: player %d of %d does not match session player %d of %d",
			cfg.Local, g.players, cfg.Session.Local(), cfg.Session.Players())
	case cfg.Endpoint.PublicKey() != cfg.Keys[cfg.Local]:
		return nil, fmt.Errorf("online: endpoint identity does not match player %d", cfg.Local)
	case cfg.Local > 0 && (!cfg.Host.IsValid() || cfg.Host.Port() == 0):
		return nil, errors.New("online: a guest needs the address of the host")
	case cfg.Local == 0 && !cfg.Session.Leads() && cfg.Migrate == nil:
		return nil, errors.New("online: without Migrate nobody but player 0 is the host")
	}
	for player, key := range cfg.Keys {
		if key == (netcode.PublicKey{}) {
			return nil, fmt.Errorf("online: player %d has no public key", player)
		}
		if other := slices.Index(cfg.Keys[:player], key); other >= 0 {
			return nil, fmt.Errorf("online: players %d and %d have the same public key", other, player)
		}
	}
	g.cfg.Keys = slices.Clone(cfg.Keys)
	if cfg.CatchUp <= 0 {
		g.cfg.CatchUp = 60
	}
	if err := g.initMigration(); err != nil {
		return nil, err
	}
	g.start = cfg.Session.Known() + 1
	if g.host() {
		if err := g.initHistory(); err != nil {
			return nil, err
		}
		_, _ = rand.Read(g.id[:]) // never fails
		g.guests = make([]guest, g.players)
	} else if cfg.Migrate != nil {
		// A guest keeps what it would need as the host.
		if err := g.initHistory(); err != nil {
			return nil, err
		}
		g.guests = make([]guest, g.players)
	}
	g.dialed = -redial
	g.lonely = -1
	return g, nil
}

// maxPlayers is how many players a message can name: one byte.
const maxPlayers = 256

// MaxCommand is the byte limit per player per tick: all commands of a tick
// fit one [netcode.MaxCommand], after a byte for pacing and the length of
// each, one byte up to 127 and two above. Zero means the player count is
// unsupported. 2 players have 525 bytes each, 8 have 129, 16 have 64 and 32
// have 31.
func MaxCommand(players int) int {
	if players < 1 || players > maxPlayers {
		return 0
	}
	per := (netcode.MaxCommand - 1) / players
	if per-1 < 1<<7 {
		return max(0, per-1)
	}
	return per - 2
}

// appendLength appends the length of a command: n below 1<<7 as one byte,
// else as two with the high bit of the first set.
func appendLength(b []byte, n int) []byte {
	if n < 1<<7 {
		return append(b, byte(n))
	}
	return append(b, byte(n>>8)|0x80, byte(n))
}

func (g *Game) host() bool { return g.cfg.Session.Leads() }

// Connected reports whether a player can be reached: for a guest, whether it
// plays with the host.
func (g *Game) Connected(player int) bool {
	if g.host() {
		return player >= 0 && player < g.players && player != g.cfg.Local && g.guests[player].next > 0
	}
	return player == g.leader && g.welcomed
}

// Host returns the player who is the host, as far as this one knows.
func (g *Game) Host() int { return g.leader }

// Drop ends the host's connection with a guest, for instance one whose state
// went another way. The guest may come back; it is welcomed only if its state
// is on the host's way.
func (g *Game) Drop(player int) {
	if g.host() && player >= 0 && player < g.players && g.guests[player].peer != nil {
		g.guests[player].peer.Close()
	}
}

// Behind returns how many ticks a guest still has to simulate before it
// plays. It is 0 for one that plays.
func (g *Game) Behind() uint64 {
	known := max(g.cfg.Session.Known(), g.backlog)
	return known - min(known, g.cfg.Session.Tick())
}

// Driver returns what runs the ticks of an App, see [core.App.SetTickDriver]:
// one Tick for each that is due, which share one [Config].CatchUp. now is the
// time, and command what the local player does at the moment.
func (g *Game) Driver(now func() time.Duration, command func() []byte) core.TickDriver {
	return func(due int, ticks core.Ticks) error {
		budget := g.cfg.CatchUp
		for range due {
			followed, err := g.tick(ticks, now(), command(), budget)
			if err != nil {
				return err
			}
			budget -= followed
		}
		return nil
	}
}

// Tick takes what has arrived by now, simulates, and sends. Most of the time
// that is one tick more, but a game may also wait, or catch up. The time
// counts as in [netcode.Endpoint.Poll]. Errors of a connection are no errors
// of the game: a guest dials again.
func (g *Game) Tick(ticks core.Ticks, now time.Duration, command []byte) error {
	_, err := g.tick(ticks, now, command, g.cfg.CatchUp)
	return err
}

// tick is Tick with a guest catching up at most catchUp ticks. It returns
// how many it caught up.
func (g *Game) tick(ticks core.Ticks, now time.Duration, command []byte, catchUp int) (followed int, err error) {
	if len(command) > MaxCommand(g.players) {
		return 0, fmt.Errorf("online: a command of %d bytes, the most is %d", len(command), MaxCommand(g.players))
	}
	if g.err != nil {
		return 0, g.err
	}
	g.now = now
	g.cfg.Endpoint.Poll(now)
	defer g.cfg.Endpoint.Flush(now)
	if g.host() {
		err = g.lead(ticks, now, command)
	} else {
		followed, err = g.follow(ticks, now, command, catchUp)
	}
	return followed, errors.Join(err, g.compare())
}

// lead is the tick of the host.
func (g *Game) lead(ticks core.Ticks, now time.Duration, command []byte) error {
	s := g.cfg.Session
	for e, ok := g.cfg.Endpoint.NextEvent(); ok; e, ok = g.cfg.Endpoint.NextEvent() {
		g.event(e)
	}
	for p := range g.guests {
		if q := &g.guests[p]; q.peer != nil {
			if err := g.receive(p, q); err != nil {
				q.peer.Close() // it breaks the rules; that is no fault of ours
			}
		}
	}
	if err := g.quorum(now); err != nil {
		return err
	}
	if _, _, err := s.Step(ticks, command); err != nil {
		return err
	}
	for {
		tick, commands, ok := s.NextTick(g.commands[:0])
		g.commands = commands
		if !ok {
			break
		}
		if tick != g.history.end {
			return fmt.Errorf("online: tick %d was taken from the session elsewhere", tick-1)
		}
		g.history.push(commands)
	}
	for p := range g.guests {
		g.send(&g.guests[p])
	}
	return nil
}

// event takes a connection or its end, of a guest or of one who asks this
// guest to become the host.
func (g *Game) event(e netcode.Event) {
	p := g.player(e.Peer.Key())
	if p < 0 || p == g.cfg.Local || g.guests == nil {
		e.Peer.Close()
		return
	}
	switch e.Kind {
	case netcode.EventConnected:
		if q := &g.guests[p]; q.peer != nil && q.peer != e.Peer {
			q.peer.Close()
		}
		g.guests[p] = guest{peer: e.Peer}
	case netcode.EventClosed:
		if g.guests[p].peer == e.Peer {
			g.guests[p] = guest{}
		}
	}
}

// readHello takes a guest's hello once it is complete.
func (q *guest) readHello() bool {
	if len(q.in) < helloSize {
		var b [helloSize]byte
		q.in = append(q.in, b[:q.peer.RecvBulk(b[:helloSize-len(q.in)])]...)
		if len(q.in) < helloSize {
			return false
		}
		q.hello = parseHello(q.in)
	}
	return true
}

// receive takes what a guest has sent.
func (g *Game) receive(player int, q *guest) error {
	s := g.cfg.Session
	if q.rejected {
		return nil
	}
	if q.next == 0 {
		if !q.readHello() {
			return nil
		}
		g.welcome(player, q)
		if q.rejected {
			return nil
		}
	}
	for tick, c, ok := q.peer.RecvCommand(); ok; tick, c, ok = q.peer.RecvCommand() {
		if len(c) > MaxCommand(g.players) {
			return fmt.Errorf("online: a command of %d bytes", len(c))
		}
		if err := s.Receive(player, tick, c); err != nil {
			return err
		}
		q.newest = tick
	}
	return nil
}

// send gives a guest the ticks it lacks, as far as there is room.
func (g *Game) send(q *guest) {
	if q.peer == nil {
		return
	}
	if len(q.out) > 0 {
		if q.out = q.out[q.peer.SendBulk(q.out):]; len(q.out) == 0 {
			q.out = nil
		}
	}
	if q.next == 0 {
		return
	}
	now := g.cfg.Session.Tick()
	if q.newest > 0 { // else its commands are still on their way
		copy(q.margins[1:], q.margins[:])
		q.margins[0] = int8(max(-marginZero, min(marginZero-1, int64(q.newest)-int64(now))))
	}
	low := q.margins[0]
	for _, m := range q.margins {
		low = min(low, m)
	}
	if q.next < g.history.first {
		// The peer's command window filled and stayed full through an
		// entire rotation. Redial to resume on the bulk channel.
		q.peer.Close()
		return
	}
	for ; q.next < g.history.end; q.next++ {
		g.buf = append(append(g.buf[:0], byte(int(low)+marginZero)), g.history.at(q.next)...)
		if q.peer.SendCommand(q.next, g.buf) != nil {
			return // again in the next frame
		}
	}
}

// follow is the tick of a guest. It returns how many ticks it caught up.
func (g *Game) follow(ticks core.Ticks, now time.Duration, command []byte, catchUp int) (int, error) {
	s := g.cfg.Session
	for e, ok := g.cfg.Endpoint.NextEvent(); ok; e, ok = g.cfg.Endpoint.NextEvent() {
		if e.Peer != g.peer {
			if g.cfg.Migrate != nil {
				g.event(e)
			}
			continue
		}
		switch e.Kind {
		case netcode.EventConnected:
			e.Peer.SendBulk(g.hello().appendTo(nil))
			g.dialed = now // a candidate has Wait to answer
		case netcode.EventClosed:
			g.hangUp()
		}
	}
	if g.cfg.Migrate != nil {
		if err := g.migrate(ticks, now); err != nil || g.host() {
			return 0, err
		}
	} else if g.peer == nil && now-g.dialed >= redial {
		g.dialed = now
		g.peer, _ = g.cfg.Endpoint.Dial(now, g.cfg.Host, g.cfg.Keys[0]) // again in a second
	}
	if err := g.take(ticks, now); err != nil {
		if g.peer != nil {
			g.peer.Close()
		}
		return 0, err
	}
	if g.peer != nil && len(g.out) > 0 {
		g.out = g.out[g.peer.SendBulk(g.out):]
	}
	// The initial handshake must succeed before speculative commands can
	// affect the world. A guest that already joined may predict offline.
	if !g.welcomed && g.id == [idSize]byte{} {
		return 0, nil
	}
	followed := 0
	if from := s.Tick(); s.Known() > from {
		done, err := s.Follow(ticks, catchUp)
		if followed = int(s.Tick() - from); !done || err != nil {
			return followed, err
		}
	}
	if g.Behind() > 0 {
		return followed, nil // more is on its way
	}
	steps := 1
	switch {
	case g.steps > 0:
		extra := min(g.steps, 3)
		g.steps -= extra
		steps += extra
	case g.steps < 0:
		g.steps++
		steps = 0
	}
	if now >= g.settle {
		g.steady--
	}
	for range steps {
		tick, ok, err := s.Step(ticks, command)
		if err != nil {
			return followed, err
		}
		if ok && g.welcomed {
			g.tell(tick, command)
		}
	}
	return followed, nil
}

// tell sends a command. Ticks that were not played here have none.
func (g *Game) tell(tick uint64, command []byte) {
	if g.sent == 0 {
		g.sent = tick - 1
	}
	for ; g.sent < tick; g.sent++ {
		c := command
		if g.sent+1 < tick {
			c = nil
		}
		if g.peer.SendCommand(g.sent+1, c) != nil {
			return // the host hears nothing at the moment, and decides
		}
	}
}

// hangUp forgets the connection to the host.
func (g *Game) hangUp() {
	g.peer, g.welcomed, g.in, g.held, g.sent, g.backlog = nil, false, nil, nil, 0, 0
	g.steps, g.settle, g.steady, g.waiting, g.out = 0, 0, 0, false, nil
}

// take gives the session the ticks that have arrived.
func (g *Game) take(ticks core.Ticks, now time.Duration) error {
	s := g.cfg.Session
	if g.peer == nil {
		return nil
	}
	if !g.welcomed || s.Known() < g.backlog {
		if !g.welcomed {
			if ok, err := g.readWelcome(ticks); !ok || err != nil {
				return err
			}
		}
		g.readBulk(readAhead)
		rest := g.in
		for s.Known() < g.backlog {
			commands, after, err := split(g.commands[:0], rest, g.players)
			if g.commands = commands; errors.Is(err, errShort) {
				break
			} else if err != nil {
				return err
			}
			if err := s.Confirm(s.Known()+1, commands); errors.Is(err, rollback.ErrAhead) {
				break
			} else if err != nil {
				return err
			}
			g.record(s.Known(), commands)
			rest = after
		}
		g.in = g.in[:copy(g.in, rest)]
		if s.Known() < g.backlog {
			return nil
		}
		g.in = nil
	}
	for {
		tick, b := g.heldTick, g.held
		if b == nil {
			var ok bool
			if tick, b, ok = g.peer.RecvCommand(); !ok {
				return nil
			}
		}
		if len(b) == 0 {
			return errors.New("online: the host sent an empty tick")
		}
		commands, after, err := split(g.commands[:0], b[1:], g.players)
		if g.commands = commands; err != nil || len(after) > 0 {
			return fmt.Errorf("online: the host sent a malformed tick %d", tick)
		}
		if err := s.Confirm(tick, commands); errors.Is(err, rollback.ErrAhead) {
			g.heldTick, g.held = tick, append([]byte{}, b...)
			return nil
		} else if err != nil {
			return err
		}
		g.record(tick, commands)
		g.held = nil
		g.pace(int(b[0])-marginZero, now)
	}
}

// pace keeps a guest so far ahead that the host has its commands in time. A
// change shows after a round trip, and once the host's window has passed.
func (g *Game) pace(margin int, now time.Duration) {
	if g.sent == 0 || g.steady > 0 {
		return
	}
	switch {
	case margin < marginMin:
		g.steps = marginMin + 1 - margin
	case margin > marginMax:
		g.steps = marginMin + 1 - margin
	default:
		return
	}
	g.steps = max(-30, min(30, g.steps))
	g.settle = now + g.peer.Stats().RTT
	g.steady = marginWindow + 10
}

// compare sends the hashes of confirmed ticks and looks at the answers.
func (g *Game) compare() error {
	s := g.cfg.Session
	var err error
	check := func(player int, p *netcode.Peer) {
		if d, ok := p.Diverged(); ok && err == nil {
			err = &DivergedError{player, d}
		}
	}
	for h, ok := s.NextHash(); ok; h, ok = s.NextHash() {
		if g.cfg.OnHash != nil {
			g.cfg.OnHash(h)
		}
		g.remember(h)
		if !g.host() {
			if g.welcomed && h.Tick > g.backlog {
				_ = g.peer.SendHash(h.Tick, h.Hash) // a full window skips some
			}
			continue
		}
		for p := range g.guests {
			if q := &g.guests[p]; q.next > 0 && q.peer != nil && h.Tick+1 >= q.next-min(q.next, netcode.CommandWindow) {
				_ = q.peer.SendHash(h.Tick, h.Hash)
			}
		}
	}
	if g.peer != nil {
		check(g.candidate, g.peer)
	}
	for p := range g.guests {
		if g.guests[p].peer != nil && g.guests[p].next > 0 {
			check(p, g.guests[p].peer)
		}
	}
	return err
}

func (g *Game) player(key netcode.PublicKey) int {
	for p, k := range g.cfg.Keys {
		if k == key {
			return p
		}
	}
	return -1
}

// errShort means the bytes end before the commands of a tick do.
var errShort = errors.New("online: a tick cut short")

// split reads the commands of one tick. errShort means b ends before they
// do. Any other error means a length that appendLength does not write, or a
// command over MaxCommand.
func split(dst [][]byte, b []byte, players int) (commands [][]byte, rest []byte, err error) {
	limit := MaxCommand(players)
	for range players {
		if len(b) == 0 {
			return dst, nil, errShort
		}
		head, n := 1, int(b[0])
		if n >= 1<<7 {
			if len(b) < 2 {
				return dst, nil, errShort
			}
			head, n = 2, int(b[0]&0x7f)<<8|int(b[1])
			if n < 1<<7 {
				return dst, nil, errors.New("online: a length of two bytes below 128")
			}
		}
		if n > limit {
			return dst, nil, fmt.Errorf("online: a command of %d bytes, the most is %d", n, limit)
		}
		if len(b) < head+n {
			return dst, nil, errShort
		}
		dst, b = append(dst, b[head:head+n:head+n]), b[head+n:]
	}
	return dst, b, nil
}
