package store_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// Cross both sides of the small-intersection limit. A visit can stop early,
// and the next structural edit must work even after an empty result.
func TestOrderedRows(t *testing.T) {
	s := store.NewStore(worldtest.NewTypes())
	var rows world.OrderedRows = s
	const n = 4096
	const body, marker = worldtest.BodyComponentID, worldtest.MarkerComponentID
	for i := range n {
		e, err := s.Spawn(worldtest.ID(i))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Add(e, body); err != nil {
			t.Fatal(err)
		}
	}
	check := func(start, limit int, with ...core.ComponentID) {
		t.Helper()
		var got, want []world.Entity
		rows.EachOrdered(with, start, func(e world.Entity, id uuid.UUID) bool {
			if id != s.ID(e) || !s.Alive(e) {
				t.Fatal("stale row", e, id)
			}
			got = append(got, e)
			return len(got) < limit
		})
		for i := start; i < s.Len() && len(want) < limit; i++ {
			e := s.At(i)
			if !slices.ContainsFunc(with, func(c core.ComponentID) bool { return !s.Has(e, c) }) {
				want = append(want, e)
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("from %d, limit %d, with %v: got %d rows, want %d in stable order", start, limit, with, len(got), len(want))
		}
	}
	check(0, n, marker)
	check(0, n, ^core.ComponentID(0))
	check(11, 1, body)
	check(n, n)
	check(n-3, n)
	for i := range 129 {
		e, _ := s.Lookup(worldtest.ID(i))
		if _, err := s.Add(e, marker); err != nil {
			t.Fatal(err)
		}
		if i >= 127 {
			check(0, n, marker)
			check(n/2, n, body, marker)
			check(13, 1, marker)
		}
	}
	e, _ := s.Lookup(worldtest.ID(12))
	if err := s.Destroy(e); err != nil {
		t.Fatal(err)
	}
	check(15, n, marker)
}
