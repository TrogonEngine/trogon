package physics

import (
	"math/rand/v2"
	"testing"
)

// A ray at the edge that two triangles of a mesh share hits one of them.
func TestRayHitsSharedEdges(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for _, w := range []float32{1, 4, 20} {
		miss := 0
		for range 4000 {
			q := randomQuat(r)
			at := vec3{float32(r.IntN(100)), 0, float32(r.IntN(100))}
			m := cubeMesh(1, vec3{}, vec3{w / 2, w / 2, w / 2})
			for i := range m {
				m[i].a, m[i].b, m[i].c = add(at, rotate(q, m[i].a)), add(at, rotate(q, m[i].b)), add(at, rotate(q, m[i].c))
				m[i].bounds()
			}
			sp := newSpace(m, nil, nil)
			x := (r.Float32() - .5) * w * .9
			for _, y := range []float32{0, x, -x} {
				p := add(at, rotate(q, vec3{y, x * min(1, abs(y)*1e9), -w / 2}))
				fw := rotate(q, vec3{0, 0, 1})
				if h, ok := sp.RayCast(madd(p, fw, -w), fw, 5*w, 1); !ok || h.Distance > w*1.1 {
					miss++
				}
			}
		}
		if miss > 0 {
			t.Errorf("cube of %v m: %d of 12000 rays went through its face", w, miss)
		}
	}
}
