package physics

import (
	"math"
	"math/rand"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

// everyAxis is contact without its shortcuts.
func everyAxis(a, b polytope, margin float32) (vec3, float32, bool) {
	axes := append(append([]vec3(nil), a.normals...), b.normals...)
	for _, e := range a.edges {
		for _, f := range b.edges {
			axes = append(axes, cross(e, f))
		}
	}
	best := float32(math.Inf(1))
	var normal vec3
	for _, n := range axes {
		axis, l := normalize(n)
		if l == 0 {
			continue
		}
		al, ah := a.project(axis)
		bl, bh := b.project(axis)
		if al-bh > margin || bl-ah > margin {
			return vec3{}, 0, false
		}
		if d := bh - al; d < best {
			best, normal = d, axis
		}
		if d := ah - bl; d < best {
			best, normal = d, neg(axis)
		}
	}
	return normal, best, true
}

// Skipping axes must not change a contact. Only a gap that the bounds show
// to be wider than the margin may be dropped.
func TestContactSkipsNoAxis(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	f := func() float32 { return 2*r.Float32() - 1 }
	var hulls []*ConvexHull
	for _, n := range []int{4, 6, 8, 16, 32} {
		for range 4 {
			size := vec3{.1 + r.Float32(), .1 + r.Float32(), 1}
			var points []mgl32.Vec3
			for range n {
				p, _ := normalize(vec3{f(), f(), f()})
				points = append(points, mgl32.Vec3{p[0] * size[0], p[1] * size[1], p[2]})
			}
			if h, err := NewConvexHull(points); err == nil {
				hulls = append(hulls, h)
			}
		}
	}
	turn := func() quat { return normQuat(quat{W: f(), V: vec3{f(), f(), f()}}) }
	var sa, sb hullScratch
	touching := 0
	for i := range 3000 {
		a, _ := sa.pose(hulls[r.Intn(len(hulls))], vec3{}, turn())
		b, _ := sb.pose(hulls[r.Intn(len(hulls))], scale(vec3{f(), f(), f()}, 1.6), turn())
		margin := []float32{0, .02, .1}[i%3]
		wn, wd, wok := everyAxis(a, b, margin)
		n, d, ok := a.contact(b, margin)
		if wok {
			touching++
		}
		if n != wn || d != wd || ok != wok {
			if wok && !ok && wd < 0 {
				continue
			}
			t.Fatalf("pair %d: %v %v %v, want %v %v %v", i, n, d, ok, wn, wd, wok)
		}
	}
	if touching < 300 {
		t.Fatalf("only %d pairs touch", touching)
	}
}
