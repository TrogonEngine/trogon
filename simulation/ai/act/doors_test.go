package act_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/simulation/ai/behave"
	nav "github.com/trogonengine/trogon/simulation/navigation"
)

func TestPatrolRecheckDoors(t *testing.T) {
	// Open a shortcut through the wall, then close it mid-patrol.
	door := []nav.Cell{{X: 20, Z: 20}}
	goal := mgl32.Vec3{5, 0, 0}
	replay := func() uint64 {
		g := room(t)
		open, err := g.Grid.WithDoor(0, door, true)
		if err != nil {
			t.Fatal(err)
		}
		g.Grid = open
		r := start(t, g, mgl32.Vec3{-5, 0, 0}, behave.Do("patrol", behave.With{"stop": "$stop", "speed": 3}))
		b := &r.a.body
		b.Patrol = []mgl32.Vec3{goal}
		h := core.NewStateHasher(0)
		detour := false
		for tick := range 12 * rate {
			if tick == rate {
				g.Grid, err = open.WithDoor(r.now, door, false)
				if err != nil {
					t.Fatal(err)
				}
				region, _ := open.Region(door[0])
				want := nav.DoorBlock{Tick: r.now, Cell: door[0], Region: region}
				if got, hit := g.RecheckDoors(open, b); !hit || got != want {
					t.Fatalf("door report %+v, hit %v, want %+v", got, hit, want)
				}
				t.Logf("closed cell %v in region %v at tick %d", want.Cell, want.Region, want.Tick)
				if len(b.Route) != 0 || b.Velocity != (mgl32.Vec3{}) {
					t.Fatal("patrol kept walking towards the closed door")
				}
			}
			from := b.At
			status := r.step()
			if tick == rate {
				if b.Planned != uint64(tick) || len(b.Route) == 0 {
					t.Fatalf("missing replacement at tick %d: %+v", tick, b)
				}
				t.Logf("replacement at tick %d: %v", b.Planned, b.Route)
			}
			if !g.Grid.ClearLine(g.Point(from), g.Point(b.At)) {
				t.Fatalf("tick %d crossed blocked ground from %v to %v", tick, from, b.At)
			}
			b.Hash(&h)
			r.state.Hash(&h)
			detour = detour || b.At[2] < -8
			if status != behave.Running {
				if status != behave.Success || !detour || dist(b.At, goal) > .25 {
					t.Fatalf("tick %d ended in %v at %v, detour %v", tick, status, b.At, detour)
				}
				return h.Sum64()
			}
		}
		t.Fatalf("patrol stalled at %v", b.At)
		return 0
	}
	if a, b := replay(), replay(); a != b {
		t.Fatalf("patrol replay diverged: %x and %x", a, b)
	}
}

// The same patrol goes around the wall on the way out and takes the
// newly opened door on the way back.
func TestPatrolDoorRoundTrip(t *testing.T) {
	g := room(t)
	door := nav.Cell{X: 20, Z: 20}
	home := mgl32.Vec3{-5, 0, 0}
	goal := mgl32.Vec3{5, 0, 0}
	r := start(t, g, home, behave.Do("patrol", behave.With{"stop": "$stop", "speed": 3}))
	b := &r.a.body
	b.Patrol = []mgl32.Vec3{goal, home}

	walk := func(to mgl32.Vec3, throughDoor bool) {
		t.Helper()
		usedDoor, detoured := false, false
		for range 20 * rate {
			from := b.At
			status := r.step()
			at := g.Point(b.At)
			if !g.Grid.ClearLine(g.Point(from), at) {
				t.Fatalf("tick %d: crossed blocked ground from %v to %v", r.now, from, b.At)
			}
			cell := at.Cell()
			usedDoor = usedDoor || cell == door
			detoured = detoured || cell.X == door.X && cell.Z < 4
			if status == behave.Running {
				continue
			}
			if status != behave.Success || dist(b.At, to) > .25 {
				t.Fatalf("patrol to %v ended in %v at %v", to, status, b.At)
			}
			if usedDoor != throughDoor || detoured == throughDoor {
				t.Fatalf("patrol to %v: used door %v, detoured %v", to, usedDoor, detoured)
			}
			return
		}
		t.Fatalf("patrol to %v stalled at %v", to, b.At)
	}
	walk(goal, false)
	before := g.Grid
	open, err := before.WithDoor(r.now, []nav.Cell{door}, true)
	if err != nil {
		t.Fatal(err)
	}
	g.Grid = open
	if _, stopped := g.RecheckDoors(before, b); stopped {
		t.Fatal("opening the door stopped the patrol")
	}
	walk(home, true)
}
