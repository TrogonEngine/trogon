package map2d

import (
	"reflect"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func TestProjectionIsolation(t *testing.T) {
	st := build(t, player, floor)
	before, err := Read(st)
	if err != nil {
		t.Fatal(err)
	}
	e, err := st.Spawn(uuid.NewV4())
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.Add(e, ProjectionComponentID)
	if err != nil {
		t.Fatal(err)
	}
	st.Get(e, ProjectionComponentID).(*Projection).Space = true
	tr, err := st.Add(e, world.TransformComponentID)
	if err != nil {
		t.Fatal(err)
	}
	*tr.(*world.Transform) = world.IdentityTransform()
	c, err := st.Add(e, physics.ColliderComponentID)
	if err != nil {
		t.Fatal(err)
	}
	*c.(*physics.Collider) = physics.DefaultCollider()
	if after, err := Read(st); err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("3D-only obstacle changed XY map: %+v %v", after, err)
	}
	st.Get(e, ProjectionComponentID).(*Projection).Space = false
	st.Touch()
	if after, err := Read(st); err != nil || len(after.Solids) != len(before.Solids)+1 {
		t.Fatalf("missing top-down obstacle: %+v %v", after, err)
	}
	// The top-down obstacle overlaps the player but must never block gravity Play.
	route := Route{{60, Right}}
	if got, want := run(t, st, route), run(t, build(t, player, floor), route); got != want {
		t.Fatalf("side-view route changed: %+v, want %+v", got, want)
	}
	// An invalid dynamic character must be skipped before body validation.
	st.Get(e, ProjectionComponentID).(*Projection).Space = true
	if _, err := st.Add(e, physics.CharacterBodyComponentID); err != nil {
		t.Fatal(err)
	}
	b, err := st.Add(e, BodyComponentID)
	if err != nil {
		t.Fatal(err)
	}
	b.(*Body).Dynamic = true
	if after, err := Read(st); err != nil || after.Player != before.Player || len(after.Bodies) != 0 {
		t.Fatalf("3D-only character affected XY validation: %+v %v", after, err)
	}
}
