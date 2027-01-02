// Package layout keeps one logical interior (rooms, doors, locks, keys,
// spawn and objective, from package worlds) in a scene and projects it
// twice: a top-down 2D map on the XY plane, read by package map2d, and a
// 3D level on the XZ plane. A scripted route walks either projection and
// records the logical checkpoints it passes; both record the same ones.
//
// The layout is an opaque component on a host entity. Its rooms can be
// locked by hand: regeneration with another seed or other parameters
// keeps a locked room's entities as they are, constrains the generator
// around it and proves the result solvable with the worlds solver, or
// returns the solver's diagnostic and changes nothing.
package layout

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
)

// Component is the opaque scene component that holds a [Layout].
const Component = "worlds.layout"

// Cell is a room's place on the grid.
type Cell = procedural.Cell

// Config sizes a layout: Width by Depth rooms, RoomSize metres apart,
// with Locks locked doors on the way to the objective and Loops extra
// doors (see [worlds.InteriorConfig]).
type Config struct {
	Width    int32 `json:"width"`
	Depth    int32 `json:"depth"`
	RoomSize int32 `json:"room_size"`
	Locks    int   `json:"locks"`
	Loops    int   `json:"loops"`
}

// DefaultConfig is a five by five grid of six-metre rooms with two locks.
func DefaultConfig() Config { return Config{Width: 5, Depth: 5, RoomSize: 6, Locks: 2, Loops: 3} }

// Check reports a configuration Studio cannot project.
func (c Config) Check() error {
	switch {
	case c.Width < 1 || c.Width > 16 || c.Depth < 1 || c.Depth > 16 || c.Width*c.Depth < 2:
		return fmt.Errorf("expected 1..16 rooms on each side and at least two rooms")
	case c.RoomSize < 4 || c.RoomSize > 32:
		return fmt.Errorf("room size %d outside 4..32 m", c.RoomSize)
	case c.Locks < 0 || c.Locks > 8:
		return fmt.Errorf("locks %d outside 0..8", c.Locks)
	case c.Loops < 0 || c.Loops > 64:
		return fmt.Errorf("loops %d outside 0..64", c.Loops)
	}
	return nil
}

// Door joins two adjacent rooms; A is the lower one. Lock is the key
// that opens it, or -1.
type Door struct {
	A    Cell `json:"a"`
	B    Cell `json:"b"`
	Lock int  `json:"lock"`
}

// Layout is a solved interior and the rooms locked by hand.
type Layout struct {
	Seed      uint64 `json:"seed"`
	Config    Config `json:"config"`
	Doors     []Door `json:"doors"` // sorted by A, then B
	Keys      []Cell `json:"keys"`  // by key number
	Spawn     Cell   `json:"spawn"`
	Objective Cell   `json:"objective"`
	Locked    []Cell `json:"locked,omitempty"` // sorted
}

// Parse reads a layout payload.
func Parse(data []byte) (*Layout, error) {
	var l Layout
	if err := json.Unmarshal(data, &l); err != nil {
		return nil, fmt.Errorf("layout: %w", err)
	}
	if err := l.Config.Check(); err != nil {
		return nil, fmt.Errorf("layout: %w", err)
	}
	return &l, nil
}

// Marshal writes the payload.
func (l *Layout) Marshal() ([]byte, error) { return json.Marshal(l) }

// Interior returns the layout as a worlds interior, for the solver.
func (l *Layout) Interior() *worlds.Interior {
	in := &worlds.Interior{Seed: l.Seed, Width: l.Config.Width, Depth: l.Config.Depth, RoomSize: l.Config.RoomSize,
		Spawn: l.Spawn, Objective: l.Objective}
	for _, d := range l.Doors {
		in.Doors = append(in.Doors, worlds.Door{A: d.A, B: d.B, Lock: d.Lock})
	}
	for _, k := range l.Keys {
		in.Keys = append(in.Keys, worlds.Key{Room: k, Node: "layout"})
	}
	return in
}

// Route is the solver's shortest walk from spawn to the objective that
// picks up each key before crossing its lock. When there is none, the
// error is a *[worlds.Diagnostic].
func (l *Layout) Route() ([]Cell, error) { return l.Interior().Solve() }

// IsLocked reports whether the room at c is locked.
func (l *Layout) IsLocked(c Cell) bool {
	_, ok := slices.BinarySearchFunc(l.Locked, c, cellCmp)
	return ok
}

// SetLocked locks or unlocks the room at c.
func (l *Layout) SetLocked(c Cell, locked bool) error {
	if !l.inside(c) {
		return fmt.Errorf("no room %d,%d", c.X, c.Z)
	}
	i, ok := slices.BinarySearchFunc(l.Locked, c, cellCmp)
	switch {
	case locked && !ok:
		l.Locked = slices.Insert(l.Locked, i, c)
	case !locked && ok:
		l.Locked = slices.Delete(l.Locked, i, i+1)
	}
	return nil
}

func (l *Layout) inside(c Cell) bool {
	return c.X >= 0 && c.X < l.Config.Width && c.Z >= 0 && c.Z < l.Config.Depth
}

func cellCmp(a, b Cell) int { return cmp.Or(cmp.Compare(a.Z, b.Z), cmp.Compare(a.X, b.X)) }

// Sides of a room, in the order of worlds' module sockets.
var sides = [4]Cell{{X: 1}, {Z: 1}, {X: -1}, {Z: -1}}

const (
	wall = -2 // a side without a door
	open = -1 // a door without a lock
)

// room is what a room is in the logical layout: each side's wall, door
// or lock and the items in it. A locked room keeps it across
// regeneration, so its pieces keep their IDs.
type room struct {
	Cell      Cell
	Sides     [4]int
	Keys      []int
	Spawn     bool
	Objective bool
}

func (l *Layout) room(c Cell) room {
	r := room{Cell: c, Sides: [4]int{wall, wall, wall, wall}, Spawn: l.Spawn == c, Objective: l.Objective == c}
	for _, d := range l.Doors {
		for s, dir := range sides {
			if d.A == c && d.B == (Cell{X: c.X + dir.X, Z: c.Z + dir.Z}) || d.B == c && d.A == (Cell{X: c.X + dir.X, Z: c.Z + dir.Z}) {
				r.Sides[s] = d.Lock
			}
		}
	}
	for k, at := range l.Keys {
		if at == c {
			r.Keys = append(r.Keys, k)
		}
	}
	return r
}

func (r room) equal(o room) bool {
	return r.Cell == o.Cell && r.Sides == o.Sides && slices.Equal(r.Keys, o.Keys) && r.Spawn == o.Spawn && r.Objective == o.Objective
}

// Generate lays out the interior for seed and cfg with worlds. The locked
// rooms of prev, if any, keep their doors, locks and items: their keys
// are placed there by hand, doors around them follow their sides, spawn,
// objective and keys generated into them move to the nearest unlocked
// room, rooms that this cuts off get a new door, and the solver checks the
// result. When the objective, a key or a room cannot be reached, the error
// is a *[worlds.Diagnostic].
func Generate(ctx context.Context, prev *Layout, seed uint64, cfg Config) (*Layout, error) {
	if err := cfg.Check(); err != nil {
		return nil, err
	}
	next := &Layout{Seed: seed, Config: cfg}
	var locked []room
	wc := worlds.InteriorConfig{Width: cfg.Width, Depth: cfg.Depth, RoomSize: cfg.RoomSize, Locks: cfg.Locks, Loops: cfg.Loops}
	if prev != nil {
		next.Locked = slices.Clone(prev.Locked)
		for _, c := range prev.Locked {
			if !next.inside(c) {
				return nil, fmt.Errorf("locked room %d,%d is outside %d x %d rooms", c.X, c.Z, cfg.Width, cfg.Depth)
			}
			if cfg.RoomSize != prev.Config.RoomSize {
				return nil, errors.New("unlock every room before changing the room size")
			}
			r := prev.room(c)
			for _, k := range r.Keys {
				if k >= cfg.Locks {
					return nil, fmt.Errorf("locked room %d,%d holds key %d of %d locks", c.X, c.Z, k, cfg.Locks)
				}
				if wc.Keys == nil {
					wc.Keys = map[int]procedural.Cell{}
				}
				wc.Keys[k] = c
			}
			for _, lock := range r.Sides {
				if lock >= cfg.Locks {
					return nil, fmt.Errorf("locked room %d,%d has a door with lock %d of %d", c.X, c.Z, lock, cfg.Locks)
				}
			}
			locked = append(locked, r)
		}
	}
	g, err := worlds.NewInteriors(wc)
	if err != nil {
		return nil, err
	}
	in, err := g.Generate(ctx, seed)
	if err != nil {
		return nil, err
	}
	for _, d := range in.Doors {
		next.Doors = append(next.Doors, Door{A: d.A, B: d.B, Lock: d.Lock})
	}
	for _, k := range in.Keys {
		next.Keys = append(next.Keys, k.Room)
	}
	next.Spawn, next.Objective = in.Spawn, in.Objective
	if len(locked) == 0 {
		return next, nil
	}
	if err := next.keep(locked); err != nil {
		return nil, err
	}
	if err := next.check(); err != nil {
		return nil, err
	}
	return next, nil
}

// check reports the objective, a key or a room that the player cannot reach.
func (l *Layout) check() error {
	in := l.Interior()
	if _, err := in.Solve(); err != nil {
		return err
	}
	held := map[int]bool{}
	var seen map[Cell]bool
	for more := true; more; {
		seen, more = l.reach(func(d Door) bool { return d.Lock == open || held[d.Lock] }), false
		for k, c := range l.Keys {
			if seen[c] && !held[k] {
				held[k], more = true, true
			}
		}
	}
	// The solver says why, when it looks for the way there.
	missing := func(what string, c Cell) error {
		in.Objective = c
		_, err := in.Solve()
		if d, ok := errors.AsType[*worlds.Diagnostic](err); ok && d.At == c {
			d.Target = what
		}
		return err
	}
	for k, c := range l.Keys {
		if !seen[c] {
			return missing(fmt.Sprintf("key %d", k), c)
		}
	}
	for z := range l.Config.Depth {
		for x := range l.Config.Width {
			if c := (Cell{X: x, Z: z}); !seen[c] {
				return missing("a part of the level", c)
			}
		}
	}
	return nil
}

// reach is every room that doors which pass lets through connect to spawn.
func (l *Layout) reach(pass func(Door) bool) map[Cell]bool {
	seen := map[Cell]bool{l.Spawn: true}
	for more := true; more; {
		more = false
		for _, d := range l.Doors {
			if seen[d.A] != seen[d.B] && pass(d) {
				seen[d.A], seen[d.B], more = true, true, true
			}
		}
	}
	return seen
}

// join opens a door to each part of the level that no door leads to, between
// two rooms that are not locked. One door to a part cannot lead around a lock.
func (l *Layout) join() {
	for more := true; more; {
		seen := l.reach(func(Door) bool { return true })
		more = false
	rooms:
		for z := range l.Config.Depth {
			for x := range l.Config.Width {
				a := Cell{X: x, Z: z}
				for _, side := range sides[:2] {
					b := Cell{X: x + side.X, Z: z + side.Z}
					if l.inside(b) && seen[a] != seen[b] && !l.IsLocked(a) && !l.IsLocked(b) {
						l.Doors = append(l.Doors, Door{A: a, B: b, Lock: open})
						more = true
						break rooms
					}
				}
			}
		}
	}
	slices.SortFunc(l.Doors, func(a, b Door) int { return cmp.Or(cellCmp(a.A, b.A), cellCmp(a.B, b.B)) })
}

// keep fits the generated layout around the locked rooms.
func (l *Layout) keep(locked []room) error {
	l.Doors = slices.DeleteFunc(l.Doors, func(d Door) bool { return l.IsLocked(d.A) || l.IsLocked(d.B) })
	added := map[[2]Cell]bool{}
	for _, r := range locked {
		for s, lock := range r.Sides {
			if lock == wall {
				continue
			}
			n := Cell{X: r.Cell.X + sides[s].X, Z: r.Cell.Z + sides[s].Z}
			if !l.inside(n) {
				return fmt.Errorf("locked room %d,%d has a door out of the grid", r.Cell.X, r.Cell.Z)
			}
			a, b := r.Cell, n
			if s >= 2 {
				a, b = n, r.Cell
			}
			// Two locked neighbours that disagree fail the check below.
			if !added[[2]Cell{a, b}] {
				added[[2]Cell{a, b}] = true
				l.Doors = append(l.Doors, Door{A: a, B: b, Lock: lock})
			}
		}
	}
	l.join()

	var spawn, objective *Cell
	held := map[int]bool{}
	for _, r := range locked {
		if r.Spawn {
			spawn = &r.Cell
		}
		if r.Objective {
			objective = &r.Cell
		}
		for _, k := range r.Keys {
			held[k] = true
		}
	}
	var err error
	nowhere := Cell{X: -1, Z: -1}
	place := func(at *Cell, kept *Cell, except Cell) {
		switch {
		case err != nil:
		case kept != nil:
			*at = *kept
		case l.IsLocked(*at) || *at == except:
			*at, err = l.nearestUnlocked(*at, except)
		}
	}
	place(&l.Spawn, spawn, nowhere)
	place(&l.Objective, objective, l.Spawn) // or the level ends at once
	for k := range l.Keys {
		if !held[k] {
			place(&l.Keys[k], nil, nowhere)
		}
	}
	if err != nil {
		return err
	}
	for _, r := range locked {
		if !l.room(r.Cell).equal(r) {
			return fmt.Errorf("locked room %d,%d changed", r.Cell.X, r.Cell.Z)
		}
	}
	return nil
}

// nearestUnlocked finds the unlocked room closest to c through open
// doors, or through any door if open ones reach none. It is not except.
func (l *Layout) nearestUnlocked(c, except Cell) (Cell, error) {
	for _, all := range []bool{false, true} {
		seen := map[Cell]bool{c: true}
		queue := []Cell{c}
		for i := 0; i < len(queue); i++ {
			at := queue[i]
			if !l.IsLocked(at) && at != except {
				return at, nil
			}
			for _, d := range l.Doors {
				if d.Lock != open && !all {
					continue
				}
				var n Cell
				switch at {
				case d.A:
					n = d.B
				case d.B:
					n = d.A
				default:
					continue
				}
				if !seen[n] {
					seen[n] = true
					queue = append(queue, n)
				}
			}
		}
	}
	return c, fmt.Errorf("no unlocked room reachable from %d,%d", c.X, c.Z)
}
