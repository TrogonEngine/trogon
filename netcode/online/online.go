// Package online plays a [rollback.Session] over [netcode]: a host and its
// guests, who may join late, leave, and come back.
//
// A guest sends its commands to the host. The host sends back each tick with
// the commands of all players once it has decided them. A guest that connects
// first gets all ticks it lacks on the bulk channel, and simulates them
// without drawing until it has caught up. So a newcomer needs the same start,
// for instance the same seed, and no copy of the world. One whose process
// still runs lacks only the ticks since it was gone.
//
// Everyone sends state hashes of confirmed ticks, and [Game.Tick] fails with
// a [DivergedError] once they differ.
package online

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"time"

	"github.com/trogonengine/core"
	"github.com/trogonengine/trogon/netcode"
	"github.com/trogonengine/trogon/netcode/rollback"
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
	Session  *rollback.Session
	Endpoint *netcode.Endpoint
	// Keys lists one distinct public key per player, host first. New copies
	// the slice. The host endpoint must authorize the guests.
	Keys []netcode.PublicKey
	// Local is which of them is here, as in [rollback.Config].
	Local int
	// Host is the address of the host, for a guest.
	Host netip.AddrPort
	// CatchUp is how many ticks a guest that is behind simulates for each one
	// that is due. 0 is 60.
	CatchUp int
	// OnHash, if not nil, is called with the state hashes of confirmed ticks,
	// in order.
	OnHash func(rollback.Hash)
}

const (
	idSize      = 16
	helloSize   = idSize + 8         // the game, the last tick the guest knows
	welcomeSize = idSize + 1 + 8 + 8 // the game, the player, the first and the last tick that follow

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
	log     []byte       // of the host: what every guest has to know
	ticks   []uint32     // where each tick starts in the log
	first   uint64       // the tick at ticks[0]

	// Of a guest.
	peer     *netcode.Peer
	dialed   time.Duration
	welcomed bool
	backlog  uint64 // the bulk channel has the ticks up to this one
	in       []byte // of the bulk channel, not used yet
	held     []byte // a tick the session had no room for
	heldTick uint64
	sent     uint64 // the last command that was sent in this session
	steps    int    // to make or, below 0, to leave out
	steady   int    // frames until steps may change again

	commands [][]byte
	buf      []byte
}

// guest is how far the host is with one.
type guest struct {
	peer    *netcode.Peer
	in      []byte // its hello
	out     []byte // for the bulk channel
	next    uint64 // the tick to send next, 0 before the hello
	newest  uint64 // the last tick that came
	margins [marginWindow]int8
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
	g.first = cfg.Session.Known() + 1
	if g.host() {
		_, _ = rand.Read(g.id[:]) // never fails
		g.guests = make([]guest, g.players)
	}
	g.dialed = -redial
	return g, nil
}

// MaxCommand is the byte limit per player per tick. Zero means the
// player count is unsupported. Reserve one byte for pacing and one
// length byte per command.
func MaxCommand(players int) int {
	if players < 1 {
		return 0
	}
	return max(0, (netcode.MaxCommand-1)/players-1)
}

func (g *Game) host() bool { return g.cfg.Local == 0 }

// Connected reports whether a player can be reached: for a guest, whether it
// plays with the host.
func (g *Game) Connected(player int) bool {
	if g.host() {
		return player > 0 && player < g.players && g.guests[player].next > 0
	}
	return player == 0 && g.welcomed
}

// Behind returns how many ticks a guest still has to simulate before it
// plays. It is 0 for one that plays.
func (g *Game) Behind() uint64 {
	known := max(g.cfg.Session.Known(), g.backlog)
	return known - min(known, g.cfg.Session.Tick())
}

// Driver returns what runs the ticks of an App, see [core.App.SetTickDriver]:
// one Tick for each that is due. now is the time, and command what the local
// player does at the moment.
func (g *Game) Driver(now func() time.Duration, command func() []byte) core.TickDriver {
	return func(due int, ticks core.Ticks) error {
		for range due {
			if err := g.Tick(ticks, now(), command()); err != nil {
				return err
			}
		}
		return nil
	}
}

// Tick takes what has arrived by now, simulates, and sends. Most of the time
// that is one tick more, but a game may also wait, or catch up. The time
// counts as in [netcode.Endpoint.Poll]. Errors of a connection are no errors
// of the game: a guest dials again.
func (g *Game) Tick(ticks core.Ticks, now time.Duration, command []byte) error {
	if len(command) > MaxCommand(g.players) {
		return fmt.Errorf("online: a command of %d bytes, the most is %d", len(command), MaxCommand(g.players))
	}
	g.cfg.Endpoint.Poll(now)
	defer g.cfg.Endpoint.Flush(now)
	var err error
	if g.host() {
		err = g.lead(ticks, command)
	} else {
		err = g.follow(ticks, now, command)
	}
	return errors.Join(err, g.compare())
}

// lead is the tick of the host.
func (g *Game) lead(ticks core.Ticks, command []byte) error {
	s := g.cfg.Session
	for e, ok := g.cfg.Endpoint.NextEvent(); ok; e, ok = g.cfg.Endpoint.NextEvent() {
		p := g.player(e.Peer.Key())
		if p < 1 {
			e.Peer.Close()
			continue
		}
		switch e.Kind {
		case netcode.EventConnected:
			g.guests[p] = guest{peer: e.Peer}
		case netcode.EventClosed:
			if g.guests[p].peer == e.Peer {
				g.guests[p] = guest{}
			}
		}
	}
	for p := range g.guests {
		if q := &g.guests[p]; q.peer != nil {
			if err := g.receive(p, q); err != nil {
				q.peer.Close() // it breaks the rules; that is no fault of ours
			}
		}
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
		if tick != g.first+uint64(len(g.ticks)) {
			return fmt.Errorf("online: tick %d was taken from the session elsewhere", tick-1)
		}
		g.ticks = append(g.ticks, uint32(len(g.log)))
		for _, c := range commands {
			g.log = append(append(g.log, byte(len(c))), c...)
		}
	}
	for p := range g.guests {
		g.send(&g.guests[p])
	}
	return nil
}

// receive takes what a guest has sent.
func (g *Game) receive(player int, q *guest) error {
	s := g.cfg.Session
	if q.next == 0 {
		var b [helloSize]byte
		q.in = append(q.in, b[:q.peer.RecvBulk(b[:helloSize-len(q.in)])]...)
		if len(q.in) < helloSize {
			return nil
		}
		from, end := binary.BigEndian.Uint64(q.in[idSize:])+1, g.first+uint64(len(g.ticks))
		out := append(append(q.out, g.id[:]...), byte(player))
		fresh := [idSize]byte{}
		if id := [idSize]byte(q.in); id != g.id && (id != fresh || from != g.first) || from < g.first || from > end {
			from, end = 1, 0 // another game: nothing follows
		}
		out = binary.BigEndian.AppendUint64(out, from)
		out = binary.BigEndian.AppendUint64(out, end-1)
		if from < end {
			out = append(out, g.log[g.ticks[from-g.first]:]...)
		}
		if q.out, q.next = out, end; end == 0 {
			q.next = ^uint64(0)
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
	if q.peer == nil || q.next == 0 {
		return
	}
	if len(q.out) > 0 {
		if q.out = q.out[q.peer.SendBulk(q.out):]; len(q.out) == 0 {
			q.out = nil
		}
	}
	now := g.cfg.Session.Tick()
	copy(q.margins[1:], q.margins[:])
	q.margins[0] = int8(max(-marginZero, min(marginZero-1, int64(q.newest)-int64(now))))
	low := q.margins[0]
	for _, m := range q.margins {
		low = min(low, m)
	}
	for ; q.next < g.first+uint64(len(g.ticks)); q.next++ {
		from, to := g.ticks[q.next-g.first], uint32(len(g.log))
		if i := q.next - g.first + 1; i < uint64(len(g.ticks)) {
			to = g.ticks[i]
		}
		g.buf = append(append(g.buf[:0], byte(int(low)+marginZero)), g.log[from:to]...)
		if q.peer.SendCommand(q.next, g.buf) != nil {
			return // again in the next frame
		}
	}
}

// follow is the tick of a guest.
func (g *Game) follow(ticks core.Ticks, now time.Duration, command []byte) error {
	s := g.cfg.Session
	for e, ok := g.cfg.Endpoint.NextEvent(); ok; e, ok = g.cfg.Endpoint.NextEvent() {
		if e.Peer != g.peer {
			continue
		}
		switch e.Kind {
		case netcode.EventConnected:
			hello := binary.BigEndian.AppendUint64(g.id[:len(g.id):len(g.id)], s.Known())
			e.Peer.SendBulk(hello)
		case netcode.EventClosed:
			g.peer, g.welcomed, g.in, g.held, g.sent, g.backlog = nil, false, nil, nil, 0, 0
			g.steps, g.steady = 0, 0
		}
	}
	if g.peer == nil && now-g.dialed >= redial {
		g.dialed = now
		g.peer, _ = g.cfg.Endpoint.Dial(now, g.cfg.Host, g.cfg.Keys[0]) // again in a second
	}
	if err := g.take(); err != nil {
		if g.peer != nil {
			g.peer.Close()
		}
		return err
	}
	if s.Known() > s.Tick() {
		if done, err := s.Follow(ticks, g.cfg.CatchUp); !done || err != nil {
			return err
		}
	}
	if g.Behind() > 0 {
		return nil // more is on its way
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
	g.steady--
	for range steps {
		tick, ok, err := s.Step(ticks, command)
		if err != nil {
			return err
		}
		if ok && g.welcomed {
			g.tell(tick, command)
		}
	}
	return nil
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

// take gives the session the ticks that have arrived.
func (g *Game) take() error {
	s := g.cfg.Session
	if g.peer == nil {
		return nil
	}
	if !g.welcomed || s.Known() < g.backlog {
		if room := readAhead - len(g.in); room > 0 {
			if cap(g.buf) < readAhead {
				g.buf = make([]byte, readAhead)
			}
			g.in = append(g.in, g.buf[:g.peer.RecvBulk(g.buf[:room])]...)
		}
		if !g.welcomed {
			if len(g.in) < welcomeSize {
				return nil
			}
			id, player := [idSize]byte(g.in), int(g.in[idSize])
			from, to := binary.BigEndian.Uint64(g.in[idSize+1:]), binary.BigEndian.Uint64(g.in[idSize+9:])
			switch {
			case g.id != id && g.id != [idSize]byte{}, from != s.Known()+1 || to+1 < from:
				return ErrOtherGame
			case player != g.cfg.Local:
				return fmt.Errorf("online: the host says this is player %d, not %d", player, g.cfg.Local)
			}
			g.id, g.backlog, g.welcomed, g.in = id, to, true, g.in[welcomeSize:]
		}
		rest := g.in
		for s.Known() < g.backlog {
			commands, after, ok := split(g.commands[:0], rest, g.players)
			if g.commands = commands; !ok {
				break
			}
			if err := s.Confirm(s.Known()+1, commands); errors.Is(err, rollback.ErrAhead) {
				break
			} else if err != nil {
				return err
			}
			rest = after
		}
		g.in = g.in[:copy(g.in, rest)]
		if s.Known() < g.backlog {
			return nil
		}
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
		commands, after, ok := split(g.commands[:0], b[1:], g.players)
		if g.commands = commands; !ok || len(after) > 0 {
			return fmt.Errorf("online: the host sent a malformed tick %d", tick)
		}
		if err := s.Confirm(tick, commands); errors.Is(err, rollback.ErrAhead) {
			g.heldTick, g.held = tick, append([]byte{}, b...)
			return nil
		} else if err != nil {
			return err
		}
		g.held = nil
		g.pace(int(b[0]) - marginZero)
	}
}

// pace keeps a guest so far ahead that the host has its commands in time. A
// change shows after a round trip, and once the host's window has passed.
func (g *Game) pace(margin int) {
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
	g.steady = marginWindow + 10 + int(g.peer.Stats().RTT*60/time.Second)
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
		if !g.host() {
			if g.welcomed && h.Tick > g.backlog {
				_ = g.peer.SendHash(h.Tick, h.Hash) // a full window skips some
			}
			continue
		}
		for p := range g.guests {
			if q := &g.guests[p]; q.next > 0 && h.Tick+1 >= q.next-min(q.next, netcode.CommandWindow) {
				_ = q.peer.SendHash(h.Tick, h.Hash)
			}
		}
	}
	if g.peer != nil {
		check(0, g.peer)
	}
	for p := range g.guests {
		if g.guests[p].peer != nil {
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

// split reads the commands of one tick. ok is false if b ends before they do.
func split(dst [][]byte, b []byte, players int) (commands [][]byte, rest []byte, ok bool) {
	for range players {
		if len(b) == 0 || len(b) < 1+int(b[0]) {
			return dst, nil, false
		}
		dst, b = append(dst, b[1:1+b[0]]), b[1+int(b[0]):]
	}
	return dst, b, true
}
