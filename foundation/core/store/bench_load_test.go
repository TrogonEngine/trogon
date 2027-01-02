package store_test

import (
	"fmt"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func BenchmarkLoadEntities(b *testing.B) {
	for _, n := range []int{55, 10000} {
		src := benchStore(b, n)
		types := src.Types()
		sc := world.Capture(src, core.ScenePersist)
		data := world.AppendWorld(nil, src, core.SnapshotPersist)
		var state world.StateCopy
		state.Take(src, core.SnapshotPersist)
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			for _, tc := range []struct {
				name string
				load func(world.Store) error
			}{
				{"scene", func(s world.Store) error { _, err := world.Instantiate(s, sc, core.ScenePersist); return err }},
				{"snapshot", func(s world.Store) error { return world.LoadWorld(s, data, core.SnapshotPersist) }},
				{"restore", state.Restore},
			} {
				b.Run(tc.name, func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						s := store.NewStore(types)
						if err := tc.load(s); err != nil {
							b.Fatal(err)
						}
						if s.Len() != n {
							b.Fatalf("want %d entities, got %d", n, s.Len())
						}
					}
				})
			}
		})
	}
}

func BenchmarkPopulateMixed(b *testing.B) {
	types := worldtest.NewTypes()
	for _, n := range []int{55, 10000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				s := store.NewStore(types)
				for i := range n {
					e, err := s.Spawn(worldtest.ID(i))
					if err != nil {
						b.Fatal(err)
					}
					if _, err = s.Add(e, world.TransformComponentID); err != nil {
						b.Fatal(err)
					}
					if i%2 == 0 {
						if _, err = s.Add(e, worldtest.BodyComponentID); err != nil {
							b.Fatal(err)
						}
					}
					if i%3 == 0 {
						if _, err = s.Add(e, world.NameComponentID); err != nil {
							b.Fatal(err)
						}
					}
					if i%5 == 0 {
						if _, err = s.Add(e, worldtest.MarkerComponentID); err != nil {
							b.Fatal(err)
						}
					}
				}
				s.Propagate()
				if s.Len() != n {
					b.Fatal(s.Len())
				}
			}
		})
	}
}

// The command buffer is reused, as it is across levels.
func BenchmarkSpawnBatch(b *testing.B) {
	t := worldtest.NewTypes()
	for _, n := range []int{55, 10000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			var queue world.CommandBuffer
			run := func() {
				s := store.NewStore(t)
				for range n {
					r := queue.Spawn()
					queue.Add(r, world.TransformComponentID)
					queue.Add(r, worldtest.BodyComponentID)
				}
				queue.Flush(s, 1)
				s.Propagate()
				if s.Len() != n {
					b.Fatal(s.Len())
				}
			}
			run()
			b.ReportAllocs()
			for b.Loop() {
				run()
			}
		})
	}
}
