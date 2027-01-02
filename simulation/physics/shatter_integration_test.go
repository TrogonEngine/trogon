package physics_test

import (
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/simulation/physics/rigid"
)

func TestShatterRotatingBody(t *testing.T) {
	for _, c := range []physics.Collider{box(vec3{.9, 1, .75}), ball(.9), capsule(.8, 1.2)} {
		sc := newScene(t)
		c.Center = vec3{.4, .1, -.2}
		p, v := vec3{2, 3, 0}, vec3{4, 1, 0}
		q := mgl32.QuatRotate(.9, vec3{0, 1, 0})
		e := sc.body(1, p, q, c, func(b *physics.RigidBody) {
			b.LinearVelocity = v
			b.AngularVelocity = vec3{.4, .7, 1}
			b.Mass = 10
		})
		ids := []uuid.UUID{id(2), id(3), id(4), id(5)}
		seeds := []vec3{{.5, .25, .3}, {-.3, .1, .1}, {.15, -.4, .2}, {-.1, 0, -.5}}
		impacts := []physics.ContactEvent{{Phase: physics.TriggerEnter, Other: id(1), Impulse: 50}}
		if f, err := rigid.Shatter(sc.s, e, impacts, 51, ids, seeds); err != nil || f != nil {
			t.Fatal(f, err)
		}
		if _, err := rigid.Shatter(sc.s, e, impacts, 49, ids, make([]vec3, 4)); err == nil {
			t.Fatal("coincident seeds accepted")
		}
		if _, ok := sc.s.Lookup(id(1)); !ok {
			t.Fatal("failed fracture destroyed source")
		}
		pieces, err := rigid.Shatter(sc.s, e, impacts, 49, ids, seeds)
		if err != nil || len(pieces) != len(ids) {
			t.Fatal(err)
		}
		if _, ok := sc.s.Lookup(id(1)); ok {
			t.Fatal("source survived")
		}
		var mass, volume float32
		var center, momentum vec3
		for i, f := range pieces {
			part, ok := sc.s.Lookup(ids[i])
			if !ok || f.ID != ids[i] || f.Interior == 0 || f.Interior >= len(f.Triangles) {
				t.Fatal("missing piece, exterior or cut", i)
			}
			b := sc.rigid(part)
			mass += b.Mass
			volume += f.Volume
			momentum = momentum.Add(b.LinearVelocity.Mul(b.Mass))
			center = center.Add(sc.pos(part).Mul(b.Mass))
			var computed float32
			for _, t := range f.Triangles {
				computed += t[0].Dot(t[1].Cross(t[2])) / 6
			}
			if !near(computed, f.Volume, .0001) {
				t.Fatalf("bad mesh volume %g %g", computed, f.Volume)
			}
		}
		if !near(mass, 10, .0001) || center.Mul(.1).Sub(p.Add(q.Rotate(c.Center))).Len() > .0001 || momentum.Sub(v.Mul(10)).Len() > .0001 {
			t.Fatal("loss of mass, center or momentum", mass, center, momentum)
		}
		if c.Shape == physics.ShapeBox && !near(volume, 5.4, .0001) {
			t.Fatal("bad volume", volume)
		}
		sc.tick(1)
		if refused := sc.sp.Refused(); len(refused) > 0 {
			t.Fatal(refused)
		}
	}
}
