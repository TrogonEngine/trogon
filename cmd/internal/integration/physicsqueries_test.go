package integration_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	assetsplugin "github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// TestPhysicsMeshTriggerAndQueries drops a character through a mesh
// trigger, the test scene's floor quad held 2.5 m up, onto a solid floor,
// then looks at the result with the overlap and all-hits queries.
func TestPhysicsMeshTriggerAndQueries(t *testing.T) {
	src := assetsplugin.NewMemSource()
	for _, b := range shapes.Assets() {
		if err := src.Put(b); err != nil {
			t.Fatal(err)
		}
	}
	pw := startMeshPhysics(t, src)
	pw.floor(1)
	sheet := pw.entity(2, mgl32.Vec3{0, 2.5, 0}, mgl32.QuatIdent(), mgl32.Vec3{9, 1, 7})
	pw.meshCollider(sheet, shapes.MeshGUID(shapes.Floor))
	pw.s.Get(sheet, physics.ColliderComponentID).(*physics.Collider).Trigger = true
	c := pw.character(3, mgl32.Vec3{0, 4, 0})

	pw.waitLoaded()
	if ev := pw.sp.Events(); len(ev) != 0 {
		t.Fatalf("events before the character reached the sheet: %v", ev)
	}
	var phases []physics.TriggerPhase
	for range 120 {
		pw.walk(c, mgl32.Vec3{}, 1)
		for _, ev := range pw.sp.Events() {
			if ev.Trigger != id(2) || ev.Other != id(3) {
				t.Fatalf("unexpected event %+v", ev)
			}
			phases = append(phases, ev.Phase)
		}
	}
	if n := len(phases); n < 3 || phases[0] != physics.TriggerEnter || phases[n-1] != physics.TriggerExit ||
		slices.ContainsFunc(phases[1:n-1], func(p physics.TriggerPhase) bool { return p != physics.TriggerStay }) {
		t.Fatalf("falling through the sheet gave %v", phases)
	}
	if p, b := pw.pos(c), pw.body(c); !approx(p[1], 0.005, 0.002) || !b.OnFloor {
		t.Fatalf("the sheet stopped the character: feet at %v, on floor %v", p, b.OnFloor)
	}

	solid := physics.Filter{Mask: physics.AllLayers}
	everything := physics.Filter{Mask: physics.AllLayers, Triggers: true}
	entities := func(hits []physics.Hit) (out []uuid.UUID) {
		for _, h := range hits {
			out = append(out, h.Entity)
		}
		return out
	}
	top, down := mgl32.Vec3{0, 6, 0}, mgl32.Vec3{0, -1, 0}
	if got := entities(pw.sp.RayCastAll(top, down, 10, solid, nil)); !slices.Equal(got, []uuid.UUID{id(3), id(1)}) {
		t.Errorf("solid hits down the middle: %v", got)
	}
	hits := pw.sp.RayCastAll(top, down, 10, everything, nil)
	if got := entities(hits); !slices.Equal(got, []uuid.UUID{id(2), id(3), id(1)}) || !approx(hits[0].Distance, 3.5, 1e-3) {
		t.Errorf("all hits down the middle: %+v", hits)
	}
	if got := pw.sp.OverlapSphere(mgl32.Vec3{0, 2.5, 0}, 0.5, solid, nil); len(got) != 0 {
		t.Errorf("a sphere on the sheet overlaps solids %v", got)
	}
	if got := pw.sp.OverlapSphere(mgl32.Vec3{0, 2.5, 0}, 0.5, everything, nil); !slices.Equal(got, []uuid.UUID{id(2)}) {
		t.Errorf("a sphere on the sheet: %v", got)
	}
	if got := pw.sp.OverlapBox(mgl32.Vec3{0, 1.5, 0}, mgl32.QuatIdent(), mgl32.Vec3{0.2, 1.6, 0.2}, everything, nil); !slices.Equal(got, []uuid.UUID{id(1), id(2), id(3)}) {
		t.Errorf("a tall box through everything: %v", got)
	}
	if got := pw.sp.OverlapCapsule(mgl32.Vec3{2, 1, 0}, mgl32.Vec3{2, 2, 0}, 0.3, everything, nil); len(got) != 0 {
		t.Errorf("a capsule in free space: %v", got)
	}
	if h, ok := pw.sp.CapsuleCast(mgl32.Vec3{-3, 0.5, 0}, mgl32.Vec3{-3, 1.5, 0}, 0.25, mgl32.Vec3{1, 0, 0}, 10, physics.AllLayers); !ok || h.Entity != id(3) || !approx(h.Distance, 2.45, 0.02) {
		t.Errorf("a capsule cast at the character: %+v %v", h, ok)
	}
}
