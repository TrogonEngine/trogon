package scene3d

import (
	"math"
	"testing"
)

func TestOrthoPickingAndVisibility(t *testing.T) {
	s := New().Scene()
	c := s.OrthographicCamera(4)
	c.Position = Vec3{0, 0, 4}
	g, err := Triangles([]Vec3{{0, 0, 0}, {2, 0, 0}, {0, 2, 0}}, nil, []Vec2{{0, 0}, {1, 0}, {0, 1}}, []uint32{0, 1, 2})
	if err != nil {
		t.Fatal(err)
	}
	o := Mesh(g, nil)
	s.Add(o)
	h, ok := s.Raycast(.125, .25, 2)
	if !ok || h.Object != o || h.Face != 0 || h.Point != (Vec3{.5, .5, 0}) || h.Normal != (Vec3{0, 0, 1}) || h.UV != (Vec2{.25, .25}) || h.Barycentric != (Vec3{.5, .25, .25}) {
		t.Fatalf("bad hit %+v", h)
	}
	for _, reverse := range []bool{false, true} {
		p := c.projection(2, reverse)
		x := p.Mul4x1(c.view().Mul4x1(h.Point.Vec4(1)))
		if x[0] != .125 || x[1] != .25 || math.Abs(float64(x[2])) > 1 || x[3] != 1 {
			t.Fatal(x)
		}
	}
	volume := frustum(c.projection(2, false).Mul4(c.view()))
	if !volume.contains(Vec3{}, Vec3{1, 1, 1}) || volume.contains(Vec3{5, 1, 1}, Vec3{7, 3, 3}) {
		t.Fatal("frustum intersection")
	}
	c.Zoom(.5)
	c.Pan(.25, 0)
	if c.OrthoHeight != 2 || c.Position[0] != -.5 {
		t.Fatal("orthographic camera scaling")
	}
	s.PerspectiveCamera(45)
	if c.OrthoHeight != 0 {
		t.Fatal("perspective")
	}
	o.Levels = []LOD{{3, Box(1, 1, 1)}}
	s.drawables(func(d drawItem) {
		if d.geometry != o.Levels[0].Geometry {
			t.Fatal("wrong level")
		}
	})
	c.Position = Vec3{0, 0, 2}
	s.drawables(func(d drawItem) {
		if d.geometry != g {
			t.Fatal("wrong level")
		}
	})
}

func TestSpatialIndexAndGeneratedLevels(t *testing.T) {
	s := New().Scene()
	s.Camera.Position = Vec3{0, 0, 6}
	g := Sphere(1, 48)
	o := Mesh(g, nil)
	o.Scale = Vec3{-2, 1, 1.5}
	s.Add(o)
	h, ok := s.Raycast(0, 0, 1)
	if !ok || g.tree == nil || math.Abs(float64(h.Distance-4.5)) > .03 {
		t.Fatal("scaled BVH hit", h)
	}
	o.Levels = g.AutoLOD(4, 80, 3)
	if len(o.Levels) == 0 || o.Levels[0].Geometry.Triangles() >= g.Triangles() {
		t.Fatal("expected simplified levels")
	}
}
