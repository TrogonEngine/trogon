package map2d

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// piece is one entity of a test map: a box collider, or the player when
// player is set.
type piece struct {
	at, half mgl32.Vec2
	trigger  bool
	player   bool
	shape    uint8
	layer    uint32
}

func build(t *testing.T, pieces ...piece) world.Store {
	t.Helper()
	a := core.NewApp(store.NewPlugin(), Plugin{})
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Shutdown() })
	w, err := a.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay})
	if err != nil {
		t.Fatal(err)
	}
	st, _ := world.StoreOf(w)
	for _, p := range pieces {
		e, err := st.Spawn(uuid.NewV4())
		if err != nil {
			t.Fatal(err)
		}
		tr, _ := st.Add(e, world.TransformComponentID)
		*tr.(*world.Transform) = world.Transform{Position: mgl32.Vec3{p.at[0], p.at[1], 0}, Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1}}
		if p.player {
			c, _ := st.Add(e, physics.CharacterBodyComponentID)
			*c.(*physics.CharacterBody) = physics.DefaultCharacterBody()
			continue
		}
		c, _ := st.Add(e, physics.ColliderComponentID)
		col := physics.DefaultCollider()
		col.Shape, col.HalfExtents, col.Trigger = p.shape, mgl32.Vec3{p.half[0], p.half[1], .5}, p.trigger
		if p.layer != 0 {
			col.Layer = p.layer
		}
		*c.(*physics.Collider) = col
	}
	return st
}

func run(t *testing.T, st world.Store, route Route) Result {
	t.Helper()
	r := NewRun(route)
	for tick := uint64(1); !r.Done(); tick++ {
		if err := r.Step(st, tick); err != nil {
			t.Fatal(err)
		}
		st.Propagate()
	}
	return r.Result()
}

var (
	player = piece{player: true}
	floor  = piece{at: mgl32.Vec2{4, -.5}, half: mgl32.Vec2{6, .5}}
)

func TestRouteStopsAtWallsAndLands(t *testing.T) {
	// The controller leaves 5 mm between the player and each surface.
	wall := piece{at: mgl32.Vec2{3, 2}, half: mgl32.Vec2{.5, 2}}
	res := run(t, build(t, player, floor, wall), Route{{120, Right | Jump}, {60, Right}})
	if res.Reached || res.Fell || res.Ticks != 180 || !strings.HasPrefix(res.String(), "ended at tick 180") || abs(res.X-2.195) > 1e-4 || abs(res.Y-.005) > 1e-4 {
		t.Fatalf("wall %+v x=%g y=%g", res, res.X, res.Y)
	}
	// Without input the player stands on the floor; past its edge it falls.
	if res := run(t, build(t, player, floor), Route{{30, 0}}); abs(res.Y-.005) > 1e-4 || res.X != 0 {
		t.Fatalf("stand %+v x=%g y=%g", res, res.X, res.Y)
	}
	if res := run(t, build(t, player, floor), Route{{600, Left}}); !res.Fell || res.X >= -2 || !strings.HasPrefix(res.String(), "fell at tick") {
		t.Fatal("fall", res)
	}
	// A ceiling ends the jump early.
	ceiling := piece{at: mgl32.Vec2{0, 2.5}, half: mgl32.Vec2{2, .5}}
	r := NewRun(Route{{1, 0}, {1, Jump}, {40, 0}})
	st := build(t, player, floor, ceiling)
	high := float32(0)
	for tick := uint64(1); !r.Done(); tick++ {
		if err := r.Step(st, tick); err != nil {
			t.Fatal(err)
		}
		high = max(high, r.Result().Y)
	}
	if abs(high-.195) > 1e-4 {
		t.Fatal("ceiling", high)
	}
}

func TestRouteReachesGoalDeterministically(t *testing.T) {
	goal := piece{at: mgl32.Vec2{8, 1}, half: mgl32.Vec2{.5, 1}, trigger: true}
	ignored := piece{at: mgl32.Vec2{4, .5}, half: mgl32.Vec2{.5, .5}, shape: physics.ShapeMesh}
	a := run(t, build(t, floor, goal, player, ignored), DefaultRoute)
	b := run(t, build(t, player, goal, ignored, floor), DefaultRoute)
	if !a.Reached || !a.Done || a.GoalTick != a.Ticks || a != b || !strings.HasPrefix(a.String(), fmt.Sprintf("goal at tick %d", a.Ticks)) {
		t.Fatal("goal", a, b)
	}
	if r := NewRun(DefaultRoute); !strings.HasPrefix(r.Result().String(), "tick 0") {
		t.Fatal("unstarted", r.Result())
	}
	if m, err := Read(build(t, player, floor, ignored)); err != nil || m.Unsupported != 1 || len(m.Solids) != 1 {
		t.Fatal("unsupported shapes", m, err)
	}
	// A collider on a layer the player's mask leaves out does not block.
	ghost := piece{at: mgl32.Vec2{3, 1}, half: mgl32.Vec2{.5, 1}, layer: 1 << 31}
	st := build(t, player, floor, goal, ghost)
	e, _ := st.Lookup(mustRead(t, st).Player)
	st.Get(e, physics.CharacterBodyComponentID).(*physics.CharacterBody).Mask = 1
	if c := run(t, st, DefaultRoute); c != a {
		t.Fatal("masked collider blocked", c, a)
	}
	if _, err := Read(build(t, floor)); !errors.Is(err, ErrNoPlayer) {
		t.Fatal("no player", err)
	}
}

func mustRead(t *testing.T, st world.Store) Map {
	t.Helper()
	m, err := Read(st)
	if err != nil {
		t.Fatal(err)
	}
	return m
}
