package physics_test

import (
	"math"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

type vec3 = mgl32.Vec3

func near(a, b vec3) bool { return a.Sub(b).Len() < 1e-5 }

func TestAttach(t *testing.T) {
	self := world.GlobalTransform{Position: vec3{1, 2, 3}, Rotation: mgl32.QuatRotate(.7, vec3{0, 1, 0}), Scale: vec3{2, 1, 1}}
	other := world.GlobalTransform{Position: vec3{-4, 0, 1}, Rotation: mgl32.QuatRotate(1.2, vec3{1, 0, 0}), Scale: vec3{1, 3, .5}}
	place := func(g world.GlobalTransform, p vec3) vec3 {
		return g.Position.Add(g.Rotation.Rotate(vec3{p[0] * g.Scale[0], p[1] * g.Scale[1], p[2] * g.Scale[2]}))
	}
	for kind := physics.JointFixed; kind <= physics.JointSlider; kind++ {
		for _, to := range []world.GlobalTransform{other, world.IdentityGlobal()} {
			j := physics.DefaultJoint()
			j.Kind, j.Anchor = kind, vec3{.5, -1, 2}
			if err := j.Attach(self, to); err != nil {
				t.Fatal(err)
			}
			if a, b := place(self, j.Anchor), place(to, j.OtherAnchor); !near(a, b) {
				t.Errorf("kind %d: anchors at %v and %v", kind, a, b)
			}
			if q := to.Rotation.Mul(j.Rest); math.Abs(float64(q.Dot(self.Rotation))) < .99999 {
				t.Errorf("kind %d: rest %v", kind, j.Rest)
			}
		}
	}
	rod := physics.DefaultJoint()
	rod.Kind, rod.Anchor, rod.OtherAnchor = physics.JointDistance, vec3{1, 0, 0}, vec3{0, 1, 0}
	if err := rod.Attach(self, other); err != nil {
		t.Fatal(err)
	}
	want := place(self, vec3{1, 0, 0}).Sub(place(other, vec3{0, 1, 0})).Len()
	if rod.OtherAnchor != (vec3{0, 1, 0}) || rod.Min != rod.Max || rod.Length != rod.Min || math.Abs(float64(rod.Length-want)) > 1e-5 {
		t.Errorf("rod %+v, want %v m", rod, want)
	}
	other.Scale[1] = 0
	was := rod
	if err := rod.Attach(self, other); core.CodeOf(err) != core.CodeInvalid || rod != was {
		t.Errorf("attached to something flat: %v", err)
	}
}

// Scenes see the other end as a reference to an entity, so links, prefab
// instances and deletions follow it.
func TestJointRefersToItsOtherEnd(t *testing.T) {
	types := world.NewTypes()
	if err := types.Add(world.Define[physics.Joint](physics.DefaultJoint())); err != nil {
		t.Fatal(err)
	}
	other := uuid.UUID{7}
	j := physics.Joint{Other: other}
	s := j.Schema()
	var c world.SceneComponent
	c.Name = s.Name
	for _, f := range s.Fields {
		if v, ok := j.GetField(f.ID); ok && f.Class == core.Authored {
			c.Fields = append(c.Fields, world.SceneField{ID: f.ID, Value: v})
		}
	}
	sc := &world.Scene{Entities: []world.SceneEntity{{ID: uuid.UUID{1}, Components: []world.SceneComponent{c}}}}
	if got := world.EntityTargets(sc, types); len(got) != 1 || got[0] != other {
		t.Errorf("the scene refers to %v, want %v", got, other)
	}
}
