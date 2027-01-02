package store

import (
	"uuid"

	"github.com/mlange-42/ark/ecs"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// SpawnComponents creates a row in its final Ark archetype. The loaders
// fill fields after this call and propagate once the whole scene is ready.
// Nil entries represent skipped, unknown scene components.
func (s *Store) SpawnComponents(id uuid.UUID, types []*world.ComponentType) (world.Entity, error) {
	if len(types) == 0 {
		return s.Spawn(id)
	}
	var columns [world.MaxTypeSet]ecs.ID
	var seen [world.MaxTypeSet]bool
	copy(columns[:], s.baseIDs[:])
	n := len(s.baseIDs)
	local := false
	for _, ct := range types {
		if ct == nil {
			continue
		}
		sl := s.slot(ct.ID())
		if sl == nil || sl.typ != ct.GoType() {
			return world.Entity{}, core.Codef(core.CodeNotFound, "spawn: invalid component %d", ct.ID())
		}
		i := sl.id.Index()
		if seen[i] {
			continue
		}
		seen[i] = true
		columns[n] = sl.id
		n++
		if ct.ID() == world.TransformComponentID {
			local = true
		}
	}
	implicit := local && !seen[s.hier.globalID.Index()]
	if implicit {
		columns[n] = s.hier.globalID
		n++
	}
	e, err := s.spawn(id, columns[:n])
	if err != nil {
		return world.Entity{}, err
	}
	a := s.handles[e.Index()]
	t := s.slots.Load()
	if implicit {
		*s.hier.gx.GetUnchecked(a) = world.IdentityGlobal()
		n--
	}
	for _, col := range columns[len(s.baseIDs):n] {
		sl := &t.slots[t.index[col.Index()]]
		sl.ct.Init(s.box(sl, a))
	}
	if local {
		s.hier.dirty = true
	}
	return e, nil
}
