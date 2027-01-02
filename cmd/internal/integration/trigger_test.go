package integration_test

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"slices"
	"strings"
	"testing"
)

func TestSnapshotManifest(t *testing.T) {
	pw := startPhysics(t)
	type undeclared struct{}
	pw.w.SetResource(undeclared{})
	if _, err := pw.w.CheckpointResources(); err == nil || !strings.Contains(err.Error(), "undeclared") {
		t.Fatalf("missing manifest diagnostic: %v", err)
	}
	pw.w.SetDerivedResource(undeclared{})
	saved, err := pw.w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	pw.w.SetResource(undeclared{})
	if err := pw.w.RestoreResources(saved); err == nil {
		t.Fatal("accepted a replaced resource")
	}
	if _, err := pw.w.CheckpointResources(); err == nil {
		t.Fatal("replacement inherited old declaration")
	}
	pw.w.RemoveResource[undeclared]()
	buf, _ := world.BufferOf(pw.w)
	buf.Spawn()
	if _, err := pw.w.CheckpointResources(); err == nil {
		t.Fatal("accepted unflushed commands")
	}
}

func TestTriggerEdgeSemantics(t *testing.T) {
	pw := startPhysics(t)
	v := mgl32.Vec3{}
	half := mgl32.Vec3{1, 1, 1}
	// Spawn out of ID order, with two triggers and two different body types.
	for _, n := range []int{9, 6} {
		e := pw.box(n, v, half, mgl32.QuatIdent())
		c := pw.s.Get(e, physics.ColliderComponentID).(*physics.Collider)
		c.Trigger = true
		c.Mask = 3
	}
	ch := pw.character(5, v)
	pw.body(ch).Mask = 0
	k := pw.box(2, v, half.Mul(.2), mgl32.QuatIdent())
	b := pw.s.Get(k, physics.ColliderComponentID).(*physics.Collider)
	b.Motion = physics.MotionKinematic
	b.Layer = 2
	event := func(tr, body int, p physics.TriggerPhase) physics.TriggerEvent {
		return physics.TriggerEvent{Trigger: id(tr), Other: id(body), Phase: p}
	}
	tick := func(want ...physics.TriggerEvent) {
		t.Helper()
		pw.tick()
		if !slices.Equal(pw.sp.Events(), want) {
			t.Fatalf("tick %d: got %v want %v", pw.app.Clock().Tick(), pw.sp.Events(), want)
		}
	}
	const enter, stay, exit = physics.TriggerEnter, physics.TriggerStay, physics.TriggerExit
	tick(event(6, 2, enter), event(6, 5, enter), event(9, 2, enter), event(9, 5, enter))
	saved, err := pw.w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	at, hash := pw.app.Clock().Tick(), pw.w.StateHash()
	run := func() uint64 {
		find := func(n int) world.Entity {
			e, ok := pw.s.Lookup(id(n))
			if !ok {
				t.Fatalf("missing %d", n)
			}
			return e
		}
		tick(event(6, 2, stay), event(6, 5, stay), event(9, 2, stay), event(9, 5, stay))
		tr := pw.s.Get(find(6), physics.ColliderComponentID).(*physics.Collider)
		tr.Mask = 1
		tick(event(6, 2, exit), event(6, 5, stay), event(9, 2, stay), event(9, 5, stay))
		tr.Mask = 3
		tick(event(6, 2, enter), event(6, 5, stay), event(9, 2, stay), event(9, 5, stay))
		// Unload one volume while both bodies are inside.
		if err := pw.s.Destroy(find(9)); err != nil {
			t.Fatal(err)
		}
		tick(event(6, 2, stay), event(6, 5, stay), event(9, 2, exit), event(9, 5, exit))
		if err := pw.s.Destroy(find(5)); err != nil {
			t.Fatal(err)
		}
		tick(event(6, 2, stay), event(6, 5, exit))
		p := pw.s.Get(find(2), world.TransformComponentID).(*world.Transform)
		p.Position[0] = -3
		tick(event(6, 2, exit))
		p.Position[0] = 3
		tick()
		p.Position[0] = 0
		tick(event(6, 2, enter))
		if err := pw.s.Remove(find(2), physics.ColliderComponentID); err != nil {
			t.Fatal(err)
		}
		tick(event(6, 2, exit))
		tick()
		return pw.w.StateHash()
	}
	want := run()
	for range 2 {
		if err := pw.w.RestoreResources(saved); err != nil {
			t.Fatal(err)
		}
		pw.app.Clock().Restore(at)
		if len(pw.sp.Events()) != 0 || pw.w.StateHash() != hash {
			t.Fatal("restore emitted events or changed state")
		}
		if got := run(); got != want {
			t.Fatalf("restored branch %x want %x", got, want)
		}
	}
}
