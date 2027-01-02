package physics_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func BenchmarkColliderTick(b *testing.B) {
	for _, tc := range []struct {
		name   string
		stride int
	}{{"static", 0}, {"move128", 32}, {"moveAll", 1}, {"reverseX", 1}} {
		b.Run(tc.name, func(b *testing.B) {
			sc := newScene(b)
			var moving []world.Entity
			shapes := [...]physics.Collider{cube(.3), ball(.3), capsule(.3, .5)}
			for i := range 4096 {
				e := sc.solid(i+1, vec3{float32(i%64) * 2, 1, float32(i/64) * 2}, ident(), shapes[i%3])
				if tc.stride != 0 && i%tc.stride == 0 {
					moving = append(moving, e)
				}
			}
			sc.tick(3)
			axis, extent := 1, float32(3)
			if tc.name == "reverseX" {
				// Force the median partitions to change on every tick.
				axis, extent = 0, 126
			}
			b.ReportAllocs()
			for b.Loop() {
				for _, e := range moving {
					x := sc.xf(e)
					x.Position[axis] = extent - x.Position[axis]
				}
				sc.tick(1)
			}
		})
	}
}

func TestStaticSlotInvalidation(t *testing.T) {
	sc := newScene(t)
	a := sc.solid(1, vec3{}, ident(), cube(.4))
	b := sc.solid(2, vec3{2, 0, 0}, ident(), ball(.4))
	sc.solid(3, vec3{4, 0, 0}, ident(), capsule(.4, .5))
	check := func(x float32, n int) {
		t.Helper()
		h, ok := sc.sp.RayCast(vec3{x, 5, 0}, vec3{0, -1, 0}, 8, 1)
		if ok != (n != 0) || ok && h.Entity != id(n) {
			t.Fatalf("ray x=%v: %v %v, want %d", x, h.Entity, ok, n)
		}
	}
	sc.tick(3)
	check(0, 1)
	sc.s.Get(a, physics.ColliderComponentID).(*physics.Collider).Trigger = true
	sc.tick(2)
	check(2, 2)
	check(4, 3)
	sc.s.Get(a, physics.ColliderComponentID).(*physics.Collider).Trigger = false
	sc.xf(b).Position[0] = 6
	sc.tick(2)
	check(0, 1)
	check(2, 0)
	check(4, 3)
	check(6, 2)
	sc.s.Get(b, physics.ColliderComponentID).(*physics.Collider).Layer = 2
	sc.tick(2)
	check(6, 0)
	add[physics.RigidBody](sc, a, physics.RigidBodyComponentID)
	sc.tick(30)
	if !(sc.pos(a)[1] < -.5) {
		t.Fatal("new rigid body stayed in a previously static slot")
	}
}

func TestStaticColliderRowReplacement(t *testing.T) {
	sc := newScene(t)
	var es []world.Entity
	for i := range 300 {
		es = append(es, sc.solid(i+1, vec3{float32(i * 2), 0, 0}, ident(), cube(.4)))
	}
	check := func(x float32, n int) {
		t.Helper()
		h, ok := sc.sp.RayCast(vec3{x, 2, 0}, vec3{0, -1, 0}, 4, 1)
		if ok != (n != 0) || ok && h.Entity != id(n) {
			t.Fatalf("x=%v got %v, hit=%v want %d", x, h.Entity, ok, n)
		}
	}
	sc.tick(3)
	// Replace a row without changing the total count. Ark may move the
	// last entity to the gap, then reuse the old handle's slot.
	if err := sc.s.Destroy(es[10]); err != nil {
		t.Fatal(err)
	}
	sc.solid(501, vec3{20, 0, 0}, ident(), ball(.4))
	sc.tick(2)
	check(20, 501)
	check(598, 300)
	if err := sc.s.Remove(es[20], physics.ColliderComponentID); err != nil {
		t.Fatal(err)
	}
	sc.tick(2)
	check(40, 0)
	*add[physics.Collider](sc, es[20], physics.ColliderComponentID) = capsule(.25, .5)
	sc.tick(2)
	check(40, 21)
	check(20, 501)
	check(598, 300)
}

func TestEmptyColliderScanAfterRestore(t *testing.T) {
	sc := newScene(t)
	sc.solid(1, vec3{}, ident(), cube(.5))
	sc.tick(3)
	saved, err := sc.w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	if err := sc.w.RestoreResources(saved); err != nil {
		t.Fatal(err)
	}
	cast := func() bool {
		_, ok := sc.sp.RayCast(vec3{0, 3, 0}, vec3{0, -1, 0}, 6, 1)
		return ok
	}
	if !cast() {
		t.Fatal("checkpoint lost its collider")
	}
	e, _ := sc.s.Lookup(id(1))
	if err := sc.s.Destroy(e); err != nil {
		t.Fatal(err)
	}
	sc.tick(1)
	if cast() {
		t.Fatal("stale checkpoint collider survived an empty scan")
	}
}
