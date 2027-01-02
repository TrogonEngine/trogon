package store

import (
	"encoding/binary"
	"slices"
	"uuid"

	"github.com/mlange-42/ark/ecs"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Cap the temporary storage per sparse query. Only larger intersections
// use the 24 KiB buffer. The common case keeps a 3 KiB buffer.
const (
	smallOrderedBatch = 128
	maxOrderedBatch   = 1024
)

// EachOrdered implements world.OrderedRows.
func (s *Store) EachOrdered(with []core.ComponentID, start int, visit func(world.Entity, uuid.UUID) bool) {
	s.settle()
	rows := s.sorted[start:]
	if len(with) != 0 && len(rows) >= 256 {
		// Ark copies the mask before query releases the shared ID buffer.
		q, ok := s.query(with)
		if !ok {
			return
		}
		count := q.Count()
		switch {
		case count == 0:
			q.Close()
			return
		case count == len(s.sorted):
			with = nil // every row matches
		case count <= min(maxOrderedBatch, len(rows)/16):
			// Sorting a small intersection costs less than testing the
			// unvisited suffix. Both paths exhaust q before calling visit.
			if count <= smallOrderedBatch {
				var scratch [smallOrderedBatch]entry
				s.visitSubset(&q, rows[0].id, scratch[:0], visit)
			} else {
				s.visitLargeSubset(&q, rows[0].id, visit)
			}
			return
		}
		q.Close()
	}
	// A direct scan needs its own IDs because the visitor can issue a
	// second query on this store. Resolve once outside the row loop.
	var local [8]ecs.ID
	ids := slices.Grow(local[:0], len(with))
	for _, c := range with {
		sl := s.slot(c)
		if sl == nil {
			return
		}
		ids = append(ids, sl.id)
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

// Keep the large scratch array out of the stack frame of every query.
//
//go:noinline
func (s *Store) visitLargeSubset(q *ecs.UnsafeQuery, first uuid.UUID, visit func(world.Entity, uuid.UUID) bool) {
	var scratch [maxOrderedBatch]entry
	s.visitSubset(q, first, scratch[:0], visit)
}

func (s *Store) visitSubset(q *ecs.UnsafeQuery, first uuid.UUID, hits []entry, visit func(world.Entity, uuid.UUID) bool) {
	for q.Next() {
		a := q.Entity()
		id := s.ids.GetUnchecked(a).id
		if !lessID(&id, &first) {
			hits = append(hits, entry{id: id, e: a})
		}
	}
	// Next closed the query. Ark's table order can change on edits.
	sortEntries(hits)
	for _, row := range hits {
		if !visit(handle(row.e), row.id) {
			return
		}
	}
}

// Two unsigned big-endian words give the byte order of UUID.Compare,
// including IDs that differ only in the last byte.
func lessID(a, b *uuid.UUID) bool {
	ah, bh := binary.BigEndian.Uint64(a[:8]), binary.BigEndian.Uint64(b[:8])
	if ah != bh {
		return ah < bh
	}
	return binary.BigEndian.Uint64(a[8:]) < binary.BigEndian.Uint64(b[8:])
}

func sortEntries(rows []entry) {
	if len(rows) < 2 {
		return
	}
	if len(rows) > maxOrderedBatch {
		slices.SortFunc(rows, func(a, b entry) int { return a.id.Compare(b.id) })
		return
	}
	// Recognize existing runs, including reversed rows, before sorting.
	// Live IDs are unique, so one comparison gives the direction.
	forward := lessID(&rows[0].id, &rows[1].id)
	i := 2
	for i < len(rows) && lessID(&rows[i-1].id, &rows[i].id) == forward {
		i++
	}
	if i == len(rows) {
		if !forward {
			slices.Reverse(rows)
		}
		return
	}

	// Shellsort with Ciura gaps for bounded batches. Compare in place
	// rather than copying a pair of entries on every comparison.
	for _, gap := range [...]int{701, 301, 132, 57, 23, 10, 4, 1} {
		for i := gap; i < len(rows); i++ {
			if !lessID(&rows[i].id, &rows[i-gap].id) {
				continue
			}
			v, j := rows[i], i
			for {
				rows[j] = rows[j-gap]
				j -= gap
				if j < gap || !lessID(&v.id, &rows[j-gap].id) {
					break
				}
			}
			rows[j] = v
		}
	}
}
