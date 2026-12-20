package rollback

import (
	"errors"
	"fmt"
	"slices"

	"github.com/trogonengine/core"
)

// Local checkpoints contain restore closures tied to one live world. A game
// can additionally encode portable state at a subset of those boundaries.
type snapshots struct {
	every uint64
	write func() ([]byte, error)
	hash  Hash
	data  []byte
}

// EnableSnapshots asks the host for portable state at checkpoint boundaries,
// at most interval ticks apart. The writer may also run on predicted or
// replayed ticks and must have no side effects. Only confirmed snapshots
// become available through [Session.Snapshot]. Call before driving the game.
func (s *Session) EnableSnapshots(interval uint64, write func() ([]byte, error)) error {
	if !s.host() || interval < s.cfg.Every || write == nil {
		return errors.New("rollback: snapshots need a host, a writer and at least one checkpoint interval")
	}
	s.snapshots = snapshots{every: interval - interval%s.cfg.Every, write: write}
	return nil
}

// Snapshot returns the latest confirmed portable snapshot and its hash.
// The tick is zero until the first one. The returned bytes are read-only.
func (s *Session) Snapshot() (Hash, []byte) {
	return s.snapshots.hash, s.snapshots.data
}

// RestoreSnapshot moves a guest forward to a confirmed boundary. Commands
// are the inputs at that boundary, used to predict the next tick. Load must
// restore the complete game state, including any events or queued work that
// affect later ticks. The driver resets the clock, events and command queue
// before load. A failed load or hash check restores the prior local state.
func (s *Session) RestoreSnapshot(ticks core.Ticks, h Hash, commands [][]byte, load func() error) error {
	if s.err != nil {
		return s.err
	}
	if s.host() || load == nil || len(commands) != len(s.ring) || h.Tick <= s.Known() ||
		h.Tick%s.cfg.Every != 0 || h.Tick >= 1<<63 {
		return errors.New("rollback: invalid guest snapshot")
	}
	w, events, now := s.cfg.World, s.cfg.App.Events(), s.Tick()
	before, err := w.CheckpointResources()
	if err != nil {
		return err
	}
	restoreEvents := events.Checkpoint()
	w.Restarted()
	events.Clear()
	ticks.Rewind(h.Tick)
	err = load()
	if err == nil && w.StateHash() != h.Hash {
		err = fmt.Errorf("rollback: snapshot hash mismatch at tick %d", h.Tick)
	}
	if err == nil {
		err = s.save()
	}
	if err != nil {
		ticks.Rewind(now)
		restoreEvents()
		if restoreErr := w.RestoreResources(before); restoreErr != nil {
			return s.fail(errors.Join(err, restoreErr))
		}
		return err
	}
	s.saved = slices.Delete(s.saved, 0, len(s.saved)-1)
	for p, cmd := range commands {
		clear(s.ring[p])
		*s.at(p, h.Tick) = entry{tick: h.Tick, has: true, cmd: slices.Clone(cmd), used: slices.Clone(cmd)}
		s.known[p] = h.Tick
	}
	// The snapshot supersedes all local predictions. Do not replay
	// historical sounds or writes from the gap.
	clear(s.effects)
	s.effects = s.effects[:0]
	s.published = h.Tick
	s.told, s.hashed, s.wrong = h.Tick, h.Tick, 0
	s.hashes = append(s.hashes[:0], h)
	return nil
}
