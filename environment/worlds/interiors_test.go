package worlds

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/trogonengine/trogon/environment/procedural"
)

func interiors(t testing.TB, c InteriorConfig) *Interiors {
	t.Helper()
	g, err := NewInteriors(c)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func interior(t testing.TB, g *Interiors, seed uint64) *Interior {
	t.Helper()
	in, err := g.Generate(t.Context(), seed)
	if err != nil {
		t.Fatal(err)
	}
	return in
}

func diagnostic(t *testing.T, err error) *Diagnostic {
	t.Helper()
	var d *Diagnostic
	if !errors.As(err, &d) {
		t.Fatalf("got %v, want a diagnostic", err)
	}
	return d
}

// walk replays a route and fails unless it crosses only doors, picks up
// each key before its lock and ends on the objective.
func walk(t *testing.T, in *Interior, route []procedural.Cell) {
	t.Helper()
	if len(route) == 0 || route[0] != in.Spawn || route[len(route)-1] != in.Objective {
		t.Fatalf("seed %d: route %v does not lead from spawn %v to objective %v", in.Seed, route, in.Spawn, in.Objective)
	}
	held := map[int]bool{}
	pick := func(c procedural.Cell) {
		for k, key := range in.Keys {
			if key.Room == c {
				held[k] = true
			}
		}
	}
	pick(route[0])
	for i := 1; i < len(route); i++ {
		a, b := route[i-1], route[i]
		if cellCmp(a, b) > 0 {
			a, b = b, a
		}
		j := slices.IndexFunc(in.Doors, func(d Door) bool { return d.A == a && d.B == b })
		if j < 0 {
			t.Fatalf("seed %d: route crosses a wall between %v and %v", in.Seed, a, b)
		}
		if l := in.Doors[j].Lock; l >= 0 && !held[l] {
			t.Fatalf("seed %d: route opens lock %d without its key", in.Seed, l)
		}
		pick(route[i])
	}
}

// reachable is an oracle independent of Solve: it grows the reached
// rooms and the keys held until neither changes.
func reachable(in *Interior) bool {
	reached := map[procedural.Cell]bool{in.Spawn: true}
	for grown := true; grown; {
		grown = false
		held := map[int]bool{}
		for k, key := range in.Keys {
			held[k] = reached[key.Room]
		}
		for _, d := range in.Doors {
			if (d.Lock < 0 || held[d.Lock]) && reached[d.A] != reached[d.B] {
				reached[d.A], reached[d.B], grown = true, true, true
			}
		}
	}
	return reached[in.Objective]
}

func TestInteriorsSolvable(t *testing.T) {
	c := DefaultInteriorConfig()
	g := interiors(t, c)
	for seed := range uint64(100) {
		in := interior(t, g, seed)
		walk(t, in, in.Route)
		locked := 0
		for _, d := range in.Doors {
			if d.Lock >= 0 {
				locked++
			}
		}
		if len(in.Keys) != c.Locks || locked != c.Locks || len(in.Rooms) != int(c.Width*c.Depth) {
			t.Fatalf("seed %d: %d keys, %d locks, %d rooms", seed, len(in.Keys), locked, len(in.Rooms))
		}
		// Every lock matters: without its key the objective is out of reach.
		for k := range in.Keys {
			cut := *in
			cut.Keys = slices.Clone(in.Keys)
			cut.Keys[k].Room = in.Objective
			if reachable(&cut) {
				t.Fatalf("seed %d: lock %d can be bypassed", seed, k)
			}
		}
		if got := len(in.Instances()); got != len(in.Rooms)+len(in.Doors)+len(in.Keys)+2 {
			t.Fatalf("seed %d: %d instances", seed, got)
		}
	}
}

func TestInteriorsDeterministic(t *testing.T) {
	g := interiors(t, DefaultInteriorConfig())
	run := func(workers int) []*Interior {
		out := make([]*Interior, 100)
		var wg sync.WaitGroup
		for w := range workers {
			wg.Go(func() {
				for seed := w; seed < len(out); seed += workers {
					in, err := g.Generate(context.Background(), uint64(seed))
					if err != nil {
						t.Error(err)
						return
					}
					out[seed] = in
				}
			})
		}
		wg.Wait()
		return out
	}
	want := run(1)
	for _, workers := range []int{1, 3, 8} {
		if got := run(workers); !reflect.DeepEqual(got, want) {
			t.Fatalf("%d workers changed the interiors", workers)
		}
	}
	if reflect.DeepEqual(want[0].Doors, want[1].Doors) {
		t.Fatal("seeds 0 and 1 share their doors")
	}
}

func TestInteriorsOwnAuthoredKeys(t *testing.T) {
	c := DefaultInteriorConfig()
	spawn := interior(t, interiors(t, c), 42).Spawn
	c.Keys = map[int]procedural.Cell{0: spawn}
	g := interiors(t, c)
	delete(c.Keys, 0)
	if key := interior(t, g, 42).Keys[0]; key.Room != spawn || key.Node != nodeAuthored {
		t.Fatalf("expected authored key at spawn, got %+v", key)
	}
}

func TestModulesMatchDoors(t *testing.T) {
	in := interior(t, interiors(t, DefaultInteriorConfig()), 7)
	sockets := map[procedural.Cell]uint8{}
	for _, d := range in.Doors {
		if d.B.X > d.A.X {
			sockets[d.A] |= 1
			sockets[d.B] |= 4
		} else {
			sockets[d.A] |= 2
			sockets[d.B] |= 8
		}
	}
	for _, r := range in.Rooms {
		i := slices.IndexFunc(Modules, func(m Module) bool { return m.Name == r.Module })
		s, turns := Modules[i].Sockets, r.Yaw/90
		if got := (s<<turns | s>>(4-turns)) & 0xF; got != sockets[r.Cell] {
			t.Fatalf("room %v: %s turned %d gives sockets %04b, doors %04b", r.Cell, r.Module, r.Yaw, got, sockets[r.Cell])
		}
	}
	for s := uint8(1); s < 16; s++ {
		if _, _, ok := module(s); !ok {
			t.Fatalf("no module for sockets %04b", s)
		}
	}
}

// A key placed behind its own lock yields a diagnostic and no interior.
func TestImpossibleKeyPlacement(t *testing.T) {
	c := DefaultInteriorConfig()
	g := interiors(t, c)
	for seed := range uint64(20) {
		ok := interior(t, g, seed)
		c.Keys = map[int]procedural.Cell{0: ok.Objective}
		in, err := interiors(t, c).Generate(t.Context(), seed)
		if in != nil {
			t.Fatalf("seed %d: published an unsolvable interior", seed)
		}
		d := diagnostic(t, err)
		want := Diagnostic{Seed: seed, Target: "key 0", At: ok.Objective, Lock: 0, Rule: RuleKeyOrder, Node: nodeAuthored, Blocked: d.Blocked}
		if *d != want {
			t.Fatalf("got %+v, want %+v", *d, want)
		}
		lock := ok.Doors[slices.IndexFunc(ok.Doors, func(d Door) bool { return d.Lock == 0 })]
		if d.Blocked != lock.A && d.Blocked != lock.B {
			t.Fatalf("seed %d: blocked at %v, not at lock 0 %v-%v", seed, d.Blocked, lock.A, lock.B)
		}
		if seed == 0 {
			t.Log(err)
		}
	}
}

// Keys that each wait behind the other's lock name the cycle.
func TestKeyCycle(t *testing.T) {
	cell := func(x int32) procedural.Cell { return procedural.Cell{X: x} }
	in := &Interior{
		Seed: 5, Width: 4, Depth: 1, Spawn: cell(1), Objective: cell(3),
		Doors: []Door{{A: cell(0), B: cell(1), Lock: 1}, {A: cell(1), B: cell(2), Lock: 0}, {A: cell(2), B: cell(3), Lock: -1}},
		Keys:  []Key{{Room: cell(0), Node: "k0"}, {Room: cell(3), Node: "k1"}},
	}
	_, err := in.Solve()
	want := Diagnostic{Seed: 5, Target: "key 1", At: cell(3), Blocked: cell(1), Lock: 0, Rule: RuleKeyOrder, Node: "k1"}
	if d := diagnostic(t, err); *d != want {
		t.Fatalf("got %+v, want %+v", *d, want)
	}
	// With key 1 at spawn the player fetches key 0 first.
	in.Keys[1].Room = cell(1)
	route, err := in.Solve()
	if err != nil {
		t.Fatal(err)
	}
	if want := []procedural.Cell{cell(1), cell(0), cell(1), cell(2), cell(3)}; !slices.Equal(route, want) {
		t.Fatalf("route %v, want %v", route, want)
	}
}

// Removing any one door must agree with the oracle, and removing a door
// of a tree-shaped interior that the route crosses must be caught.
func TestSolverCatchesRemovedDoor(t *testing.T) {
	for _, loops := range []int{0, 6} {
		c := DefaultInteriorConfig()
		c.Loops = loops
		g := interiors(t, c)
		caught := 0
		for seed := range uint64(20) {
			ok := interior(t, g, seed)
			for i, door := range ok.Doors {
				in := *ok
				in.Doors = slices.Delete(slices.Clone(ok.Doors), i, i+1)
				route, err := in.Solve()
				if (err == nil) != reachable(&in) {
					t.Fatalf("seed %d without door %v-%v: solver says %v, oracle disagrees", seed, door.A, door.B, err)
				}
				if err == nil {
					walk(t, &in, route)
					continue
				}
				caught++
				d := diagnostic(t, err)
				if loops == 0 && d.Rule != RuleConnected {
					t.Fatalf("seed %d without door %v-%v: %v", seed, door.A, door.B, err)
				}
				if d.Rule == RuleConnected && (d.Lock != -1 || d.Node != nodeMaze) {
					t.Fatalf("seed %d: %+v", seed, *d)
				}
			}
			if loops == 0 {
				// The last door of the route is a bridge to the objective.
				in := *ok
				a, b := ok.Route[len(ok.Route)-2], ok.Route[len(ok.Route)-1]
				in.Doors = slices.DeleteFunc(slices.Clone(ok.Doors), func(d Door) bool {
					return d.A == a && d.B == b || d.A == b && d.B == a
				})
				_, err := in.Solve()
				d := diagnostic(t, err)
				stop := in
				stop.Objective = d.Blocked
				if d.Target != "objective" || d.Rule != RuleConnected || d.Lock != -1 || !reachable(&stop) {
					t.Fatalf("seed %d: %+v", seed, *d)
				}
			}
		}
		if caught == 0 {
			t.Fatalf("loops %d: no removed door was caught", loops)
		}
	}
}

func TestTooManyLocks(t *testing.T) {
	g := interiors(t, InteriorConfig{Width: 2, Depth: 1, RoomSize: 4, Locks: 2})
	in, err := g.Generate(t.Context(), 1)
	if d := diagnostic(t, err); in != nil || d.Rule != RuleLockCount || d.Seed != 1 || d.Node != nodePlan {
		t.Fatalf("got %v, %v", in, err)
	}
}

func TestInteriorConfig(t *testing.T) {
	ok := DefaultInteriorConfig()
	for i, c := range []InteriorConfig{
		{Width: 1, Depth: 1, RoomSize: 8},
		{Width: 65, Depth: 1, RoomSize: 8},
		{Width: 2, Depth: 2, RoomSize: 0},
		{Width: 2, Depth: 2, RoomSize: 8, Locks: -1},
		{Width: 2, Depth: 2, RoomSize: 8, Locks: maxLocks + 1},
		{Width: 2, Depth: 2, RoomSize: 8, Loops: -1},
		{Width: 2, Depth: 2, RoomSize: 8, Locks: 1, Keys: map[int]procedural.Cell{1: {}}},
		{Width: 2, Depth: 2, RoomSize: 8, Locks: 1, Keys: map[int]procedural.Cell{0: {X: 2}}},
	} {
		if _, err := NewInteriors(c); err == nil {
			t.Errorf("config %d accepted", i)
		}
	}
	if _, err := NewInteriors(ok); err != nil {
		t.Fatal(err)
	}
}

func TestSolveRejectsMalformed(t *testing.T) {
	base := func() *Interior {
		return &Interior{Width: 2, Depth: 2, Objective: procedural.Cell{X: 1}, Keys: []Key{{}},
			Doors: []Door{{A: procedural.Cell{}, B: procedural.Cell{X: 1}, Lock: 0}}}
	}
	for name, mutate := range map[string]func(*Interior){
		"diagonal door":  func(in *Interior) { in.Doors[0].B = procedural.Cell{X: 1, Z: 1} },
		"reversed door":  func(in *Interior) { in.Doors[0].A, in.Doors[0].B = in.Doors[0].B, in.Doors[0].A },
		"unknown lock":   func(in *Interior) { in.Doors[0].Lock = 1 },
		"duplicate door": func(in *Interior) { in.Doors = append(in.Doors, in.Doors[0]) },
		"spawn outside":  func(in *Interior) { in.Spawn.X = 2 },
		"key outside":    func(in *Interior) { in.Keys[0].Room.Z = -1 },
		"too many keys":  func(in *Interior) { in.Keys = make([]Key, 65) },
		"empty":          func(in *Interior) { in.Width = 0 },
		"area overflow":  func(in *Interior) { in.Width, in.Depth = 1<<16, 1<<16 },
	} {
		in := base()
		mutate(in)
		_, err := in.Solve()
		var d *Diagnostic
		if err == nil || errors.As(err, &d) {
			t.Errorf("%s: got %v, want a structural error", name, err)
		}
	}
	if route, err := base().Solve(); err != nil || len(route) != 2 {
		t.Fatalf("base: %v %v", route, err)
	}
}

func ExampleInteriors_Generate() {
	g, err := NewInteriors(DefaultInteriorConfig())
	if err != nil {
		panic(err)
	}
	in, err := g.Generate(context.Background(), 42)
	if err != nil {
		panic(err)
	}
	fmt.Println(len(in.Rooms), "rooms,", len(in.Keys), "keys, route of", len(in.Route), "rooms")
	// Output:
	// 36 rooms, 3 keys, route of 19 rooms
}
