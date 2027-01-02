package scene3d

import (
	"bytes"
	"context"
	"math"
	"slices"
	"testing"

	"github.com/qmuntal/gltf"
)

func TestPrimitiveTopology(t *testing.T) {
	p := []Vec3{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}, {1, 1, 0}}
	c := []Color{RGB(0xff0000), RGB(0xff7700), RGB(0x224455), RGB(0xffffff)}
	for _, tc := range []struct {
		mode          Primitive
		points, lines int
	}{{PointList, 4, 0}, {LineList, 0, 2}, {LineLoop, 0, 4}, {LineStrip, 0, 3}} {
		t.Run(tc.mode.String(), func(t *testing.T) {
			ids := []uint32{3, 0, 2, 1}
			g, err := NewPrimitive(tc.mode, p, c, ids)
			if err != nil {
				t.Fatal(err)
			}
			n := tc.points + tc.lines
			if g.Triangles() != 0 || g.Points() != tc.points || g.Lines() != tc.lines {
				t.Fatal("incorrect counts")
			}
			v, i, w := g.drawBuffers()
			if w != 18 || len(i) != n*6 || len(v) != n*4*w || Color(v[14:18]) != c[3] {
				t.Fatal("invalid upload")
			}
			a, b := g.endpoints(n - 1)
			if tc.mode == LineLoop && (a != 1 || b != 3) {
				t.Fatal("open loop")
			}
			if Vec3(v[(n-1)*4*w+3:][:3]) != p[b].Sub(p[a]) {
				t.Fatal("wrong segment vector")
			}
			ids[0] = 0
			if g.indices[0] != 3 {
				t.Fatal("indices were aliased")
			}
			m := Paint(0xabcdef)
			m.PointSize, m.LineWidth = 9, 5
			o := Mesh(g, m)
			for _, format := range []string{"glb", "gltf"} {
				var dst bytes.Buffer
				var l Loader
				if err := l.Export(o, format, &dst); err != nil {
					t.Fatal(err)
				}
				root, err := l.codec(format, nil).Decode(context.Background(), dst.Bytes())
				if err != nil {
					t.Fatal(err)
				}
				found := false
				root.Visit(func(part *Object) {
					if part.Geometry == nil {
						return
					}
					found = true
					a := part.Geometry
					if a.Primitive() != tc.mode || !slices.Equal(a.indices, g.indices) || !slices.Equal(a.colors, g.colors) || part.Material.PointSize != 9 || part.Material.LineWidth != 5 {
						t.Errorf("lost %s attributes", format)
					}
				})
				if !found {
					t.Fatal("lost geometry")
				}
			}
			if err := o.WriteSTL(&bytes.Buffer{}); err == nil {
				t.Fatal("empty STL")
			}
		})
	}
	for _, mode := range []Primitive{PointList, LineList, LineLoop, LineStrip} {
		root, err := DecodeGLB(quantizedQuad(t, gltf.PrimitiveMode(mode), nil))
		if err != nil {
			t.Fatal(err)
		}
		root.Visit(func(o *Object) {
			if o.Geometry != nil && (o.posed().Primitive() != mode || o.posed().point(0)[2] != .5) {
				t.Fatal("deformation lost")
			}
		})
	}
}

func TestPrimitiveBatches(t *testing.T) {
	s := New().Scene()
	indices := make([]uint32, primitivesPerUpload+3)
	for i := range indices {
		indices[i] = uint32(i % 3)
	}
	g, err := NewPrimitive(LineLoop, []Vec3{{}, {1, 0, 0}, {2, 0, 0}}, nil, indices)
	if err != nil {
		t.Fatal(err)
	}
	s.Add(Mesh(g, nil))
	var parts []*Geometry
	for frame := range 2 {
		var stats Stats
		n := 0
		s.renderItems(func(d drawItem, pose *Geometry) {
			part := d.geometry
			if pose != nil || part.Lines() > primitivesPerUpload {
				t.Fatal("oversized upload or unexpected deformation")
			}
			if frame == 0 {
				parts = append(parts, part)
			} else if parts[n] != part {
				t.Fatal("lost upload cache")
			}
			for i := range part.Lines() {
				a, b := part.endpoints(i)
				x, y := g.endpoints(stats.Lines + i)
				if a != x || b != y {
					t.Fatal("split lost an endpoint")
				}
			}
			stats.addGeometry(part, 1)
			n++
		})
		if n != 2 || stats.Instances != 1 || stats.Lines != len(indices) {
			t.Fatal("incorrect batch counts", stats)
		}
	}
}

func TestPrimitiveErrors(t *testing.T) {
	for _, tc := range []struct {
		mode    Primitive
		indices []uint32
	}{
		{PointList, []uint32{}}, {LineList, []uint32{0, 0, 0}}, {LineLoop, []uint32{0}}, {LineStrip, []uint32{0, 2}},
		{TriangleList, []uint32{0, 1, math.MaxUint32}}, {Primitive(250), nil},
	} {
		if _, err := NewPrimitive(tc.mode, []Vec3{{}, {}}, nil, tc.indices); err == nil {
			t.Fatalf("accepted %v", tc)
		}
	}
	if _, err := NewPrimitive(PointList, []Vec3{{}}, []Color{{float32(math.NaN())}}, nil); err == nil {
		t.Fatal("invalid color")
	}
	if _, err := NewPrimitive(PointList, []Vec3{{}}, []Color{{}, {}}, nil); err == nil {
		t.Fatal("invalid color count")
	}
	if (&Material{PointSize: -1}).Validate() == nil || (&Material{LineWidth: float32(math.Inf(1))}).Validate() == nil {
		t.Fatal("invalid size")
	}
}

func TestPrimitivePicking(t *testing.T) {
	s := New().Scene()
	s.Camera = Camera{Target: Vec3{0, 0, -1}, Near: .1, Far: 12, FOV: 90}
	m := Paint(0xff7700)
	m.PointSize, m.LineWidth = 10, 6
	p, _ := NewPrimitive(PointList, []Vec3{{0, 0, -2}, {0, 0, -1}}, nil, nil)
	points := Mesh(p, m)
	s.Add(points)
	if h, ok := s.RaycastViewport(.049, .098, 200, 100); !ok || h.Face != 1 || h.Distance < 1 || h.Primitive != PointList {
		t.Fatal("point corner", h)
	}
	if _, ok := s.RaycastViewport(.051, 0, 200, 100); ok {
		t.Fatal("point overflow")
	}
	if _, ok := s.RaycastViewport(.049, 0, 400, 200); ok {
		t.Fatal("point grew on resize")
	}
	points.Remove()
	g, err := primitiveGeometry(LineList, []Vec3{{-1, 0, -1}, {3, 0, -3}}, nil, []Vec2{{0, 0}, {1, 1}}, []uint32{0, 1})
	if err != nil {
		t.Fatal(err)
	}
	line := Mesh(g, m)
	s.Add(line)
	h, ok := s.RaycastViewport(0, .059, 200, 100)
	if !ok || h.Point.Sub(Vec3{0, 0, -1.5}).Len() > 1e-5 || absSize(h.UV[0]-.25) > 1e-5 || h.Primitive != LineList {
		t.Fatal("perspective-correct hit", h)
	}
	for _, v := range []Vec2{{0, .061}, {.51, 0}, {-.51, 0}} {
		if _, ok := s.RaycastViewport(v[0], v[1], 200, 100); ok {
			t.Fatal("outside segment", v)
		}
	}
	line.Geometry, _ = NewPrimitive(LineStrip, []Vec3{{-1, 0, 1}, {1, 0, -3}}, nil, nil)
	if _, ok := s.RaycastViewport(0, 0, 200, 100); !ok {
		t.Fatal("near-plane crossing")
	}
	line.Hidden = true
	s.Add(points)
	s.Camera.OrthoHeight = 4
	s.Camera.Aspect = 1
	points.Position[0] = 1
	s.viewportHeight = 100
	if h, ok := s.Raycast(.54, 0, 2); !ok || h.Object != points {
		t.Fatal("orthographic pick")
	}
	s.Camera.Far = .5
	if _, ok := s.Raycast(.5, 0, 2); ok {
		t.Fatal("picked beyond far plane")
	}
	if len(s.primitiveSurfaces) != 1 || m.Unlit || !points.CastShadow {
		t.Fatal("modified shared source material or leaked variants")
	}
}

func TestOBJPointsLines(t *testing.T) {
	text := "v 0 0 0 1 0 0\nv 1 0 0 0 1 0\nv 0 1 0 0 0 1\nvt 0.5 0.3\np -1 -2\nl 1/1 2 3 1/1\nf 1 2 3\n"
	for range 2 {
		root, err := DecodeOBJ(context.Background(), []byte(text), nil)
		if err != nil {
			t.Fatal(err)
		}
		var stats Stats
		root.Visit(func(o *Object) {
			if o.Geometry != nil {
				stats.addGeometry(o.Geometry, 1)
			}
		})
		if stats.Triangles != 1 || stats.Lines != 3 || stats.Points != 2 || root.children[0].Geometry.colors[0] != [4]float32{0, 0, 1, 1} {
			t.Fatal(stats)
		}
		var b bytes.Buffer
		if err := root.WriteOBJ(&b); err != nil {
			t.Fatal(err)
		}
		text = b.String()
	}
	for _, s := range []string{"l 1", "l 1 3", "p", "p 0"} {
		if _, err := DecodeOBJ(context.Background(), []byte("v 0 0 0\n"+s), nil); err == nil {
			t.Fatal(s)
		}
	}
}
