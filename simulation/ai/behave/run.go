package behave

import (
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// Tick is what an action or condition gets: the game's own G, the state of the
// agent and the time.
type Tick[G any] struct {
	Game  G
	Now   uint64
	State *State

	started uint64
	node    int
}

// Elapsed returns how many ticks ago the action started: 0 the first time.
func (t Tick[G]) Elapsed() uint64 { return t.Now - t.started }

// First reports whether the action starts in this tick.
func (t Tick[G]) First() bool { return t.Now == t.started }

// Read returns the value of an argument.
func (t Tick[G]) Read[T Data](in Input[T]) T {
	if in.key.at > 0 {
		return fromValue[T](t.State.Board[in.key.at-1])
	}
	return in.value
}

// Rand returns a new generator from the seed of the state. Each call gives
// another one.
func (t Tick[G]) Rand() core.Rand {
	t.State.Draws++
	return core.NewRand(t.State.Seed, t.State.Draws, 0, uuid.UUID{})
}

// RunRand returns a generator that is the same in every tick of one run of the
// action. An action can draw from it again instead of storing what it drew.
func (t Tick[G]) RunRand() core.Rand {
	return core.NewRand(t.State.Seed, t.started, uint64(t.node)+1, uuid.UUID{})
}

type runner[G any] struct {
	tree *Tree[G]
	tick Tick[G]
	mem  []int64
}

// Step advances one agent by one tick and returns how the tree stands. A tree
// that ended starts again from its root in the next Step. Call it with a now
// that grows by 1. It panics if s belongs to another tree.
func (t *Tree[G]) Step(now uint64, s *State, game G) Status {
	r := t.runner(now, s, game)
	s.Last = r.step(0, s.Last != Running)
	return s.Last
}

// Stop ends what the agent is doing, as when it dies or a cutscene takes it.
// The next Step starts from the root.
func (t *Tree[G]) Stop(now uint64, s *State, game G) {
	r := t.runner(now, s, game)
	if s.Last == Running {
		r.stop(0)
	}
	s.Last = 0
}

func (t *Tree[G]) runner(now uint64, s *State, game G) runner[G] {
	if s.Tree != t.id || len(s.Memory) != t.cells || len(s.Board) != len(t.board.start) {
		panic("behave: the state belongs to another tree")
	}
	return runner[G]{t, Tick[G]{Game: game, Now: now, State: s}, s.Memory}
}

// step runs node i for a tick. A fresh node starts; another one goes on.
func (r *runner[G]) step(i int, fresh bool) Status {
	n := &r.tree.nodes[i]
	switch n.kind {
	case sequence, selector:
		at := &r.mem[n.at]
		if fresh {
			*at = 0
		} else if n.watched {
			for k := range *at {
				if c := n.sub[k]; r.tree.nodes[c].interrupt && r.ready(c) {
					r.stop(n.sub[*at])
					*at, fresh = k, true
					break
				}
			}
		}
		next := Success
		if n.kind == selector {
			next = Failure
		}
		for ; *at < int64(len(n.sub)); *at++ {
			if s := r.step(n.sub[*at], fresh); s != next {
				return s
			}
			fresh = true
		}
		return next
	case parallel:
		return r.parallel(n, fresh)
	case random:
		at := &r.mem[n.at]
		if fresh {
			g := r.tick.Rand()
			x := g.Float64() * n.sums[len(n.sums)-1]
			for *at = 0; *at < int64(len(n.sums)-1) && x >= n.sums[*at]; *at++ {
			}
		}
		return r.step(n.sub[*at], fresh)
	case invert:
		switch s := r.step(n.sub[0], fresh); s {
		case Success:
			return Failure
		case Failure:
			return Success
		default:
			return s
		}
	case repeat:
		count, between := &r.mem[n.at], &r.mem[n.at+1]
		if fresh {
			*count = 0
		}
		fresh = fresh || *between != 0
		*between = 0
		s := r.step(n.sub[0], fresh)
		if s != Success {
			return s
		}
		if *count++; n.number > 0 && *count >= n.number {
			return Success
		}
		*between = 1
		return Running
	case cooldown:
		until := &r.mem[n.at]
		if fresh && int64(r.tick.Now) < *until {
			return Failure
		}
		s := r.step(n.sub[0], fresh)
		if s != Running {
			*until = int64(r.tick.Now) + n.number
		}
		return s
	case limit:
		start := &r.mem[n.at]
		if fresh {
			*start = int64(r.tick.Now)
		}
		s := r.step(n.sub[0], fresh)
		if s == Running && int64(r.tick.Now)-*start+1 >= n.number {
			r.stop(n.sub[0])
			return Failure
		}
		return s
	case guard:
		if !r.test(n.when) {
			if !fresh {
				r.stop(n.sub[0])
			}
			return Failure
		}
		return r.step(n.sub[0], fresh)
	case action:
		if fresh {
			r.mem[n.at] = int64(r.tick.Now)
		}
		if s := n.task.Run(r.at(i)); s == Success || s == Running {
			return s
		}
		return Failure
	}
	if r.test(i) {
		return Success
	}
	return Failure
}

func (r *runner[G]) parallel(n *node[G], fresh bool) Status {
	ended, won := &r.mem[n.at], &r.mem[n.at+1]
	if fresh {
		*ended, *won = 0, 0
	}
	var wins, losses int64
	for k, c := range n.sub {
		bit := int64(1) << k
		if *ended&bit == 0 {
			switch r.step(c, fresh) {
			case Success:
				*ended |= bit
				*won |= bit
			case Failure:
				*ended |= bit
			}
		}
		if *won&bit != 0 {
			wins++
		} else if *ended&bit != 0 {
			losses++
		}
	}
	result := Success
	if wins < n.number {
		if losses <= int64(len(n.sub))-n.number {
			return Running
		}
		result = Failure
	}
	r.stopParallel(n)
	return result
}

func (r *runner[G]) stopParallel(n *node[G]) {
	for k, c := range n.sub {
		if r.mem[n.at]&(1<<k) == 0 {
			r.stop(c)
		}
	}
}

// stop ends node i, which runs, and what runs below it.
func (r *runner[G]) stop(i int) {
	n := &r.tree.nodes[i]
	switch n.kind {
	case sequence, selector, random:
		r.stop(n.sub[r.mem[n.at]])
	case parallel:
		r.stopParallel(n)
	case repeat:
		if r.mem[n.at+1] == 0 {
			r.stop(n.sub[0])
		}
	case cooldown:
		r.mem[n.at] = int64(r.tick.Now) + n.number
		r.stop(n.sub[0])
	case invert, limit, guard:
		r.stop(n.sub[0])
	case action:
		if n.task.Stop != nil {
			n.task.Stop(r.at(i))
		}
	}
}

// at returns the tick as action i sees it.
func (r *runner[G]) at(i int) Tick[G] {
	t := r.tick
	t.node, t.started = i, uint64(r.mem[r.tree.nodes[i].at])
	return t
}

// test answers a condition, or conditions joined by other nodes.
func (r *runner[G]) test(i int) bool {
	n := &r.tree.nodes[i]
	switch n.kind {
	case invert:
		return !r.test(n.sub[0])
	case sequence, selector:
		for _, c := range n.sub {
			if r.test(c) == (n.kind == selector) {
				return n.kind == selector
			}
		}
		return n.kind == sequence
	}
	t := r.tick
	t.node, t.started = i, t.Now
	return n.test(t)
}

// ready reports whether node i would get past the conditions and cooldowns it
// starts with. Without this a guard above a cooldown would stop the running
// branch only to fail.
func (r *runner[G]) ready(i int) bool { return r.outlook(i) != fails }

// outlook is how a node that starts now would end in its first tick, as far
// as conditions and cooldowns decide that.
type outlook uint8

const (
	open outlook = iota // an action decides, or chance
	succeeds
	fails
)

func (r *runner[G]) outlook(i int) outlook {
	n := &r.tree.nodes[i]
	switch n.kind {
	case condition:
		if r.test(i) {
			return succeeds
		}
		return fails
	case guard:
		if !r.test(n.when) {
			return fails
		}
		return r.outlook(n.sub[0])
	case cooldown:
		if int64(r.tick.Now) < r.mem[n.at] {
			return fails
		}
		return r.outlook(n.sub[0])
	case limit:
		return r.outlook(n.sub[0])
	case repeat:
		if o := r.outlook(n.sub[0]); o != succeeds || n.number == 1 {
			return o
		}
	case invert:
		switch r.outlook(n.sub[0]) {
		case succeeds:
			return fails
		case fails:
			return succeeds
		}
	case sequence, selector:
		next := succeeds
		if n.kind == selector {
			next = fails
		}
		for _, c := range n.sub {
			if o := r.outlook(c); o != next {
				return o
			}
		}
		return next
	case parallel:
		var wins, losses int64
		for _, c := range n.sub {
			switch r.outlook(c) {
			case succeeds:
				wins++
			case fails:
				losses++
			}
		}
		if wins >= n.number {
			return succeeds
		}
		if losses > int64(len(n.sub))-n.number {
			return fails
		}
	}
	return open
}
