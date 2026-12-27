package dynamicgi

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

// A grid that moved by whole cells keeps every probe that stayed in place, and
// the others take the closest one.
func TestCarryPlan(t *testing.T) {
	grid := func(x float32) Region {
		return Region{Min: mgl32.Vec3{x - 2, 0, 0}, Max: mgl32.Vec3{x + 2, 1, 1}, Res: [3]int{5, 2, 2}}
	}
	plan := carryPlan(nil, []Region{grid(0)}, []Region{grid(2)}, false)
	for i, word := range plan {
		x := i % 5
		want := uint32(i-x+min(x+2, 4)) + 1
		if x <= 2 {
			want |= carryExact
		}
		if word != want {
			t.Errorf("probe %d comes from %x, want %x", i, word, want)
		}
	}
	for i, word := range carryPlan(nil, []Region{grid(0)}, []Region{grid(2)}, true) {
		if (word == 0) != (i%5 > 2) {
			t.Errorf("probe %d with authored light comes from %x", i, word)
		}
	}
	for i, word := range carryPlan(nil, []Region{grid(0)}, []Region{grid(20)}, false) {
		if word != 0 {
			t.Errorf("probe %d far away comes from %x", i, word)
		}
	}
	// A wider grid covers what the finer one left, with other walls in reach.
	wide := Region{Min: mgl32.Vec3{-8, 0, 0}, Max: mgl32.Vec3{8, 1, 1}, Res: [3]int{5, 2, 2}}
	if word := carryPlan(nil, []Region{grid(0), wide}, []Region{grid(2)}, false)[4]; word != 20+3+1 {
		t.Errorf("the last probe comes from %x", word)
	}
}
