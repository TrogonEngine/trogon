package store_test

import (
	"strconv"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

// BenchmarkFlushChurn runs one tick of entity churn in a 10k-entity world,
// as the world plugin does: a command buffer flush of n spawns, each with
// a body (and, with xf, a transform) and a field write, and n destroys of
// the entities the previous tick spawned, then a propagate. Without xf
// the churn leaves the transform hierarchy alone.
func BenchmarkFlushChurn(b *testing.B) {
	for _, xf := range []bool{false, true} {
		for _, n := range []int{64, 512, 2048} {
			b.Run("xf="+strconv.FormatBool(xf)+"/n="+strconv.Itoa(n), func(b *testing.B) { benchChurn(b, n, xf) })
		}
	}
}

func benchChurn(b *testing.B, n int, xf bool) {
	s := benchStore(b, 10000)
	var buf cw.CommandBuffer
	var prev []cw.Entity
	tick := func() {
		for _, e := range prev {
			buf.Destroy(cw.RefID(s.ID(e)))
		}
		for range n {
			r := buf.Spawn()
			buf.Add(r, worldtest.BodyComponentID)
			if xf {
				buf.Add(r, cw.TransformComponentID)
			}
			buf.Set(r, worldtest.BodyComponentID, 7, core.Float64Value(2))
		}
		spawns := s.SpawnCounter()
		buf.Flush(s, 1)
		s.Propagate()
		prev = prev[:0]
		for i := range n {
			e, _ := s.Lookup(cw.DeriveID(1, spawns+uint64(i)))
			prev = append(prev, e)
		}
	}
	tick()
	for b.Loop() {
		tick()
	}
}
