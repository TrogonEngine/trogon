package life

import (
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
)

// Walks within a town reuse the same immutable paths, and walks to one goal
// share one search of the roads. Callers only consume suffixes. Keep
// Town.Route independent so public callers can edit its result. Only the
// simulation goroutine owns this cache. It is absent in idle towns.
type walkKey struct {
	from, to procedural.Cell // from is zero in the key of a goal
	home     procedural.Cell
	radius   uint16
}

const (
	maxWalks     = 1024
	maxWalkCells = 1 << 16 // of all paths together, 8 bytes each
	maxGoalCells = 1 << 20 // of all searches together, 4 bytes each
)

type walkCache struct {
	paths shelf[[]procedural.Cell]
	goals shelf[*worlds.Distances]
}

// shelf keeps values by key and drops the oldest first.
type shelf[V any] struct {
	held  map[walkKey]V
	order []walkKey
	sizes []int // of the values, as order
	size  int   // of all of them
}

// put adds a value under a new key and makes room for it.
func (s *shelf[V]) put(k walkKey, v V, size, most int) {
	for len(s.order) > 0 && (len(s.order) == maxWalks || s.size+size > most) {
		delete(s.held, s.order[0])
		s.size -= s.sizes[0]
		s.order, s.sizes = s.order[1:], s.sizes[1:]
	}
	if s.held == nil {
		s.held = make(map[walkKey]V)
	}
	s.held[k] = v
	s.order, s.sizes = append(s.order, k), append(s.sizes, size)
	s.size += size
}

func (t *Town) walkCache() *walkCache {
	if t.walks == nil {
		t.walks = &walkCache{}
	}
	return t.walks
}

func (t *Town) residentPath(from, to procedural.Cell) []procedural.Cell {
	return t.pathFor(walkKey{from: from, to: to})
}

func (t *Town) pathFor(k walkKey) []procedural.Cell {
	w := t.walkCache()
	if path, ok := w.paths.held[k]; ok {
		return path
	}
	var path []procedural.Cell
	if (k.radius == 0 || inRange(k.home, k.to, k.radius)) && (k.from == k.to || !t.RoadBlocked(k.to)) {
		if d := t.distances(k); d != nil {
			path = d.Route(k.from)
		}
	}
	// A nil entry caches an unreachable goal until the next gate change,
	// restore or eviction.
	w.paths.put(k, path, len(path), maxWalkCells)
	return path
}

// distances measures the roads from the goal of a walk, which may itself be
// closed, within the reach of the walk. It returns nil off the roads.
func (t *Town) distances(k walkKey) *worlds.Distances {
	k.from = procedural.Cell{}
	w := t.walkCache()
	if d, ok := w.goals.held[k]; ok {
		return d
	}
	var blocked func(procedural.Cell) bool
	switch {
	case k.radius != 0:
		blocked = func(c procedural.Cell) bool { return !inRange(k.home, c, k.radius) || t.RoadBlocked(c) }
	case len(t.data.Closed) != 0:
		blocked = t.RoadBlocked
	}
	d := t.net.Distances(k.to, blocked)
	if d != nil {
		w.goals.put(k, d, d.Len(), maxGoalCells)
	}
	return d
}
