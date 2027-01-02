// Package rollback runs a world in step with other players and hides the
// time their commands are under way.
//
// Every player runs the same simulation and gives one command a tick. A
// [Session] does not wait for the commands of the others: it predicts them.
// When one turns out to be another than predicted, it puts back the last
// checkpoint before that tick and simulates from there again, within the same
// frame.
//
// One player is the host, and decides what every command was. A guest sends
// its commands to the host, and the host sends each tick with the commands of
// all players back once it has them. Such a tick is confirmed, and its state
// is the same for everyone. The host waits MaxAhead ticks for a command; then
// the player gave none in that tick. So nobody holds up the game, a player may
// leave and come back, and one who comes late needs only the confirmed ticks.
//
// The package knows nothing of the network; package online joins it to
// netcode.
//
// # What the simulation must do
//
//   - Read [Session.Command] in its systems, and neither [core.Input] nor
//     anything else that differs between players.
//   - Keep all its state where the world's checkpoints find it.
//   - Give the same bits on every processor; see foundation/core/exact.
//
// What a tick causes outside of it and cannot be taken back, such as a sound,
// can be deferred with [Session.OnConfirmed].
package rollback

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/foundation/core"
)

// Defaults and limits of a [Config].
const (
	DefaultMaxAhead = 30 // of a guest: good for a round trip of 300 ms
	DefaultPatience = 8  // MaxAhead of the host
	DefaultEvery    = 4
	// DefaultHashEvery hashes the state once a second at 60 ticks a second.
	DefaultHashEvery = 60

	maxAhead   = 120
	maxPlayers = 256
)

// minRing is how many ticks a guest can take at least before it has to
// simulate them.
const minRing = 256

// What [Session.Receive] and [Session.Confirm] return.
var (
	ErrOrder = errors.New("rollback: not the next tick")
	// ErrAhead means a tick too far ahead. No correct guest sends one; a
	// guest that follows takes it again after the next Follow.
	ErrAhead = errors.New("rollback: tick too far ahead")
)

// Config describes a [Session]. All but App, World, Local, Guest,
// MaxAhead and Predict must be the same for every player.
type Config struct {
	App   *core.App
	World *core.World

	Players int // how many, this one included
	Local   int // which one is here, from 0, which is the host

	// Guest lets player 0 start as a guest too: it comes back to a match in
	// which another one was promoted.
	Guest bool

	// Delay is how many ticks after it was given a command takes effect. Each
	// tick of it hides a tick of the network without any prediction.
	Delay uint64
	// MaxAhead is the most ticks to simulate past the last confirmed one. Then
	// a guest waits, and the host decides. The host needs a good deal less
	// than the guests: their commands come in time only if a guest may be
	// ahead by the host's, the round trip and Delay together. 0 is
	// DefaultMaxAhead for a guest and DefaultPatience for the host, the most
	// is 120.
	MaxAhead uint64
	// Every is the number of ticks between checkpoints. More cost fewer
	// copies, and more ticks to simulate again. 0 is DefaultEvery.
	Every uint64
	// HashEvery is the number of ticks between state hashes, a multiple of
	// Every; another is rounded down to one. A hash reads the whole state,
	// and is taken whether the tick is confirmed or predicted, so fewer
	// cost less but find a difference between players later. 0 is
	// DefaultHashEvery.
	HashEvery uint64
	// Predict guesses a command from the last one known, nil at the start. It
	// must not change or keep last. Nil repeats it.
	Predict func(player int, last []byte) []byte
}

// Session is one world that several players run. Its methods are for the
// App's [core.TickDriver], except for [Session.Command] and
// [Session.Replaying], which are for systems.
type Session struct {
	cfg   Config
	clock *core.Clock
	leads bool // this one decides: the host

	known  []uint64            // by player: commands are decided up to this tick
	told   uint64              // NextTick has returned the ticks up to this one
	ring   [][]entry           // by player, then by tick modulo the length
	untold map[uint64][][]byte // only commands displaced before NextTick read them
	saved  []checkpoint
	spare  []*core.ResourceCheckpoint // of dropped checkpoints, to take again
	wrong  uint64                     // the first tick simulated with a wrong command, or 0

	confirmedState
	replaying bool
	running   bool
	published uint64
	effects   []effect
	stats     Stats
	err       error // the App failed; nothing works any more
}

// Follow can collect hashes and the latest snapshot in a copy until the
// whole batch succeeds. New hashes only append beyond the published slice.
type confirmedState struct {
	hashed    uint64
	hashes    []Hash
	snapshots snapshots
}

type entry struct {
	tick uint64
	has  bool // cmd is decided, or was given here
	cmd  []byte
	used []byte // what the tick was simulated with
}

type checkpoint struct {
	tick, hash uint64 // hash only at HashEvery and snapshot ticks
	world      *core.ResourceCheckpoint
	events     func()
	portable   []byte
}

// Hash is the state hash of the world after a confirmed tick.
type Hash struct{ Tick, Hash uint64 }

// Stats count what a session did.
type Stats struct {
	Rollbacks uint64 // times a prediction was wrong
	Replayed  uint64 // ticks simulated again
	Deepest   uint64 // the most ticks one rollback simulated again
	Waits     uint64 // calls of Step that waited for the host
	Late      uint64 // commands that came to the host after it decided
	Decided   uint64 // commands that never came in time
}

// New starts a session at the world's present tick and state, which must be
// the same for every player. From here on only the session may run ticks:
// install a [core.TickDriver] that calls it.
func New(cfg Config) (*Session, error) {
	leads := cfg.Local == 0 && !cfg.Guest
	if cfg.MaxAhead == 0 {
		if cfg.MaxAhead = DefaultMaxAhead; leads {
			cfg.MaxAhead = DefaultPatience
		}
	}
	if cfg.Every == 0 {
		cfg.Every = DefaultEvery
	}
	if cfg.HashEvery == 0 {
		cfg.HashEvery = DefaultHashEvery
	}
	cfg.HashEvery = max(cfg.Every, cfg.HashEvery-cfg.HashEvery%cfg.Every)
	switch {
	case cfg.App == nil || cfg.World == nil || cfg.World.Mode() != core.WorldPlay || cfg.World.StepOnly():
		return nil, errors.New("rollback: a session needs a play world that ticks with its App")
	case cfg.Players < 1 || cfg.Players > maxPlayers:
		return nil, fmt.Errorf("rollback: %d players, want 1 to %d", cfg.Players, maxPlayers)
	case cfg.Local < 0 || cfg.Local >= cfg.Players:
		return nil, fmt.Errorf("rollback: player %d of %d is not there", cfg.Local, cfg.Players)
	case cfg.MaxAhead > maxAhead || cfg.Delay > maxAhead || cfg.Every > maxAhead:
		return nil, fmt.Errorf("rollback: MaxAhead %d, Delay %d and Every %d must be at most %d", cfg.MaxAhead, cfg.Delay, cfg.Every, maxAhead)
	}
	worlds := cfg.App.Worlds()
	if !slices.Contains(worlds, cfg.World) {
		return nil, errors.New("rollback: the play world belongs to another app or was destroyed")
	}
	for _, w := range worlds {
		if w != cfg.World && w.Mode() == core.WorldPlay && !w.StepOnly() {
			return nil, fmt.Errorf("rollback: the world %q ticks on the same clock", w.Name())
		}
	}
	s := &Session{cfg: cfg, clock: cfg.App.Clock(), leads: leads}
	now := s.clock.Tick()
	// Reserve history back to the oldest checkpoint and space for future
	// commands. A guest can predict further ahead than the host does, and
	// every guest may become the host; see Promote.
	size := max(cfg.MaxAhead+maxAhead+2*cfg.Delay+cfg.Every+2, minRing)
	for range cfg.Players {
		ring := make([]entry, size)
		for t := now; t <= now+cfg.Delay; t++ { // nobody can give these
			ring[t%size] = entry{tick: t, has: true}
		}
		s.ring = append(s.ring, ring)
		s.known = append(s.known, now+cfg.Delay)
	}
	s.published, s.hashed, s.told = now, now, now+cfg.Delay
	if err := s.save(); err != nil {
		return nil, err
	}
	return s, nil
}

// Players returns the number of player slots, including the host.
func (s *Session) Players() int { return s.cfg.Players }

// Local returns this session's player index. The host is player zero, until
// a guest is promoted; see [Config].Guest.
func (s *Session) Local() int { return s.cfg.Local }

// Leads reports whether this session decides the commands: whether it is
// the host.
func (s *Session) Leads() bool { return s.leads }

// Command returns the command of a player for the tick that runs, as known
// or predicted. It is good for this tick. Outside of a tick it is the one of
// the last tick.
func (s *Session) Command(player int) []byte {
	if player < 0 || player >= len(s.ring) {
		return nil
	}
	if e := s.at(player, s.clock.Tick()); e.tick == s.clock.Tick() {
		return e.used
	}
	return nil
}

// Replaying reports whether the tick that runs was simulated before.
func (s *Session) Replaying() bool { return s.replaying }

// Tick returns the last tick that was simulated.
func (s *Session) Tick() uint64 { return s.clock.Tick() }

// Confirmed returns the last simulated tick whose commands are decided.
func (s *Session) Confirmed() uint64 { return min(s.Known(), s.clock.Tick()) }

// Known returns the last tick whose commands are decided. A guest that comes
// late knows more ticks than it has simulated; see [Session.Follow].
func (s *Session) Known() uint64 { return slices.Min(s.known) }

// Stats returns the counters.
func (s *Session) Stats() Stats { return s.stats }

func (s *Session) host() bool { return s.leads }

// Receive gives the host a command of a guest. Ticks must increase. One that
// is skipped is an empty command, and one that was decided before is dropped.
// The bytes are copied. Nothing is simulated before the next [Session.Step].
func (s *Session) Receive(player int, tick uint64, cmd []byte) error {
	now := s.clock.Tick()
	switch {
	case !s.host():
		return errors.New("rollback: only the host receives commands of one player")
	case player < 0 || player >= len(s.ring) || player == s.cfg.Local:
		return fmt.Errorf("rollback: player %d is not a guest", player)
	case tick <= s.known[player]:
		s.stats.Late++
		return nil
	case tick > now+s.reach():
		return fmt.Errorf("%w: player %d sent tick %d at tick %d", ErrAhead, player, tick, now)
	}
	for s.known[player]+1 < tick {
		s.stats.Decided++
		s.learn(player, s.known[player]+1, nil)
	}
	s.learn(player, tick, cmd)
	return nil
}

// reach is how many ticks past the present one a command may be for.
func (s *Session) reach() uint64 {
	return uint64(len(s.ring[0])) - s.cfg.MaxAhead - s.cfg.Every - 1
}

// NextTick returns the ticks that the host has decided, each once and in
// order, until ok is false. The first is the one after the Delay ticks at the
// start, in which nobody has a command. The commands, by player, are for all guests to
// [Session.Confirm] and good until the next call of any method.
// Drain regularly. The host retains unread commands past the simulation
// window until consumed.
func (s *Session) NextTick(dst [][]byte) (tick uint64, commands [][]byte, ok bool) {
	if !s.host() || s.told >= s.Confirmed() {
		return 0, dst, false
	}
	s.told++
	for p := range s.ring {
		e := s.at(p, s.told)
		if e.tick == s.told {
			dst = append(dst, e.cmd)
		} else {
			dst = append(dst, s.untold[s.told][p])
		}
	}
	delete(s.untold, s.told)
	if len(s.untold) == 0 {
		s.untold = nil
	}
	return s.told, dst, true
}

// Confirm gives a guest the commands of all players for the next tick after
// [Session.Known], as the host decided them. They are copied. With ErrAhead
// the tick was not taken, as there is no room; simulate first.
func (s *Session) Confirm(tick uint64, commands [][]byte) error {
	switch {
	case s.host():
		return errors.New("rollback: the host decides itself")
	case len(commands) != len(s.ring):
		return fmt.Errorf("rollback: tick %d has commands of %d players, want %d", tick, len(commands), len(s.ring))
	case tick != s.Known()+1:
		return fmt.Errorf("%w: tick %d after %d", ErrOrder, tick, s.Known())
	case tick > s.clock.Tick()+s.reach():
		return fmt.Errorf("%w: tick %d at tick %d", ErrAhead, tick, s.clock.Tick())
	}
	for p, cmd := range commands {
		s.learn(p, tick, cmd)
	}
	return nil
}

// Step corrects what was predicted wrongly and simulates one tick more. The
// command of the local player is for the returned tick, under which a guest
// sends it to the host. ok is false if a guest waits, because it is MaxAhead
// ticks ahead of what it knows: the command was not taken, try again after the
// next ticks were confirmed.
func (s *Session) Step(ticks core.Ticks, local []byte) (tick uint64, ok bool, err error) {
	if err := s.Settle(ticks); err != nil {
		return 0, false, err
	}
	now := s.clock.Tick()
	if now >= s.Known()+s.cfg.MaxAhead {
		if !s.host() {
			s.stats.Waits++
			return 0, false, nil
		}
		// One tick a Step, unless a guest was promoted with a gap.
		for p := range s.known {
			for s.known[p]+s.cfg.MaxAhead <= now {
				s.stats.Decided++
				s.learn(p, s.known[p]+1, nil)
			}
		}
	}
	tick = now + 1 + s.cfg.Delay
	if s.host() {
		s.learn(s.cfg.Local, tick, local)
	} else if e := s.at(s.cfg.Local, tick); tick > s.known[s.cfg.Local] {
		e.tick, e.has, e.cmd = tick, true, append(e.cmd[:0], local...)
	}
	return tick, true, s.simulate(ticks, now+1)
}

// ErrBehind means a guest has to simulate what it knows first.
var ErrBehind = errors.New("rollback: follow all known ticks first")

// Promote makes a guest the host, when the host has left. From the tick after
// [Session.Known] on it decides: its own commands keep what it gave, and those
// of the others are empty when they do not come within patience ticks, its
// new MaxAhead (0 is DefaultPatience). Every confirmed tick it knows has to be
// simulated, or it returns ErrBehind; see Follow. The guests that remain then
// take the ticks it decides with Confirm. Ticks that the old host confirmed
// and nobody here knows are decided again, so any guest that knows more than
// this one has to hand its ticks over first.
func (s *Session) Promote(patience uint64) error {
	switch {
	case s.err != nil:
		return s.err
	case s.leads:
		return errors.New("rollback: the host cannot be promoted")
	case patience > maxAhead:
		return fmt.Errorf("rollback: patience %d, the most is %d", patience, maxAhead)
	case s.clock.Tick() < s.Known():
		return fmt.Errorf("%w: at tick %d of %d", ErrBehind, s.clock.Tick(), s.Known())
	}
	local := s.cfg.Local
	for t := s.known[local] + 1; t <= s.clock.Tick()+s.cfg.Delay; t++ {
		var cmd []byte
		if e := s.at(local, t); e.tick == t && e.has {
			cmd = e.cmd
		}
		s.learn(local, t, cmd)
	}
	s.leads, s.told = true, s.Known()
	s.cfg.MaxAhead = cmp.Or(patience, DefaultPatience)
	return nil
}

// Follow simulates at most max confirmed ticks, for a guest that is behind.
// It reports whether the guest has caught up with all it knows.
func (s *Session) Follow(ticks core.Ticks, max int) (done bool, err error) {
	if max < 0 {
		return false, fmt.Errorf("rollback: cannot follow a negative number of ticks (%d)", max)
	}
	if err := s.Settle(ticks); err != nil {
		return false, err
	}
	now := s.clock.Tick()
	if to := min(s.Known(), now+uint64(max)); to > now {
		pending := s.confirmedState
		queued := len(s.hashes)
		if err := s.run(ticks, to, &pending); err != nil {
			return false, err
		}
		s.publishEffects(to)
		// Previous hashes may have been read while this batch ran.
		if len(s.hashes) < queued {
			pending.hashes = append(s.hashes, pending.hashes[queued:]...)
		}
		s.confirmedState = pending
	}
	return s.clock.Tick() >= s.Known(), nil
}

// simulate goes on to a tick, correcting first what Step has just decided.
func (s *Session) simulate(ticks core.Ticks, to uint64) error {
	if err := s.Settle(ticks); err != nil {
		return err
	}
	if err := s.run(ticks, to, nil); err != nil {
		return err
	}
	s.settled()
	return nil
}

// Settle corrects what was predicted wrongly, up to the present tick. Step
// and Follow do so too.
func (s *Session) Settle(ticks core.Ticks) error {
	if s.err != nil || s.wrong == 0 {
		if s.err == nil {
			s.settled()
		}
		return s.err
	}
	now := s.clock.Tick()
	// There is always one: the oldest is of a tick that was confirmed.
	i := len(s.saved) - 1
	for s.saved[i].tick >= s.wrong {
		i--
	}
	c := s.saved[i]
	s.drop(i+1, len(s.saved))
	if err := s.cfg.World.RestoreResources(c.world); err != nil {
		return s.fail(err)
	}
	c.events()
	ticks.Rewind(c.tick)
	s.rewindEffects(c.tick)
	s.wrong, s.replaying = 0, true
	err := s.run(ticks, now, nil)
	s.replaying = false
	if err != nil {
		return err
	}
	s.stats.Rollbacks++
	s.stats.Replayed += now - c.tick
	s.stats.Deepest = max(s.stats.Deepest, now-c.tick)
	s.settled()
	return nil
}

// NextHash returns the next state hash of a confirmed tick, until ok is
// false. There is one for every tick that is a multiple of [Config].HashEvery.
func (s *Session) NextHash() (h Hash, ok bool) {
	if len(s.hashes) == 0 {
		return Hash{}, false
	}
	h = s.hashes[0]
	s.hashes = s.hashes[:copy(s.hashes, s.hashes[1:])]
	return h, true
}

func (s *Session) at(player int, tick uint64) *entry {
	r := s.ring[player]
	return &r[tick%uint64(len(r))]
}

// writable preserves a host command if the simulation or a new guest
// input overtakes NextTick. Transfer ownership so append cannot reuse
// the published bytes. The usual drain-per-step path never spills.
func (s *Session) writable(player int, tick uint64) *entry {
	e := s.at(player, tick)
	if s.leads && e.tick != tick && e.has && e.tick > s.told {
		if s.untold == nil {
			s.untold = make(map[uint64][][]byte)
		}
		if s.untold[e.tick] == nil {
			s.untold[e.tick] = make([][]byte, len(s.ring))
		}
		s.untold[e.tick][player] = e.cmd
		e.cmd = nil
	}
	return e
}

// learn records what a player's next command was decided to be.
func (s *Session) learn(player int, tick uint64, cmd []byte) {
	e := s.writable(player, tick)
	e.tick, e.has, e.cmd = tick, true, append(e.cmd[:0], cmd...)
	s.known[player] = tick
	if tick <= s.clock.Tick() && !bytes.Equal(e.used, cmd) && (s.wrong == 0 || tick < s.wrong) {
		s.wrong = tick
	}
}

// prepare decides which commands a tick is simulated with.
func (s *Session) prepare(tick uint64) {
	for p := range s.ring {
		e := s.writable(p, tick)
		if e.tick != tick {
			e.tick, e.has = tick, false
		}
		cmd := e.cmd
		if !e.has {
			cmd = s.at(p, s.known[p]).cmd
			if s.cfg.Predict != nil {
				cmd = s.cfg.Predict(p, cmd)
			}
		}
		e.used = append(e.used[:0], cmd...)
	}
}

// run simulates up to a tick and takes the checkpoints on the way. Only
// Follow knows that every tick in the batch is already confirmed.
func (s *Session) run(ticks core.Ticks, to uint64, follow *confirmedState) error {
	for now := s.clock.Tick(); now < to; now = s.clock.Tick() {
		stop := min(to, now+s.cfg.Every-now%s.cfg.Every)
		for t := now + 1; t <= stop; t++ {
			s.prepare(t)
		}
		s.running = true
		err := ticks.Run(int(stop - now))
		s.running = false
		if err != nil {
			return s.fail(err)
		}
		if stop%s.cfg.Every == 0 {
			if err := s.save(); err != nil {
				return s.fail(err)
			}
			if follow != nil {
				s.settleCheckpoints(stop, follow)
			}
		}
	}
	return nil
}

// save takes a checkpoint of the present tick, into the storage of one that
// was dropped if there is one.
func (s *Session) save() error {
	var into *core.ResourceCheckpoint
	if n := len(s.spare); n > 0 {
		into, s.spare = s.spare[n-1], s.spare[:n-1]
	}
	c, err := s.cfg.World.CheckpointResourcesInto(into)
	if err != nil {
		return fmt.Errorf("rollback: %w", err)
	}
	cp := checkpoint{tick: s.clock.Tick(), world: c, events: s.cfg.App.Events().Checkpoint()}
	snap := &s.snapshots
	portable := snap.write != nil && cp.tick%snap.every == 0
	if portable || cp.tick%s.cfg.HashEvery == 0 {
		cp.hash = s.cfg.World.StateHash()
	}
	if portable {
		data, err := snap.write()
		if err != nil {
			return fmt.Errorf("rollback: snapshot at tick %d: %w", cp.tick, err)
		}
		cp.portable = slices.Clone(data)
	}
	s.saved = append(s.saved, cp)
	return nil
}

// drop removes the checkpoints saved[i:j] and keeps their storage.
func (s *Session) drop(i, j int) {
	for _, c := range s.saved[i:j] {
		s.spare = append(s.spare, c.world)
	}
	s.saved = slices.Delete(s.saved, i, j)
}

func (s *Session) settled() {
	confirmed := s.Confirmed()
	s.publishEffects(confirmed)
	s.settleCheckpoints(confirmed, &s.confirmedState)
}

// settleCheckpoints collects confirmed hashes and snapshots and keeps
// the latest confirmed checkpoint as the base for replay.
func (s *Session) settleCheckpoints(confirmed uint64, dst *confirmedState) {
	last := 0
	for i, c := range s.saved {
		if c.tick > confirmed {
			break
		}
		if last = i; c.tick > dst.hashed {
			if snap := &dst.snapshots; snap.write != nil && c.tick%snap.every == 0 {
				snap.hash, snap.data = Hash{c.tick, c.hash}, c.portable
			}
			dst.hashed = c.tick
			if c.tick%s.cfg.HashEvery == 0 {
				dst.hashes = append(dst.hashes, Hash{c.tick, c.hash})
			}
		}
	}
	s.drop(0, last)
}

func (s *Session) fail(err error) error {
	s.err = fmt.Errorf("rollback: %w", err)
	return s.err
}
