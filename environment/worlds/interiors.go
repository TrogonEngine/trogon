package worlds

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/environment/procedural"
)

// InteriorConfig sizes a modular interior. Rooms sit on a Width by Depth
// grid of procedural cells, RoomSize metres apart.
type InteriorConfig struct {
	Width, Depth int32
	RoomSize     int32
	// Locks is the number of locked doors on the way from spawn to the
	// objective, each opened by its own key.
	Locks int
	// Loops adds doors that close cycles between rooms the same keys
	// reach, so no loop bypasses a lock.
	Loops int
	// Keys places keys by hand, by key number, in place of the generated
	// rooms. The solver checks them like generated ones.
	Keys map[int]procedural.Cell
}

// DefaultInteriorConfig is a six by six grid of eight-metre rooms with
// three locks.
func DefaultInteriorConfig() InteriorConfig {
	return InteriorConfig{Width: 6, Depth: 6, RoomSize: 8, Locks: 3, Loops: 4}
}

// Interiors generates interiors from one configuration. It can be shared
// by concurrent Generate calls.
type Interiors struct {
	cfg  InteriorConfig
	plan *procedural.Plan
}

// Layout nodes, named in diagnostics as the rule that placed an item.
const (
	nodeMaze     = "maze"     // spanning tree of doors
	nodePlan     = "plan"     // spawn, objective, locks, loops and keys
	nodeAuthored = "authored" // keys placed by hand
)

// NewInteriors copies the configuration, validates it and compiles the layout.
func NewInteriors(c InteriorConfig) (*Interiors, error) {
	switch {
	case c.Width < 1 || c.Width > 64 || c.Depth < 1 || c.Depth > 64 || c.Width*c.Depth < 2:
		return nil, fmt.Errorf("expected 1..64 rooms on each side and at least two rooms")
	case c.RoomSize < 1 || c.RoomSize > 1<<16:
		return nil, fmt.Errorf("room size %d outside 1..65536", c.RoomSize)
	case c.Locks < 0 || c.Locks > maxLocks:
		return nil, fmt.Errorf("locks %d outside 0..%d", c.Locks, maxLocks)
	case c.Loops < 0:
		return nil, fmt.Errorf("negative loops")
	}
	var authored []procedural.Instance
	for k, r := range c.Keys {
		if k < 0 || k >= c.Locks {
			return nil, fmt.Errorf("authored key %d has no lock", k)
		}
		if r.X < 0 || r.X >= c.Width || r.Z < 0 || r.Z >= c.Depth {
			return nil, fmt.Errorf("authored key %d at room %d,%d outside the grid", k, r.X, r.Z)
		}
		authored = append(authored, procedural.Instance{Point: roomPoint(r), Asset: keyAsset(k)})
	}
	slices.SortFunc(authored, func(a, b procedural.Instance) int { return cmp.Compare(a.Asset, b.Asset) })
	plan, err := procedural.CompileLayout(procedural.Layout{
		Ops: []procedural.Op{mazeOp, planOp, keysOp},
		Nodes: []procedural.Call{
			{ID: "grid", Value: procedural.Value{Type: procedural.Bounds, Box: procedural.Box{Max: [3]int32{c.Width, 1, c.Depth}}}},
			{ID: "locks", Value: procedural.Value{Type: procedural.Scalar, Scalar: int64(c.Locks)}},
			{ID: "loops", Value: procedural.Value{Type: procedural.Scalar, Scalar: int64(c.Loops)}},
			{ID: nodeAuthored, Value: procedural.Value{Type: procedural.Instances, Instances: authored}},
			{ID: nodeMaze, Op: "maze", Inputs: []string{"grid"}},
			{ID: nodePlan, Op: "plan", Inputs: []string{"grid", nodeMaze, "locks", "loops"}},
			{ID: "keys", Op: "keys", Inputs: []string{nodePlan, nodeAuthored}},
		},
		Outputs: []string{nodeMaze, "keys"},
	})
	if err != nil {
		return nil, err
	}
	c.Keys = maps.Clone(c.Keys)
	return &Interiors{cfg: c, plan: plan}, nil
}

const maxLocks = 16

// Interior is a solved room graph. Generate returns one only when the
// objective is reachable from spawn.
type Interior struct {
	Seed         uint64
	Width, Depth int32
	RoomSize     int32
	Rooms        []Room // row by row, in increasing Z, then X
	Doors        []Door // sorted by A, then B
	Keys         []Key  // by key number; key k opens every door with Lock k
	Spawn        procedural.Cell
	Objective    procedural.Cell
	// Route is a shortest walk from spawn to the objective that picks up
	// each key before crossing its lock.
	Route []procedural.Cell
}

// Room places a module. Its sockets face the sides that have doors.
type Room struct {
	Cell   procedural.Cell
	Module string
	// Yaw turns the module from its authored sockets in steps of 90
	// degrees, each moving a socket one side along +X, +Z, -X, -Z.
	Yaw int32
}

// Door joins two adjacent rooms; A is the lower one. Lock is the key
// number that opens it, or -1 when it is open.
type Door struct {
	A, B procedural.Cell
	Lock int
}

// Key sits in a room. Node names the layout rule that placed it.
type Key struct {
	Room procedural.Cell
	Node string
}

// Module is a room prefab with doorway sockets on the sides set in
// Sockets: bit 0 is +X, then +Z, -X and -Z.
type Module struct {
	Name    string
	Sockets uint8
}

// Modules lists the room modules. A corridor runs straight through.
var Modules = []Module{
	{"end", 0b0001},
	{"corridor", 0b0101},
	{"corner", 0b0011},
	{"tee", 0b0111},
	{"cross", 0b1111},
}

// module picks the module and the quarter turns whose sockets match the
// doors of a room.
func module(sockets uint8) (string, int32, bool) {
	for _, m := range Modules {
		for r := range 4 {
			if (m.Sockets<<r|m.Sockets>>(4-r))&0xF == sockets {
				return m.Name, int32(90 * r), true
			}
		}
	}
	return "", 0, false
}

// Generate builds the interior for one seed and proves it solvable. It
// returns either a complete interior or an error, never both; when the
// objective or a key cannot be reached, the error is a *Diagnostic.
func (g *Interiors) Generate(ctx context.Context, seed uint64) (*Interior, error) {
	out, err := g.plan.Run(ctx, seed)
	var d *Diagnostic
	if errors.As(err, &d) {
		d.Seed = seed
		return nil, d
	}
	if err != nil {
		return nil, err
	}
	in, err := g.decode(seed, out[0].Points, out[1].Instances)
	if err != nil {
		return nil, err
	}
	if in.Route, err = in.Solve(); err != nil {
		return nil, err
	}
	return in, nil
}

func (g *Interiors) decode(seed uint64, maze []procedural.Point, placed []procedural.Instance) (*Interior, error) {
	in := &Interior{Seed: seed, Width: g.cfg.Width, Depth: g.cfg.Depth, RoomSize: g.cfg.RoomSize, Keys: make([]Key, g.cfg.Locks)}
	doors := map[procedural.Point]int{}
	add := func(p procedural.Point) error {
		a, b, ok := doorRooms(p)
		if !ok {
			return fmt.Errorf("no door at %d,%d", p.X, p.Z)
		}
		doors[procedural.Point{X: p.X, Z: p.Z}] = len(in.Doors)
		in.Doors = append(in.Doors, Door{A: a, B: b, Lock: -1})
		return nil
	}
	for _, p := range maze {
		if err := add(p); err != nil {
			return nil, err
		}
	}
	placedKeys := 0
	for _, s := range placed {
		switch name, n := parseAsset(s.Asset); name {
		case "spawn":
			in.Spawn = pointRoom(s.Point)
		case "objective":
			in.Objective = pointRoom(s.Point)
		case "door":
			if err := add(s.Point); err != nil {
				return nil, err
			}
		case "door/lock":
			i, ok := doors[procedural.Point{X: s.X, Z: s.Z}]
			if !ok || n >= len(in.Keys) {
				return nil, fmt.Errorf("lock %s at %d,%d has no door", s.Asset, s.X, s.Z)
			}
			in.Doors[i].Lock = n
		case "key":
			if n >= len(in.Keys) {
				return nil, fmt.Errorf("key %d has no lock", n)
			}
			node := nodePlan
			if _, ok := g.cfg.Keys[n]; ok {
				node = nodeAuthored
			}
			in.Keys[n] = Key{Room: pointRoom(s.Point), Node: node}
			placedKeys++
		default:
			return nil, fmt.Errorf("unexpected %q", s.Asset)
		}
	}
	if placedKeys != len(in.Keys) {
		return nil, fmt.Errorf("placed %d keys for %d locks", placedKeys, len(in.Keys))
	}
	in.sortDoors()
	if err := in.buildRooms(); err != nil {
		return nil, err
	}
	return in, nil
}

func (in *Interior) sortDoors() {
	slices.SortFunc(in.Doors, func(a, b Door) int {
		return cmp.Or(cellCmp(a.A, b.A), cellCmp(a.B, b.B))
	})
}

func cellCmp(a, b procedural.Cell) int { return cmp.Or(cmp.Compare(a.Z, b.Z), cmp.Compare(a.X, b.X)) }

// buildRooms fits a module to the doors of every room.
func (in *Interior) buildRooms() error {
	sockets := make([]uint8, in.Width*in.Depth)
	for _, d := range in.Doors {
		if d.B.X > d.A.X {
			sockets[in.id(d.A)] |= 1 << 0
			sockets[in.id(d.B)] |= 1 << 2
		} else {
			sockets[in.id(d.A)] |= 1 << 1
			sockets[in.id(d.B)] |= 1 << 3
		}
	}
	in.Rooms = make([]Room, 0, len(sockets))
	for i, s := range sockets {
		c := in.cell(int32(i))
		name, yaw, ok := module(s)
		if !ok {
			return fmt.Errorf("room %d,%d has no doors", c.X, c.Z)
		}
		in.Rooms = append(in.Rooms, Room{Cell: c, Module: name, Yaw: yaw})
	}
	return nil
}

func (in *Interior) id(c procedural.Cell) int32 { return c.Z*in.Width + c.X }
func (in *Interior) cell(id int32) procedural.Cell {
	return procedural.Cell{X: id % in.Width, Z: id / in.Width}
}

// Instances materializes the interior as prefabs in world metres: one
// module per room at its centre, a "door" or "door/lock/K" on each shared
// wall, "key/K", "spawn" and "objective" at room centres.
func (in *Interior) Instances() []procedural.Instance {
	s := in.RoomSize
	centre := func(c procedural.Cell) procedural.Point {
		return procedural.Point{X: c.X*s + s/2, Z: c.Z*s + s/2}
	}
	out := make([]procedural.Instance, 0, len(in.Rooms)+len(in.Doors)+len(in.Keys)+2)
	for _, r := range in.Rooms {
		p := centre(r.Cell)
		p.Yaw = r.Yaw
		out = append(out, procedural.Instance{Point: p, Asset: r.Module})
	}
	for _, d := range in.Doors {
		p := centre(d.A)
		if d.B.X > d.A.X {
			p.X += s - s/2
		} else {
			p.Z += s - s/2
			p.Yaw = 90
		}
		out = append(out, procedural.Instance{Point: p, Asset: doorAsset(d.Lock)})
	}
	for k, key := range in.Keys {
		out = append(out, procedural.Instance{Point: centre(key.Room), Asset: keyAsset(k)})
	}
	out = append(out,
		procedural.Instance{Point: centre(in.Spawn), Asset: "spawn"},
		procedural.Instance{Point: centre(in.Objective), Asset: "objective"})
	return out
}

func keyAsset(k int) string { return "key/" + strconv.Itoa(k) }

func doorAsset(lock int) string {
	if lock < 0 {
		return "door"
	}
	return "door/lock/" + strconv.Itoa(lock)
}

// parseAsset splits a numbered asset such as "key/2" into "key" and 2.
func parseAsset(s string) (string, int) {
	i := strings.LastIndexByte(s, '/')
	if i < 0 {
		return s, -1
	}
	n, err := strconv.Atoi(s[i+1:])
	if err != nil || n < 0 {
		return s, -1
	}
	return s[:i], n
}

// Layout points use doubled coordinates: room X/Z sits at 2X/2Z and the
// door between two rooms at the odd coordinate between them.
func roomPoint(c procedural.Cell) procedural.Point {
	return procedural.Point{X: 2 * c.X, Z: 2 * c.Z}
}

func pointRoom(p procedural.Point) procedural.Cell { return procedural.Cell{X: p.X / 2, Z: p.Z / 2} }

func doorPoint(a, b procedural.Cell) procedural.Point {
	return procedural.Point{X: a.X + b.X, Z: a.Z + b.Z}
}

func doorRooms(p procedural.Point) (a, b procedural.Cell, ok bool) {
	switch {
	case p.X&1 == 1 && p.Z&1 == 0:
		a = procedural.Cell{X: (p.X - 1) / 2, Z: p.Z / 2}
		return a, procedural.Cell{X: a.X + 1, Z: a.Z}, true
	case p.X&1 == 0 && p.Z&1 == 1:
		a = procedural.Cell{X: p.X / 2, Z: (p.Z - 1) / 2}
		return a, procedural.Cell{X: a.X, Z: a.Z + 1}, true
	}
	return a, b, false
}

// grid indexes the rooms of a Bounds value.
type grid struct{ w, d int32 }

func gridOf(b procedural.Box) grid { return grid{b.Max[0], b.Max[2]} }

func (g grid) id(c procedural.Cell) int32    { return c.Z*g.w + c.X }
func (g grid) cell(id int32) procedural.Cell { return procedural.Cell{X: id % g.w, Z: id / g.w} }

// mazeOp joins every room through a random spanning tree of doors.
var mazeOp = procedural.Op{
	Name: "maze",
	In:   []procedural.Pin{{Name: "grid", Type: procedural.Bounds}},
	Out:  procedural.Points,
	Eval: func(c procedural.Context, in []procedural.Value) (procedural.Value, error) {
		g := gridOf(in[0].Box)
		type edge struct {
			a, b int32
			r    uint64
		}
		var edges []edge
		for z := range g.d {
			for x := range g.w {
				a := procedural.Cell{X: x, Z: z}
				for _, b := range []procedural.Cell{{X: x + 1, Z: z}, {X: x, Z: z + 1}} {
					if b.X < g.w && b.Z < g.d {
						p := doorPoint(a, b)
						edges = append(edges, edge{g.id(a), g.id(b), c.RandomAt(p.X, p.Z, 0)})
					}
				}
			}
		}
		slices.SortStableFunc(edges, func(a, b edge) int { return cmp.Compare(a.r, b.r) })
		root := make([]int32, g.w*g.d)
		for i := range root {
			root[i] = int32(i)
		}
		find := func(i int32) int32 {
			for root[i] != i {
				root[i] = root[root[i]]
				i = root[i]
			}
			return i
		}
		var pts []procedural.Point
		for _, e := range edges {
			if ra, rb := find(e.a), find(e.b); ra != rb {
				root[ra] = rb
				pts = append(pts, doorPoint(g.cell(e.a), g.cell(e.b)))
			}
		}
		slices.SortFunc(pts, func(a, b procedural.Point) int { return cmp.Or(cmp.Compare(a.Z, b.Z), cmp.Compare(a.X, b.X)) })
		return procedural.Value{Type: procedural.Points, Points: pts}, nil
	},
}

// planOp picks spawn at random and the objective in the room farthest
// from it through the maze. It locks Locks doors spread along the way,
// numbered from spawn, and puts key K in a random room reached after lock
// K-1 and before lock K. Loop doors only join rooms behind the same locks.
var planOp = procedural.Op{
	Name: "plan",
	In: []procedural.Pin{
		{Name: "grid", Type: procedural.Bounds},
		{Name: "maze", Type: procedural.Points},
		{Name: "locks", Type: procedural.Scalar},
		{Name: "loops", Type: procedural.Scalar},
	},
	Out: procedural.Instances,
	Eval: func(c procedural.Context, in []procedural.Value) (procedural.Value, error) {
		g := gridOf(in[0].Box)
		n := g.w * g.d
		locks, loops := int(in[2].Scalar), int(in[3].Scalar)
		adj := make([][]int32, n)
		tree := map[[2]int32]bool{}
		for _, p := range in[1].Points {
			a, b, _ := doorRooms(p)
			ia, ib := g.id(a), g.id(b)
			adj[ia], adj[ib] = append(adj[ia], ib), append(adj[ib], ia)
			tree[[2]int32{ia, ib}] = true
		}
		spawn := int32(c.RandomAt(0, 0, 0) % uint64(n))
		parent := make([]int32, n)
		order := []int32{spawn}
		parent[spawn] = -1
		seen := make([]bool, n)
		seen[spawn] = true
		for i := 0; i < len(order); i++ {
			for _, b := range adj[order[i]] {
				if !seen[b] {
					seen[b], parent[b] = true, order[i]
					order = append(order, b)
				}
			}
		}
		if len(order) != int(n) {
			return procedural.Value{}, fmt.Errorf("maze reaches %d of %d rooms", len(order), n)
		}
		// BFS order ends with a farthest room.
		objective := order[len(order)-1]
		var way []int32
		for r := objective; r >= 0; r = parent[r] {
			way = append(way, r)
		}
		slices.Reverse(way)
		steps := len(way) - 1
		if locks > steps {
			return procedural.Value{}, &Diagnostic{
				Target: "objective", At: g.cell(objective), Blocked: g.cell(spawn), Lock: -1,
				Rule: RuleLockCount, Node: nodePlan,
			}
		}
		lockOf := map[[2]int32]int{}
		var out []procedural.Instance
		for k := range locks {
			lo, hi := k*steps/locks, (k+1)*steps/locks
			i := lo + int(c.RandomAt(int32(k), 0, 1)%uint64(hi-lo))
			a, b := way[i], way[i+1]
			lockOf[[2]int32{a, b}], lockOf[[2]int32{b, a}] = k, k
			out = append(out, procedural.Instance{Point: doorPoint(g.cell(a), g.cell(b)), Asset: doorAsset(k)})
		}
		zone := make([]int, n)
		for _, r := range order[1:] {
			zone[r] = zone[parent[r]]
			if _, ok := lockOf[[2]int32{parent[r], r}]; ok {
				zone[r]++
			}
		}
		type edge struct {
			p procedural.Point
			r uint64
		}
		var extra []edge
		for id := range n {
			a := g.cell(id)
			for _, b := range []procedural.Cell{{X: a.X + 1, Z: a.Z}, {X: a.X, Z: a.Z + 1}} {
				ib := g.id(b)
				if b.X < g.w && b.Z < g.d && !tree[[2]int32{id, ib}] && zone[id] == zone[ib] {
					p := doorPoint(a, b)
					extra = append(extra, edge{p, c.RandomAt(p.X, p.Z, 2)})
				}
			}
		}
		slices.SortStableFunc(extra, func(a, b edge) int { return cmp.Compare(a.r, b.r) })
		for _, e := range extra[:min(loops, len(extra))] {
			out = append(out, procedural.Instance{Point: e.p, Asset: "door"})
		}
		for k := range locks {
			var rooms []int32
			for _, r := range order {
				if zone[r] == k && r != spawn {
					rooms = append(rooms, r)
				}
			}
			if len(rooms) == 0 {
				rooms = []int32{spawn}
			}
			r := rooms[c.RandomAt(int32(k), 0, 3)%uint64(len(rooms))]
			out = append(out, procedural.Instance{Point: roomPoint(g.cell(r)), Asset: keyAsset(k)})
		}
		out = append(out,
			procedural.Instance{Point: roomPoint(g.cell(spawn)), Asset: "spawn"},
			procedural.Instance{Point: roomPoint(g.cell(objective)), Asset: "objective"})
		return procedural.Value{Type: procedural.Instances, Instances: out}, nil
	},
}

// keysOp replaces generated keys with the authored ones of the same number.
var keysOp = procedural.Op{
	Name: "keys",
	In:   []procedural.Pin{{Name: "placed", Type: procedural.Instances}, {Name: "authored", Type: procedural.Instances}},
	Out:  procedural.Instances,
	Eval: func(_ procedural.Context, in []procedural.Value) (procedural.Value, error) {
		authored := map[string]procedural.Instance{}
		for _, s := range in[1].Instances {
			authored[s.Asset] = s
		}
		out := make([]procedural.Instance, 0, len(in[0].Instances))
		for _, s := range in[0].Instances {
			if a, ok := authored[s.Asset]; ok {
				s = a
			}
			out = append(out, s)
		}
		return procedural.Value{Type: procedural.Instances, Instances: out}, nil
	},
}
