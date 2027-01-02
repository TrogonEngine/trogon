package physics

import (
	"github.com/go-gl/mathgl/mgl32"
	"reflect"
	"testing"
)

func TestHullExportAndDecomposition(t *testing.T) {
	points := []vec3{{5, 0, 0}, {6, 0, 0}, {5, 1, 0}, {5, 0, 1}, {5, 0, 1}}
	h, err := NewHull(points)
	if err != nil || len(h.Points) != 4 || len(h.Faces) != 4 {
		t.Fatalf("tetrahedron: %+v, %v", h, err)
	}
	for _, p := range h.Points {
		if p[0] < 5 || p[0] > 6 {
			t.Fatalf("lost object-space position %v", p)
		}
	}
	if _, err := NewHull(points[:3]); err == nil {
		t.Fatal("accepted planar input")
	}
	indices := []uint32{0, 1, 2, 0, 1, 3, 0, 2, 3, 1, 2, 3}
	first, err := DecomposeMesh(points, indices)
	if err != nil || len(first) != 1 {
		t.Fatalf("decompose: %+v, %v", first, err)
	}
	second, err := DecomposeMesh(points, indices)
	if err != nil || !reflect.DeepEqual(first, second) {
		t.Fatal("decomposition changed between runs")
	}
}
func TestCompoundQueriesRespectGap(t *testing.T) {
	left := shape{cvx: unitBox(), center: vec3{-3, 0, 0}, rot: ident()}
	right := shape{cvx: unitBox(), center: vec3{3, 0, 0}, rot: ident()}
	parts, err := compoundOf([]shape{left, right})
	if err != nil {
		t.Fatal(err)
	}
	s := shape{parts: parts, rot: ident()}
	s.bounds()
	if s.lo[0] != -4 || s.hi[0] != 4 {
		t.Fatalf("bounds %v %v", s.lo, s.hi)
	}
	hit, _, ok := s.rayCast(vec3{}, vec3{1, 0, 0}, 10)
	if !ok || abs(hit-2) > 1e-5 {
		t.Fatalf("first part at %v, hit %t", hit, ok)
	}
	if _, _, ok := s.rayCast(vec3{}, vec3{0, 1, 0}, 10); ok {
		t.Fatal("ray hit the gap")
	}
	probe := shape{radius: 0.25}
	probe.bounds()
	if shapesOverlap(&probe, &s) || shapesOverlap(&s, &probe) {
		t.Fatal("gap reported as a solid")
	}
	probe.a, probe.b = vec3{1.9, 0, 0}, vec3{1.9, 0, 0}
	probe.bounds()
	if !shapesOverlap(&probe, &s) || !shapesOverlap(&s, &probe) {
		t.Fatal("missed the right part")
	}
	var ps patches
	ps.pair(&s, &probe, 0)
	if ps.count == 0 {
		t.Fatal("no contacts with right part")
	}
}

// unitBox is the hull of a box of half extents 1, its corners in the order
// of hull.corner; a box takes its faces and edges from it.
func unitBox() *convex {
	var pts [8]mgl32.Vec3
	for k := range pts {
		for i := range 3 {
			pts[k][i] = float32((k>>i&1)*2 - 1)
		}
	}
	c, err := convexOf(pts[:])
	if err != nil || len(c.faces) != 6 || len(c.verts) != 8 {
		panic("physics: the unit box has no hull")
	}
	return c
}
