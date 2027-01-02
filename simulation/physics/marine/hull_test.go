package marine

import (
	"math"
	"testing"
)

func TestPanelLoads(t *testing.T) {
	p := []vec{{0, 0, 0}, {2, 0, 0}, {0, 2, 0}, {2, 2, 0}}
	w := vec{0, 0, 4}
	faces := [][3]int{{0, 1, 2}, {3, 1, 2}} // opposite windings
	load := SailLoad(p, nil, faces, w, vec{}, .1, 1)
	want := float32(.5 * 1.225 * 16 * 4)
	if load.Force.Sub(vec{0, 0, want}).Len() > .0001 || load.Torque.Sub(vec{want, -want, 0}).Len() > .0001 {
		t.Fatal(load)
	}
	if f := SailLoad(p, nil, faces, w.Mul(-1), vec{1, 1, 0}, .1, 1); f.Torque.Len() > .0001 || f.Force[2] >= 0 {
		t.Fatal(f)
	}
	prev := make([]vec, len(p))
	for i, v := range p {
		prev[i] = v.Sub(w.Mul(.1))
	}
	if f := SailLoad(p, prev, faces, w, vec{}, .1, 1); f.Force.Len() > 1e-6 {
		t.Fatal("moving with air", f)
	}
	p[0] = p[1]
	if f := SailLoad(p, nil, faces[:1], w, vec{}, .1, 1); f != (Load{}) {
		t.Fatal("degenerate panel", f)
	}
}

func TestWaveConservation(t *testing.T) {
	g, err := NewRippleGrid(33, 33, -8, -8, 0, .5, 4, 1.4)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := g.HeightAt(8.1, 0); ok {
		t.Fatal("outside")
	}
	moved := false
	for i := range 360 {
		var want float64
		if i < 180 {
			g.Displace(.25, .25, .1)
			g.Displace(8, 8, .02)
			want = .12
		}
		if i == 0 && g.Step(1) == nil {
			t.Fatal("accepted long tick")
		}
		if err := g.Step(1.0 / 30); err != nil {
			t.Fatal(err)
		}
		if i < 50 {
			if x, _ := g.HeightAt(2, 2); x > .0001 {
				moved = true
			}
		}
		var volume float64
		for _, x := range g.height {
			volume += float64(x) * .25
		}
		if !(math.Abs(volume-want) < .0001) {
			t.Fatalf("tick %d displaced %v m³ instead of %v", i, volume, want)
		}
	}
	if !moved {
		t.Fatal("wave did not propagate")
	}
	for _, x := range g.height {
		if math.Abs(float64(x)) > .001 {
			t.Fatal("failed to settle")
		}
	}
}
