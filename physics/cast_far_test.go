package physics

import (
	"math/rand/v2"
	"testing"
)

// A long cast meets a registered compound as it does any other shape.
func TestLongCastsMeetCompounds(t *testing.T) {
	s := boxShape(1, vec3{}, vec3{2, 2, 2}, ident())
	sp := newSpace([]shape{s}, nil, nil)
	if _, err := SetCompound(sp, s.id, Compound{{Hull: proxyHull(t, hullBox(s.half))}}); err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewPCG(9, 2))
	for _, far := range []float32{100, 400, 1000} {
		var miss [3]int
		for range 500 {
			d, _ := normalize(vec3{r.Float32() - .5, r.Float32() - .5, r.Float32() - .5})
			o := scale(d, -far*(.2+.75*r.Float32()))
			h, a := sp.SphereCast(o, .1, d, far, 1)
			_, b := sp.CapsuleCast(o, add(o, vec3{0, .5, 0}), .1, d, far, 1)
			_, c := sp.BoxCast(o, ident(), vec3{.1, .1, .1}, d, far, 1)
			for i, ok := range []bool{a, b, c} {
				if !ok {
					miss[i]++
				}
			}
			if near := length(o) - 4; a && !(h.Distance > near && h.Distance < near+3) {
				t.Fatalf("sphere from %v: %+v", o, h)
			}
		}
		if miss != [3]int{} {
			t.Errorf("casts of %v m: missed by %d spheres, %d capsules, %d boxes of 500", far, miss[0], miss[1], miss[2])
		}
	}
}
