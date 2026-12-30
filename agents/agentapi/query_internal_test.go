//go:build agentapi

package agentapi

import (
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/core/store"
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
