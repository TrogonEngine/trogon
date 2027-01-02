//go:build agentapi

package agentapi

import (
	"fmt"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// BenchmarkFindCandidates isolates component selection from RPC and encoding.
// The two components overlap in half of the rare rows. Spawn order differs
// from UUID order, and the tail cursor leaves only eight entities to inspect.
func BenchmarkFindCandidates(b *testing.B) {
	for _, n := range []int{10000, 100000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			types := worldtest.NewTypes()
			body, _ := types.ByID(worldtest.BodyComponentID)
			marker, _ := types.ByID(worldtest.MarkerComponentID)
			s := store.NewStore(types)
			s.ReserveEntities(n)
			a := &storeEntities{s: s, target: s}
			for i := range n {
				e, err := s.Spawn(worldtest.ID(i))
				if err != nil {
					b.Fatal(err)
				}
				if i%1001 == 0 {
					if _, err := s.Add(e, body.ID()); err != nil {
						b.Fatal(err)
					}
				}
				if i%2 == 0 {
					if _, err := s.Add(e, marker.ID()); err != nil {
						b.Fatal(err)
					}
				}
			}
			tail := s.ID(s.At(s.Len() - 9))
			rare := []*core.ComponentSchema{body.Schema()}
			dense := []*core.ComponentSchema{marker.Schema()}
			missing := []*core.ComponentSchema{{ID: world.EditorInfoComponentID}}
			for _, tc := range []struct {
				label       string
				with        []*core.ComponentSchema
				after       uuid.UUID
				limit, want int
			}{
				{"miss", missing, uuid.UUID{}, n, 0},
				{"rare", rare, uuid.UUID{}, n, n / 1000},
				{"join", []*core.ComponentSchema{marker.Schema(), body.Schema()}, uuid.UUID{}, n, n / 2000},
				{"dense", dense, uuid.UUID{}, n, n / 2},
				{"first", dense, uuid.UUID{}, 1, 1},
				{"tail", missing, tail, n, 0},
			} {
				b.Run(tc.label, func(b *testing.B) {
					f := findFilter{with: tc.with}
					b.ReportAllocs()
					for b.Loop() {
						got := 0
						f.candidates(a, tc.after, func(uuid.UUID) bool {
							got++
							return got < tc.limit
						})
						if got != tc.want {
							b.Fatalf("got %d entities, want %d", got, tc.want)
						}
					}
				})
			}
		})
	}
}
