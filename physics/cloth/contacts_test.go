package cloth

import (
	"slices"
	"testing"
)

func TestCrossPanelContact(t *testing.T) {
	// The fourth point hits face interiors and edges, far from any corner.
	for _, p := range []V{{.3, .4, .01}, {.3, .4, -.01}, {.3, .4, 0}, {.5, -.01, 0}, {.51, .51, 0}} {
		pos := []V{{}, {1, 0, 0}, {0, 1, 0}, p}
		start := slices.Clone(pos)
		var solver Solver
		solver.Project(pos, []bool{true, true, true, false}, nil, nil, nil, [][3]int{{0, 1, 2}}, .05, 2)
		if !slices.Equal(start[:3], pos[:3]) || pos[3] == p {
			t.Fatal(pos)
		}
		w := closest(pos[3], pos[0], pos[1], pos[2])
		if d := pos[3].Sub(V{w[1], w[2], 0}).Len(); !(d >= .04999 && d < .05001) {
			t.Fatal("gap", d, pos)
		}
	}
}

func TestMovingPanelConservesCenter(t *testing.T) {
	pos := []V{{}, {1, 0, 0}, {0, 1, 0}, {.3, .4, .01}}
	var solver Solver
	solver.Project(pos, make([]bool, 4), nil, nil, nil, [][3]int{{0, 1, 2}}, .05, 1)
	var center V
	for _, x := range pos {
		center = center.Add(x)
	}
	if pos[0][2] >= 0 || pos[3][2] <= .01 || center.Sub(V{1.3, 1.4, .01}).Len() > 1e-6 {
		t.Fatal(pos)
	}
}

func net(n int) []V {
	pos := make([]V, n)
	for i := range n {
		pos[i] = V{float32(i%100-50) * .4, 0, float32(i/100-50) * .4}
	}
	return pos
}

func TestSpatialContacts(t *testing.T) {
	pos := net(10000)
	// On opposing sides of a cell boundary, with a pinned neighbour.
	pos[0] = V{-.001, 0, 0}
	pin := make([]bool, len(pos))
	pin[5050] = true
	var solver Solver
	solver.Project(pos, pin, nil, nil, nil, nil, .05, 1)
	if pos[5050] != (V{}) || pos[0][0] > -.04999 {
		t.Fatal(pos[0], pos[5050])
	}
	if allocs := testing.AllocsPerRun(4, func() { solver.Project(pos, pin, nil, nil, nil, nil, .05, 1) }); allocs != 0 {
		t.Fatal("steady-state allocations", allocs)
	}
}

func BenchmarkContacts10K(b *testing.B) {
	pos := net(10000)
	pin := make([]bool, len(pos))
	var s Solver
	s.Project(pos, pin, nil, nil, nil, nil, .05, 1)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		s.Project(pos, pin, nil, nil, nil, nil, .05, 1)
	}
}
