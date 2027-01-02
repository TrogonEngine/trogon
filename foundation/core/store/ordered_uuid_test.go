package store_test

import (
	"encoding/binary"
	"math/rand/v2"
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestOrderedUUIDPages(t *testing.T) {
	t.Run("random", func(t *testing.T) { checkUUIDPages(t, worldtest.ID) })
	t.Run("shared-prefix", func(t *testing.T) {
		checkUUIDPages(t, func(i int) uuid.UUID {
			id := worldtest.ID(0)
			binary.BigEndian.PutUint16(id[14:], uint16(i))
			return id
		})
	})
}

func checkUUIDPages(t *testing.T, makeID func(int) uuid.UUID) {
	const n = 16384
	const marker = worldtest.MarkerComponentID
	rng := rand.New(rand.NewPCG(42, 7))
	s := store.NewStore(worldtest.NewTypes())
	ids := make([]uuid.UUID, n)
	for i := range ids {
		ids[i] = makeID(i)
	}
	// Use ranks in the input, independent of both Store.At and archetype order.
	slices.SortFunc(ids, uuid.UUID.Compare)
	entities := make([]world.Entity, n)
	spawn := func(rank int) {
		e, err := s.Spawn(ids[rank])
		if err != nil {
			t.Fatal(err)
		}
		entities[rank] = e
	}
	for _, rank := range rng.Perm(n) {
		spawn(rank)
	}

	picks := rng.Perm(n)
	check := func(count int) {
		t.Helper()
		want := slices.Clone(picks[:count])
		slices.Sort(want)
		page := func(start, limit int) {
			t.Helper()
			first, _ := slices.BinarySearch(want, start)
			ranks := want[first:min(count, first+limit)]
			seen := 0
			s.EachOrdered([]core.ComponentID{marker}, start, func(e world.Entity, id uuid.UUID) bool {
				if seen >= len(ranks) || id != ids[ranks[seen]] || e != entities[ranks[seen]] {
					t.Fatalf("count %d start %d: unexpected row %d (%s, %v)", count, start, seen, id, e)
				}
				seen++
				return seen < limit
			})
			if seen != len(ranks) {
				t.Fatalf("count %d start %d: got %d rows, want %d", count, start, seen, len(ranks))
			}
		}
		page(0, n)
		page(0, 7)
		page(want[min(7, count)-1]+1, n)
		page(want[0], n)
	}
	used := 0
	for _, count := range []int{1, 2, 3, 7, 8, 12, 13, 16, 17, 32, 64, 127, 128, 129, 512, 1023, 1024, 1025} {
		for _, rank := range picks[used:count] {
			if _, err := s.Add(entities[rank], marker); err != nil {
				t.Fatal(err)
			}
		}
		check(count)
		used = count
	}

	// Destroy a row in the middle of the table. The same UUID returns
	// with a new generation and no marker, leaving 1024 matches.
	picks[32], picks[1024] = picks[1024], picks[32]
	rank := picks[1024]
	if err := s.Destroy(entities[rank]); err != nil {
		t.Fatal(err)
	}
	spawn(rank)
	check(1024)
	if _, err := s.Add(entities[rank], marker); err != nil {
		t.Fatal(err)
	}
	check(1025)
}

// A nested query can reuse the store's mask buffer while the outer query
// is scanning dense rows or visiting a sorted batch.
func TestOrderedQueryReuse(t *testing.T) {
	s := store.NewStore(worldtest.NewTypes())
	for i := range 1024 {
		e, err := s.Spawn(worldtest.ID(i))
		if err != nil {
			t.Fatal(err)
		}
		if i%2 == 0 {
			if _, err := s.Add(e, worldtest.BodyComponentID); err != nil {
				t.Fatal(err)
			}
		}
		if i%64 == 0 {
			if _, err := s.Add(e, worldtest.MarkerComponentID); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, tc := range []struct {
		id   core.ComponentID
		want int
	}{
		{worldtest.BodyComponentID, 512},
		{worldtest.MarkerComponentID, 16},
	} {
		with := []core.ComponentID{tc.id}
		got := 0
		s.EachOrdered(with, 0, func(e world.Entity, id uuid.UUID) bool {
			got++
			if got == 1 {
				s.Each([]core.ComponentID{world.NameComponentID}, func(world.Entity) bool { return false })
			}
			return true
		})
		if got != tc.want {
			t.Fatalf("after nested query got %d, want %d", got, tc.want)
		}
		visit := func(world.Entity, uuid.UUID) bool { return true }
		if n := testing.AllocsPerRun(25, func() { s.EachOrdered(with, 0, visit) }); n != 0 {
			t.Errorf("ordered component %d allocated %v times after warmup", tc.id, n)
		}
	}
}
