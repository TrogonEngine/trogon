package scene3d

import (
	"math"
	"testing"

	"github.com/trogonengine/trogon/presentation/text/shape"
	"golang.org/x/image/font/gofont/goregular"
)

func TestShapedGeometry(t *testing.T) {
	for _, text := range []string{"Trogon 3D", "سلام", "שָׁלוֹם 42", "नमस्ते", "cafe\u0301", "AV שלום 2026"} {
		g, err := TextGeometry(goregular.TTF, text, 1, .12)
		if err != nil {
			t.Errorf("%q: %v", text, err)
			continue
		}
		lo, hi, _ := Mesh(g, nil).Bounds()
		if !(hi[0] > lo[0] && hi[1] > 0 && hi[2] > .05 && lo[2] < -.05) {
			t.Errorf("%q bad bounds: %v..%v", text, lo, hi)
		}
	}
	single, err := TextGeometry(goregular.TTF, "A", 1, .2)
	if err != nil {
		t.Fatal(err)
	}
	a, b, _ := Mesh(single, nil).Bounds()
	pair, err := TextGeometry(goregular.TTF, "A\r\nA", 1, .2)
	if err != nil {
		t.Fatal(err)
	}
	c, d, _ := Mesh(pair, nil).Bounds()
	if !b.ApproxEqualThreshold(d, .0001) || math.Abs(float64(a[1]-c[1]-1.2)) > .0001 || pair.Triangles() != 2*single.Triangles() {
		t.Fatal(a, b, c, d)
	}
	line := shape.Layout("שלום", 128, false)
	if !line.RTL() {
		t.Fatal("direction")
	}
	g, err := TextLineGeometry(line, 1./128, .2)
	if err != nil {
		t.Fatal(err)
	}
	lo, hi, _ := Mesh(g, nil).Bounds()
	if math.Abs(float64(hi[0]-lo[0])-line.Width()/128) > .25 {
		t.Fatal("advance mismatch")
	}
	if _, err = TextGeometry(goregular.TTF, "  \n ", 1, 1); err == nil {
		t.Fatal("blank text")
	}
}

// Overlap stays solid for same-winding contours, but reversing a nested
// contour cuts a hole. Count front and side area to catch internal walls.
func TestGlyphWinding(t *testing.T) {
	rect := func(x, y, w, h float32) []Vec2 { return []Vec2{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}} }
	for _, tc := range []struct {
		rings           [][]Vec2
		area, perimeter float32
	}{
		{[][]Vec2{rect(0, 0, 2, 2), rect(1, 0, 2, 2)}, 6, 10},
		{[][]Vec2{rect(0, 0, 3, 3), rect(1, 1, 1, 1)}, 9, 12},
		{[][]Vec2{rect(0, 0, 3, 3), rect(1, 2, 1, -1)}, 8, 16},
		{[][]Vec2{rect(0, 0, 2, 1), rect(0, 1, 2, 1)}, 4, 8},
	} {
		var g Geometry
		if err := g.outline(tc.rings, 1, true); err != nil {
			t.Fatal(err)
		}
		var front, walls float32
		for i := 0; i < len(g.indices); i += 3 {
			a, b, c := g.point(g.indices[i]), g.point(g.indices[i+1]), g.point(g.indices[i+2])
			n := b.Sub(a).Cross(c.Sub(a))
			if n[2] > 0 {
				front += n[2] * .5
			}
			if n[2] == 0 {
				walls += n.Len() * .5
			}
		}
		if front != tc.area || walls != tc.perimeter {
			t.Fatalf("area %v, wall area %v for %+v", front, walls, tc)
		}
	}
}
