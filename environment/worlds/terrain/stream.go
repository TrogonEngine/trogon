package terrain

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/environment/worlds/terrain/internal/land"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// StreamBudget bounds the samples retained by a Map and new background
// loads per physics tick. Collision patches are always ready before physics,
// even if they alone exceed the target. Drawing has its own upload budget.
type StreamBudget struct {
	LoadsPerTick   int
	MaxPatches     int
	MaxSampleBytes int64 // heights and biomes, including each patch's ring
	MaxRequests    int   // total input cells across all owners, including repeats
}

// StreamPriority orders background work. Within each class, earlier cells
// in the input path win. Equal positions break ties in row order.
type StreamPriority uint8

const (
	PlayerPath StreamPriority = iota
	RemoteCamera
	Mission
)

// StreamStats describes the last completed tick. Queued patches fit the
// target and await a turn. Deferred patches wait for capacity or a change
// in priority. SampleBytes excludes mesh, physics and bookkeeping storage.
type StreamStats struct {
	Owners, Requests, Distinct           int
	Required, Resident, Queued, Deferred int
	Loaded, Evicted                      int    // changes since the previous tick
	Generated, Reused                    uint64 // cumulative for this terrain
	SampleBytes                          int64
	OverBudget                           bool
}

type request struct {
	owner    uuid.UUID
	priority StreamPriority
	path     []procedural.Cell
}

type rankedPatch struct {
	cell     procedural.Cell
	priority StreamPriority
	index    int
}

func earlier(a, b rankedPatch) int {
	return cmp.Or(cmp.Compare(a.priority, b.priority), cmp.Compare(a.index, b.index), cmp.Compare(a.cell.Z, b.cell.Z), cmp.Compare(a.cell.X, b.cell.X))
}

type patchStream struct {
	requests []request
	count    int
	dirty    bool
	order    []rankedPatch
	indices  map[procedural.Cell]int
	cells    []procedural.Cell
	window   *worlds.Window
	stats    StreamStats
}

// PatchCell converts a point in world metres to a patch coordinate.
func (m *Map) PatchCell(x, z float32) (procedural.Cell, bool) {
	if l := m.resolve(nil); l != nil {
		return l.Cell(x, z)
	}
	return procedural.Cell{}, false
}

// RequestPatches replaces one owner's ordered path. Repeated cells have
// one reference per owner. A failed request preserves the old path. An
// empty path releases the owner. Call on the app goroutine between ticks
// or from a system ordered before SystemGround with terrain read access.
// These are cache hints, never a source of simulation state. A new terrain
// entity or generation settings clear the requests.
func (m *Map) RequestPatches(owner uuid.UUID, priority StreamPriority, cells []procedural.Cell) error {
	if owner == (uuid.UUID{}) || priority > Mission {
		return errors.New("invalid terrain request owner or priority")
	}
	if len(cells) == 0 {
		m.ReleasePatches(owner)
		return nil
	}
	l := m.resolve(nil)
	if l == nil {
		return errors.New("cannot request patches without a valid terrain")
	}
	s := &m.stream
	i := s.find(owner)
	var prev request
	if i >= 0 {
		prev = s.requests[i]
		if prev.priority == priority && slices.Equal(prev.path, cells) {
			return nil
		}
	}
	if len(cells) > m.cfg.Stream.MaxRequests-(s.count-len(prev.path)) {
		return fmt.Errorf("terrain request exceeds %d input cells", m.cfg.Stream.MaxRequests)
	}
	limit := int32(land.Limit) / l.Spec.Size
	for _, c := range cells {
		if c.X < -limit || c.X >= limit || c.Z < -limit || c.Z >= limit {
			return fmt.Errorf("patch %v outside terrain", c)
		}
	}
	if i < 0 {
		i = len(s.requests)
		s.requests = append(s.requests, request{})
	}
	s.count += len(cells) - len(prev.path)
	s.requests[i] = request{owner, priority, slices.Clone(cells)}
	s.dirty = true
	return nil
}

func (s *patchStream) find(owner uuid.UUID) int {
	for i := range s.requests {
		if s.requests[i].owner == owner {
			return i
		}
	}
	return -1
}

// ReleasePatches drops this owner's references. The next tick cancels
// abandoned work and evicts patches that no remaining source needs.
func (m *Map) ReleasePatches(owner uuid.UUID) {
	s := &m.stream
	if i := s.find(owner); i >= 0 {
		s.count -= len(s.requests[i].path)
		s.requests = slices.Delete(s.requests, i, i+1)
		s.dirty = true
	}
}

// Patch returns an immutable resident patch, if available after the last
// tick. Keeping the result alive also retains its samples after eviction.
func (m *Map) Patch(cell procedural.Cell) (*worlds.Patch, bool) {
	if m.stream.window == nil {
		return nil, false
	}
	return m.stream.window.Patch(cell)
}

// GroundLoaded reports whether this patch has resident samples and a
// matching collider in this world's physics space. Call between ticks.
// A request alone only warms samples. Place an active focus at a landing
// before moving the player to it, then keep it covered through the handoff.
func (m *Map) GroundLoaded(cell procedural.Cell) bool {
	l := m.resolve(nil)
	if l == nil || m.from.PhysicsDistance <= 0 {
		return false
	}
	if _, ok := m.Patch(cell); !ok {
		return false
	}
	sp, ok := physics.SpaceOf(m.w)
	return ok && l.HasGround(sp, m.id, m.from.Layer, cell)
}

// Streaming returns cache diagnostics for the last completed tick.
func (m *Map) Streaming() StreamStats { return m.stream.stats }

func (s *patchStream) rank() {
	s.order = s.order[:0]
	if s.indices == nil {
		s.indices = make(map[procedural.Cell]int)
	}
	clear(s.indices)
	for _, r := range s.requests {
		for i, c := range r.path {
			candidate := rankedPatch{c, r.priority, i}
			if at, ok := s.indices[c]; ok {
				if earlier(candidate, s.order[at]) < 0 {
					s.order[at] = candidate
				}
				continue
			}
			s.indices[c] = len(s.order)
			s.order = append(s.order, candidate)
		}
	}
	slices.SortFunc(s.order, earlier)
}

func row(a, b procedural.Cell) int { return cmp.Or(cmp.Compare(a.Z, b.Z), cmp.Compare(a.X, b.X)) }

// update admits the highest-ranked distinct cells before choosing a batch.
// Already resident low-priority cells cannot block a newly arrived player.
// The limit counts cells rather than milliseconds so workers and frame
// timings cannot change admission.
//
// Required cells are all generated in the tick, however many there are,
// and before the tick's physics: the grounds of a tick are those around
// its foci whatever came before, which restoring a checkpoint and replays
// rely on. Requests ahead of a teleport (see GroundLoaded) keep that tick
// short. Cancelling ctx, at shutdown, stops the generation.
func (s *patchStream) update(ctx context.Context, l *land.Land, required []procedural.Cell, changed bool, cfg *Config, shared *worlds.Window) error {
	if l == nil {
		return nil
	}
	if !s.dirty && !changed && s.stats.Queued == 0 {
		s.stats.Loaded, s.stats.Evicted = 0, 0
		return nil
	}
	if s.dirty {
		s.rank()
	}
	n := int64(l.Spec.Size) + 3
	bytes := n * n * 5 // int32 height and uint8 biome per sample
	capacity := int(min(int64(cfg.Stream.MaxPatches), cfg.Stream.MaxSampleBytes/bytes))
	next := StreamStats{Owners: len(s.requests), Requests: s.count, Distinct: len(s.order), Required: len(required), OverBudget: len(required) > capacity}
	s.cells = append(s.cells[:0], required...)
	free, loads := capacity-len(required), cfg.Stream.LoadsPerTick
	for _, item := range s.order {
		c := item.cell
		if _, held := slices.BinarySearchFunc(required, c, row); held {
			continue
		}
		if free <= 0 {
			next.Deferred++
			continue
		}
		free--
		present := false
		if s.window != nil {
			_, present = s.window.Patch(c)
		}
		if !present {
			if loads == 0 {
				next.Queued++
				continue
			}
			loads--
		}
		s.cells = append(s.cells, c)
	}
	if s.window == nil && len(s.cells) > 0 {
		w, err := l.Window()
		if err != nil {
			return err
		}
		s.window = w
	}
	if s.window != nil {
		added, reused, err := s.window.MoveSharing(ctx, s.cells, cfg.Workers, shared)
		if err != nil {
			s.dirty = true
			return err
		}
		next.Loaded = len(added)
		next.Resident = s.window.Len()
		next.SampleBytes = int64(next.Resident) * bytes
		next.Evicted = s.stats.Resident + next.Loaded - next.Resident
		next.Generated = s.stats.Generated + uint64(next.Loaded-reused)
		next.Reused = s.stats.Reused + uint64(reused)
	}
	s.stats = next
	s.dirty = false
	return nil
}
