//go:build !(js && wasm)

package main

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestBrazier(t *testing.T) {
	grid, err := brazier()
	if err != nil {
		t.Fatal(err)
	}
	if err := grid.Validate(); err != nil {
		t.Fatal(err)
	}
	// The fire is sparse. Storing the whole box would waste most of its
	// memory and change the cost of the liquid and smoke simulations.
	stored := len(grid.Points) / gfx.VolumeBrickPoints
	t.Logf("%d of %d bricks, %d packed bytes", stored, len(grid.Index), 4*(len(grid.Points)+len(grid.Index)))
	if stored == 0 || stored >= len(grid.Index) || grid.Temperature == 0 || grid.Emission == 0 {
		t.Fatal("expected a sparse emitting volume")
	}
	// Compare the two stored copies of every shared brick face. A single
	// mismatched sample can put a rectangular seam through a bright tongue.
	const n = gfx.VolumeBrick + 1
	x, y := int(grid.Bricks[0]), int(grid.Bricks[1])
	at := func(slot uint32, offset int) uint32 {
		if slot == 0 {
			return 0
		}
		return grid.Points[int(slot-1)*gfx.VolumeBrickPoints+offset]
	}
	for i, slot := range grid.Index {
		for axis, stride := range []int{1, x, x * y} {
			if i/stride%int(grid.Bricks[axis]) == 0 {
				continue
			}
			prev := grid.Index[i-stride]
			if slot == 0 && prev == 0 {
				continue
			}
			step := [3]int{1, n, n * n}
			for a := range n {
				for b := range n {
					k := a*step[(axis+1)%3] + b*step[(axis+2)%3]
					if at(slot, k) != at(prev, k+gfx.VolumeBrick*step[axis]) {
						t.Fatalf("brick %d has a seam on axis %d", i, axis)
					}
				}
			}
		}
	}
}
