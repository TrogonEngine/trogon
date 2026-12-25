package life

import "github.com/trogonengine/trogon/procedural"

// Walks within a town reuse the same immutable paths. Callers only consume
// suffixes. Keep Town.Route independent so public callers can edit its result.
// Only the simulation goroutine owns this cache. It is absent in idle towns.
type walkKey struct {
	from, to procedural.Cell
	home     procedural.Cell
	radius   uint16
}

const (
	maxWalks     = 128
	maxWalkCells = 256
)

type walkCache struct {
	paths map[walkKey][]procedural.Cell
	order [maxWalks]walkKey
	next  int
}

func (t *Town) residentPath(from, to procedural.Cell) []procedural.Cell {
	return t.pathFor(walkKey{from: from, to: to})
}

func (t *Town) pathFor(k walkKey) []procedural.Cell {
	if t.walks != nil {
		if path, ok := t.walks.paths[k]; ok {
			return path
		}
	}
	var path []procedural.Cell
	if k.radius == 0 {
		path = t.Route(k.from, k.to)
	} else if inRange(k.home, k.to, k.radius) {
		path = t.net.RouteAvoiding(k.from, k.to, func(c procedural.Cell) bool {
			return !inRange(k.home, c, k.radius) || t.RoadBlocked(c)
		})
	}
	// Do not retain oversized backing arrays. A nil entry caches an
	// unreachable goal until the next gate change, restore or eviction.
	if cap(path) > maxWalkCells {
		return path
	}
	if t.walks == nil {
		t.walks = &walkCache{paths: make(map[walkKey][]procedural.Cell)}
	}
	w := t.walks
	if len(w.paths) == len(w.order) {
		delete(w.paths, w.order[w.next])
	}
	w.order[w.next] = k
	w.next = (w.next + 1) % len(w.order)
	w.paths[k] = path
	return path
}
