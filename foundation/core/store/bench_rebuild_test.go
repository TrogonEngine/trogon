package store_test

import "testing"

// BenchmarkRebuild10k signals a possible hierarchy edit each tick.
// No link changes, so this measures a parent scan and propagation.
func BenchmarkRebuild10k(b *testing.B) {
	s := benchStore(b, 10000)
	for b.Loop() {
		s.HierarchyChanged()
		s.Propagate()
	}
}
