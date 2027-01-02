package online

import (
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/rollback"
)

const (
	// DefaultHistoryTicks keeps a little over two minutes at 60 Hz.
	DefaultHistoryTicks = 8192
	// MaxSnapshotBytes limits a game's encoded state before framing.
	MaxSnapshotBytes = 4 << 20
)

// ErrHistoryExpired means the guest needs an older tick than the host
// retains, and a portable snapshot is unavailable.
var ErrHistoryExpired = errors.New("online: command history expired and no snapshot is available")

// Each slot owns its storage. The transport copies commands into its own
// retransmission window and a pending welcome owns a copy of its suffix.
type commandHistory struct {
	first, end uint64 // [first, end)
	slots      [][]byte
}

func (g *Game) initHistory() error {
	n := g.cfg.HistoryTicks
	if n == 0 {
		n = DefaultHistoryTicks
	}
	if n < netcode.CommandWindow || n > 1<<20 {
		return fmt.Errorf("online: invalid history of %d ticks", n)
	}
	g.history = commandHistory{first: g.start, end: g.start, slots: make([][]byte, n)}
	return g.enableSnapshots()
}

// enableSnapshots lets the host send snapshots, if the game can save them. A
// guest that may become the host takes them too, or it would have none for
// those who join it in its first HistoryTicks.
func (g *Game) enableSnapshots() error {
	save := g.cfg.SaveSnapshot
	if save == nil {
		return nil
	}
	interval := uint64(len(g.history.slots))
	if n := g.cfg.SnapshotInterval; n != 0 {
		if n > interval {
			return fmt.Errorf("online: snapshot interval %d exceeds history of %d ticks", n, interval)
		}
		interval = n
	}
	return g.cfg.Session.EnableSnapshots(interval, func() ([]byte, error) {
		data, err := save()
		if len(data) > MaxSnapshotBytes {
			return nil, fmt.Errorf("online: snapshot exceeds %d bytes", MaxSnapshotBytes)
		}
		return data, err
	})
}

func (h *commandHistory) at(tick uint64) []byte {
	return h.slots[tick%uint64(len(h.slots))]
}

func (h *commandHistory) push(commands [][]byte) {
	n := uint64(len(h.slots))
	b := h.at(h.end)[:0]
	for _, cmd := range commands {
		b = append(appendLength(b, len(cmd)), cmd...)
	}
	h.slots[h.end%n] = b
	h.end++
	if h.end-h.first > n {
		h.first++
	}
}

// record keeps a tick a guest has confirmed, for when it becomes the host.
func (g *Game) record(tick uint64, commands [][]byte) {
	if g.history.slots == nil {
		return
	}
	if tick != g.history.end { // after a snapshot
		g.history.first, g.history.end = tick, tick
	}
	g.history.push(commands)
}

// welcome replies to a complete hello.
func (g *Game) welcome(player int, q *guest) {
	h := q.hello
	from := h.known + 1
	last := g.history.end - 1
	var snap []byte
	code := uint64(0)
	switch {
	case g.cfg.AllowJoin != nil && !g.cfg.AllowJoin(player):
		code = denied
	case h.match != g.cfg.Match:
		code = mismatch
	case h.id != g.id && (h.id != [idSize]byte{} || from != g.start), from < g.start:
		code = other
	case g.cfg.Migrate != nil && h.id == g.id && g.epoch.before(h.epoch):
		// The others may have gone on without this host. One guest's word is
		// not enough to stop: the lack of a quorum does that. Send it on.
		q.out = g.message(q.out, player, kindStale, 0, 0)
		q.rejected = true
		return
	case from > g.history.end || g.forked(h):
		code = forked
	case from < g.history.first:
		if from, snap = g.snapshot(); snap == nil {
			code = expired
		}
	}
	if code != 0 {
		q.out = g.message(q.out, player, kindRejected, 0, code)
		q.rejected = true
		return
	}
	out := g.message(q.out, player, kindJoined, from, last)
	binary.BigEndian.PutUint32(out[len(out)-welcomeSize+idSize+2+16:], uint32(len(snap)))
	out = append(out, snap...)
	for tick := from; tick <= last; tick++ {
		out = append(out, g.history.at(tick)...)
	}
	for i := range q.margins {
		q.margins[i] = marginMax // no reason to hurry or wait yet
	}
	q.next = last + 1
	q.out = out
}

// snapshot packs the last confirmed snapshot, with its hash and the commands
// of its tick, for one who lacks ticks that left the history. It is nil if
// there is none that the history goes on from, at tick from.
func (g *Game) snapshot() (from uint64, packed []byte) {
	h, data := g.cfg.Session.Snapshot()
	if h.Tick < g.history.first || h.Tick >= g.history.end {
		return 0, nil
	}
	seed := g.history.at(h.Tick)
	packed = binary.BigEndian.AppendUint64(make([]byte, 0, 8+len(seed)+len(data)), h.Hash)
	return h.Tick + 1, append(append(packed, seed...), data...)
}

// checkSnapshot reports whether this one can take a snapshot of so many bytes
// with the state before tick from.
func (g *Game) checkSnapshot(from uint64, size uint32) error {
	switch {
	case size > MaxSnapshotBytes+8+netcode.MaxCommand || size < 8 || from <= g.cfg.Session.Known()+1:
		return errors.New("online: invalid snapshot header")
	case g.cfg.LoadSnapshot == nil:
		return ErrHistoryExpired
	}
	return nil
}

// restore goes on from a packed snapshot, at tick from.
func (g *Game) restore(ticks core.Ticks, from uint64, packed []byte) error {
	h := rollback.Hash{Tick: from - 1, Hash: binary.BigEndian.Uint64(packed)}
	cmds, state, err := split(nil, packed[8:], g.players)
	if err != nil || len(packed)-8-len(state) >= netcode.MaxCommand || len(state) > MaxSnapshotBytes {
		return errors.New("online: malformed snapshot")
	}
	if err := g.cfg.Session.RestoreSnapshot(ticks, h, cmds, func() error { return g.cfg.LoadSnapshot(state) }); err != nil {
		return err
	}
	g.record(h.Tick, cmds)
	return nil
}

// message appends a message of the host or of a candidate to a guest, without
// a snapshot.
func (g *Game) message(b []byte, player int, kind byte, from, last uint64) []byte {
	b = append(append(append(b, g.id[:]...), byte(player)), kind)
	b = binary.BigEndian.AppendUint64(b, from)
	b = binary.BigEndian.AppendUint64(b, last)
	b = binary.BigEndian.AppendUint32(b, 0)
	return g.epoch.appendTo(b)
}

// readBulk appends at most one read-ahead block, stopping at limit.
func (g *Game) readBulk(limit int) {
	room := min(readAhead, limit-len(g.in))
	if room <= 0 {
		return
	}
	if cap(g.buf) < room {
		g.buf = make([]byte, room)
	}
	if n := g.peer.RecvBulk(g.buf[:room]); n > 0 {
		g.in = append(g.in, g.buf[:n]...)
		g.dialed = g.now // a snapshot may be long under way: this is no silence
	}
}

// readWelcome reads what the host, or a candidate, says. It is true once this
// guest plays.
func (g *Game) readWelcome(ticks core.Ticks) (bool, error) {
	for {
		g.readBulk(welcomeSize)
		if len(g.in) < welcomeSize {
			return false, nil
		}
		joined, again, err := g.readMessage(ticks)
		if !again || err != nil || g.peer == nil {
			return joined, err
		}
	}
}

// readMessage takes one message of the host or of a candidate. again is true
// if another one may follow.
func (g *Game) readMessage(ticks core.Ticks) (joined, again bool, err error) {
	b := g.in
	id, player, kind := [idSize]byte(b), int(b[idSize]), b[idSize+1]
	from, to := binary.BigEndian.Uint64(b[idSize+2:]), binary.BigEndian.Uint64(b[idSize+10:])
	size := binary.BigEndian.Uint32(b[idSize+18:])
	ep := parseEpoch(b[welcomeSize-17:])
	s := g.cfg.Session
	switch {
	case player != g.cfg.Local:
		return false, false, fmt.Errorf("online: the host says this is player %d, not %d", player, g.cfg.Local)
	case g.id != id && g.id != [idSize]byte{} && !g.seeking():
		return false, false, ErrOtherGame
	case g.id != id && g.id != [idSize]byte{}, kind == kindStale:
		g.skip() // another game, or one this guest is past
		return false, false, nil
	case kind == kindHold:
		if g.pending {
			g.abandon(g.candidate) // a candidate before this one
		}
		g.waiting = true
		g.in = g.in[:copy(g.in, g.in[welcomeSize:])]
		return false, true, nil
	case kind == kindRedirect:
		g.redirect(ep.leader)
		return false, false, nil
	case kind == kindPull:
		g.in = g.in[:copy(g.in, g.in[welcomeSize:])]
		g.handOver(from)
		return false, true, nil
	case kind == kindRejected && to == denied:
		return false, false, ErrJoinDenied
	case kind == kindRejected && to == mismatch:
		return false, false, ErrMatchMismatch
	case kind == kindRejected && to == expired:
		return false, false, ErrHistoryExpired
	case kind == kindRejected && to == forked:
		return false, false, ErrForked
	case kind != kindJoined || from == 0 || to >= 1<<63 || to+1 < from || size == 0 && from != s.Known()+1:
		return false, false, ErrOtherGame
	case ep.leader != g.candidate || ep.n >= 1<<63:
		return false, false, fmt.Errorf("online: player %d says player %d is the host", g.candidate, ep.leader)
	}
	if size != 0 {
		if err := g.checkSnapshot(from, size); err != nil {
			return false, false, err
		}
		if g.pending {
			g.abandon(ep.leader) // this may take longer than a candidate waits
		}
		end := welcomeSize + int(size)
		g.readBulk(end)
		if len(g.in) < end {
			return false, false, nil
		}
		if err := g.restore(ticks, from, g.in[welcomeSize:end]); err != nil {
			return false, false, err
		}
	}
	g.id, g.backlog, g.welcomed, g.in = id, to, true, nil
	g.joined(ep)
	return true, false, nil
}
