package map2d

import (
	"math"
	"strings"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func TestTileShapes(t *testing.T) {
	// A circle and the lower end of a capsule fit past a corner of the
	// player's bounding box. Trigger detection uses the actual shape.
	for _, shape := range []uint8{physics.ShapeSphere, physics.ShapeCapsule} {
		for _, dx := range []float32{.6, .7} {
			goal := piece{at: mgl32.Vec2{dx, 2.16}, shape: shape, trigger: true}
			if shape == physics.ShapeCapsule {
				goal.at[1] += .5
			}
			st := build(t, player, floor, goal)
			m := mustRead(t, st)
			if len(m.Goals) != 1 || abs(m.Goals[0].MinY-1.66) > 1e-4 {
				t.Fatal("bounds", m)
			}
			if got := run(t, st, Route{{1, 0}}); got.Reached != (dx == .6) {
				t.Fatalf("shape %d at %g: %v", shape, dx, got)
			}
		}
	}
}

func TestRotatedTile(t *testing.T) {
	st := build(t, player, piece{at: mgl32.Vec2{0, -1.5}, half: mgl32.Vec2{.5, 3}})
	tileID := mustRead(t, st).Solids[0].ID
	e, _ := st.Lookup(tileID)
	tr := st.Get(e, world.TransformComponentID).(*world.Transform)
	tr.Rotation = mgl32.QuatRotate(math.Pi/2, mgl32.Vec3{0, 0, 1})
	st.Get(e, physics.ColliderComponentID).(*physics.Collider).Center[0] = 1
	b, role := Bounds(st, e)
	if role != Solid || abs(b.MaxY) > 1e-5 || abs(b.MinX+3) > 1e-5 || abs(b.MaxX-3) > 1e-5 {
		t.Fatal(b, role)
	}
	if got := run(t, st, Route{{30, Right}}); abs(got.X-2) > 1e-4 || abs(got.Y-.005) > 1e-4 {
		t.Fatal("rotation missing from collision", got)
	}
}

func TestCharacterStepHeight(t *testing.T) {
	step := piece{at: mgl32.Vec2{2, .1}, half: mgl32.Vec2{1, .1}}
	for _, h := range []float32{.05, .3} {
		st := build(t, player, floor, step)
		e, _ := st.Lookup(mustRead(t, st).Player)
		c := st.Get(e, physics.CharacterBodyComponentID).(*physics.CharacterBody)
		c.StepHeight = h
		got := run(t, st, Route{{30, Right}})
		if !c.OnFloor || c.FloorNormal[1] != 1 || c.Velocity[1] != 0 {
			t.Fatal("floor state missing", c)
		}
		if h < .2 {
			if abs(got.X-.695) > 1e-4 || abs(got.Y-.005) > 1e-4 {
				t.Fatal("stepped too high", got)
			}
		} else if abs(got.X-2) > 1e-4 || abs(got.Y-.205) > 1e-4 {
			t.Fatal("step failed", got)
		}
	}
}

func TestKinematicRideAndRemoval(t *testing.T) {
	st := build(t, player, floor)
	m := mustRead(t, st)
	e, _ := st.Lookup(m.Solids[0].ID)
	st.Get(e, physics.ColliderComponentID).(*physics.Collider).Motion = physics.MotionKinematic
	r := NewRun(Route{{100, 0}})
	if err := r.Step(st, 1); err != nil {
		t.Fatal(err)
	}
	tr := st.Get(e, world.TransformComponentID).(*world.Transform)
	tr.Position[0]++
	tr.Position[1] += .25
	if err := r.Step(st, 2); err != nil {
		t.Fatal(err)
	}
	if got := r.Result(); abs(got.X-1) > 1e-4 || abs(got.Y-.255) > 1e-4 {
		t.Fatal("rider lost", got)
	}
	if err := st.Destroy(e); err != nil {
		t.Fatal(err)
	}
	for tick := uint64(3); !r.Done(); tick++ {
		if err := r.Step(st, tick); err != nil {
			t.Fatal(err)
		}
	}
	if !r.Result().Fell {
		t.Fatal("still on removed platform", r.Result())
	}
}

func TestMovingGoal(t *testing.T) {
	// A moving trigger crosses both a platform and the player. Only the
	// player can win, and only if it is in the trigger's mask.
	for _, include := range []bool{true, false} {
		st := build(t, player, floor, piece{at: mgl32.Vec2{-2, 0}, half: mgl32.Vec2{.1, .5}, trigger: true})
		m := mustRead(t, st)
		e, _ := st.Lookup(m.Goals[0].ID)
		col := st.Get(e, physics.ColliderComponentID).(*physics.Collider)
		col.Motion = physics.MotionKinematic
		col.Mask = 2
		tile, _ := st.Lookup(m.Solids[0].ID)
		platform := st.Get(tile, physics.ColliderComponentID).(*physics.Collider)
		platform.Layer, platform.Motion = 2, physics.MotionKinematic
		if include {
			p, _ := st.Lookup(m.Player)
			st.Get(p, physics.CharacterBodyComponentID).(*physics.CharacterBody).Layer = 2
		}
		r := NewRun(Route{{2, 0}})
		if err := r.Step(st, 1); err != nil || r.Done() {
			t.Fatal(err, r.Result())
		}
		st.Get(e, world.TransformComponentID).(*world.Transform).Position[0] = 2
		if err := r.Step(st, 2); err != nil || r.Result().Reached != include {
			t.Fatal("swept trigger", include, err, r.Result())
		}
	}
}

func TestParentedPlayer(t *testing.T) {
	st := build(t, player, floor)
	p, _ := st.Lookup(mustRead(t, st).Player)
	id := uuid.NewV4()
	parent, err := st.Spawn(id)
	if err != nil {
		t.Fatal(err)
	}
	v, err := st.Add(parent, world.TransformComponentID)
	if err != nil {
		t.Fatal(err)
	}
	v.(*world.Transform).Scale[0] = 2
	v, err = st.Add(p, world.ParentComponentID)
	if err != nil {
		t.Fatal(err)
	}
	v.(*world.Parent).Entity = id
	st.HierarchyChanged()
	got := run(t, st, Route{{30, Right}})
	tr := st.Get(p, world.TransformComponentID).(*world.Transform)
	if abs(got.X-2) > 1e-4 || abs(tr.Position[0]-1) > 1e-4 {
		t.Fatal("parent scale", tr, got)
	}
}

func TestInvalidTile(t *testing.T) {
	st := build(t, player, floor)
	m := mustRead(t, st)
	e, _ := st.Lookup(m.Solids[0].ID)
	st.Get(e, physics.ColliderComponentID).(*physics.Collider).HalfExtents[0] = 0
	r := NewRun(DefaultRoute)
	if err := r.Step(st, 1); err == nil || !strings.Contains(err.Error(), st.ID(e).String()) || r.Result().Ticks != 0 {
		t.Fatal("invalid tile", err, r.Result())
	}
}

func TestStepAllocs(t *testing.T) {
	st := build(t, player, floor)
	r := NewRun(Route{{1000, 0}})
	tick := uint64(0)
	step := func() {
		tick++
		if err := r.Step(st, tick); err != nil {
			t.Fatal(err)
		}
	}
	for range 10 {
		step()
	}
	if n := testing.AllocsPerRun(100, step); n != 0 {
		t.Fatalf("%g allocations per tick", n)
	}
}

func TestMissingTransform(t *testing.T) {
	for _, body := range []bool{false, true} {
		st := build(t, player, floor)
		m := mustRead(t, st)
		id := m.Solids[0].ID
		if body {
			id = m.Player
		}
		e, _ := st.Lookup(id)
		if err := st.Remove(e, world.TransformComponentID); err != nil {
			t.Fatal(err)
		}
		if err := NewRun(DefaultRoute).Step(st, 1); err == nil || !strings.Contains(err.Error(), id.String()) {
			t.Fatal("missing transform", err)
		}
	}
}

func TestLiveShapeChange(t *testing.T) {
	st := build(t, player, floor, piece{at: mgl32.Vec2{2, 1}, half: mgl32.Vec2{.1, 1}, trigger: true})
	m := mustRead(t, st)
	e, _ := st.Lookup(m.Goals[0].ID)
	r := NewRun(Route{{5, 0}})
	if err := r.Step(st, 1); err != nil || r.Done() {
		t.Fatal(err, r.Result())
	}
	col := st.Get(e, physics.ColliderComponentID).(*physics.Collider)
	col.Shape = physics.ShapeSphere
	col.Radius = 0
	if err := r.Step(st, 2); err == nil || !strings.Contains(err.Error(), st.ID(e).String()) {
		t.Fatal("zero radius", err)
	}
	col.Radius = 2
	if err := r.Step(st, 2); err != nil || !r.Result().Reached || r.Result().GoalTick != 2 {
		t.Fatal("expanded goal", err, r.Result())
	}
	final := r.Result()
	if err := r.Step(st, 3); err != nil || r.Result() != final {
		t.Fatal("route advanced after goal", err, r.Result())
	}
}
