package playtest

import "slices"

// cell is what an exploration knows about one key.
type cell struct {
	key    string
	ticks  int // spent in it
	visits int // times it was entered or returned to
	next   []int32
	ground bool // the character stood in it
	stuck  bool // the character got stuck in it
	ended  bool // playing ended in it: a fall, a crash or an exit
	exit   bool

	// The shortest way to it, to return by. Cells passed in the air have
	// none.
	kept  bool
	trail *trail
	place Vec
	hash  string
	saved any // a snapshot, if the game makes them
}

// atlas is a graph of cells and the steps seen between them.
type atlas struct {
	index map[string]int32
	cells []*cell
}

func (a *atlas) cell(key string) int32 {
	i, ok := a.index[key]
	if !ok {
		i = int32(len(a.cells))
		a.index[key] = i
		a.cells = append(a.cells, &cell{key: key})
	}
	return i
}

func (c *cell) leads(to int32) {
	if !slices.Contains(c.next, to) {
		c.next = append(c.next, to)
	}
}

// add joins what another exploration of the same level saw.
func (a *atlas) add(b *atlas) {
	at := make([]int32, len(b.cells))
	for i, c := range b.cells {
		at[i] = a.cell(c.key)
	}
	for i, c := range b.cells {
		o := a.cells[at[i]]
		o.ticks += c.ticks
		o.ground, o.stuck, o.ended, o.exit = o.ground || c.ground, o.stuck || c.stuck, o.ended || c.ended, o.exit || c.exit
		for _, to := range c.next {
			o.leads(at[to])
		}
		if c.kept && (!o.kept || c.trail.total() < o.trail.total()) {
			o.kept, o.trail, o.place, o.hash = true, c.trail, c.place, c.hash
		}
	}
}

// trap is a set of cells that lead to one another and nowhere else.
type trap struct {
	cells []int32
	ticks int
}

// traps returns the places that no step was seen to leave. Once an exit
// was reached, a level without faults has none. Before that the largest
// place is taken for the level itself.
func (a *atlas) traps() []trap {
	part, n := a.parts()
	members := make([][]int32, n)
	leaves := make([]bool, n)
	exit := false
	for i, c := range a.cells {
		p := part[i]
		members[p] = append(members[p], int32(i))
		exit = exit || c.exit
		if c.ended || slices.ContainsFunc(c.next, func(to int32) bool { return part[to] != p }) {
			leaves[p] = true
		}
	}
	home := -1
	if !exit {
		for p := range members {
			if home < 0 || len(members[p]) > len(members[home]) {
				home = p
			}
		}
	}
	var out []trap
	for p, cells := range members {
		if p == home || leaves[p] {
			continue
		}
		t := trap{cells: cells}
		stands := false
		for _, i := range cells {
			c := a.cells[i]
			t.ticks += c.ticks
			// Where the character cannot move at all it is Stuck instead.
			stands = stands || c.kept && c.ground && !c.stuck
		}
		if stands {
			out = append(out, t)
		}
	}
	return out
}

// parts numbers the strongly connected parts of the graph, by Tarjan's
// algorithm with a stack of its own.
func (a *atlas) parts() (part []int32, n int) {
	part = make([]int32, len(a.cells))
	low := make([]int32, len(a.cells))
	order := make([]int32, len(a.cells)) // from 1; 0 is not visited
	type frame struct {
		cell int32
		next int
	}
	var calls []frame
	var open []int32
	count := int32(0)
	for i := range part {
		part[i] = -1
	}
	for root := range a.cells {
		if order[root] != 0 {
			continue
		}
		calls = append(calls, frame{cell: int32(root)})
		for len(calls) > 0 {
			f := &calls[len(calls)-1]
			c := f.cell
			if f.next == 0 {
				count++
				order[c], low[c] = count, count
				open = append(open, c)
			}
			if f.next < len(a.cells[c].next) {
				to := a.cells[c].next[f.next]
				f.next++
				if order[to] == 0 {
					calls = append(calls, frame{cell: to})
				} else if part[to] < 0 {
					low[c] = min(low[c], order[to])
				}
				continue
			}
			calls = calls[:len(calls)-1]
			if len(calls) > 0 {
				p := calls[len(calls)-1].cell
				low[p] = min(low[p], low[c])
			}
			if low[c] == order[c] {
				for {
					top := open[len(open)-1]
					open = open[:len(open)-1]
					part[top] = int32(n)
					if top == c {
						break
					}
				}
				n++
			}
		}
	}
	return part, n
}
