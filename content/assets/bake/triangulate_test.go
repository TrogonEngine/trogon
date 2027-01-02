package bake

import (
	"math"
	"testing"
)

func TestTriangulate(t *testing.T) {
	// An arrowhead: only one diagonal is inside.
	arrow := []vec3{{0, 0, 0}, {2, 0, 0}, {.3, .3, 0}, {0, 2, 0}}
	for _, tri := range triangulate(arrow) {
		if tri != [3]int{0, 1, 2} && tri != [3]int{0, 2, 3} && tri != [3]int{3, 0, 2} && tri != [3]int{1, 2, 0} && tri != [3]int{2, 3, 0} && tri != [3]int{2, 0, 1} {
			t.Errorf("cut to %v", tri)
		}
	}
	// A star of ten corners keeps its area.
	var star []vec3
	for i := range 10 {
		s, c := math.Sincos(float64(i) * math.Pi / 5)
		r := 1 - .6*float64(i%2)
		star = append(star, vec3{r * c, 0, r * s})
	}
	area := func(p []vec3) (sum float64) {
		for i := range p {
			a, b := p[i], p[(i+1)%len(p)]
			sum += (a[0]*b[2] - a[2]*b[0]) / 2
		}
		return sum
	}
	sum := 0.0
	for _, tri := range triangulate(star) {
		a := area([]vec3{star[tri[0]], star[tri[1]], star[tri[2]]})
		if a <= 0 {
			t.Errorf("the triangle %v is turned over", tri)
		}
		sum += a
	}
	if math.Abs(sum-area(star)) > 1e-9 {
		t.Errorf("the triangles cover %v of %v", sum, area(star))
	}
}
