package worlds

import (
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/environment/procedural"
)

// Rules that a Diagnostic reports as broken.
const (
	// RuleConnected: no doors lead to the target, even with every lock open.
	RuleConnected = "connected"
	// RuleKeyOrder: the target lies behind a lock whose key can only be
	// reached through that lock or through a lock that needs this key.
	RuleKeyOrder = "key-order"
	// RuleLockCount: the way to the objective has fewer doors than locks.
	RuleLockCount = "lock-count"
)

// Diagnostic explains why an interior has no solution. Generate returns
// it in place of the interior.
type Diagnostic struct {
	Seed uint64
	// Target is "objective" or "key K", the first item the player cannot
	// reach; At is its room.
	Target string
	At     procedural.Cell
	// Blocked is the reachable room where the way to the target stops.
	// Lock is the key number of the locked door there, or -1 when the
	// way has no door at all.
	Blocked procedural.Cell
	Lock    int
	Rule    string
	// Node is the layout rule that placed the target or, for a missing
	// connection, built the doors.
	Node string
}

func (d *Diagnostic) Error() string {
	by := "no door"
	if d.Lock >= 0 {
		by = fmt.Sprintf("lock %d", d.Lock)
	}
	return fmt.Sprintf("seed %d: %s in room %d,%d is unreachable from spawn (rule %s, node %q): blocked at room %d,%d by %s",
		d.Seed, d.Target, d.At.X, d.At.Z, d.Rule, d.Node, d.Blocked.X, d.Blocked.Z, by)
}

// maxStates bounds both the solver's per-room storage and the search.
const maxStates = 1 << 22

// Solve searches the states of room and keys held, starting at spawn
// with nothing, and returns a shortest walk to the objective. Keys open
// every door with their number and are kept. When no walk exists, the
// error is a *Diagnostic.
func (in *Interior) Solve() ([]procedural.Cell, error) {
	adj, err := in.check()
	if err != nil {
		return nil, err
	}
	n := in.Width * in.Depth
	keysAt := make([]uint64, n)
	for k, key := range in.Keys {
		keysAt[in.id(key.Room)] |= 1 << k
	}
	type state struct {
		room int32
		keys uint64
	}
	start := state{in.id(in.Spawn), keysAt[in.id(in.Spawn)]}
	from := map[state]state{start: start}
	queue := []state{start}
	goal := in.id(in.Objective)
	for i := 0; i < len(queue); i++ {
		s := queue[i]
		if s.room == goal {
			var route []procedural.Cell
			for ; s != start; s = from[s] {
				route = append(route, in.cell(s.room))
			}
			route = append(route, in.Spawn)
			slices.Reverse(route)
			return route, nil
		}
		for _, l := range adj[s.room] {
			if l.lock >= 0 && s.keys&(1<<l.lock) == 0 {
				continue
			}
			t := state{l.to, s.keys | keysAt[l.to]}
			if _, ok := from[t]; !ok {
				if len(from) >= maxStates {
					return nil, fmt.Errorf("seed %d: solver exceeded %d states", in.Seed, maxStates)
				}
				from[t] = s
				queue = append(queue, t)
			}
		}
	}
	reached := make([]bool, n)
	var held uint64
	for s := range from {
		reached[s.room] = true
		held |= s.keys
	}
	return nil, in.diagnose(adj, reached, held)
}

type link struct {
	to   int32
	lock int
}

// check validates the structure that the solver relies on and returns
// the doors of each room.
func (in *Interior) check() ([][]link, error) {
	inside := func(c procedural.Cell) bool { return c.X >= 0 && c.X < in.Width && c.Z >= 0 && c.Z < in.Depth }
	switch {
	case in.Width < 1 || in.Depth < 1:
		return nil, fmt.Errorf("empty interior")
	case int64(in.Width)*int64(in.Depth) > maxStates:
		return nil, fmt.Errorf("interior %d by %d exceeds the solver limit of %d rooms", in.Width, in.Depth, maxStates)
	case len(in.Keys) > 64:
		return nil, fmt.Errorf("%d keys, at most 64", len(in.Keys))
	case !inside(in.Spawn) || !inside(in.Objective):
		return nil, fmt.Errorf("spawn or objective outside the grid")
	}
	for k, key := range in.Keys {
		if !inside(key.Room) {
			return nil, fmt.Errorf("key %d outside the grid", k)
		}
	}
	adj := make([][]link, in.Width*in.Depth)
	seen := map[[2]procedural.Cell]bool{}
	for _, d := range in.Doors {
		dx, dz := d.B.X-d.A.X, d.B.Z-d.A.Z
		if !inside(d.A) || !inside(d.B) || dx+dz != 1 || dx*dz != 0 || dx < 0 || dz < 0 {
			return nil, fmt.Errorf("door %v-%v does not join adjacent rooms", d.A, d.B)
		}
		if d.Lock < -1 || d.Lock >= len(in.Keys) {
			return nil, fmt.Errorf("door %v-%v has lock %d without a key", d.A, d.B, d.Lock)
		}
		if seen[[2]procedural.Cell{d.A, d.B}] {
			return nil, fmt.Errorf("duplicate door %v-%v", d.A, d.B)
		}
		seen[[2]procedural.Cell{d.A, d.B}] = true
		a, b := in.id(d.A), in.id(d.B)
		adj[a] = append(adj[a], link{b, d.Lock})
		adj[b] = append(adj[b], link{a, d.Lock})
	}
	return adj, nil
}

// diagnose names the first item out of reach. It follows the objective
// back through the locks that block it: each blocking lock makes its key
// the next item, until a key is missing a connection or a lock repeats.
func (in *Interior) diagnose(adj [][]link, reached []bool, held uint64) *Diagnostic {
	// Spread from the reached rooms through every door, remembering where
	// each room's shortest way leaves the reached area.
	n := int32(len(adj))
	exit := make([]link, n) // reached room and lock of the leaving door
	found := make([]bool, n)
	var queue []int32
	for r := range n {
		if reached[r] {
			found[r] = true
			for _, l := range adj[r] {
				if !reached[l.to] && !found[l.to] {
					found[l.to] = true
					exit[l.to] = link{r, l.lock}
					queue = append(queue, l.to)
				}
			}
		}
	}
	for i := 0; i < len(queue); i++ {
		r := queue[i]
		for _, l := range adj[r] {
			if !found[l.to] {
				found[l.to], exit[l.to] = true, exit[r]
				queue = append(queue, l.to)
			}
		}
	}
	d := &Diagnostic{Seed: in.Seed, Target: "objective", At: in.Objective, Node: nodePlan}
	tried := map[int]bool{}
	for {
		t := in.id(d.At)
		if !found[t] {
			d.Rule, d.Lock, d.Blocked, d.Node = RuleConnected, -1, in.nearest(reached, d.At), nodeMaze
			return d
		}
		d.Blocked, d.Lock = in.cell(exit[t].to), exit[t].lock
		k := d.Lock
		if k < 0 || tried[k] || held&(1<<k) != 0 {
			d.Rule = RuleKeyOrder
			return d
		}
		tried[k] = true
		d.Target, d.At, d.Node = fmt.Sprintf("key %d", k), in.Keys[k].Room, in.Keys[k].Node
	}
}

// nearest returns the reached room closest to c, the lowest on ties.
func (in *Interior) nearest(reached []bool, c procedural.Cell) procedural.Cell {
	best, dist := in.Spawn, int32(-1)
	for r, ok := range reached {
		if !ok {
			continue
		}
		rc := in.cell(int32(r))
		if d := abs(rc.X-c.X) + abs(rc.Z-c.Z); dist < 0 || d < dist {
			best, dist = rc, d
		}
	}
	return best
}

func abs(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}
