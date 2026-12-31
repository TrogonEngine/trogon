package scene3d

import (
	"testing"

	"golang.org/x/image/font/gofont/goregular"
)

func TestContourAndText(t *testing.T) {
	g, err := ExtrudeContours([][]Vec2{{{-2, -2}, {2, -2}, {2, 2}, {-2, 2}}, {{-1, -1}, {1, -1}, {1, 1}, {-1, 1}}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	s := New().Scene()
	s.OrthographicCamera(4)
	s.Camera.Position = Vec3{0, 0, 5}
	s.Add(Mesh(g, nil))
	if h, _ := s.Pick(0, 0, 1); h != nil {
		t.Fatal("filled hole")
	}
	if h, _ := s.Pick(.75, 0, 1); h == nil {
		t.Fatal("missing surface")
	}
	text, e := TextGeometry(goregular.TTF, "Trogon 3D", 1, .12)
	if e != nil || text.Triangles() < 40 {
		t.Fatal("font", e)
	}
}
func TestPatch(t *testing.T) {
	a := SplineAxis{1, []float32{0, 0, 1, 1}}
	g, e := NURBSSurface([]Vec4{{0, 0, 0, 1}, {1, 0, 0, 1}, {0, 1, 0, 1}, {1, 1, 1, 2}}, a, a, 2, 2)
	if e != nil || g.Triangles() != 8 || !g.point(4).ApproxEqual(Vec3{.6, .6, .4}) {
		t.Fatal("rational patch", e)
	}
	l, e := Line([]Vec3{{0, 0, 0}, {2, 0, 0}, {2, 2, 0}}, .1, .75, .25, nil)
	if e != nil || len(l.children) != 4 {
		t.Fatal("dashes", e)
	}
}
func TestDragAndBillboards(t *testing.T) {
	s := New().Scene()
	s.OrthographicCamera(4)
	s.Camera.Position = Vec3{4, 0, 0}
	o := Points([]Vec3{{}}, 1, nil)
	o.Scale = Vec3{2, 2, 2}
	s.Add(o)
	hit, ok := s.Raycast(0, 0, 1)
	if !ok {
		t.Fatal("sprite")
	}
	d := s.Camera.BeginDrag(hit)
	if !d.Move(&s.Camera, 0, .5, 1, Vec3{}) || hit.Object.Position[1] != .5 {
		t.Fatal("parent-space drag")
	}
	d.Cancel()
	if hit.Object.Position != (Vec3{}) {
		t.Fatal("cancel")
	}
	s.Camera.Trackball(Vec2{}, Vec2{.3, .5})
	s.Camera.FirstPerson(Vec3{0, 0, 1}, .1, .2)
	s.Camera.Fly(Vec3{1, 2, 3}, .1, .2, .3)
	for _, v := range s.Camera.view() {
		if !finite(v) {
			t.Fatal("invalid camera")
		}
	}
}
