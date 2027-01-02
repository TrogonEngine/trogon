package rollback

import (
	"errors"
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/foundation/core"
)

// Local checkpoints contain restore closures tied to one live world. A game
// can additionally encode portable state at a subset of those boundaries.
type snapshots struct {
	every uint64
	write func() ([]byte, error)
	hash  Hash
	data  []byte
}

// EnableSnapshots asks for portable state at checkpoint boundaries, at most
// interval ticks apart: of the host, and of a guest that may be promoted, so
// that it has a snapshot when it is. The writer may also run on predicted or
// replayed ticks and must have no side effects. Only confirmed snapshots
// become available through [Session.Snapshot]. Call before driving the game.
func (s *Session) EnableSnapshots(interval uint64, write func() ([]byte, error)) error {
	if interval < s.cfg.Every || write == nil {
		return errors.New("rollback: snapshots need a writer and at least one checkpoint interval")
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
	if s.host() {
		return errors.New("rollback: invalid guest snapshot")
	}
	return s.restoreSnapshot(ticks.Rewind, h, commands, load)
}

// ResumeHost installs a confirmed snapshot on a newly created host before
// the first frame. It starts a new prediction window. Commands after the
// saved boundary, including any queued local inputs, are discarded.
func (s *Session) ResumeHost(h Hash, commands [][]byte, data []byte, load func([]byte) error) error {
	if !s.host() || s.Tick() != 0 || s.snapshots.write == nil || load == nil {
		return errors.New("rollback: resuming requires a fresh host and a snapshot codec")
	}
	state := slices.Clone(data)
	if err := s.restoreSnapshot(s.clock.Restore, h, commands, func() error { return load(data) }); err != nil {
		return err
	}
	// A new guest may need the restored snapshot before the next capture.
	s.snapshots.hash, s.snapshots.data = h, state
	for i := uint64(1); i <= s.cfg.Delay; i++ {
		s.learn(s.cfg.Local, h.Tick+i, nil)
	}
	return nil
}

func (s *Session) restoreSnapshot(rewind func(uint64), h Hash, commands [][]byte, load func() error) error {
	if s.err != nil {
		return s.err
	}
	if load == nil || len(commands) != len(s.ring) || h.Tick <= s.Known() ||
		h.Tick%s.cfg.Every != 0 || h.Tick >= 1<<63 {
		return errors.New("rollback: invalid snapshot boundary or commands")
	}
	w, events, now := s.cfg.World, s.cfg.App.Events(), s.Tick()
	before, err := w.CheckpointResources()
	if err != nil {
		return err
	}
	restoreEvents := events.Checkpoint()
	w.Restarted()
	events.Clear()
	rewind(h.Tick)
	err = load()
	if err == nil && w.StateHash() != h.Hash {
		err = fmt.Errorf("rollback: snapshot hash mismatch at tick %d", h.Tick)
	}
	if err == nil {
		err = s.save()
	}
	if err != nil {
		rewind(now)
		restoreEvents()
		if restoreErr := w.RestoreResources(before); restoreErr != nil {
			return s.fail(errors.Join(err, restoreErr))
		}
		return err
	}
	s.drop(0, len(s.saved)-1)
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
	if cp, snap := &s.saved[0], &s.snapshots; cp.portable != nil {
		snap.hash, snap.data = h, cp.portable
	}
	s.told, s.hashed, s.wrong = h.Tick, h.Tick, 0
	s.hashes = append(s.hashes[:0], h)
	return nil
}
