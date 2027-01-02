package worlds

import (
	"slices"

	"github.com/trogonengine/trogon/environment/procedural"
)

// paths numbers the road cells of a region in row order. Few cells carry a
// road, so a walk over the numbers costs far less than one over the region.
type paths struct {
	cells []int32    // region index of each road cell, rising
	links [][4]int32 // the road cells beside it at -X, +X, -Z and +Z, or -1
}

func newPaths(gr *ground, road []bool) *paths {
	p := &paths{}
	for i, ok := range road {
		if ok {
			p.cells = append(p.cells, int32(i))
		}
	}
	p.links = make([][4]int32, len(p.cells))
	for k, i := range p.cells {
		x := i % gr.w
		p.links[k] = [4]int32{-1, -1, -1, -1}
		for side, beside := range [4]struct {
			cell   int32
			inside bool
		}{{i - 1, x > 0}, {i + 1, x < gr.w-1}, {i - gr.w, true}, {i + gr.w, true}} {
			if n, ok := slices.BinarySearch(p.cells, beside.cell); ok && beside.inside {
				p.links[k][side] = int32(n)
			}
		}
	}
	return p
}

// path numbers a road cell. It reports false for any other.
func (n *Network) path(c procedural.Cell) (int32, bool) {
	i, ok := n.ground.index(c)
	if !ok || !n.road[i] {
		return 0, false
	}
	k, _ := slices.BinarySearch(n.paths.cells, i)
	return int32(k), true
}

// Distances holds how many steps along the roads every road cell is from one
// of them. Walks that share an end then need one search between them. It
// never changes, so any goroutine may use it.
type Distances struct {
	n     *Network
	to    int32
	steps []int32 // plus one; zero is out of reach
}

// Distances measures the roads from one road cell, or returns nil for any
// other cell. No walk enters a blocked cell, but the cell measured from may
// be one. The predicate must remain stable during the call. A nil predicate
// leaves all roads open.
func (n *Network) Distances(to procedural.Cell, blocked func(procedural.Cell) bool) *Distances {
	k, ok := n.path(to)
	if !ok {
		return nil
	}
	return n.measure(k, -1, blocked)
}

// Len returns how many cells the distances cover, which says what keeping
// them costs: four bytes each.
func (d *Distances) Len() int { return len(d.steps) }

// measure searches from one road cell, until it meets another if until is
// not negative. A blocked cell may be met but not passed.
func (n *Network) measure(to, until int32, blocked func(procedural.Cell) bool) *Distances {
	d := &Distances{n: n, to: to, steps: make([]int32, len(n.paths.cells))}
	d.steps[to] = 1
	queue := []int32{to}
	for i := 0; i < len(queue); i++ {
		at := queue[i]
		for _, k := range n.paths.links[at] {
			if k < 0 || d.steps[k] != 0 {
				continue
			}
			if k != until && blocked != nil && blocked(n.ground.cell(n.paths.cells[k])) {
				continue
			}
			d.steps[k] = d.steps[at] + 1
			if k == until {
				return d
			}
			queue = append(queue, k)
		}
	}
	return d
}

// left returns the steps from road cell k plus one, or zero when it is cut
// off. A walker in a blocked cell may leave it.
func (d *Distances) left(k int32) int32 {
	if s := d.steps[k]; s != 0 {
		return s
	}
	least := int32(0)
	for _, b := range d.n.paths.links[k] {
		if b >= 0 && d.steps[b] != 0 && (least == 0 || d.steps[b] < least) {
			least = d.steps[b]
		}
	}
	if least == 0 {
		return 0
	}
	return least + 1
}

// Steps returns the length of a shortest walk between a road cell and the
// one measured from. It reports false when there is none.
func (d *Distances) Steps(from procedural.Cell) (int, bool) {
	k, ok := d.n.path(from)
	if !ok {
		return 0, false
	}
	s := d.left(k)
	return int(s) - 1, s != 0
}

// Route returns the walk from a road cell to the one measured from that
// Network.RouteAvoiding finds, or nil when there is none.
func (d *Distances) Route(from procedural.Cell) []procedural.Cell {
	k, ok := d.n.path(from)
	if !ok {
		return nil
	}
	s := d.left(k)
	if s == 0 {
		return nil
	}
	out := make([]procedural.Cell, 1, s)
	out[0] = from
	for s--; s > 0; s-- {
		// Of several shortest walks, take the first side at every step.
		for _, b := range d.n.paths.links[k] {
			if b >= 0 && d.steps[b] == s {
				k = b
				break
			}
		}
		out = append(out, d.n.ground.cell(d.n.paths.cells[k]))
	}
	return out
}

// Route returns a shortest walk along road cells from one road cell to
// another, both included, or nil when either is off the roads.
func (n *Network) Route(from, to procedural.Cell) []procedural.Cell {
	return n.RouteAvoiding(from, to, nil)
}

// RouteAvoiding finds a shortest road route without entering a blocked cell.
// A walker already in a closed cell may leave it. The predicate must remain
// stable during the search. A nil predicate leaves all roads open. Use
// Distances for many walks to one cell.
func (n *Network) RouteAvoiding(from, to procedural.Cell, blocked func(procedural.Cell) bool) []procedural.Cell {
	a, okA := n.path(from)
	b, okB := n.path(to)
	if !okA || !okB {
		return nil
	}
	if a != b && blocked != nil && blocked(to) {
		return nil
	}
	return n.measure(b, a, blocked).Route(from)
}
