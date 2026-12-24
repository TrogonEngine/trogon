package world_test

import "testing"

// BenchmarkRebuild10k propagates after a structural hierarchy change, as
// every tick that spawns, destroys or reparents an entity with a
// transform does: the depth-sorted sweep list is rebuilt, then swept.
func BenchmarkRebuild10k(b *testing.B) {
	s := benchStore(b, 10000)
	for b.Loop() {
		s.HierarchyChanged()
		s.Propagate()
	}
}
