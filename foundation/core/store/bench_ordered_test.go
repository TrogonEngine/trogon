package store_test

import (
	"encoding/binary"
	"fmt"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// BenchmarkOrderedRows exercises the sparse-to-dense crossover. Add markers
// in different orders to the same component column, keeping the scene size
// fixed. Sequential UUIDs share their first 13 bytes.
func BenchmarkOrderedRows(b *testing.B) {
	const n = 100_000
	for _, layout := range []string{"random", "prefix", "ordered", "reverse"} {
		b.Run(layout, func(b *testing.B) {
			s := store.NewStore(worldtest.NewTypes())
			s.ReserveEntities(n)
			makeID := func(i int) uuid.UUID {
				var id uuid.UUID
				switch layout {
				case "random":
					id = worldtest.ID(i)
				case "prefix":
					binary.BigEndian.PutUint64(id[8:], uint64(1+(i*7919)%n))
				case "ordered":
					binary.BigEndian.PutUint64(id[8:], uint64(i+1))
				case "reverse":
					binary.BigEndian.PutUint64(id[8:], uint64(n-i))
				}
				return id
			}
			for i := range n {
				if _, err := s.Spawn(makeID(i)); err != nil {
					b.Fatal(err)
				}
			}
			s.Len() // settle before timing
			with := []core.ComponentID{worldtest.MarkerComponentID}
			added := 0
			for _, count := range []int{10, 100, 128, 129, 512, 1024, 2048} {
				if layout != "random" && count != 100 && count != 512 {
					continue
				}
				for added < count {
					e, _ := s.Lookup(makeID(added * 47))
					if _, err := s.Add(e, with[0]); err != nil {
						b.Fatal(err)
					}
					added++
				}
				b.Run(fmt.Sprint(count), func(b *testing.B) {
					got := 0
					visit := func(world.Entity, uuid.UUID) bool {
						got++
						return true
					}
					b.ReportAllocs()
					for b.Loop() {
						got = 0
						s.EachOrdered(with, 0, visit)
						if got != count {
							b.Fatalf("got %d, want %d", got, count)
						}
					}
				})
			}
		})
	}
}
