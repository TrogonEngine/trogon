package physics_test

import (
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	plugin "github.com/trogonengine/trogon/simulation/physics"
)

func TestCompoundSceneReload(t *testing.T) {
	src := newScene(t)
	saved, half, err := gate(t).Authored()
	if err != nil {
		t.Fatal(err)
	}
	e := src.solid(1, vec3{}, ident(), box(half))
	*add[plugin.CompoundShape](src, e, plugin.CompoundShapeComponentID) = saved
	data, err := world.MarshalScene(world.Capture(src.s, core.ScenePersist), src.s.Types())
	if err != nil {
		t.Fatal(err)
	}
	for _, binary := range []bool{true, false} {
		dst := newScene(t)
		if binary {
			err = world.LoadWorld(dst.s, world.AppendWorld(nil, src.s, core.SavePersist), core.SavePersist)
		} else {
			scene, parseErr := world.ParseScene(data, dst.s.Types(), world.SceneMigrations())
			if parseErr != nil {
				t.Fatal(parseErr)
			}
			_, err = world.Instantiate(dst.s, scene, core.ScenePersist)
		}
		if err != nil {
			t.Fatal(err)
		}
		dst.tick(1)
		for _, x := range []float32{0, 1} {
			from := vec3{x, 0, 2}
			dir := vec3{0, 0, -1}
			h, hit := dst.sp.CapsuleCast(from, vec3{x, .5, 2}, .1, dir, 4, 1)
			b, boxHit := dst.sp.BoxCast(from, ident(), vec3{.1, .1, .1}, dir, 4, 1)
			if hit != (x == 1) || boxHit != hit || hit && (!near(h.Distance, 1.645, .001) || !near(b.Distance, 1.645, .001) || h.Normal[2] < .999) {
				t.Fatal(x, h, b)
			}
		}
	}
	saved.Points = saved.Positions
	if _, err := saved.Parts(); err == nil {
		t.Fatal("accepted short point list")
	}
}

func TestCompoundCharacterAndCCD(t *testing.T) {
	for _, x := range []float32{0, 1} {
		sc := newScene(t)
		sc.solid(1, vec3{}, ident(), sc.compound(1, gate(t)))
		player := sc.character(2, vec3{x, -.9, 2})
		sc.char(player).Velocity = vec3{0, 0, -5}
		sc.tick(48)
		if (sc.pos(player)[2] > 0) != (x == 1) {
			t.Fatal(sc.pos(player))
		}
		for _, col := range []physics.Collider{capsule(.1, .5), cube(.1)} {
			sc := newScene(t)
			sc.solid(1, vec3{}, ident(), sc.compound(1, gate(t)))
			e := sc.body(2, vec3{x, 0, 2}, ident(), col, func(b *physics.RigidBody) { b.LinearVelocity[2] = -240 })
			sc.tick(1)
			if z := sc.pos(e)[2]; x == 1 && !near(z, .355, .002) || x == 0 && z > -1 {
				t.Fatal(x, z)
			}
		}
	}
}

func TestCompoundCapsuleRamp(t *testing.T) {
	ramp, err := plugin.NewConvexHull([]vec3{
		{-2, -1, -1}, {2, -1, -1}, {2, 1, -1},
		{-2, -1, 1}, {2, -1, 1}, {2, 1, 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	sc := newScene(t)
	sc.solid(1, vec3{}, ident(), sc.compound(1, plugin.Compound{{Hull: ramp}}))
	sc.tick(1)
	// The sloping face is y = x/2. Only the lower cap touches the ramp.
	n := vec3{-1, 2, 0}.Normalize()
	hit, ok := sc.sp.CapsuleCast(vec3{0, 2, 0}, vec3{0, 3, 0}, .2, vec3{0, -1, 0}, 4, 1)
	if !ok || hit.Normal.Dot(n) < .99999 || !near(hit.Distance, 2-.205/n[1], 1e-4) || !near(hit.Point.Dot(n), 0, 1e-4) {
		t.Fatal(hit, ok)
	}
	for _, gap := range []float32{-.001, .001} {
		y := (.2 + gap) / n[1]
		ids := sc.sp.OverlapCapsule(vec3{0, y, 0}, vec3{0, y + .4, 0}, .2, physics.Filter{Mask: 1}, nil)
		if (len(ids) == 1) != (gap < 0) {
			t.Fatal(gap, ids)
		}
	}
}

func TestCompoundTerrainAndMesh(t *testing.T) {
	for _, mesh := range []bool{false, true} {
		guid := uuid.UUID{9}
		sc := newScene(t, meshes(guid, quad(5)))
		if mesh {
			c := physics.DefaultCollider()
			c.Shape, c.Mesh = physics.ShapeMesh, guid
			sc.solid(1, vec3{}, ident(), c)
		} else {
			sc.terrain(1, flat)
		}
		parts := plugin.Compound{{Hull: solidHull(t, vec3{.4, .2, .4}), Position: vec3{0, .6, 0}}}
		e := sc.body(2, vec3{0, 2, 0}, ident(), sc.compound(2, parts), func(b *physics.RigidBody) { b.LinearVelocity[1] = -240; b.LockRotation = 7 })
		sc.tick(1)
		if y := sc.pos(e)[1]; !near(y, -.395, .01) {
			t.Fatal("sweep", mesh, y)
		}
		sc.tick(90)
		if y := sc.pos(e)[1]; !near(y, -.4, .02) {
			t.Fatal("rest", mesh, y)
		}
	}
}

func TestCompoundRotationalCCD(t *testing.T) {
	for _, pivot := range []float32{0, 3, -2} {
		checkRotationalCCD(t, pivot)
	}
}

func checkRotationalCCD(t *testing.T, pivot float32) {
	t.Helper()
	sc := newScene(t)
	_ = sc.sp.SetGravity(vec3{})
	// The tip crosses the obstacle in the middle of the arc. Neither the
	// initial nor final position of the tip overlaps it.
	tip := solidHull(t, vec3{.05, .05, .05})
	// Moving the entity origin must not alter the arc of either tip.
	parts := plugin.Compound{{Hull: tip, Position: vec3{pivot + 2, 0, 0}}, {Hull: tip, Position: vec3{pivot - 2, 0, 0}}}
	sc.solid(1, vec3{1.65, 1.13, 0}, ident(), cube(.09))
	rod := sc.body(2, vec3{-pivot, 0, 0}, ident(), sc.compound(2, parts), func(b *physics.RigidBody) { b.AngularVelocity[2] = 90 })
	sc.tick(1)
	p := sc.pos(rod).Add(sc.xf(rod).Rotation.Rotate(parts[0].Position))
	if p[1] < .9 || p[1] > 1.1 || p[0] < 1.65 {
		t.Fatalf("pivot %v: tip swept through obstacle at %v", pivot, p)
	}
}

func TestCompoundRelativeCCD(t *testing.T) {
	sc := newScene(t)
	_ = sc.sp.SetGravity(vec3{})
	parts := plugin.Compound{{Hull: solidHull(t, vec3{.02, .5, .5})}}
	a := sc.body(1, vec3{-1, 0, 0}, ident(), sc.compound(1, parts), func(b *physics.RigidBody) { b.LinearVelocity[0] = 180 })
	b := sc.body(2, vec3{1, 0, 0}, ident(), capsule(.1, .3), func(b *physics.RigidBody) { b.LinearVelocity[0] = -180 })
	sc.tick(1)
	if !near(sc.pos(b)[0]-sc.pos(a)[0], .125, .001) {
		t.Fatal(sc.pos(a), sc.pos(b))
	}
}
