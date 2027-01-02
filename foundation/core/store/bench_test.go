package store_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// benchStore builds n entities with a transform and a body, in a hierarchy
// four levels deep.
func benchStore(b *testing.B, n int) *store.Store {
	b.Helper()
	s := store.NewStore(worldtest.NewTypes())
	for i := range n {
		e, _ := s.Spawn(worldtest.ID(i))
		tr, _ := s.Add(e, cw.TransformComponentID)
		tr.(*cw.Transform).Position = mgl32.Vec3{float32(i), 0, 0}
		if i >= 4 {
			p, _ := s.Add(e, cw.ParentComponentID)
			p.(*cw.Parent).Entity = worldtest.ID(i / 4)
		}
		_, _ = s.Add(e, worldtest.BodyComponentID)
	}
	s.Propagate()
	return s
}

func BenchmarkPropagate10k(b *testing.B) {
	s := benchStore(b, 10000)
	for b.Loop() {
		s.Propagate()
	}
}

func BenchmarkHashStore10k(b *testing.B) {
	s := benchStore(b, 10000)
	for b.Loop() {
		h := core.NewStateHasher(0)
		cw.HashStore(s, &h)
	}
}

func BenchmarkGet(b *testing.B) {
	s := benchStore(b, 1000)
	e := s.At(500)
	for b.Loop() {
		_ = s.Get(e, worldtest.BodyComponentID)
	}
}

// BenchmarkViewGet reads a component through a read view, as systems do.
func BenchmarkViewGet(b *testing.B) {
	s := benchStore(b, 1000)
	e := s.At(500)
	v := cw.Read[worldtest.Body](nil, s)
	for b.Loop() {
		_ = v.Get(e)
	}
}

func BenchmarkSave10k(b *testing.B) {
	s := benchStore(b, 10000)
	var buf []byte
	for b.Loop() {
		buf = cw.AppendWorld(buf[:0], s, core.SavePersist)
	}
}

// BenchmarkStateCopy10k is what a checkpoint costs, each rollback tick.
func BenchmarkStateCopy10k(b *testing.B) {
	s := benchStore(b, 10000)
	var c cw.StateCopy
	for b.Loop() {
		c.Take(s, core.SnapshotPersist)
	}
}

// BenchmarkSceneReads visits stable IDs spread across different archetypes.
// Name is sparse, Transform is present on every entity, Body is game defined.
func BenchmarkSceneReads(b *testing.B) {
	s := benchStore(b, 10_000)
	for i := 0; i < s.Len(); i += 2 {
		p, err := s.Add(s.At(i), cw.NameComponentID)
		if err != nil {
			b.Fatal(err)
		}
		p.(*cw.Name).Text = core.MustText("Box")
	}
	for _, tc := range []struct {
		name string
		id   core.ComponentID
		want int
	}{
		{"name", cw.NameComponentID, 5000},
		{"pose", cw.TransformComponentID, 10000},
		{"body", worldtest.BodyComponentID, 10000},
	} {
		b.Run(tc.name, func(b *testing.B) {
			for b.Loop() {
				got := 0
				for i := range s.Len() {
					if s.Get(s.At(i), tc.id) != nil {
						got++
					}
				}
				if got != tc.want {
					b.Fatalf("got %d, want %d", got, tc.want)
				}
			}
		})
	}
}

// BenchmarkWorldTransform measures the live path before propagation, when
// the last computed global pose may be stale.
func BenchmarkWorldTransform(b *testing.B) {
	s := store.NewStore(worldtest.NewTypes())
	var chain [16]cw.Entity
	for i := range chain {
		e, err := s.Spawn(worldtest.ID(i))
		if err != nil {
			b.Fatal(err)
		}
		chain[i] = e
		if _, err := s.Add(e, cw.TransformComponentID); err != nil {
			b.Fatal(err)
		}
		if i > 0 {
			p, err := s.Add(e, cw.ParentComponentID)
			if err != nil {
				b.Fatal(err)
			}
			p.(*cw.Parent).Entity = worldtest.ID(i - 1)
		}
	}
	for _, tc := range []struct {
		name  string
		level int
	}{{"root", 0}, {"child", 1}, {"four", 3}, {"sixteen", 15}} {
		b.Run(tc.name, func(b *testing.B) {
			e := chain[tc.level]
			for b.Loop() {
				if _, ok := cw.WorldTransform(s, e); !ok {
					b.Fatal("missing transform")
				}
			}
		})
	}
}
