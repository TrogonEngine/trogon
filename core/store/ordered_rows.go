package store

import (
	"slices"
	"uuid"

	"github.com/mlange-42/ark/ecs"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
)

// EachOrdered implements world.OrderedRows. Resolve the component IDs once
// for both the archetype query and the direct scan of the stable-ID index.
func (s *Store) EachOrdered(with []core.ComponentID, start int, visit func(world.Entity, uuid.UUID) bool) {
	var local [8]ecs.ID
	ids := slices.Grow(local[:0], len(with))
	for _, c := range with {
		sl := s.slot(c)
		if sl == nil {
			return
		}
		ids = append(ids, sl.id)
	}

	s.settle()
	rows := s.sorted[start:]
	if len(ids) != 0 && len(rows) >= 256 {
		var hits [128]entry
		if selected, ok := s.orderedSubset(ids, rows, hits[:]); ok {
			rows, ids = selected, nil // all selected rows already match
		}
	}
	u := s.w.Unsafe()
scan:
	for _, row := range rows {
		for _, id := range ids {
			if !u.HasUnchecked(row.e, id) {
				continue scan
			}
		}
		if !visit(handle(row.e), row.id) {
			return
		}
	}
}

// orderedSubset uses archetype counts to skip an empty or universal filter.
// For rare matches, sorting the intersection is cheaper than checking every
// entity. Bound the work by both scratch size and the unvisited suffix.
// Return false for a direct scan. Never hold the query during a callback.
func (s *Store) orderedSubset(ids []ecs.ID, rows, scratch []entry) ([]entry, bool) {
	q := ecs.NewUnsafeFilter(s.w, ids...).Query()
	defer q.Close()
	count := q.Count()
	switch {
	case count == 0:
		return nil, true
	case count == len(s.sorted):
		return rows, true
	case count > min(len(scratch), len(rows)/16):
		return nil, false
	}
	first := rows[0].id
	hits := scratch[:0]
	for q.Next() {
		a := q.Entity()
		id := s.ids.GetUnchecked(a).id
		if id.Compare(first) >= 0 {
			hits = append(hits, entry{id: id, e: a})
		}
	}
	// Ark's table order can change on edits.
	slices.SortFunc(hits, func(a, b entry) int { return a.id.Compare(b.id) })
	return hits, true
}
