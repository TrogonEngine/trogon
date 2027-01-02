//go:build agentapi

package agentapi

import (
	"math"
	"slices"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// A cursor can fall between two IDs. Exercise both indexes and the public
// Entities fallback, including short pages and a restored checkpoint.
func TestFindCandidates(t *testing.T) {
	types := worldtest.NewTypes()
	body, _ := types.ByID(worldtest.BodyComponentID)
	marker, _ := types.ByID(worldtest.MarkerComponentID)
	reg := core.NewApp().Schemas()
	if err := reg.RegisterBatch(*body.Schema(), *marker.Schema()); err != nil {
		t.Fatal(err)
	}
	m := newMemEntities(reg)
	s := store.NewStore(types)
	a := &storeEntities{s: s, target: s}
	for _, ents := range []Entities{m, a} {
		for _, i := range []byte{8, 6, 4, 2, 10} {
			id := uuid.UUID{i}
			name := "LÂMPADA"
			if i == 6 {
				name = ""
			}
			if err := ents.Spawn(id, uuid.UUID{}, name, 1); err != nil {
				t.Fatal(err)
			}
			if err := ents.AddComponent(id, body.ID()); err != nil {
				t.Fatal(err)
			}
			if i != 4 {
				if err := ents.AddComponent(id, marker.ID()); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	f := findFilter{name: "lâmp", with: []*core.ComponentSchema{body.Schema(), marker.Schema()}}
	check := func(ents Entities, after byte, limit int, want ...byte) {
		t.Helper()
		var got []byte
		f.candidates(ents, uuid.UUID{after}, func(id uuid.UUID) bool {
			got = append(got, id[0])
			return len(got) < limit
		})
		if !slices.Equal(got, want) {
			t.Errorf("%T after %d: got %v, want %v", ents, after, got, want)
		}
	}
	for _, ents := range []Entities{m, a, struct{ Entities }{m}} {
		check(ents, 0, 2, 2, 8)
		check(ents, 2, 3, 8, 10)
		check(ents, 7, 3, 8, 10)
		check(ents, 10, 3)
	}
	saved := m.saveState()
	for range 2 {
		if err := m.Despawn(uuid.UUID{2}); err != nil {
			t.Fatal(err)
		}
		if err := m.RemoveComponent(uuid.UUID{8}, marker.ID()); err != nil {
			t.Fatal(err)
		}
		check(m, 0, 3, 10)
		if err := m.loadState(saved); err != nil {
			t.Fatal(err)
		}
		check(m, 0, 3, 2, 8, 10)
	}
}

// The unrotated path must give the same box as rotating the two opposite
// corners, including degenerate scales and overflowing local coordinates.
func TestUnrotatedStoreBounds(t *testing.T) {
	s := store.NewStore(worldtest.NewTypes())
	e, err := s.Spawn(uuid.UUID{1})
	if err != nil {
		t.Fatal(err)
	}
	value, err := s.Add(e, world.TransformComponentID)
	if err != nil {
		t.Fatal(err)
	}
	tr := value.(*world.Transform)
	tr.Position = mgl32.Vec3{0, 3, 4}
	lo, hi := mgl32.Vec3{-2, 1, -3}, mgl32.Vec3{1, 2, 5}
	local := func(world.Store, world.Entity) ([3]float32, [3]float32, bool) { return lo, hi, true }
	for _, scale := range []float32{-3, 1.25, 0, float32(math.Copysign(0, -1)), math.MaxFloat32, float32(math.NaN()), float32(math.Inf(-1))} {
		tr.Scale = mgl32.Vec3{scale, -4, 5}
		gotLo, gotHi, ok := storeBounds(s, e, local)
		if !ok {
			t.Fatal("missing transform")
		}
		corner := func(v mgl32.Vec3) mgl32.Vec3 {
			for i := range v {
				v[i] *= tr.Scale[i]
			}
			return tr.Rotation.Rotate(v).Add(tr.Position)
		}
		a, b := corner(lo), corner(hi)
		equal := func(a, b float32) bool {
			return math.Float32bits(a) == math.Float32bits(b) || math.IsNaN(float64(a)) && math.IsNaN(float64(b))
		}
		for i := range 3 {
			if !equal(gotLo[i], min(float32(math.MaxFloat32), a[i], b[i])) || !equal(gotHi[i], max(float32(-math.MaxFloat32), a[i], b[i])) {
				t.Fatalf("scale %v: got %v to %v, corners %v and %v", scale, gotLo, gotHi, a, b)
			}
		}
	}
}
