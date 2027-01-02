package physics

import (
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

func hullBox(half vec3) []vec3 {
	out := make([]vec3, 8)
	for i := range out {
		out[i] = half
		for j := range 3 {
			if i>>j&1 == 0 {
				out[i][j] = -half[j]
			}
		}
	}
	return out
}

func proxyHull(t testing.TB, points []vec3) *ConvexHull {
	t.Helper()
	h, err := NewConvexHull(points)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestConvexHullBuild(t *testing.T) {
	points := hullBox(vec3{1, 1, 1})
	points = append(points, vec3{}, points[0], vec3{0, .5, .75})
	h := proxyHull(t, points)
	if len(h.faces) != 12 || len(h.points) != 8 {
		t.Fatalf("vertices %d, faces %d", len(h.points), len(h.faces))
	}
	slices.Reverse(points)
	if !reflect.DeepEqual(h, proxyHull(t, points)) {
		t.Fatal("input order changed hull")
	}
	clear(points)
	if h.points[0] != (vec3{-1, -1, -1}) {
		t.Fatal("hull aliases input")
	}
	rng := rand.New(rand.NewPCG(17, 74))
	for n := 4; n <= MaxConvexPoints; n++ {
		ps := make([]vec3, n)
		for i := range ps {
			ps[i] = vec3{rng.Float32(), rng.Float32(), rng.Float32()}
		}
		a := proxyHull(t, ps)
		for _, f := range a.faces {
			for _, v := range ps {
				if dot(f.normal, sub(v, a.points[f.a])) > 1e-5 {
					t.Fatalf("point escaped hull of size %d", n)
				}
			}
		}
		rng.Shuffle(n, func(i, j int) { ps[i], ps[j] = ps[j], ps[i] })
		if !reflect.DeepEqual(a, proxyHull(t, ps)) {
			t.Fatalf("unstable hull of size %d", n)
		}
	}
}

func TestConvexRejectsDegenerate(t *testing.T) {
	many := make([]vec3, MaxConvexPoints+1)
	for i := range many {
		many[i] = vec3{float32(i), float32(i % 2), float32(i % 3)}
	}
	for _, points := range [][]vec3{nil, {{}, {1, 0, 0}, {0, 0, 1}, {}}, {{}, {1, 0, 0}, {2, 0, 0}, {3, 0, 0}}, {{}, {1, 0, 0}, {0, 0, 1}, {1, 0, 1}}, {{}, {1, 0, 0}, {0, 0, 1}, {0, 1e-8, 0}}, {{}, {1, 0, 0}, {0, 0, 1}, {0, float32(math.NaN()), 0}}, many} {
		if h, err := NewConvexHull(points); err == nil || h != nil {
			t.Errorf("accepted %v", points)
		}
	}
	valid := ConvexPart{Hull: proxyHull(t, hullBox(vec3{1, 1, 1}))}
	for _, bad := range []ConvexPart{{}, {Hull: new(ConvexHull)}, {Hull: valid.Hull, Position: vec3{float32(math.Inf(1))}}, {Hull: valid.Hull, Rotation: quat{W: float32(math.NaN())}}} {
		if _, _, hit := valid.Penetration(bad); hit {
			t.Fatal("invalid part hit")
		}
		parts := Compound{valid, bad}
		if got, err := parts.Overlap(queryScene(), vec3{}, quat{}, all, ids(85)); err == nil || !slices.Equal(got, ids(85)) {
			t.Fatalf("invalid compound: %v %v", got, err)
		}
	}
}

func TestConvexPenetration(t *testing.T) {
	a := ConvexPart{Hull: proxyHull(t, hullBox(vec3{1, 1, 1}))}
	for _, x := range []float32{2, 2.5, 10} {
		b := ConvexPart{Hull: a.Hull, Position: vec3{x, 0, 0}}
		if _, _, hit := a.Penetration(b); hit {
			t.Fatalf("contact at x=%g", x)
		}
	}
	b := ConvexPart{Hull: a.Hull, Position: vec3{1.75, 0, 0}}
	n, d, ok := a.Penetration(b)
	if !ok || n != (vec3{-1, 0, 0}) || d != .25 {
		t.Fatal(n, d, ok)
	}
	b.Rotation = mgl32.QuatRotate(math.Pi/4, vec3{0, 0, 1})
	n, d, ok = a.Penetration(b)
	if !ok || n != (vec3{-1, 0, 0}) || abs(d-(sqrt2-.75)) > 1e-5 {
		t.Fatal(n, d, ok)
	}
	b = ConvexPart{Hull: proxyHull(t, hullBox(vec3{.25, .25, .25})), Position: vec3{0, -.5, 0}}
	n, d, ok = b.Penetration(a)
	if !ok || n != (vec3{0, -1, 0}) || d != .75 {
		t.Fatal("contained", n, d, ok)
	}
	// Bounds overlap but the sloped faces do not.
	a = ConvexPart{Hull: proxyHull(t, []vec3{{}, {1, 0, 0}, {0, 1, 0}, {0, 0, 1}})}
	b.Position = vec3{.75, .75, .75}
	if _, _, hit := a.Penetration(b); hit {
		t.Fatal("false positive across diagonal")
	}
	b.Position = vec3{.5, .5, .5}
	n, d, ok = b.Penetration(a)
	if !ok || abs(d-.25/float32(math.Sqrt(3))) > 1e-5 {
		t.Fatal(n, d, ok)
	}
	b.Position = madd(b.Position, n, d+1e-5)
	if _, _, hit := a.Penetration(b); hit {
		t.Fatal("translation did not separate")
	}
}

func TestConvexCompoundOverlap(t *testing.T) {
	sp := queryScene()
	box := proxyHull(t, hullBox(vec3{.5, .5, .5}))
	parts := Compound{{Hull: box, Position: vec3{70, 0, 0}}, {Hull: box, Position: vec3{50, 0, 0}},
		{Hull: box, Position: vec3{31, 0, 0}}, {Hull: box, Position: vec3{40, 0, 0}}, {Hull: box},
		{Hull: box, Position: vec3{0, .25, 0}}, {Hull: box, Position: vec3{61, 0, 0}}, {Hull: box, Position: vec3{10, 0, 0}}}
	check := func(pos vec3, rot quat, f physics.Filter, want ...byte) {
		t.Helper()
		got, err := parts.Overlap(sp, pos, rot, f, ids(90))
		if err != nil || !slices.Equal(got, append(ids(90), ids(want...)...)) {
			t.Fatalf("got %v %v, want %v", got, err, want)
		}
	}
	check(vec3{}, quat{}, all, 1, 2, 4, 5, 6, 7, 8)
	check(vec3{}, quat{}, solids, 1, 2, 4, 5, 8)
	check(vec3{}, quat{}, physics.Filter{Mask: 2}, 8)
	parts = Compound{{Hull: box}}
	check(vec3{1.5, 0, 0}, quat{}, all)
	check(vec3{10, 0, 0}, quat{}, all, 2)
	check(vec3{20, 0, 0}, quat{}, all, 3)
	check(vec3{30, 0, 0}, quat{}, all) // enclosed by a mesh, away from its surface
	parts = Compound{{Hull: box, Position: vec3{0, 0, 10}}}
	check(vec3{10, 0, 0}, mgl32.QuatRotate(math.Pi/2, vec3{0, 1, 0}), all, 3)
	parts = Compound{{Hull: box, Position: vec3{-2, 0, 0}}, {Hull: box, Position: vec3{2, 0, 0}}}
	check(vec3{}, quat{}, all) // the box fits between the parts
}

func TestConvexComparedWithBox(t *testing.T) {
	sp := newSpace(append([]shape{boxShape(1, vec3{}, vec3{1, .8, 1.2}, mgl32.QuatRotate(.7, vec3{0, 1, 0})),
		capShape(2, vec3{.5, -1, 0}, vec3{1, 1, 0}, .3), ballShape(3, vec3{-1, 0, 0}, .75)}, cubeMesh(4, vec3{.5, .2, 1}, vec3{1, 1, .5})...), nil, nil)
	setGround(t, sp, 5, land(-2, -2, .5, 9, 9, rough(2, .6)))
	half := vec3{.9, .3, .7}
	parts := Compound{{Hull: proxyHull(t, hullBox(half))}}
	rng := rand.New(rand.NewPCG(16, 7))
	f := func() float32 { return 2*rng.Float32() - 1 }
	for i := range 2000 {
		pos := vec3{3 * f(), 2 * f(), 3 * f()}
		r := normQuat(quat{W: f(), V: vec3{f(), f(), f()}})
		want := sp.OverlapBox(pos, r, half, all, nil)
		got, err := parts.Overlap(sp, pos, r, all, nil)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("case %d pos %v rot %v: got %v %v want %v", i, pos, r, got, err, want)
		}
	}
}

func TestConvexQueryAllocations(t *testing.T) {
	sp := queryScene()
	parts := Compound{{Hull: proxyHull(t, hullBox(vec3{12, 1, 1}))}}
	buf := make([]uuid.UUID, 0, 12)
	if n := testing.AllocsPerRun(50, func() {
		if got, err := parts.Overlap(sp, vec3{22, 0, 0}, quat{}, all, buf[:0]); err != nil || len(got) != 3 {
			panic("bad query")
		}
	}); n != 0 {
		t.Fatalf("allocations %g", n)
	}
}

func TestConvexRoundedContacts(t *testing.T) {
	sp := newSpace([]shape{
		ballShape(1, vec3{1.5, 0, 0}, .5),
		ballShape(2, vec3{}, .1),
		capShape(3, vec3{-2, 1, 0}, vec3{2, 1, 0}, 0),
		capShape(4, vec3{-2, .8, 0}, vec3{2, .8, 0}, 0),
		capShape(5, vec3{0, 0, 0}, vec3{.9, .9, 0}, 0),
		capShape(6, vec3{-2, 1.2, 1.2}, vec3{2, 1.2, 1.2}, .25),
		capShape(7, vec3{-2, 1.2, 1.2}, vec3{2, 1.2, 1.2}, .3),
	}, nil, nil)
	parts := Compound{{Hull: proxyHull(t, hullBox(vec3{1, 1, 1}))}}
	got, err := parts.Overlap(sp, vec3{}, quat{}, all, nil)
	if err != nil || !slices.Equal(got, ids(2, 4, 5, 7)) {
		t.Fatalf("rounded: %v %v", got, err)
	}
}

func TestConvexPenetrationAgainstOrientedBoxes(t *testing.T) {
	halfA, halfB := vec3{1.3, .2, .3}, vec3{.5, .8, .1}
	a, b := ConvexPart{Hull: proxyHull(t, hullBox(halfA))}, ConvexPart{Hull: proxyHull(t, hullBox(halfB))}
	rng := rand.New(rand.NewPCG(830, 59))
	f := func() float32 { return 2*rng.Float32() - 1 }
	for i := range 1500 {
		a.Rotation = normQuat(quat{W: f(), V: vec3{f(), f(), f()}})
		b.Rotation = normQuat(quat{W: f(), V: vec3{f(), f(), f()}})
		a.Position = vec3{f(), f(), f()}
		b.Position = vec3{f(), f(), f()}
		x, y := boxShape(1, a.Position, halfA, a.Rotation), boxShape(2, b.Position, halfB, b.Rotation)
		n, d, ok := a.Penetration(b)
		if ok != shapesOverlap(&x, &y) {
			t.Fatalf("case %d: expected contact %v, got %v", i, !ok, ok)
		}
		if ok {
			if !(d > 0) || abs(length(n)-1) > 1e-5 {
				t.Fatalf("case %d: normal %v depth %g", i, n, d)
			}
			x.center = madd(a.Position, n, d+1e-4)
			if shapesOverlap(&x, &y) {
				t.Fatalf("case %d: still penetrating", i)
			}
			x.center = madd(a.Position, n, max(0, d-1e-4))
			if !shapesOverlap(&x, &y) {
				t.Fatalf("case %d: excessive separation", i)
			}
		}
	}
}

// Two long bars meet along skew edges. Neither has a face aligned with
// the separating direction. The point should sit midway between the two
// support planes, even when the pair is far from the world origin.
func TestCompoundEdgeContacts(t *testing.T) {
	half := vec3{2, .2, .2}
	a := shape{box: true, half: half, rot: quat{W: 1}, center: vec3{200, 500, 800}}
	b := shape{box: true, half: half}
	b.rot = mgl32.QuatRotate(.95, vec3{0, 0, 1}).Mul(mgl32.QuatRotate(.7, vec3{0, 1, 0}))
	x, y := frame(&a), frame(&b)
	axis, _ := normalize(cross(x.ax[0], y.ax[0]))
	reach := x.reach(axis) + y.reach(axis)
	b.center = madd(a.center, axis, reach-.02)
	parts := Compound{{Hull: proxyHull(t, hullBox(half)), Rotation: quat{W: 1}}}
	var contacts patches
	for _, peer := range []Compound{nil, parts} {
		collide := func() {
			contacts.count = 0
			contacts.compound(&a, &b, parts, peer, a.center, .01)
			contacts.shift(a.center)
		}
		collide()
		hit := &contacts.list[0]
		if contacts.count != 1 || hit.count != 1 || dot(hit.n, axis) > -.99999 {
			t.Fatalf("edge pair produced %d patches, first %+v", contacts.count, hit)
		}
		point := hit.pts[0]
		if abs(point.sep+.02) > .0001 || abs(dot(sub(point.p, a.center), axis)-(x.reach(axis)-.01)) > .0001 {
			t.Fatalf("point missed the support planes %+v", point)
		}
		if allocs := testing.AllocsPerRun(100, collide); allocs != 0 {
			t.Fatalf("contact allocated %v times", allocs)
		}
	}
	b.center = madd(a.center, axis, reach+.02)
	contacts.count = 0
	contacts.compound(&a, &b, parts, parts, a.center, .01)
	if contacts.count != 0 {
		t.Fatal("contact across a gap wider than the margin")
	}
}
