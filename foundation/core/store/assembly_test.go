package store_test

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// The public composition function computes the full pose independently
// of the sweep. Include displacements too small to survive an addition
// to a large position and transitions between signed zeros.
func TestMovingParentsMatchComposition(t *testing.T) {
	s := store.NewStore(worldtest.NewTypes())
	var chain [4]cw.Entity
	for i := range chain {
		e, _ := s.Spawn(worldtest.ID(i))
		chain[i] = e
		_, _ = s.Add(e, cw.TransformComponentID)
		if i != 0 {
			p, _ := s.Add(e, cw.ParentComponentID)
			p.(*cw.Parent).Entity = worldtest.ID(i - 1)
		}
	}
	var local [4]*cw.Transform
	for i, e := range chain {
		local[i] = s.Get(e, cw.TransformComponentID).(*cw.Transform)
	}
	rng := rand.New(rand.NewPCG(71, 19))
	vec := func() mgl32.Vec3 {
		return mgl32.Vec3{rng.Float32()*2 - 1, rng.Float32()*2 - 1, rng.Float32()*2 - 1}
	}
	var last [4]cw.GlobalTransform
	for i := range 1024 {
		for _, tr := range local {
			*tr = cw.Transform{Position: vec(), Rotation: mgl32.Quat{W: rng.Float32(), V: vec()}, Scale: vec()}
		}
		for pass, x := range [...]float32{1 << 28, -1, 0, math.Float32frombits(1 << 31), .125, .125} {
			local[0].Position[0] = x
			if pass == 4 {
				local[2].Position = vec() // edit a child as the root moves
			}
			s.Propagate()
			want := cw.GlobalTransform(*local[0])
			for j, e := range chain {
				if j != 0 {
					want = cw.Compose(want, *local[j])
				}
				got := *s.Get(e, cw.GlobalTransformComponentID).(*cw.GlobalTransform)
				if !sameGlobal(got, want) {
					t.Fatalf("case %d pass %d node %d got %v, want %v", i, pass, j, got, want)
				}
				if i != 0 || pass != 0 {
					if prev, ok := s.Previous(e); !ok || !sameGlobal(prev, last[j]) {
						t.Fatalf("case %d pass %d node %d previous %v, want %v", i, pass, j, prev, last[j])
					}
				}
				last[j] = want
			}
		}
	}
}

func TestBoundPosesAcrossMoves(t *testing.T) {
	s := store.NewStore(worldtest.NewTypes())
	spawn := func(i int) cw.Entity {
		e, err := s.Spawn(worldtest.ID(i))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Add(e, cw.TransformComponentID); err != nil {
			t.Fatal(err)
		}
		return e
	}
	root, child := spawn(1), spawn(2)
	check := func(x, want float32) {
		t.Helper()
		s.Get(root, cw.TransformComponentID).(*cw.Transform).Position[0] = 10
		s.Get(child, cw.TransformComponentID).(*cw.Transform).Position[0] = x
		for range 3 {
			s.Propagate()
			if got := s.Get(child, cw.GlobalTransformComponentID).(*cw.GlobalTransform).Position[0]; got != want {
				t.Fatalf("local %g yielded global %g, want %g", x, got, want)
			}
		}
	}
	check(1, 1)
	// Moving the first row to another archetype can move the last row too.
	if _, err := s.Add(root, worldtest.BodyComponentID); err != nil {
		t.Fatal(err)
	}
	check(2, 2)
	if err := s.Remove(root, worldtest.BodyComponentID); err != nil {
		t.Fatal(err)
	}
	check(3, 3)
	link, err := s.Add(child, cw.ParentComponentID)
	if err != nil {
		t.Fatal(err)
	}
	check(4, 4)
	link.(*cw.Parent).Entity = s.ID(root)
	s.HierarchyChanged()
	check(5, 15)
	if err := s.Destroy(child); err != nil {
		t.Fatal(err)
	}
	dead := child
	if s.Alive(dead) || s.Get(dead, cw.TransformComponentID) != nil {
		t.Fatal("destroyed handle remained readable")
	}
	child = spawn(3)
	check(6, 6)
	if s.Alive(dead) || s.Has(dead, cw.TransformComponentID) {
		t.Fatal("reused row revived its old handle")
	}
}

func TestSlotIndexAfterRegistration(t *testing.T) {
	types := cw.NewTypes()
	s := store.NewStore(types)
	e, _ := s.Spawn(worldtest.ID(1))
	// Insert out of order, with a high ID outside the direct index.
	for _, ct := range []cw.ComponentType{statType[[1]int](), cw.Define[cw.Parent](cw.Parent{}), cw.Define[cw.Transform](cw.IdentityTransform())} {
		if s.Resolve(ct.ID()) != nil {
			t.Fatal("unregistered type was resolved")
		}
		if err := types.Add(ct); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Add(e, ct.ID()); err != nil {
			t.Fatal(err)
		}
		for i := range types.Len() {
			id := types.At(i).ID()
			if !s.Has(e, id) || s.Get(e, id) != s.Resolve(id).Get(e) {
				t.Fatalf("missing or misdirected slot %d after adding %d", id, ct.ID())
			}
		}
	}
}

// Move whole assemblies as a platform or vehicle would. The second case
// also changes the parent basis, so the offsets cannot be reused.
func BenchmarkMovingParents(b *testing.B) {
	for _, name := range []string{"translate", "turn"} {
		b.Run(name, func(b *testing.B) {
			s := store.NewStore(worldtest.NewTypes())
			const group = 16
			for i := range 4096 {
				e, _ := s.Spawn(worldtest.ID(i))
				tr, _ := s.Add(e, cw.TransformComponentID)
				tr.(*cw.Transform).Position = mgl32.Vec3{float32(i % group), .125, -1.5}
				if i%group != 0 {
					link, _ := s.Add(e, cw.ParentComponentID)
					link.(*cw.Parent).Entity = worldtest.ID(i - i%group)
				}
			}
			parents := make([]*cw.Transform, 4096/group)
			for i := range parents {
				e, _ := s.Lookup(worldtest.ID(i * group))
				parents[i] = s.Get(e, cw.TransformComponentID).(*cw.Transform)
				parents[i].Rotation = mgl32.Quat{W: .5, V: mgl32.Vec3{.5, .5, .5}}
			}
			s.Propagate()
			s.Propagate()
			b.ReportAllocs()
			for b.Loop() {
				for _, p := range parents {
					p.Position[1] += .015625
					if name == "turn" {
						p.Rotation.V[1] = -p.Rotation.V[1]
					}
				}
				s.Propagate()
			}
		})
	}
}
