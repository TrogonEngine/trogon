package store

import (
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Each doesn't need stable-ID order. Even without an ordered read, the
// index should grow with the live population, not the number of spawns.
func TestIncreasingIDChurn(t *testing.T) {
	s := NewStore(world.NewTypes())
	const live, total = 64, 4096
	id := func(i int) uuid.UUID { return uuid.UUID{byte(i >> 8), byte(i)} }
	var recent [live]world.Entity
	for i := 1; i <= total; i++ {
		e, err := s.Spawn(id(i))
		if err != nil {
			t.Fatal(err)
		}
		if i > live {
			if err := s.Destroy(recent[i%live]); err != nil {
				t.Fatal(err)
			}
		}
		recent[i%live] = e
	}
	if cap(s.sorted) > 4*live {
		t.Fatalf("%d live entities retained %d ordered slots with %d holes", live, cap(s.sorted), s.holes)
	}
	if n := s.Len(); n != live {
		t.Fatalf("Len = %d, want %d", n, live)
	}
	for i := range live {
		if got, want := s.ID(s.At(i)), id(total-live+i+1); got != want {
			t.Fatalf("At(%d) has ID %v, want %v", i, got, want)
		}
	}
}
