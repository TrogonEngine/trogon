package studio

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func simTestStore(t testing.TB) *store.Store {
	t.Helper()
	types := worldtest.NewTypes()
	for _, ct := range []world.ComponentType{
		world.Define[physics.Collider](physics.DefaultCollider()),
		world.Define[physics.RigidBody](physics.DefaultRigidBody()),
		world.Define[physics.CharacterBody](physics.DefaultCharacterBody()),
		world.Define[physics.Joint](physics.DefaultJoint()),
	} {
		if err := types.Add(ct); err != nil {
			t.Fatal(err)
		}
	}
	return store.NewStore(types)
}

func simTestObject(t testing.TB, st *store.Store, id int, parts ...core.ComponentID) world.Entity {
	t.Helper()
	e, err := st.Spawn(worldtest.ID(id))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Add(e, world.TransformComponentID); err != nil {
		t.Fatal(err)
	}
	for _, c := range parts {
		if _, err := st.Add(e, c); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func TestSimPushLiveEdits(t *testing.T) {
	play, sim := simTestStore(t), simTestStore(t)
	root := simTestObject(t, play, 1)
	child := simTestObject(t, play, 2, world.ParentComponentID, physics.ColliderComponentID, physics.RigidBodyComponentID)
	s := sim3D{st: sim, player: play.ID(child)}
	push := func() world.Entity {
		t.Helper()
		if err := s.push(play); err != nil {
			t.Fatal(err)
		}
		sim.Propagate()
		e, ok := sim.Lookup(s.player)
		if !ok {
			t.Fatal("player missing in simulation")
		}
		return e
	}
	push()
	before := sim.Changes()
	push()
	if sim.Changes() != before {
		t.Fatal("unchanged inputs touched the simulation")
	}
	// No Touch. A script can still have changed any of these values.
	play.Get(root, world.TransformComponentID).(*world.Transform).Position[0] = 10
	play.Get(child, world.TransformComponentID).(*world.Transform).Position[0] = 3
	play.Get(child, world.ParentComponentID).(*world.Parent).Entity = play.ID(root)
	play.Get(child, physics.ColliderComponentID).(*physics.Collider).Radius = 4
	play.Get(child, physics.RigidBodyComponentID).(*physics.RigidBody).Mass = 5
	to := push()
	if sim.Get(to, world.GlobalTransformComponentID).(*world.GlobalTransform).Position[0] != 13 ||
		sim.Get(to, physics.ColliderComponentID).(*physics.Collider).Radius != 4 ||
		sim.Get(to, physics.RigidBodyComponentID).(*physics.RigidBody).Mass != 5 {
		t.Fatal("field edits were lost")
	}
	if err := s.pushDriven(play); err != nil {
		t.Fatal(err)
	}
	sim.Get(to, physics.RigidBodyComponentID).(*physics.RigidBody).Mass = 7
	s.pull(play)
	if play.Get(child, physics.RigidBodyComponentID).(*physics.RigidBody).Mass != 7 {
		t.Fatal("moving body was lost across a quiet tick")
	}
	// The simulation alone can change structure. Replace the target and
	// reuse its ID, then change only the source's component membership.
	if err := sim.Destroy(to); err != nil {
		t.Fatal(err)
	}
	replacement := simTestObject(t, sim, 2)
	if push() != replacement || !sim.Has(replacement, physics.ColliderComponentID) {
		t.Fatal("simulation handle was stale")
	}
	if err := play.Remove(child, physics.ColliderComponentID); err != nil {
		t.Fatal(err)
	}
	if _, err := play.Add(child, physics.JointComponentID); err != nil {
		t.Fatal(err)
	}
	to = push()
	if sim.Has(to, physics.ColliderComponentID) || !sim.Has(to, physics.JointComponentID) {
		t.Fatal("added or removed component was lost")
	}
	if err := sim.Remove(to, physics.JointComponentID); err != nil {
		t.Fatal(err)
	}
	s.pull(play)
	push()
	if play.Has(child, physics.JointComponentID) || sim.Has(to, physics.JointComponentID) {
		t.Fatal("broken joint came back")
	}
}

func TestSimPushReplacementWorld(t *testing.T) {
	a, b, sim := simTestStore(t), simTestStore(t), simTestStore(t)
	first := simTestObject(t, a, 1, physics.CharacterBodyComponentID)
	second := simTestObject(t, b, 2, physics.RigidBodyComponentID)
	s := sim3D{st: sim}
	for _, play := range []*store.Store{a, b} {
		if err := s.push(play); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := sim.Lookup(a.ID(first)); ok {
		t.Fatal("old object survived a world switch with identical change counters")
	}
	if e, ok := sim.Lookup(b.ID(second)); !ok || !sim.Has(e, physics.RigidBodyComponentID) {
		t.Fatal("new object missing")
	}
}

func BenchmarkSimPush(b *testing.B) {
	play := simTestStore(b)
	s := sim3D{st: simTestStore(b)}
	player := simTestObject(b, play, 0, physics.CharacterBodyComponentID)
	for i := 1; i < 1024; i++ {
		if i%4 == 0 {
			simTestObject(b, play, i, physics.ColliderComponentID, physics.RigidBodyComponentID)
		} else {
			simTestObject(b, play, i, world.ParentComponentID)
		}
	}
	if err := s.push(play); err != nil {
		b.Fatal(err)
	}
	tr := play.Get(player, world.TransformComponentID).(*world.Transform)
	for b.Loop() {
		tr.Position[0]++
		if err := s.push(play); err != nil {
			b.Fatal(err)
		}
	}
}
