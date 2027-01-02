package online

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/network/netcode/rollback"
)

// Migration lets the guests go on when the host leaves, or cannot be reached
// for longer than the endpoint's Timeout.
//
// A guest without host dials the players in order, from the host on, for Wait
// each. The first one that has played and is reached becomes the candidate:
// it holds the others that come, and waits until it has a Quorum, itself
// included. A guest that knows ticks the candidate lacks hands them over
// first, and the candidate simulates them; a longer gap than the guest's
// HistoryTicks starts with a snapshot, or without one the candidate's Tick
// fails with ErrHistoryExpired and the others go on. A guest whose last
// confirmed state hash differs from the candidate's, or that knows ticks of a
// host after it was replaced, is refused with ErrForked. Then the candidate
// becomes the host: it decides from the tick after the last one any of them
// knew, and welcomes them as it would after a reconnection. Ticks the old
// host decided that none of them had are decided again.
//
// A candidate tries the players before it in order. If one of them is a host
// or a candidate too, it sends its guests there and follows: of two
// candidates, the one with the lower index stays. One that has had no quorum
// for five Waits lets its guests go and looks for a host among all players.
// Two candidates with a quorum each are impossible as long as Quorum is more
// than half of the players, so a partition goes on only on its larger side.
//
// A host that has had a quorum, and then had none for a Wait for each player,
// stops with ErrNoQuorum. It and the guests that stayed with it have decided
// ticks the others never had: the new host refuses them with ErrForked, and
// they start again with a new world.
//
// Player 0, who hosts at first, comes back to a match with a session that has
// [rollback.Config].Guest set. Else it would lead a new match. As a guest it
// asks the others in turn until one of them plays.
//
// From the host's last packet to the new host's first tick it takes the
// endpoint's Timeout, a Wait for the old host, and a few round trips; a host
// that closes its endpoint saves the Timeout. Meanwhile the guests predict,
// up to their MaxAhead, and then wait.
type Migration struct {
	// Address returns where a player can be reached, for instance from an
	// introducer. Required.
	Address func(player int) (netip.AddrPort, bool)
	// Quorum is how many players have to be together to go on, the host
	// included. 0 is more than half of them.
	Quorum int
	// Wait is how long a guest tries one player before the next. 0 is
	// DefaultWait.
	Wait time.Duration
	// Patience is the new host's MaxAhead, see [rollback.Session.Promote].
	Patience uint64
}

// DefaultWait is Migration.Wait when it is 0.
const DefaultWait = time.Second

var (
	// ErrForked means this player went on with another host than the others,
	// or its state differs from theirs. It has to start again with a new
	// world.
	ErrForked = errors.New("online: this player went another way than the others")
	// ErrNoQuorum means a host had too few players for too long. The others
	// may have chosen another host.
	ErrNoQuorum = errors.New("online: too few players are left with this host")
)

// What a host or a candidate sends a guest.
const (
	kindJoined   = iota // the ticks it lacks follow
	kindRejected        // the reason is in the last tick
	kindPull            // send the ticks from the first one on
	kindHold            // this one is a candidate: wait
	kindRedirect        // the host is the epoch's leader
	kindStale           // this one is no candidate: try the next
)

const (
	hashRing    = 32 // last confirmed hashes kept for a comparison
	pendingFor  = 5  // Waits a candidate without quorum waits
	answerWaits = 3  // Waits a candidate that is connected has to answer
	maxLineage  = 64
	pullHeader  = 8 + 4 // first tick, or 0; size of a snapshot before it
)

// epoch names a host. Each new one has a larger n; start is the last tick the
// hosts before it decided.
type epoch struct {
	n      uint64
	leader int
	start  uint64
}

func (e epoch) before(o epoch) bool { return e.n < o.n || e.n == o.n && e.leader < o.leader }

func (e epoch) same(o epoch) bool { return e.n == o.n && e.leader == o.leader }

func (e epoch) appendTo(b []byte) []byte {
	b = binary.BigEndian.AppendUint64(b, e.n)
	b = append(b, byte(e.leader))
	return binary.BigEndian.AppendUint64(b, e.start)
}

func parseEpoch(b []byte) epoch {
	return epoch{binary.BigEndian.Uint64(b), int(b[8]), binary.BigEndian.Uint64(b[9:])}
}

// hello is the first message of a guest.
type hello struct {
	id    [idSize]byte
	known uint64
	match Match
	epoch epoch // without start
	last  rollback.Hash
}

func (h hello) appendTo(b []byte) []byte {
	b = binary.BigEndian.AppendUint64(append(b, h.id[:]...), h.known)
	b = h.match.appendTo(b)
	b = append(binary.BigEndian.AppendUint64(b, h.epoch.n), byte(h.epoch.leader))
	b = binary.BigEndian.AppendUint64(b, h.last.Tick)
	return binary.BigEndian.AppendUint64(b, h.last.Hash)
}

func parseHello(b []byte) hello {
	return hello{
		id:    [idSize]byte(b),
		known: binary.BigEndian.Uint64(b[idSize:]),
		match: readMatch(b[idSize+8:]),
		epoch: epoch{n: binary.BigEndian.Uint64(b[idSize+32:]), leader: int(b[idSize+40])},
		last:  rollback.Hash{Tick: binary.BigEndian.Uint64(b[idSize+41:]), Hash: binary.BigEndian.Uint64(b[idSize+49:])},
	}
}

func (g *Game) hello() hello {
	return hello{g.id, g.cfg.Session.Known(), g.cfg.Match, g.epoch, g.lastHash()}
}

func (g *Game) initMigration() error {
	m := g.cfg.Migrate
	g.lineage = []epoch{{}}
	if m == nil {
		return nil
	}
	switch {
	case m.Address == nil:
		return errors.New("online: a migration needs the addresses of the players")
	case m.Quorum < 0 || m.Quorum > g.players:
		return fmt.Errorf("online: a quorum of %d of %d players", m.Quorum, g.players)
	case m.Wait < 0:
		return fmt.Errorf("online: a migration Wait of %v", m.Wait)
	case m.Patience > 120:
		return fmt.Errorf("online: a migration Patience of %d ticks, the most is 120", m.Patience)
	}
	c := *m
	if c.Quorum == 0 {
		c.Quorum = g.players/2 + 1
	}
	if c.Wait == 0 {
		c.Wait = DefaultWait
	}
	g.cfg.Migrate = &c
	return nil
}

// remember keeps a confirmed hash.
func (g *Game) remember(h rollback.Hash) {
	if len(g.hashes) == hashRing {
		g.hashes = g.hashes[:copy(g.hashes, g.hashes[1:])]
	}
	g.hashes = append(g.hashes, h)
}

func (g *Game) lastHash() rollback.Hash {
	if len(g.hashes) == 0 {
		return rollback.Hash{}
	}
	return g.hashes[len(g.hashes)-1]
}

// forked reports whether a guest's state is not on the way to this one's:
// its last hash differs, or it was left behind.
func (g *Game) forked(h hello) bool {
	if h.last.Tick != 0 {
		for _, mine := range g.hashes {
			if mine.Tick == h.last.Tick && mine.Hash != h.last.Hash {
				return true
			}
		}
	}
	return g.leftBehind(h)
}

// leftBehind reports whether a guest knows ticks that its host decided after
// another had replaced it.
func (g *Game) leftBehind(h hello) bool {
	for _, e := range g.lineage {
		if h.epoch.before(e) && h.known > e.start {
			return true
		}
	}
	return false
}

// joined adopts the host that has welcomed this guest.
func (g *Game) joined(e epoch) {
	if g.pending {
		g.abandon(e.leader)
	}
	g.leader = e.leader
	if !g.epoch.same(e) {
		g.epoch = e
		g.lineage = append(g.lineage, e)
		if len(g.lineage) > maxLineage {
			g.lineage = g.lineage[:copy(g.lineage, g.lineage[1:])]
		}
	}
}

// seeking reports whether this guest looks for a host among the players.
func (g *Game) seeking() bool { return g.cfg.Migrate != nil && g.id != [idSize]byte{} }

// migrate is the part of a guest's tick that finds a host, or becomes one.
func (g *Game) migrate(ticks core.Ticks, now time.Duration) error {
	for p := range g.guests {
		q := &g.guests[p]
		if q.peer == nil {
			continue
		}
		if len(q.out) > 0 {
			q.out = q.out[q.peer.SendBulk(q.out):]
		}
		switch {
		case q.rejected:
			if now-q.since > g.cfg.Migrate.Wait {
				q.peer.Close()
				*q = guest{}
			}
		case q.pulling:
			err := g.pull(ticks, q)
			if errors.Is(err, ErrHistoryExpired) {
				g.closeGuests()
				return err // the others go on without this one
			}
			if err != nil {
				q.peer.Close()
				*q = guest{}
			}
		case !q.voted && q.readHello():
			g.answer(p, q)
		}
	}
	if g.pending {
		if err := g.takeOver(now); err != nil || g.host() {
			return err
		}
	}
	g.seek(now)
	return nil
}

// answer replies to one who asks this guest to become the host.
func (g *Game) answer(player int, q *guest) {
	h := q.hello
	kind := byte(kindHold)
	switch {
	case !g.pending && g.welcomed:
		kind = kindRedirect // there is a host
	case !g.pending, h.match != g.cfg.Match, h.id != g.id && h.id != [idSize]byte{}:
		kind = kindStale
	case h.id == g.id && g.epoch.before(h.epoch):
		// This one was left behind. Neither it nor those it holds should
		// choose the host.
		g.abandon(-1)
		kind = kindStale
	}
	switch kind {
	case kindRedirect:
		q.out = g.redirectTo(q.out, player, g.leader)
		g.dismiss(q)
		return
	case kindStale:
		q.out = g.message(q.out, player, kind, 0, 0)
		g.dismiss(q)
		return
	}
	q.voted = true
	q.out = g.message(q.out, player, kindHold, 0, 0)
}

// redirectTo appends a message that sends a guest to another host.
func (g *Game) redirectTo(b []byte, player, leader int) []byte {
	e := g.epoch
	g.epoch.leader = leader
	b = g.message(b, player, kindRedirect, 0, 0)
	g.epoch = e
	return b
}

// abandon stops being a candidate and sends those it holds to the leader, or
// on to the next player with -1.
func (g *Game) abandon(leader int) {
	g.pending = false
	for p := range g.guests {
		q := &g.guests[p]
		if q.peer == nil || !q.voted {
			continue
		}
		if leader < 0 || leader == p {
			q.out = g.message(q.out, p, kindStale, 0, 0)
		} else {
			q.out = g.redirectTo(q.out, p, leader)
		}
		g.dismiss(q)
	}
}

// refuse tells a guest that waits here that it went another way.
func (g *Game) refuse(player int, q *guest) {
	q.out = g.message(q.out, player, kindRejected, 0, forked)
	g.dismiss(q)
}

// dismiss ends the connection with a guest in a Wait, in which it gets what
// this one had to say.
func (g *Game) dismiss(q *guest) {
	q.voted, q.pulling, q.rejected, q.since = false, false, true, g.now
}

// takeOver is the part of a candidate's tick that waits for a quorum.
func (g *Game) takeOver(now time.Duration) error {
	s := g.cfg.Session
	votes, most, source, pulling := 1, s.Known(), -1, false
	for p := range g.guests {
		q := &g.guests[p]
		if q.peer == nil || !q.voted || q.hello.id != g.id {
			continue
		}
		if g.leftBehind(q.hello) { // its ticks are not to be taken
			g.refuse(p, q)
			continue
		}
		votes++
		pulling = pulling || q.pulling
		if q.hello.known > most {
			most, source = q.hello.known, p
		}
	}
	if votes < g.cfg.Migrate.Quorum && now-g.pendingAt >= pendingFor*g.cfg.Migrate.Wait {
		// Perhaps the others went on elsewhere: look for them.
		g.abandon(-1)
		g.candidate = (g.cfg.Local + 1) % g.players
		if g.peer != nil {
			g.peer.Close()
			g.hangUp()
		}
		return nil
	}
	if votes < g.cfg.Migrate.Quorum || pulling {
		return nil
	}
	if source >= 0 {
		q := &g.guests[source]
		q.pulling = true
		q.out = g.message(q.out, source, kindPull, s.Known()+1, most)
		return nil
	}
	if s.Tick() < s.Known() {
		return nil // to follow first
	}
	if g.unhashed {
		g.unhashed = false
		return nil // compare takes them at the end of this tick
	}
	for p := range g.guests {
		q := &g.guests[p]
		if q.peer == nil || !q.voted || q.hello.id != g.id {
			continue
		}
		if g.forked(q.hello) {
			g.refuse(p, q)
			votes--
		}
	}
	if votes < g.cfg.Migrate.Quorum {
		return nil
	}
	return g.promote()
}

// readPulled reads what is handed over until limit bytes wait.
func (q *guest) readPulled(limit int) {
	var b [4096]byte
	for len(q.pulled) < limit {
		n := q.peer.RecvBulk(b[:min(len(b), limit-len(q.pulled))])
		if n == 0 {
			return
		}
		q.pulled = append(q.pulled, b[:n]...)
	}
}

// startPull reads what comes before the ticks: where they start, and a
// snapshot if they do not go on from what this one knows.
func (g *Game) startPull(ticks core.Ticks, q *guest) error {
	if q.readPulled(pullHeader); len(q.pulled) < pullHeader {
		return nil
	}
	from, size := binary.BigEndian.Uint64(q.pulled), binary.BigEndian.Uint32(q.pulled[8:])
	switch {
	case from == 0:
		return ErrHistoryExpired
	case size == 0 && from != g.cfg.Session.Known()+1:
		return errors.New("online: handed over the wrong ticks")
	case size != 0:
		if err := g.checkSnapshot(from, size); err != nil {
			return err
		}
		end := pullHeader + int(size)
		if q.readPulled(end); len(q.pulled) < end {
			return nil
		}
		if err := g.restore(ticks, from, q.pulled[pullHeader:end]); err != nil {
			return err
		}
	}
	q.started, q.pulled = true, nil
	return nil
}

// pull takes ticks the candidate lacks from one who knows them.
func (g *Game) pull(ticks core.Ticks, q *guest) error {
	if !q.started {
		if err := g.startPull(ticks, q); err != nil || !q.started {
			return err
		}
		g.unhashed = true
	}
	s := g.cfg.Session
	q.readPulled(readAhead)
	rest := q.pulled
	for s.Known() < q.hello.known {
		commands, after, err := split(g.commands[:0], rest, g.players)
		if g.commands = commands; errors.Is(err, errShort) {
			break
		} else if err != nil {
			return err
		}
		if err := s.Confirm(s.Known()+1, commands); errors.Is(err, rollback.ErrAhead) {
			break // follow first
		} else if err != nil {
			return err
		}
		g.record(s.Known(), commands)
		rest = after
	}
	q.pulled = q.pulled[:copy(q.pulled, rest)]
	q.pulling = s.Known() < q.hello.known
	return nil
}

// handOver sends the ticks from one on to a candidate that lacks them. Before
// those that are left of a longer gap comes a snapshot; without one the
// candidate hears that this one cannot help it.
func (g *Game) handOver(from uint64) {
	var snap []byte
	if from < g.history.first {
		if from, snap = g.snapshot(); snap == nil {
			g.out = append(g.out, make([]byte, pullHeader)...)
			return
		}
	}
	g.out = binary.BigEndian.AppendUint64(g.out, from)
	g.out = append(binary.BigEndian.AppendUint32(g.out, uint32(len(snap))), snap...)
	for t := from; t < g.history.end; t++ {
		g.out = append(g.out, g.history.at(t)...)
	}
}

// promote makes a candidate the host.
func (g *Game) promote() error {
	s := g.cfg.Session
	if err := s.Promote(g.cfg.Migrate.Patience); err != nil {
		return err
	}
	g.pending = false
	// No guest that waits knows a later host; see answer.
	g.joined(epoch{n: g.epoch.n + 1, leader: g.cfg.Local, start: s.Known()})
	if g.peer != nil {
		g.peer.Close()
		g.hangUp()
	}
	g.candidate, g.quorate, g.lonely = g.cfg.Local, true, -1
	return nil
}

// closeGuests ends the connections of all guests.
func (g *Game) closeGuests() {
	for p := range g.guests {
		if q := &g.guests[p]; q.peer != nil {
			q.peer.Close()
		}
	}
}

// quorum stops a host that has had too few players for too long.
func (g *Game) quorum(now time.Duration) error {
	m := g.cfg.Migrate
	if m == nil {
		return nil
	}
	votes := 1
	for p := range g.guests {
		if q := &g.guests[p]; q.peer != nil && q.next > 0 && q.peer.Connected() {
			votes++
		}
	}
	switch {
	case votes >= m.Quorum:
		g.quorate, g.lonely = true, -1
	case !g.quorate:
	case g.lonely < 0:
		g.lonely = now
	case now-g.lonely >= time.Duration(g.players)*m.Wait: // time for them to come back
		g.closeGuests()
		g.err = ErrNoQuorum
		return g.err
	}
	return nil
}

// seek dials the next player while this guest has no host.
func (g *Game) seek(now time.Duration) {
	m := g.cfg.Migrate
	if g.peer != nil {
		// An idle session carries its first bulk bytes slowly: one that is up
		// has longer to answer.
		patience := m.Wait
		if g.peer.Connected() {
			patience *= answerWaits
		}
		if g.welcomed || g.waiting || now-g.dialed < patience {
			return
		}
		g.peer.Close() // no answer: the next one
		g.hangUp()
		g.next()
	}
	if g.id == [idSize]byte{} && now-g.dialed < redial {
		return // nobody to take over from: dial calmly
	}
	if g.pending && g.cfg.Local == 0 {
		return // nobody before this one to look for
	}
	for range g.players + 1 {
		c := g.candidate
		switch {
		case c == g.cfg.Local:
			if g.id != [idSize]byte{} {
				// Then look for one before this one.
				g.pending, g.pendingAt, g.candidate = true, now, 0
				if g.cfg.Local == 0 {
					return
				}
				continue
			}
			g.next()
			continue
		case g.pending && c > g.cfg.Local:
			g.candidate = 0
			continue
		}
		g.dialed = now
		if a, ok := m.Address(c); ok {
			if p, err := g.cfg.Endpoint.Dial(now, a, g.cfg.Keys[c]); err == nil {
				g.peer = p
				return
			}
		}
		g.next()
	}
}

// next goes on to the next player to dial.
func (g *Game) next() {
	if g.pending {
		g.candidate = (g.candidate + 1) % max(1, g.cfg.Local)
		return
	}
	g.candidate = (g.candidate + 1) % g.players
}

// skip hangs up and dials the next player.
func (g *Game) skip() {
	if g.peer != nil {
		g.peer.Close()
		g.hangUp()
	}
	g.next()
}

// redirect dials the host another player names.
func (g *Game) redirect(leader int) {
	if leader < 0 || leader >= g.players || leader == g.cfg.Local {
		g.skip()
		return
	}
	if g.pending {
		g.abandon(leader)
	}
	if g.peer != nil {
		g.peer.Close()
		g.hangUp()
	}
	g.candidate = leader
}
