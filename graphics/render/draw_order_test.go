package render

import (
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Reuse one renderer and change one input at a time. In particular,
// packet indices need not be contiguous after visibility filtering.
func TestDrawGroupTransitions(t *testing.T) {
	var d drawGroups
	var meshes [3]mesh
	keys := []groupKey{
		{mesh: 3, tail: 1 << 32}, {mesh: 1, material: 9},
		{mesh: 1, material: 4}, {mesh: 2, sub: 1 << 63},
	}
	of := []int{0, 1, 2, 3, 2, 0}
	packet := []int32{1, 3, 5, 7, 8, 10}
	check := func() {
		t.Helper()
		d.reset()
		for _, g := range of {
			k := keys[g]
			d.add(&meshes[k.mesh-1], k)
		}
		sorted := slices.Clone(packet)
		d.sort(sorted)
		positions := make([]int, len(of))
		for i := range positions {
			positions[i] = i
		}
		slices.SortStableFunc(positions, func(a, b int) int { return compareGroupKeys(keys[of[a]], keys[of[b]]) })
		batch := 0
		for i, j := range positions {
			if sorted[i] != packet[j] {
				t.Fatalf("slot %d = %d, want %d", i, sorted[i], packet[j])
			}
			if i+1 == len(of) || keys[of[positions[i+1]]] != keys[of[j]] {
				if len(d.groups) > 1 && d.groupEnd(batch) != i+1 {
					t.Fatalf("batch %d ends at %d, want %d", batch, d.groupEnd(batch), i+1)
				}
				batch++
			}
		}
		if batch != len(d.groups) {
			t.Fatal("wrong batch count", batch, len(d.groups))
		}
	}
	check()
	check()
	packet[5] = 12
	check()
	of[4] = 0
	check()
	keys[2].material = gfx.MaterialID(12)
	check()
	keys[2].material = 9
	check()
	of, packet = of[:1], packet[:1]
	check()
	of, packet = of[:6], packet[:6]
	check()
}
