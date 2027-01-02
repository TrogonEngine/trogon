package physics_test

import (
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func TestMembershipReplacementAndRestore(t *testing.T) {
	sc := newScene(t)
	player := sc.character(1, vec3{})
	block := sc.solid(2, vec3{10, 4, 0}, ident(), cube(.5))
	sc.tick(2)
	// Field edits alone must be visible with the same membership.
	sc.char(player).Velocity[0] = 60
	sc.tick(1)
	if sc.pos(player)[0] != 1 {
		t.Fatal("the existing character did not move")
	}
	cp, err := sc.w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	if err := sc.s.Destroy(player); err != nil {
		t.Fatal(err)
	}
	next := sc.character(3, vec3{20, 0, 0})
	sc.char(next).Velocity[0] = 60
	add[physics.RigidBody](sc, block, physics.RigidBodyComponentID)
	sc.tick(2)
	if sc.pos(next)[0] != 22 || sc.pos(block)[1] >= 4 {
		t.Fatal("replacement character or new rigid body missing")
	}
	if err := sc.w.RestoreResources(cp); err != nil {
		t.Fatal(err)
	}
	sc.tick(1)
	a, ok := sc.s.Lookup(id(1))
	b, found := sc.s.Lookup(id(2))
	if !ok || !found || sc.pos(a)[0] != 2 || sc.pos(b)[1] != 4 {
		t.Fatal("restored world retained physics membership from a later tick")
	}
}

func TestJointMembershipSurvivesFieldChanges(t *testing.T) {
	sc := newScene(t)
	a := sc.body(1, vec3{}, ident(), cube(.2), nil)
	b := sc.body(2, vec3{5, 0, 0}, ident(), cube(.2), nil)
	for _, e := range []world.Entity{a, b} {
		sc.join(e, world.Entity{}, func(j *physics.Joint) { j.Kind = physics.JointFixed })
	}
	// A broken joint is absent from the solver. Restoring it must still
	// visit the original entity even after the active list was compacted.
	first := sc.jointOf(a)
	first.Broken = true
	sc.tick(2)
	sc.noneRefused()
	first.Broken, first.Other = false, id(100)
	sc.tick(1)
	if got := sc.sp.RefusedJoints(); len(got) != 1 || got[0].Joint != id(1) {
		t.Fatalf("missing reactivated joint, got %v", got)
	}
	first.Other = uuid.UUID{}
	sc.tick(1)
	sc.noneRefused()
}

func BenchmarkPlayerTick(b *testing.B) {
	sc := newScene(b)
	sc.floor()
	player := sc.character(1, vec3{})
	sc.tick(3)
	speed := float32(1)
	b.ReportAllocs()
	for b.Loop() {
		if x := sc.pos(player)[0]; x > 20 || x < -20 {
			speed = -speed
		}
		sc.char(player).Velocity[0] = speed
		sc.tick(1)
	}
}
