package world_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	cw "github.com/trogonengine/trogon/contracts/world"
	"github.com/trogonengine/trogon/contracts/world/worldtest"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/plugins/world"
)

// benchStore builds n entities with a transform and a body, in a hierarchy
// four levels deep.
func benchStore(b *testing.B, n int) *world.Store {
	b.Helper()
	s := world.NewStore(worldtest.NewTypes())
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

func BenchmarkSave10k(b *testing.B) {
	s := benchStore(b, 10000)
	var buf []byte
	for b.Loop() {
		buf = cw.AppendWorld(buf[:0], s, core.SavePersist)
	}
}
