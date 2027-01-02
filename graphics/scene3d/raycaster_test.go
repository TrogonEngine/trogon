package scene3d

import (
	"math"
	"slices"
	"testing"
)

func TestRaycasterOrderAndLayers(t *testing.T) {
	s := New().Scene()
	s.Camera = Camera{Target: Vec3{0, 0, -1}, FOV: 90, Near: .25, Far: 8}
	g, err := Triangles([]Vec3{{-1, -1, 0}, {1, -1, 0}, {0, 1, 0}}, nil, []Vec2{{0, 0}, {1, 0}, {0, 1}}, []uint32{0, 1, 2})
	if err != nil {
		t.Fatal(err)
	}
	g.uv1 = []Vec2{{1, 0}, {0, 0}, {1, 1}}
	// Every accepted hit improves the distance bound or ties the last.
	for i := 25; i > 0; i-- {
		for l := range 3 {
			o := Mesh(g, nil)
			o.Position[2] = -float32(i)
			if l != 0 {
				o.PickLayers = 1 << l
			}
			if l == 1 {
				o.Scale = Vec3{-2, 1, 1}
			}
			s.Add(o)
		}
	}
	behind := Mesh(g, nil)
	behind.Position[2] = 2
	s.Add(behind)
	parent := Group("invisible")
	parent.Hidden = true
	parent.Position[2] = -.75
	parent.Add(Mesh(g, nil))
	s.Add(parent)

	var all Raycaster
	origin, ray := Vec3{}, Vec3{0, 0, -7}
	hits := all.IntersectRay(s, origin, ray, nil)
	if len(hits) != 75 {
		t.Fatalf("got %d hits", len(hits))
	}
	for i, h := range hits {
		if h.Distance != float32(i/3+1) || h.Object != s.children[(24-i/3)*3+i%3] {
			t.Fatalf("wrong order at %d: %+v", i, h)
		}
		if h.UV != (Vec2{.25, .5}) || !h.HasUV1 || h.UV1 != (Vec2{.75, .5}) || h.Indices != ([3]uint32{0, 1, 2}) || h.DistanceToRay != 0 || h.Normal != (Vec3{0, 0, 1}) {
			t.Fatalf("attributes at %d: %+v", i, h)
		}
	}
	if nearest, ok := s.RaycastRay(origin, ray); !ok || nearest != hits[0] {
		t.Fatal("nearest", nearest)
	}
	for k := 1; k < 80; k++ {
		dst := make([]Hit, 1, 2*k)
		got := (Raycaster{Limit: k}).IntersectRay(s, origin, ray, dst)
		if !slices.Equal(got, hits[:min(k, len(hits))]) || &got[0] != &dst[0] {
			t.Fatalf("limit %d", k)
		}
	}
	viewport := all.IntersectViewport(s, 0, 0, 640, 320, nil)
	if !slices.Equal(viewport, hits[:24]) {
		t.Fatalf("camera far: %d", len(viewport))
	}
	r := Raycaster{Layers: 3, Near: 3, Far: 5, Limit: 6}
	got := r.Intersect(s, 0, 0, 2, nil)
	if !slices.Equal(got, []Hit{hits[6], hits[7], hits[9], hits[10], hits[12], hits[13]}) {
		t.Fatalf("layers and inclusive range %+v", got)
	}
	visits := 0
	r.Filter = func(o *Object) bool { visits++; return o.PickLayers == 2 }
	got = r.IntersectRay(s, origin, ray, got)
	// The filter also sees the visible leaf behind the ray origin.
	if visits != 51 || !slices.Equal(got, []Hit{hits[7], hits[10], hits[13]}) {
		t.Fatalf("filter %d %+v", visits, got)
	}
	r.Near = r.Far
	if got = r.Intersect(s, 0, 0, 1, got); len(got) != 1 || got[0] != hits[13] {
		t.Fatal("exact distance", got)
	}
}

func TestRaycasterBVH(t *testing.T) {
	s := New().Scene()
	m := Paint(0xaaccff)
	m.DoubleSided = true
	o := Mesh(Sphere(1, 48), m)
	o.Scale = Vec3{-2, 1, 1.5}
	s.Add(o)
	origin, dir := Vec3{.11, .27, 5}, Vec3{0, 0, -1}
	var r Raycaster
	hits := r.IntersectRay(s, origin, dir, nil)
	if len(hits) != 2 || hits[0].Distance >= 5 || hits[1].Distance <= 5 || o.Geometry.tree == nil {
		t.Fatalf("mirrored sphere %+v", hits)
	}
	r.Near, r.Limit = 5, 1
	if back := r.IntersectRay(s, origin, dir, nil); !slices.Equal(back, hits[1:]) {
		t.Fatal("culled back face", back)
	}
	m.DoubleSided = false
	if got := r.IntersectRay(s, origin, dir, nil); len(got) != 0 {
		t.Fatal("accepted back face", got)
	}
}

func TestRaycasterWorldRadius(t *testing.T) {
	s := New().Scene()
	s.Camera = Camera{Target: Vec3{0, 0, -1}, FOV: 90, Near: 1, Far: 6}
	p, _ := NewPrimitive(PointList, []Vec3{{.1, 0, -5}, {.1, 0, -.5}, {.1, 0, 1}, {.5, 0, -4}}, nil, []uint32{2, 0, 1, 3})
	p.uv1 = []Vec2{{.3, .7}, {}, {}, {}}
	points := Mesh(p, nil)
	points.Scale[0] = 2
	s.Add(points)
	g, err := primitiveGeometry(LineList, []Vec3{{-1, .25, -2}, {3, .25, -6}, {0, .2, -8}, {0, .2, -2}, {.25, 0, -1}, {.25, 0, -1}}, nil,
		[]Vec2{{0, 0}, {1, 1}, {}, {}, {}, {}}, []uint32{0, 1, 2, 3, 4, 5})
	if err != nil {
		t.Fatal(err)
	}
	g.uv1 = []Vec2{{1, 1}, {0, 0}, {}, {}, {}, {}}
	s.Add(Mesh(g, nil))
	r := Raycaster{PointThreshold: .21, LineThreshold: .25}
	origin, ray := Vec3{}, Vec3{0, 0, -5}
	got := r.IntersectRay(s, origin, ray, nil)
	if len(got) != 5 || got[0].Distance != .5 || got[1].Distance != 1 || got[2].Distance != 2 || got[3].Distance != 3 || got[4].Distance != 5 {
		t.Fatalf("distances %+v", got)
	}
	h := got[3]
	if h.Face != 0 || h.Primitive != LineList || h.UV != (Vec2{.25, .25}) || h.UV1 != (Vec2{.75, .75}) || h.Point != (Vec3{0, .25, -3}) || h.DistanceToRay != .25 || h.Barycentric != (Vec3{.75, .25, 0}) || h.Indices != ([3]uint32{0, 1, 0}) {
		t.Fatalf("line %+v", h)
	}
	if h := got[4]; h.Face != 1 || h.Indices != ([3]uint32{0, 0, 0}) || h.UV1 != p.uv1[0] || h.DistanceToRay != .2 {
		t.Fatal("point", h)
	}
	if screen := r.IntersectViewport(s, 0, 0, 500, 500, nil); !slices.Equal(screen, got[1:]) {
		t.Fatalf("viewport %+v", screen)
	}
	if pixels := (Raycaster{}).IntersectRay(s, origin, ray, nil); len(pixels) != 0 {
		t.Fatalf("pixel size %+v", pixels)
	}
	r.Near, r.Far = 4, 4.5
	if hits := r.IntersectRay(s, origin, ray, nil); len(hits) != 1 || hits[0].Distance != 4 || hits[0].Face != 1 {
		t.Fatal("parallel clipped line", hits)
	}
	r.Near, r.Far = 0, 0
	r.PointThreshold, r.LineThreshold = .19, .19
	if hits := r.IntersectRay(s, origin, ray, nil); len(hits) != 0 {
		t.Fatal("radius too large", hits)
	}
}

func TestRaycasterInvalid(t *testing.T) {
	s := New().Scene()
	s.Add(Mesh(Box(1, 1, 1), nil))
	dst := make([]Hit, 3)
	for _, r := range []Raycaster{{Near: 2, Far: 1}, {Near: -1}, {Far: float32(math.NaN())}, {LineThreshold: -1}, {PointThreshold: float32(math.Inf(1))}, {Limit: -1}} {
		if len(r.IntersectRay(s, Vec3{0, 0, 4}, Vec3{0, 0, -1}, dst)) != 0 || len(r.Intersect(s, 0, 0, 1, dst)) != 0 {
			t.Fatal("invalid options yielded hits")
		}
	}
}
