package physics_test

import (
	"math"
	"slices"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	physicsplugin "github.com/trogonengine/trogon/simulation/physics"
)

func solidHull(t testing.TB, h vec3) *physicsplugin.ConvexHull {
	t.Helper()
	points := make([]vec3, 8)
	for i := range points {
		for axis := range 3 {
			points[i][axis] = h[axis]
			if i>>axis&1 == 0 {
				points[i][axis] *= -1
			}
		}
	}
	hull, err := physicsplugin.NewConvexHull(points)
	if err != nil {
		t.Fatal(err)
	}
	return hull
}

func (sc *scene) compound(n int, parts physicsplugin.Compound) physics.Collider {
	sc.t.Helper()
	half, err := physicsplugin.SetCompound(sc.sp, id(n), parts)
	if err != nil {
		sc.t.Fatal(err)
	}
	return box(half)
}

func gate(t testing.TB) physicsplugin.Compound {
	post := solidHull(t, vec3{.25, 1, .25})
	return physicsplugin.Compound{
		{Hull: post, Position: vec3{-1, 0, 0}},
		{Hull: post, Position: vec3{1, 0, 0}},
	}
}

func TestCompoundGate(t *testing.T) {
	for _, motion := range []uint8{physics.MotionStatic, physics.MotionKinematic} {
		sc := newScene(t)
		_ = sc.sp.SetGravity(vec3{})
		parts := gate(t)
		c := sc.compound(1, parts)
		if c.HalfExtents != (vec3{1.25, 1, .25}) {
			t.Fatal(c.HalfExtents)
		}
		c.Motion = motion
		sc.solid(1, vec3{}, ident(), c)
		// The space owns a copy of the placements.
		clear(parts)
		launch := func(b *physics.RigidBody) {
			b.LinearVelocity[2], b.Restitution = -2, 1
		}
		through := sc.body(2, vec3{0, 0, 1}, ident(), cube(.15), launch)
		bounce := sc.body(3, vec3{1, 0, 1}, ident(), cube(.15), launch)
		entered, exited := false, false
		for range 60 {
			sc.tick(1)
			for _, hit := range sc.sp.Contacts() {
				if hit.Body != id(3) || hit.Other != id(1) {
					t.Fatalf("motion %d, false contact in gap %+v", motion, hit)
				}
				switch hit.Phase {
				case physics.TriggerEnter:
					entered = true
					if hit.Normal[2] < .99 || !near(hit.Point[2], .25, .03) || hit.Impulse <= 0 {
						t.Fatal(hit)
					}
				case physics.TriggerExit:
					exited = true
				}
			}
		}
		if !entered || !exited || !near(sc.pos(through)[2], -1, .001) || sc.rigid(bounce).LinearVelocity[2] < 1.8 {
			t.Fatalf("motion %d, enter/exit %v/%v, through %v, bounce %+v", motion, entered, exited, sc.pos(through), sc.rigid(bounce))
		}
	}
}

func TestCompoundMovingImpact(t *testing.T) {
	run := func(reverse bool) []uint64 {
		sc := newScene(t)
		_ = sc.sp.SetGravity(vec3{})
		// Opposite velocities, equal mass. The offset hit on the large
		// hull transfers linear momentum and spins it about Z.
		left := func() world.Entity {
			c := sc.compound(1, physicsplugin.Compound{{Hull: solidHull(t, vec3{.2, .2, .2})}})
			return sc.body(1, vec3{-1.5, .4, 0}, ident(), c, func(b *physics.RigidBody) {
				b.LinearVelocity[0], b.Friction = 1.5, 0
			})
		}
		right := func() world.Entity {
			c := sc.compound(2, physicsplugin.Compound{{Hull: solidHull(t, vec3{.5, .5, .5})}})
			return sc.body(2, vec3{}, ident(), c, func(b *physics.RigidBody) {
				b.LinearVelocity[0], b.Friction = -1.5, 0
			})
		}
		var a, b world.Entity
		if reverse {
			b, a = right(), left()
		} else {
			a, b = left(), right()
		}
		var hashes []uint64
		impulse := float32(0)
		for range 36 {
			sc.tick(1)
			hashes = append(hashes, sc.w.StateHash())
			for _, c := range sc.sp.Contacts() {
				impulse += c.Impulse
			}
		}
		l, r := sc.rigid(a), sc.rigid(b)
		if impulse < .5 || l.LinearVelocity.Add(r.LinearVelocity).Len() > 1e-4 || r.AngularVelocity[2] > -.5 || r.LinearVelocity[0] < -1 {
			t.Fatalf("impulse %v, left %+v, right %+v", impulse, l, r)
		}
		return hashes
	}
	if !slices.Equal(run(false), run(true)) {
		t.Fatal("registration or spawn order changed simulation")
	}
}

func TestCompoundRotatedSlope(t *testing.T) {
	sc := newScene(t)
	ramp, err := physicsplugin.NewConvexHull([]vec3{
		{-2, -1, -1}, {2, -1, -1}, {2, 1, -1},
		{-2, -1, 1}, {2, -1, 1}, {2, 1, 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	// y = x/2 locally. Two eighth turns put downhill along world +Z.
	q := mgl32.QuatRotate(math.Pi/4, vec3{0, 1, 0})
	c := sc.compound(1, physicsplugin.Compound{{Hull: ramp, Rotation: q}})
	c.Center = vec3{0, 1, 0}
	sc.solid(1, vec3{30, -1, 10}, q, c)
	slider := sc.body(2, vec3{30, .5, 10}, ident(), cube(.2), func(b *physics.RigidBody) {
		b.Friction, b.LockRotation = 0, physics.LockX|physics.LockY|physics.LockZ
	})
	slope := false
	for range 36 {
		sc.tick(1)
		for _, hit := range sc.sp.Contacts() {
			if hit.Impulse > 0 {
				slope = true
				if hit.Normal.Dot(vec3{0, 2, 1}.Normalize()) < .999 {
					t.Fatal(hit)
				}
			}
		}
	}
	if p := sc.pos(slider); !slope || p[2] < 10.3 || !near(p[1], .3-.5*(p[2]-10), .03) {
		t.Fatalf("slope %v, position %v", slope, p)
	}
}

func TestCompoundFrictionAndReplacement(t *testing.T) {
	sc := newScene(t)
	platform := physicsplugin.Compound{{Hull: solidHull(t, vec3{2, .25, 1})}}
	sc.solid(1, vec3{0, -.25, 0}, ident(), sc.compound(1, platform))
	c := sc.compound(2, physicsplugin.Compound{{Hull: solidHull(t, vec3{.25, .25, .25})}})
	slider := sc.body(2, vec3{-.5, .22, 0}, ident(), c, func(b *physics.RigidBody) {
		b.LinearVelocity[0], b.Friction = 2, .6
	})
	sc.tick(120)
	if p := sc.pos(slider); !near(p[1], .25, .01) || p[0] <= -.45 || p[0] > .25 || !sc.rigid(slider).Sleeping {
		t.Fatalf("did not separate and come to rest %v %+v", p, sc.rigid(slider))
	}
	hash := sc.w.StateHash()
	sc.compound(1, platform)
	if hash != sc.w.StateHash() {
		t.Fatal("identical registration invalidated sleeping contacts")
	}
	// Keep the enclosing box unchanged while removing its middle.
	side := solidHull(t, vec3{.5, .25, 1})
	sc.compound(1, physicsplugin.Compound{{Hull: side, Position: vec3{-1.5}}, {Hull: side, Position: vec3{1.5}}})
	if hash == sc.w.StateHash() {
		t.Fatal("new geometry missing from state hash")
	}
	sc.tick(1)
	if events := sc.sp.Contacts(); len(events) != 1 || events[0].Phase != physics.TriggerExit {
		t.Fatal(events)
	}
	sc.tick(20)
	if p := sc.pos(slider); p[1] >= 0 || sc.rigid(slider).Sleeping {
		t.Fatalf("resting on removed geometry %v", p)
	}
}

func TestCompoundLifecycle(t *testing.T) {
	sc := newScene(t)
	parts := gate(t)
	c := sc.compound(1, parts)
	e := sc.solid(1, vec3{}, ident(), c)
	sc.tick(1)
	probe := physicsplugin.Compound{{Hull: solidHull(t, vec3{.1, .1, .1})}}
	check := func(x float32, want bool) {
		t.Helper()
		got, err := probe.Overlap(sc.sp, vec3{x, 0, 0}, ident(), physics.Filter{Mask: 1}, nil)
		if err != nil || want && !slices.Equal(got, []uuid.UUID{id(1)}) || !want && len(got) != 0 {
			t.Fatalf("at x=%v, hits %v err %v, want hit %v", x, got, err, want)
		}
	}
	if _, err := physicsplugin.SetCompound(nil, id(1), parts); err == nil {
		t.Fatal("accepted empty space")
	}
	if _, err := physicsplugin.SetCompound(sc.sp, uuid.UUID{}, parts); err == nil {
		t.Fatal("accepted zero entity ID")
	}
	hash := sc.w.StateHash()
	for _, bad := range []physicsplugin.Compound{nil, {{}}, {{Hull: parts[0].Hull, Position: vec3{float32(math.Inf(1))}}}} {
		if _, err := physicsplugin.SetCompound(sc.sp, id(1), bad); err == nil || sc.w.StateHash() != hash {
			t.Fatal("invalid replacement changed world")
		}
	}
	check(0, false)
	check(1, true)
	col := sc.s.Get(e, physics.ColliderComponentID).(*physics.Collider)
	col.HalfExtents[0] = .5
	sc.tick(1)
	check(0, true) // proxy too small, fall back to the ordinary box
	check(1, false)
	*sc.s.Get(e, physics.ColliderComponentID).(*physics.Collider) = c
	sc.tick(1)
	check(0, false)
	if !physicsplugin.RemoveCompound(sc.sp, id(1)) || physicsplugin.RemoveCompound(sc.sp, id(1)) {
		t.Fatal("unexpected removal result")
	}
	sc.tick(1)
	check(0, true)
	sc.compound(1, parts)
	sc.tick(1)
	check(0, false)
	if err := sc.s.Remove(e, physics.ColliderComponentID); err != nil {
		t.Fatal(err)
	}
	sc.tick(1)
	check(1, false)
	if physicsplugin.RemoveCompound(sc.sp, id(1)) {
		t.Fatal("binding survived collider removal")
	}
	*add[physics.Collider](sc, e, physics.ColliderComponentID) = c
	sc.compound(1, parts)
	sc.tick(1)
	if err := sc.s.Destroy(e); err != nil {
		t.Fatal(err)
	}
	sc.tick(1)
	if physicsplugin.RemoveCompound(sc.sp, id(1)) {
		t.Fatal("binding survived entity removal")
	}
	sc.solid(1, vec3{}, ident(), c)
	sc.tick(1)
	check(0, true)
}

func TestCompoundRestore(t *testing.T) {
	sc := newScene(t)
	sc.solid(1, vec3{}, ident(), sc.compound(1, gate(t)))
	_ = sc.sp.SetGravity(vec3{})
	sc.body(2, vec3{1, 0, 1}, ident(), cube(.15), func(b *physics.RigidBody) {
		b.LinearVelocity[2], b.Restitution = -2, .5
	})
	sc.tick(5)
	saved, err := sc.w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	tick, hash := sc.app.Clock().Tick(), sc.w.StateHash()
	run := func() []uint64 {
		var hashes []uint64
		for range 30 {
			sc.tick(1)
			hashes = append(hashes, sc.w.StateHash())
		}
		return hashes
	}
	want := run()
	for range 2 {
		sc.compound(1, physicsplugin.Compound{{Hull: solidHull(t, vec3{.1, .1, .1})}})
		sc.tick(1)
		physicsplugin.RemoveCompound(sc.sp, id(1))
		if err := sc.w.RestoreResources(saved); err != nil {
			t.Fatal(err)
		}
		sc.app.Clock().Restore(tick)
		if sc.w.StateHash() != hash || !slices.Equal(run(), want) {
			t.Fatal("restored simulation diverged")
		}
	}
}

func TestCompoundSpaceQueriesAndTriggers(t *testing.T) {
	sc := newScene(t)
	_ = sc.sp.SetGravity(vec3{})
	sc.body(1, vec3{}, ident(), sc.compound(1, gate(t)), nil)
	trigger := cube(.1)
	trigger.Trigger = true
	e := sc.solid(2, vec3{}, ident(), trigger)
	sc.tick(1)
	if events := sc.sp.Events(); len(events) != 0 {
		t.Fatal("trigger inside opening", events)
	}
	f := physics.Filter{Mask: 1}
	dir := vec3{0, 0, -1}
	for _, x := range []float32{0, 1} {
		origin := vec3{x, 0, 2}
		first, ok := sc.sp.RayCast(origin, dir, 4, 1)
		all := sc.sp.RayCastAll(origin, dir, 4, f, nil)
		if x == 0 && (ok || len(all) > 0) || x == 1 && (!ok || first.Entity != id(1) || first.Distance != 1.75 || first.Normal != (vec3{0, 0, 1}) || len(all) != 1 || first != all[0]) {
			t.Fatalf("ray x=%v first %v all %v", x, first, all)
		}
		at := vec3{x, 0, 0}
		for _, got := range [][]uuid.UUID{
			sc.sp.OverlapSphere(at, .1, f, nil),
			sc.sp.OverlapCapsule(at, vec3{x, .5, 0}, .1, f, nil),
			sc.sp.OverlapBox(at, ident(), vec3{.1, .1, .1}, f, nil),
		} {
			if x == 0 && len(got) > 0 || x == 1 && !slices.Equal(got, []uuid.UUID{id(1)}) {
				t.Fatalf("overlap x=%v hits %v", x, got)
			}
		}
	}
	if hit, ok := sc.sp.RayCast(vec3{1, 0, 0}, dir, 1, 1); !ok || hit.Distance != 0 || hit.Normal != (vec3{0, 0, 1}) {
		t.Fatal("ray starting in part", hit)
	}
	sc.xf(e).Position[0] = 1
	sc.tick(1)
	if events := sc.sp.Events(); len(events) != 1 || events[0].Phase != physics.TriggerEnter || events[0].Other != id(1) {
		t.Fatal("trigger touching post", events)
	}
}
