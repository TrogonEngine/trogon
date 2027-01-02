package physics_test

import (
	"math"
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func weightless(b *physics.RigidBody) {
	b.GravityScale, b.AngularDamping, b.CanSleep, b.Mass = 0, 0, false, 2
}

// A force pushes for the step it is applied before, and then is gone.
func TestForceLastsOneStep(t *testing.T) {
	sc := newScene(t)
	e := sc.body(1, vec3{}, ident(), ball(.5), weightless)
	still := sc.body(2, vec3{0, 0, 10}, ident(), ball(.5), weightless)
	for range 60 {
		if err := sc.sp.ApplyForce(id(1), vec3{10, 0, 0}); err != nil {
			t.Fatal(err)
		}
		sc.tick(1)
	}
	// 10 N on 2 kg for a second.
	if v := sc.rigid(e).LinearVelocity; !near(v[0], 5, 1e-3) || v[1] != 0 || v[2] != 0 {
		t.Errorf("velocity %v, want 5 m/s along X", v)
	}
	if x := sc.pos(e)[0]; !near(x, 2.5, .05) {
		t.Errorf("went %v m, want 2.5", x)
	}
	sc.tick(60)
	if v := sc.rigid(e).LinearVelocity; !near(v[0], 5, 1e-3) {
		t.Errorf("without the force, velocity %v", v)
	}
	if v := sc.rigid(still).LinearVelocity; v != (vec3{}) {
		t.Errorf("a body nobody pushed moves at %v", v)
	}
	// Forces add up.
	_ = sc.sp.ApplyForce(id(2), vec3{0, 6, 0})
	_ = sc.sp.ApplyForce(id(2), vec3{0, 6, 0})
	sc.tick(1)
	if v := sc.rigid(still).LinearVelocity; !near(v[1], 12.0/2*dt, 1e-6) {
		t.Errorf("two forces of 6 N gave %v", v)
	}
}

// A torque turns a body by its inertia; a force at a point is that force
// at the centre and the torque of its arm.
func TestTorqueAndForceAt(t *testing.T) {
	sc := newScene(t)
	e := sc.body(1, vec3{}, ident(), ball(.5), weightless)
	if err := sc.sp.ApplyTorque(id(1), vec3{0, 1, 0}); err != nil {
		t.Fatal(err)
	}
	sc.tick(1)
	// A solid ball of 2 kg and 0.5 m: 0.4 * 2 * 0.25 = 0.2 kg·m².
	if w := sc.rigid(e).AngularVelocity; !near(w[1], dt/.2, 1e-5) || w[0] != 0 || w[2] != 0 || sc.rigid(e).LinearVelocity != (vec3{}) {
		t.Errorf("1 N·m turned it at %v, moved it at %v", w, sc.rigid(e).LinearVelocity)
	}

	sc = newScene(t)
	at := sc.body(1, vec3{10, 0, 0}, ident(), box(vec3{.5, .3, .2}), weightless)
	split := sc.body(2, vec3{-10, 0, 0}, ident(), box(vec3{.5, .3, .2}), weightless)
	f, arm := vec3{0, 0, 3}, vec3{0, .5, .25}
	for range 30 {
		_ = sc.sp.ApplyForceAt(id(1), f, vec3{10, 0, 0}.Add(arm))
		_ = sc.sp.ApplyForce(id(2), f)
		_ = sc.sp.ApplyTorque(id(2), arm.Cross(f))
		sc.tick(1)
	}
	a, b := sc.rigid(at), sc.rigid(split)
	if a.LinearVelocity != b.LinearVelocity || a.AngularVelocity != b.AngularVelocity || a.AngularVelocity.Len() == 0 {
		t.Errorf("at a point: %v %v; split: %v %v", a.LinearVelocity, a.AngularVelocity, b.LinearVelocity, b.AngularVelocity)
	}
	if p, q := sc.pos(at), sc.pos(split); p.Sub(vec3{10, 0, 0}) != q.Sub(vec3{-10, 0, 0}) || sc.xf(at).Rotation != sc.xf(split).Rotation {
		t.Errorf("at a point it went to %v, split to %v", p, q)
	}

	// A locked axis does not turn.
	sc = newScene(t)
	locked := sc.body(1, vec3{}, ident(), cube(.5), func(b *physics.RigidBody) {
		weightless(b)
		b.LockRotation = physics.LockY
	})
	for range 10 {
		_ = sc.sp.ApplyTorque(id(1), vec3{0, 5, 0})
		sc.tick(1)
	}
	if w := sc.rigid(locked).AngularVelocity; w != (vec3{}) {
		t.Errorf("turned about a locked axis: %v", w)
	}
}

// A force wakes a body and keeps it awake while it lasts, even if it
// does not move it; one for nobody does nothing; a value that is not
// finite is refused.
func TestForceWakes(t *testing.T) {
	sc := newScene(t)
	sc.floor()
	e := sc.body(1, vec3{0, .5, 0}, ident(), cube(.5), nil)
	sc.tick(90)
	if !sc.rigid(e).Sleeping {
		t.Fatal("did not settle")
	}
	for range 90 {
		_ = sc.sp.ApplyForce(id(1), vec3{0, -50, 0}) // into the floor
		sc.tick(1)
		if sc.rigid(e).Sleeping {
			t.Fatal("pushed and asleep")
		}
	}
	sc.tick(90)
	if !sc.rigid(e).Sleeping {
		t.Fatal("did not settle again")
	}
	// Enough to beat friction: 0.5 * 9.81 N on the kilogram.
	_ = sc.sp.ApplyForceAt(id(1), vec3{20, 0, 0}, sc.pos(e))
	sc.tick(1)
	if r := sc.rigid(e); r.Sleeping || !(r.LinearVelocity[0] > 0) {
		t.Errorf("pushed along the floor: %+v", r)
	}

	nan, inf := float32(math.NaN()), float32(math.Inf(1))
	for _, err := range []error{
		sc.sp.ApplyForce(id(1), vec3{nan, 0, 0}),
		sc.sp.ApplyForceAt(id(1), vec3{1, 0, 0}, vec3{0, inf, 0}),
		sc.sp.ApplyForceAt(id(1), vec3{0, 0, inf}, vec3{}),
		sc.sp.ApplyTorque(id(1), vec3{0, nan, 0}),
	} {
		if core.CodeOf(err) != core.CodeInvalid {
			t.Errorf("accepted: %v", err)
		}
	}
	for _, err := range []error{
		sc.sp.ApplyForce(id(77), vec3{1, 0, 0}),
		sc.sp.ApplyForceAt(id(77), vec3{1, 0, 0}, vec3{}),
		sc.sp.ApplyTorque(id(77), vec3{1, 0, 0}),
	} {
		if err != nil {
			t.Errorf("for nobody: %v", err)
		}
	}
	sc.tick(1)
}

// While the step holds the bodies, forces are dropped: they do not pile
// up into a kick when it lets go. Impulses wait.
func TestLoadingDropsForces(t *testing.T) {
	g := uuid.UUID{8}
	m := meshes(g, quad(5))
	m.Hold(true)
	sc := newScene(t, m)
	c := physics.DefaultCollider()
	c.Shape, c.Mesh = physics.ShapeMesh, g
	sc.solid(1, vec3{0, -5, 0}, ident(), c)
	e := sc.body(2, vec3{0, 1, 0}, ident(), cube(.5), weightless)
	for range 20 {
		_ = sc.sp.ApplyForce(id(2), vec3{100, 0, 0})
		_ = sc.sp.ApplyTorque(id(2), vec3{0, 100, 0})
		sc.tick(1)
	}
	_ = sc.sp.ApplyImpulse(id(2), vec3{0, 0, 1}, sc.pos(e))
	sc.tick(1)
	m.Hold(false)
	sc.tick(1)
	if r := sc.rigid(e); r.LinearVelocity != (vec3{0, 0, .5}) || r.AngularVelocity != (vec3{}) {
		t.Errorf("after loading: %v, %v", r.LinearVelocity, r.AngularVelocity)
	}
}

// push applies to every body of the pile a force and a torque that depend
// on the tick and the body.
func push(sc *scene, n int) {
	k := float32(sc.app.Clock().Tick() % 17)
	for i := range n {
		f := float32(i%7) - 3
		_ = sc.sp.ApplyForce(id(1+i), vec3{f * k, 2 * f, -k})
		if i%3 == 0 {
			_ = sc.sp.ApplyTorque(id(1+i), vec3{.1 * k, f, 0})
		}
		if i%4 == 1 {
			e, _ := sc.s.Lookup(id(1 + i))
			_ = sc.sp.ApplyForceAt(id(1+i), vec3{0, 3, f}, sc.pos(e).Add(vec3{.1, 0, 0}))
		}
	}
}

// Forces change the state hash while they wait, are part of what a
// checkpoint restores, and give the same run whatever the order the
// entities were made in.
func TestForcesReplay(t *testing.T) {
	const n = 20
	sc, step := pile(t, n, inOrder)
	step(30)
	h := sc.w.StateHash()
	_ = sc.sp.ApplyForce(id(3), vec3{0, 4, 1})
	if sc.w.StateHash() == h {
		t.Error("a waiting force does not change the state hash")
	}
	saved, err := sc.w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	tick, hash := sc.app.Clock().Tick(), sc.w.StateHash()
	run := func(sc *scene, step func(int)) []uint64 {
		var out []uint64
		for range 90 {
			push(sc, n)
			step(1)
			out = append(out, sc.w.StateHash())
		}
		return out
	}
	want := run(sc, step)
	for range 2 {
		if err := sc.w.RestoreResources(saved); err != nil {
			t.Fatal(err)
		}
		sc.app.Clock().Restore(tick)
		if got := sc.w.StateHash(); got != hash {
			t.Fatalf("restored hash %x, want %x", got, hash)
		}
		if got := run(sc, step); !slices.Equal(got, want) {
			t.Fatal("the restored branch went another way")
		}
	}

	// Built in another order, pushed the same way.
	transforms := func(sc *scene) []world.Transform {
		var out []world.Transform
		for i := range n {
			e, _ := sc.s.Lookup(id(1 + i))
			out = append(out, *sc.xf(e))
		}
		return out
	}
	a, stepA := pile(t, n, inOrder)
	b, stepB := pile(t, n, func(i int) int { return n + 4 - i })
	ha, hb := run(a, stepA), run(b, stepB)
	if !slices.Equal(ha, hb) || !slices.Equal(transforms(a), transforms(b)) {
		t.Error("the order the entities were made in changed a pushed pile")
	}
}
