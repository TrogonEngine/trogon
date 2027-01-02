package physics_test

import (
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// A static that changes wakes what sleeps beside it, before or after the
// change, and lets the rest of the world sleep on.
func TestStaticWakesOnlyWhatIsNear(t *testing.T) {
	g := uuid.UUID{5}
	mesh := physics.DefaultCollider()
	mesh.Shape, mesh.Mesh = physics.ShapeMesh, g
	for _, shape := range []struct {
		name string
		c    physics.Collider
	}{{"box", box(vec3{1, .5, 1})}, {"mesh", mesh}} {
		t.Run(shape.name, func(t *testing.T) {
			sc := newScene(t, meshes(g, grid(1, 2)))
			sc.floor()
			// Three crates in a row, 20 m apart.
			var crates [3]world.Entity
			for i := range crates {
				crates[i] = sc.body(10+i, vec3{float32(i) * 20, .5, 0}, ident(), cube(.5), nil)
			}
			sc.tick(90)
			settled := func() {
				t.Helper()
				for i, e := range crates {
					if !sc.rigid(e).Sleeping {
						t.Fatalf("crate %d does not sleep", i)
					}
				}
			}
			settled()
			woke := func(what string, want ...bool) {
				t.Helper()
				sc.tick(1)
				for i, e := range crates {
					if sc.rigid(e).Sleeping == want[i] {
						t.Errorf("%s: crate %d awake is %v, want %v", what, i, !want[i], want[i])
					}
				}
				sc.tick(90)
				settled()
			}
			beside := func(i int) vec3 { return vec3{float32(i)*20 + 1.51, .5, 0} }
			if shape.name == "mesh" { // flat, and 2 m wide
				beside = func(i int) vec3 { return vec3{float32(i) * 20, 1.01, 0} }
			}
			s := sc.solid(1, beside(0), ident(), shape.c)
			woke("added", true, false, false)
			sc.s.Get(s, physics.ColliderComponentID).(*physics.Collider).Layer = 3
			woke("on another layer", true, false, false)
			sc.xf(s).Position = beside(2)
			woke("moved from one to another", true, false, true)
			sc.s.Destroy(s)
			woke("removed", false, false, true)
			sc.solid(2, vec3{0, 50, 0}, ident(), shape.c)
			woke("added far above", false, false, false)
		})
	}
}

// The decks of a ground wake what is on them, also beyond the ground's edge.
func TestDeckWakesOnlyWhatIsNear(t *testing.T) {
	sc := newScene(t)
	sc.floor()
	g := physics.Ground{Origin: vec3{-2, -1, -2}, Spacing: 1, Width: 5, Depth: 5, Heights: make([]float32, 25), Layer: 1,
		Decks: []physics.GroundDeck{{ID: id(6), Center: vec3{4, 2, 0}, HalfExtents: vec3{4, .25, 1}}}}
	if err := sc.sp.SetGround(groundID(1), g); err != nil {
		t.Fatal(err)
	}
	on := sc.body(10, vec3{6, 2.75, 0}, ident(), cube(.5), nil)
	away := sc.body(11, vec3{30, .5, 0}, ident(), cube(.5), nil)
	sc.tick(90)
	if !sc.rigid(on).Sleeping || !sc.rigid(away).Sleeping {
		t.Fatal("the crates do not sleep")
	}
	g.Decks = nil
	if err := sc.sp.SetGround(groundID(1), g); err != nil {
		t.Fatal(err)
	}
	sc.tick(1)
	if sc.rigid(on).Sleeping || !sc.rigid(away).Sleeping {
		t.Errorf("without the deck: the crate on it sleeps %v, the one away from it %v", sc.rigid(on).Sleeping, sc.rigid(away).Sleeping)
	}
}
