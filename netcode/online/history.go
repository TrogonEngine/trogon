package online

import (
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/trogonengine/core"
	"github.com/trogonengine/trogon/netcode"
	"github.com/trogonengine/trogon/netcode/rollback"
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
	if save := g.cfg.SaveSnapshot; save != nil {
		return g.cfg.Session.EnableSnapshots(uint64(n), func() ([]byte, error) {
			data, err := save()
			if len(data) > MaxSnapshotBytes {
				return nil, fmt.Errorf("online: snapshot exceeds %d bytes", MaxSnapshotBytes)
			}
			return data, err
		})
	}
	return nil
}

func (h *commandHistory) at(tick uint64) []byte {
	return h.slots[tick%uint64(len(h.slots))]
}

func (h *commandHistory) push(commands [][]byte) {
	n := uint64(len(h.slots))
	b := h.at(h.end)[:0]
	for _, cmd := range commands {
		b = append(append(b, byte(len(cmd))), cmd...)
	}
	h.slots[h.end%n] = b
	h.end++
	if h.end-h.first > n {
		h.first++
	}
}

// welcome replies to a complete hello. First tick zero denotes rejection.
// The last tick then carries a rejection code.
func (g *Game) welcome(player int, q *guest) {
	id := [idSize]byte(q.in)
	from := binary.BigEndian.Uint64(q.in[idSize:]) + 1
	last := g.history.end - 1
	var snap rollback.Hash
	var data, seed []byte
	switch {
	case g.cfg.AllowJoin != nil && !g.cfg.AllowJoin(player):
		from, last = 0, denied
	case readMatch(q.in[idSize+8:]) != g.cfg.Match:
		from, last = 0, mismatch
	case id != g.id && (id != [idSize]byte{} || from != g.start), from < g.start, from > g.history.end:
		from, last = 0, 0
	case from < g.history.first:
		snap, data = g.cfg.Session.Snapshot()
		if snap.Tick < g.history.first || snap.Tick > last {
			from, last = 0, expired
		} else {
			seed = g.history.at(snap.Tick)
			from = snap.Tick + 1
		}
	}
	out := append(append(q.out, g.id[:]...), byte(player))
	out = binary.BigEndian.AppendUint64(out, from)
	out = binary.BigEndian.AppendUint64(out, last)
	if seed != nil {
		out = binary.BigEndian.AppendUint32(out, uint32(8+len(seed)+len(data)))
		out = binary.BigEndian.AppendUint64(out, snap.Hash)
		out = append(out, seed...)
		out = append(out, data...)
	} else {
		out = binary.BigEndian.AppendUint32(out, 0)
	}
	if from == 0 {
		q.rejected = true
	} else {
		for tick := from; tick <= last; tick++ {
			out = append(out, g.history.at(tick)...)
		}
		q.next = last + 1
	}
	q.out = out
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
	g.in = append(g.in, g.buf[:g.peer.RecvBulk(g.buf[:room])]...)
}

func (g *Game) readWelcome(ticks core.Ticks) (bool, error) {
	g.readBulk(welcomeSize)
	if len(g.in) < welcomeSize {
		return false, nil
	}
	id, player := [idSize]byte(g.in), int(g.in[idSize])
	from, to := binary.BigEndian.Uint64(g.in[idSize+1:]), binary.BigEndian.Uint64(g.in[idSize+9:])
	size := binary.BigEndian.Uint32(g.in[idSize+17:])
	s := g.cfg.Session
	switch {
	case player != g.cfg.Local:
		return false, fmt.Errorf("online: the host says this is player %d, not %d", player, g.cfg.Local)
	case g.id != id && g.id != [idSize]byte{}:
		return false, ErrOtherGame
	case from == 0 && to == denied:
		return false, ErrJoinDenied
	case from == 0 && to == mismatch:
		return false, ErrMatchMismatch
	case from == 0 && to == expired:
		return false, ErrHistoryExpired
	case from == 0 || to >= 1<<63 || to+1 < from || size == 0 && from != s.Known()+1:
		return false, ErrOtherGame
	}
	if size != 0 {
		if size > MaxSnapshotBytes+8+netcode.MaxCommand || size < 8 || from <= s.Known()+1 {
			return false, errors.New("online: invalid snapshot header")
		}
		if g.cfg.LoadSnapshot == nil {
			return false, ErrHistoryExpired
		}
		end := welcomeSize + int(size)
		g.readBulk(end)
		if len(g.in) < end {
			return false, nil
		}
		payload := g.in[welcomeSize:end]
		hash := rollback.Hash{Tick: from - 1, Hash: binary.BigEndian.Uint64(payload)}
		cmds, state, ok := split(nil, payload[8:], g.players)
		if !ok || len(payload)-8-len(state) >= netcode.MaxCommand || len(state) > MaxSnapshotBytes {
			return false, errors.New("online: malformed snapshot")
		}
		for _, cmd := range cmds {
			if len(cmd) > MaxCommand(g.players) {
				return false, errors.New("online: oversized snapshot command")
			}
		}
		if err := s.RestoreSnapshot(ticks, hash, cmds, func() error { return g.cfg.LoadSnapshot(state) }); err != nil {
			return false, err
		}
	}
	g.id, g.backlog, g.welcomed, g.in = id, to, true, nil
	return true, nil
}
