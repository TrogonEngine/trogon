package world

import (
	"uuid"

	"github.com/trogonengine/core/contracts/world"
)

// Only allocate the ring for stores with incremental readers. Any increment
// of Changes outside markTransform opens a gap. This also prevents a handle
// from being resolved across a structural change or slot reuse.
type transformJournal struct {
	base, through uint64
	entries       [4096]world.Entity
}

// TouchTransform implements world.TransformChanges.
func (s *Store) TouchTransform() { s.markTransform(world.Entity{}) }

func (s *Store) markTransform(e world.Entity) {
	s.changes++
	j := s.journal
	if j == nil {
		return
	}
	if j.through+1 != s.changes {
		j.base = s.changes - 1
	}
	j.through = s.changes
	const capacity = uint64(len(j.entries))
	if j.through-j.base > capacity {
		j.base = j.through - capacity
	}
	j.entries[j.through%capacity] = e
}

// ChangedTransforms implements world.TransformChanges.
func (s *Store) ChangedTransforms(since uint64, dst []uuid.UUID) ([]uuid.UUID, bool) {
	if s.journal == nil {
		s.journal = &transformJournal{base: s.changes, through: s.changes}
	}
	j := s.journal
	if since == s.changes {
		return dst, true
	}
	if since > s.changes || since < j.base || j.through != s.changes {
		return dst, false
	}
	for since < j.through {
		since++
		e := j.entries[since%uint64(len(j.entries))]
		if e != (world.Entity{}) {
			dst = append(dst, s.ID(e))
		}
	}
	return dst, true
}
