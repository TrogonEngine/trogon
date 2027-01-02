//go:build agentapi

package agentapi

import (
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// Hiding the store behind Entities forces a simple UUID-ordered traversal.
// Compare it with native filtering across archetype moves and slot reuse.
func TestFindStoreCandidateParity(t *testing.T) {
	types := worldtest.NewTypes()
	body, _ := types.ByID(worldtest.BodyComponentID)
	marker, _ := types.ByID(worldtest.MarkerComponentID)
	s := store.NewStore(types)
	a := &storeEntities{s: s, target: s}
	scan := struct{ Entities }{a}
	plain := &storeEntities{s: struct{ world.Store }{s}, target: s}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	id := func(n int) uuid.UUID { return uuid.UUID{byte(n >> 8), byte(n)} }
	// Descending even IDs leave gaps for cursors. Eight markers are
	// spread across entities with and without a body or a matching name.
	for n := 4096; n > 0; n -= 2 {
		name := [...]string{"", "Lâmpada", "Door"}[n%3]
		must(a.Spawn(id(n), uuid.UUID{}, name, 1))
		if n%10 != 0 {
			must(a.AddComponent(id(n), body.ID()))
		}
		if n%512 == 2 {
			must(a.AddComponent(id(n), marker.ID()))
		}
	}
	check := func(stage string) {
		t.Helper()
		for _, tc := range []struct {
			label  string
			filter findFilter
		}{
			{"dense", findFilter{with: []*core.ComponentSchema{body.Schema()}}},
			{"sparse", findFilter{with: []*core.ComponentSchema{marker.Schema()}}},
			{"both", findFilter{with: []*core.ComponentSchema{body.Schema(), marker.Schema()}}},
			{"named", findFilter{name: "lâmp", with: []*core.ComponentSchema{marker.Schema(), body.Schema()}}},
		} {
			for _, after := range []int{0, 514, 515, 4095} {
				for _, limit := range []int{2, s.Len()} {
					collect := func(ents Entities) []uuid.UUID {
						var ids []uuid.UUID
						tc.filter.candidates(ents, id(after), func(u uuid.UUID) bool {
							ids = append(ids, u)
							return len(ids) < limit
						})
						return ids
					}
					want := collect(scan)
					for _, impl := range []*storeEntities{a, plain} {
						if got := collect(impl); !slices.Equal(got, want) {
							t.Fatalf("%s %s %T after %d limit %d: got %v, want %v", stage, tc.label, impl.s, after, limit, got, want)
						}
					}
				}
			}
		}
	}
	check("initial")
	must(a.RemoveComponent(id(514), marker.ID()))
	must(a.AddComponent(id(526), marker.ID()))
	must(a.Despawn(id(1026)))
	must(a.Spawn(id(1026), uuid.UUID{}, "LÂMPADA", 2))
	must(a.AddComponent(id(1026), body.ID()))
	must(a.AddComponent(id(1026), marker.ID()))
	check("edited")
}
