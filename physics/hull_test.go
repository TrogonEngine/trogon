package physics

import (
	"errors"
	"math"
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

// boxHull returns a hull shape with the corners of a box, where the box is.
func boxHull(t testing.TB, center vec3, rot quat, half vec3) shape {
	t.Helper()
	var pts []vec3
	for k := range 8 {
		var x vec3
		for i := range 3 {
			x[i] = half[i] * float32((k>>i&1)*2-1)
		}
		pts = append(pts, x)
	}
	c, err := convexOf(pts)
	if err != nil {
		t.Fatal(err)
	}
	s := shape{cvx: c, center: center, rot: rot}
	s.bounds()
	return s
}

func solidBox(center vec3, rot quat, half vec3) shape {
	s := shape{box: true, center: center, rot: rot, half: half}
	s.bounds()
	return s
}

func randomQuat(r *rand.Rand) quat {
	return normQuat(quat{W: r.Float32()*2 - 1, V: vec3{r.Float32()*2 - 1, r.Float32()*2 - 1, r.Float32()*2 - 1}})
}

// checkHull tests that a hull is closed, convex and holds every point.
func checkHull(t *testing.T, c *convex, pts []vec3) {
	t.Helper()
	if v, e, f := len(c.verts), len(c.edges), len(c.faces); v-e+f != 2 {
		t.Fatalf("V %d - E %d + F %d is not 2", v, e, f)
	}
	if len(c.verts) > maxHullPoints {
		t.Fatalf("%d corners", len(c.verts))
	}
	size := float32(0)
	for _, p := range pts {
		size = max(size, length(p))
	}
	for i := range c.faces {
		f := &c.faces[i]
		if !near(length(f.n), 1) {
			t.Fatalf("face %d normal %v", i, f.n)
		}
		for _, v := range c.verts {
			if dot(f.n, v)-f.d > 1e-5*size {
				t.Fatalf("corner %v out of face %d", v, i)
			}
		}
		// Anticlockwise about the normal.
		ring := c.loop[f.at : f.at+f.count]
		a, b, d := c.verts[ring[0]], c.verts[ring[1]], c.verts[ring[2]]
		if dot(cross(sub(b, a), sub(d, a)), f.n) <= 0 {
			t.Fatalf("face %d turns the wrong way", i)
		}
	}
	if len(c.verts) < maxHullPoints {
		for _, p := range pts {
			x := sub(p, c.mass.shift)
			for i := range c.faces {
				if dot(c.faces[i].n, x)-c.faces[i].d > 2e-4*size {
					t.Fatalf("point %v outside face %d by %v", p, i, dot(c.faces[i].n, x)-c.faces[i].d)
				}
			}
		}
	}
}

func TestHullOfCube(t *testing.T) {
	var pts []vec3
	for k := range 8 {
		pts = append(pts, vec3{float32(k&1)*2 + 4, float32(k>>1&1) * 4, float32(k>>2&1) * 6})
	}
	// Inside, on faces, and near-duplicates of corners.
	pts = append(pts, vec3{5, 2, 3}, vec3{5, 0, 3}, vec3{4, 2, 3}, vec3{4.0000001, 0, 0}, vec3{6, 4, 6.0000005})
	c, err := convexOf(pts)
	if err != nil {
		t.Fatal(err)
	}
	checkHull(t, c, pts)
	if len(c.verts) != 8 || len(c.faces) != 6 || len(c.edges) != 12 {
		t.Fatalf("%d corners, %d faces, %d edges", len(c.verts), len(c.faces), len(c.edges))
	}
	if !near(c.mass.volume, 48) || c.mass.shift != (vec3{5, 2, 3}) {
		t.Errorf("volume %v, centroid %v", c.mass.volume, c.mass.shift)
	}
	// A box of sides 2, 4, 6: Ixx = (b²+c²)/12 per unit mass.
	want := vec3{(16 + 36) / 12., (4 + 36) / 12., (4 + 16) / 12.}
	if m := c.mass; m.skew || !near(m.moments[0], want[0]) || !near(m.moments[1], want[1]) || !near(m.moments[2], want[2]) {
		t.Errorf("moments %v (skew %t), want %v", m.moments, m.skew, want)
	}
	if !near(c.inner, 1) || !near(c.outer, float32(math.Sqrt(1+4+9))) {
		t.Errorf("inner %v outer %v", c.inner, c.outer)
	}
}

func TestHullOfClouds(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for trial := range 200 {
		n := 4 + r.IntN(60)
		pts := make([]vec3, n)
		for i := range pts {
			pts[i] = vec3{r.Float32()*4 - 2, r.Float32() - .5, r.Float32()*2 - 1}
			if trial%3 == 0 { // on a sphere: every point is a corner
				pts[i], _ = normalize(pts[i])
			}
		}
		c, err := convexOf(pts)
		if err != nil {
			t.Fatalf("trial %d: %v", trial, err)
		}
		checkHull(t, c, pts)
		again, _ := convexOf(pts)
		if !reflect.DeepEqual(c, again) {
			t.Fatalf("trial %d: not the same hull twice", trial)
		}
	}
	// Many points on a sphere keep at most maxHullPoints corners.
	pts := make([]vec3, 2000)
	for i := range pts {
		pts[i], _ = normalize(vec3{float32(r.NormFloat64()), float32(r.NormFloat64()), float32(r.NormFloat64())})
	}
	c, err := convexOf(pts)
	if err != nil {
		t.Fatal(err)
	}
	checkHull(t, c, pts)
	if len(c.verts) != maxHullPoints {
		t.Errorf("%d corners", len(c.verts))
	}
	if v := c.mass.volume; v < 0.6*4*math.Pi/3 || v > 4*math.Pi/3 {
		t.Errorf("volume %v of a unit sphere", v)
	}
}

func TestHullOfDegeneratePoints(t *testing.T) {
	for name, pts := range map[string][]vec3{
		"none":      nil,
		"one":       {{1, 2, 3}},
		"same":      {{1, 2, 3}, {1, 2, 3}, {1, 2, 3.0000001}, {1, 2, 3}},
		"line":      {{0, 0, 0}, {1, 1, 1}, {2, 2, 2}, {3, 3, 3}, {-1, -1, -1}},
		"plane":     {{0, 0, 0}, {1, 0, 0}, {0, 0, 1}, {1, 0, 1}, {.5, 0, .5}, {3, 0, -2}},
		"near flat": {{0, 0, 0}, {1, 0, 0}, {0, 0, 1}, {1, 1e-7, 1}},
		"nan":       {{0, 0, 0}, {1, 0, 0}, {0, 1, 0}, {0, 0, float32(math.NaN())}},
	} {
		if _, err := NewHull(pts); err == nil {
			t.Errorf("%s: a hull", name)
		}
	}
	if _, err := NewHull([]vec3{{0, 0, 0}, {1, 0, 0}, {0, 0, 1}, {1, 0, 1}}); !errors.Is(err, errFlat) {
		t.Errorf("a flat square: %v", err)
	}
}

// A hull with skewed axes finds them: a box turned has the box's moments.
func TestHullPrincipalAxes(t *testing.T) {
	q := normQuat(quat{W: .8, V: vec3{.3, -.4, .2}})
	var pts []vec3
	half := vec3{.5, 1, 2}
	for k := range 8 {
		var x vec3
		for i := range 3 {
			x[i] = half[i] * float32((k>>i&1)*2-1)
		}
		pts = append(pts, add(rotate(q, x), vec3{1, 2, 3}))
	}
	c, err := convexOf(pts)
	if err != nil {
		t.Fatal(err)
	}
	if !c.mass.skew {
		t.Fatal("no principal axes")
	}
	_, want, _ := massOf(&shape{box: true, half: half}, 1, false)
	got := c.mass.moments
	for i := range 3 {
		// The principal axis the hull found for each of the box's.
		var axis vec3
		axis[i] = 1
		u := rotate(q, axis)
		best := 0
		for j := range 3 {
			var e vec3
			e[j] = 1
			if abs(dot(rotate(c.mass.axes, e), u)) > .999 {
				best = j
			}
		}
		if !near(got[best], want[i]) {
			t.Errorf("axis %d: moment %v, want %v (all %v)", i, got[best], want[i], got)
		}
	}
	if !near(length(c.mass.shift), length(vec3{1, 2, 3})) {
		t.Errorf("centroid %v", c.mass.shift)
	}
	// Locked, a body takes the moments about its own axes.
	s := shape{cvx: c, rot: quat{W: 1}}
	if _, in, axes := massOf(&s, 2, true); axes != (quat{W: 1}) || !near(in[0], 2*c.mass.tensor[0]) {
		t.Errorf("locked: %v %v", in, axes)
	}
}

func TestBoxTopologyIsTheUnitBox(t *testing.T) {
	c := unitBox()
	rings, edges, normals := boxTopology()
	for i := range c.faces {
		f := &c.faces[i]
		if !reflect.DeepEqual(c.loop[f.at:f.at+f.count], rings[i][:]) || f.n != normals[i] {
			t.Errorf("face %d: %v %v", i, c.loop[f.at:f.at+f.count], f.n)
		}
	}
	if !reflect.DeepEqual(c.edges, edges[:]) {
		t.Errorf("edges %v", c.edges)
	}
}

// A hull with the corners of a box is the box to every query.
func TestHullIsLikeTheBox(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for trial := range 300 {
		rot := randomQuat(r)
		half := vec3{.2 + r.Float32(), .2 + r.Float32(), .2 + r.Float32()}
		center := vec3{r.Float32() - .5, r.Float32() - .5, r.Float32() - .5}
		b, h := solidBox(center, rot, half), boxHull(t, center, rot, half)
		if !near(b.lo[0], h.lo[0]) || !near(b.hi[2], h.hi[2]) {
			t.Fatalf("bounds %v %v, box %v %v", h.lo, h.hi, b.lo, b.hi)
		}
		p := vec3{r.Float32()*6 - 3, r.Float32()*6 - 3, r.Float32()*6 - 3}
		q := add(p, vec3{r.Float32() - .5, r.Float32() - .5, r.Float32() - .5})
		if trial%4 == 0 {
			q = p
		}
		rad := r.Float32() * .3
		cb, ch := b.distance(p, q, rad), h.distance(p, q, rad)
		if abs(cb.dist-ch.dist) > 1e-3 || (cb.dist > 1e-3 && dot(cb.normal, ch.normal) < .99) {
			t.Fatalf("trial %d: distance %v %v, box %v %v", trial, ch.dist, ch.normal, cb.dist, cb.normal)
		}
		d, _ := normalize(sub(q, p))
		if d == (vec3{}) {
			d = vec3{0, -1, 0}
		}
		tb, nb, okb := b.rayCast(p, d, 10)
		th, nh, okh := h.rayCast(p, d, 10)
		if okb != okh || (okb && (abs(tb-th) > 1e-4 || dot(nb, nh) < .999)) {
			t.Fatalf("trial %d: ray %v %v %v, box %v %v %v", trial, th, nh, okh, tb, nb, okb)
		}
		// Against a second box, turned.
		o := solidBox(vec3{r.Float32() - .5, r.Float32() - .5, r.Float32() - .5}, randomQuat(r), vec3{.3 + r.Float32(), .3, .5})
		if shapesOverlap(&b, &o) != shapesOverlap(&h, &o) || shapesOverlap(&o, &b) != shapesOverlap(&o, &h) {
			t.Fatalf("trial %d: overlap differs", trial)
		}
		oh := boxHull(t, o.center, o.rot, o.half)
		if shapesOverlap(&b, &o) != shapesOverlap(&h, &oh) {
			t.Fatalf("trial %d: hull-hull overlap differs", trial)
		}
	}
}

// deepest returns the least separation of the contacts and their normal.
func deepestPoint(ps *patches) (float32, vec3, int) {
	best, n, count := float32(math.Inf(1)), vec3{}, 0
	for i := range ps.count {
		p := &ps.list[i]
		count += p.count
		for k := range p.count {
			if p.pts[k].sep < best {
				best, n = p.pts[k].sep, p.n
			}
		}
	}
	return best, n, count
}

// A hull cube resting on every kind of shape touches as a box does.
func TestHullContactsEveryShape(t *testing.T) {
	up := vec3{0, 1, 0}
	cube := boxHull(t, vec3{0, .49, 0}, quat{W: 1}, vec3{.5, .5, .5})
	tri := shape{tri: true, a: vec3{-10, 0, -10}, b: vec3{-10, 0, 30}, c: vec3{30, 0, -10}}
	tri.bounds()
	ball := shape{a: vec3{0, -.5, 0}, b: vec3{0, -.5, 0}, radius: .5}
	ball.bounds()
	rod := shape{a: vec3{-.3, -.25, 0}, b: vec3{.3, -.25, 0}, radius: .25}
	rod.bounds()
	floorBox := solidBox(vec3{0, -.5, 0}, quat{W: 1}, vec3{5, .5, 5})
	floorHull := boxHull(t, vec3{0, -.5, 0}, quat{W: 1}, vec3{5, .5, 5})
	left := solidBox(vec3{-.45, 0, 0}, quat{W: 1}, vec3{.5, .5, .5})
	right := solidBox(vec3{.45, 0, 0}, quat{W: 1}, vec3{.5, .5, .5})
	parts, err := compoundOf([]shape{left, right})
	if err != nil {
		t.Fatal(err)
	}
	pile := shape{parts: parts, center: vec3{0, -.5, 0}, rot: quat{W: 1}}
	pile.bounds()
	for _, c := range []struct {
		name  string
		other *shape
		depth float32
		count int
	}{
		{"triangle", &tri, -.01, 4},
		{"sphere", &ball, -.01, 1},
		{"capsule", &rod, -.01, 2},
		{"box", &floorBox, -.01, 4},
		{"hull", &floorHull, -.01, 4},
		{"compound", &pile, -.01, 4},
	} {
		var ps patches
		if c.other.tri {
			ps.collide(&cube, trail{shapes: []shape{*c.other}, idx: []int32{0}}, .02)
		} else {
			ps.pair(&cube, c.other, .02)
		}
		for i := range ps.count {
			ps.list[i].reduce()
		}
		d, n, count := deepestPoint(&ps)
		if !near(d, c.depth) || dot(n, up) < .999 || count < c.count {
			t.Errorf("%s: deepest %v along %v, %d points", c.name, d, n, count)
		}
		// And the other way round: the normal turns.
		var back patches
		if !c.other.tri {
			back.pair(c.other, &cube, .02)
			if d, n, _ := deepestPoint(&back); !near(d, c.depth) || dot(n, up) > -.999 {
				t.Errorf("%s, turned: deepest %v along %v", c.name, d, n)
			}
		}
	}
	// Edge on edge: two cubes turned across each other.
	a := boxHull(t, vec3{0, .69, 0}, normQuat(quat{W: .924, V: vec3{.383, 0, 0}}), vec3{.5, .5, .5})
	b := boxHull(t, vec3{0, -.69, 0}, normQuat(quat{W: .924, V: vec3{0, 0, .383}}), vec3{.5, .5, .5})
	var ps patches
	ps.pair(&a, &b, .02)
	bb := solidBox(b.center, b.rot, vec3{.5, .5, .5})
	ab := solidBox(a.center, a.rot, vec3{.5, .5, .5})
	var want patches
	want.pair(&ab, &bb, .02)
	if d, n, k := deepestPoint(&ps); k != 1 || !near(d, func() float32 { d, _, _ := deepestPoint(&want); return d }()) || dot(n, up) < .999 {
		t.Errorf("edges: %d points, deepest %v along %v", k, d, n)
	}
	// Apart by more than the margin: nothing.
	far := boxHull(t, vec3{0, .6, 0}, quat{W: 1}, vec3{.5, .5, .5})
	for _, o := range []*shape{&floorBox, &floorHull, &ball, &pile} {
		var ps patches
		ps.pair(&far, o, .05)
		if ps.count != 0 {
			t.Errorf("contacts %d from afar", ps.count)
		}
	}
}

func TestHullRays(t *testing.T) {
	pts := []vec3{{0, 0, 0}, {2, 0, 0}, {0, 2, 0}, {0, 0, 2}}
	c, err := convexOf(pts)
	if err != nil {
		t.Fatal(err)
	}
	s := shape{cvx: c, center: c.mass.shift, rot: quat{W: 1}}
	s.bounds()
	if s.lo != (vec3{}) || !near(s.hi[0], 2) {
		t.Errorf("bounds %v %v", s.lo, s.hi)
	}
	// Down onto the slanted face.
	tt, n, ok := s.rayCast(vec3{.2, 5, .2}, vec3{0, -1, 0}, 10)
	if !ok || !near(tt, 3.4) || !near(n[0], n[1]) || n[1] < .5 {
		t.Errorf("down: %v %v %v", tt, n, ok)
	}
	if _, _, ok := s.rayCast(vec3{.2, 5, .2}, vec3{0, -1, 0}, 3); ok {
		t.Error("hit beyond the end")
	}
	if _, _, ok := s.rayCast(vec3{3, 5, 3}, vec3{0, -1, 0}, 10); ok {
		t.Error("hit beside it")
	}
	if tt, n, ok := s.rayCast(vec3{.2, .2, .2}, vec3{1, 0, 0}, 10); !ok || tt != 0 || n != (vec3{-1, 0, 0}) {
		t.Errorf("from inside: %v %v %v", tt, n, ok)
	}
	if tt, n, ok := s.rayCast(vec3{-1, .5, .5}, vec3{1, 0, 0}, 10); !ok || !near(tt, 1) || n != (vec3{-1, 0, 0}) {
		t.Errorf("side: %v %v %v", tt, n, ok)
	}
}

// A compound's mass is its parts', by the parallel axis theorem.
func TestCompoundMass(t *testing.T) {
	half := vec3{.5, .5, .5}
	a := solidBox(vec3{-1, 0, 0}, quat{W: 1}, half)
	b := boxHull(t, vec3{1, 0, 0}, quat{W: 1}, half)
	ball := shape{a: vec3{0, 3, 0}, b: vec3{0, 3, 0}, radius: .5}
	c, err := compoundOf([]shape{a, b})
	if err != nil {
		t.Fatal(err)
	}
	// Two unit cubes a metre either side: Iyy = 1/6 + 1 per unit mass.
	if m := c.mass; m.skew || !near(m.moments[0], 1./6) || !near(m.moments[1], 1./6+1) || !near(m.moments[2], 1./6+1) || m.shift != (vec3{}) {
		t.Errorf("moments %v, shift %v", m.moments, m.shift)
	}
	if !near(c.inner, .5) || !near(c.outer, 1+length(half)) || c.lo != (vec3{-1.5, -.5, -.5}) {
		t.Errorf("inner %v outer %v bounds %v %v", c.inner, c.outer, c.lo, c.hi)
	}
	// A ball and a cube, apart: the centroid is between, by volume.
	c, err = compoundOf([]shape{a, ball})
	if err != nil {
		t.Fatal(err)
	}
	vb := float32(4 * math.Pi / 3 * .125)
	want := scale(add(scale(vec3{-1, 0, 0}, 1), scale(vec3{0, 3, 0}, vb)), 1/(1+vb))
	if !near(c.mass.shift[0], want[0]) || !near(c.mass.shift[1], want[1]) || !c.mass.skew {
		t.Errorf("shift %v, want %v; skew %t", c.mass.shift, want, c.mass.skew)
	}
	if c.parts[0].center != sub(vec3{-1, 0, 0}, c.mass.shift) {
		t.Errorf("part at %v", c.parts[0].center)
	}
}

// The parts of a mesh: two separate cubes are two hulls, an L shape of one
// connected surface splits, a convex mesh does not.
func TestDecomposeMesh(t *testing.T) {
	cube := func(lo, hi vec3, pos []mgl32.Vec3, idx []uint32) ([]mgl32.Vec3, []uint32) {
		n := uint32(len(pos))
		for k := range 8 {
			var x vec3
			for i := range 3 {
				x[i] = lo[i]
				if k>>i&1 == 1 {
					x[i] = hi[i]
				}
			}
			pos = append(pos, x)
		}
		for _, f := range [6][4]uint32{{0, 1, 3, 2}, {4, 6, 7, 5}, {0, 4, 5, 1}, {2, 3, 7, 6}, {0, 2, 6, 4}, {1, 5, 7, 3}} {
			idx = append(idx, n+f[0], n+f[1], n+f[2], n+f[0], n+f[2], n+f[3])
		}
		return pos, idx
	}
	pos, idx := cube(vec3{0, 0, 0}, vec3{1, 1, 1}, nil, nil)
	pos, idx = cube(vec3{3, 0, 0}, vec3{4, 1, 1}, pos, idx)
	parts, err := DecomposeMesh(pos, idx)
	if err != nil || len(parts) != 2 {
		t.Fatalf("two cubes: %d parts, %v", len(parts), err)
	}
	one, err := DecomposeMesh(pos[:8], idx[:36])
	if err != nil || len(one) != 1 || len(one[0].Points) != 8 {
		t.Fatalf("one cube: %+v, %v", one, err)
	}
	// An L: a 3 by 1 bar and a 1 by 2 bar on its end, sharing corners.
	pos, idx = cube(vec3{0, 0, 0}, vec3{3, 1, 1}, nil, nil)
	pos, idx = cube(vec3{0, 1, 0}, vec3{1, 3, 1}, pos, idx)
	ell, err := piecesOf(pos, idx)
	if err != nil || len(ell) < 2 || len(ell) > maxParts {
		t.Fatalf("L: %d parts, %v", len(ell), err)
	}
	vol := float32(0)
	for _, h := range ell {
		vol += h.mass.volume
	}
	if vol > 5.5 || vol < 4.9 { // 5 m³; its hull is 7
		t.Errorf("L: parts of %v m³", vol)
	}
	again, _ := piecesOf(pos, idx)
	if !reflect.DeepEqual(ell, again) {
		t.Error("L: not the same twice")
	}
	// A flat quad becomes a thin slab.
	flat, err := DecomposeMesh([]vec3{{0, 0, 0}, {1, 0, 0}, {0, 0, 1}, {1, 0, 1}}, []uint32{0, 1, 2, 2, 1, 3})
	if err != nil || len(flat) != 1 || len(flat[0].Points) != 8 {
		t.Errorf("flat: %+v, %v", flat, err)
	}
	if _, err := DecomposeMesh(nil, nil); err == nil {
		t.Error("no mesh: parts")
	}
	// More groups than parts merge.
	pos, idx = nil, nil
	for i := range maxParts + 5 {
		x := float32(i) * 2
		pos, idx = cube(vec3{x, 0, 0}, vec3{x + 1, 1 + float32(i%3), 1}, pos, idx)
	}
	many, err := piecesOf(pos, idx)
	if err != nil || len(many) != maxParts {
		t.Errorf("many: %d parts, %v", len(many), err)
	}
}

func BenchmarkHullPair(b *testing.B) {
	r := rand.New(rand.NewPCG(5, 6))
	pts := make([]vec3, 200)
	for i := range pts {
		pts[i], _ = normalize(vec3{float32(r.NormFloat64()), float32(r.NormFloat64()), float32(r.NormFloat64())})
		pts[i] = mul(pts[i], vec3{.5, .3, .4})
	}
	c, err := convexOf(pts)
	if err != nil {
		b.Fatal(err)
	}
	rock := func(at vec3, q quat) shape {
		s := shape{cvx: c, center: at, rot: q}
		s.bounds()
		return s
	}
	cube := boxHull(b, vec3{.1, .75, 0}, randomQuat(r), vec3{.4, .4, .4})
	box := solidBox(vec3{0, -.5, 0}, quat{W: 1}, vec3{2, .5, 2})
	ball := shape{a: vec3{.3, .6, .1}, b: vec3{.3, .6, .1}, radius: .35}
	ball.bounds()
	cases := []struct {
		name string
		a, b shape
	}{
		{"hull-hull", rock(vec3{}, quat{W: 1}), rock(vec3{.2, .5, .1}, randomQuat(r))},
		{"cube-hull", rock(vec3{}, quat{W: 1}), cube},
		{"hull-box", rock(vec3{0, .25, 0}, randomQuat(r)), box},
		{"sphere-hull", ball, rock(vec3{}, quat{W: 1})},
	}
	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) {
			var ps patches
			b.ReportAllocs()
			for b.Loop() {
				ps.count = 0
				ps.pair(&c.a, &c.b, .02)
			}
			if ps.count == 0 {
				b.Fatal("no contact")
			}
		})
	}
}

// Against the triangles of a flat mesh, a hull with the corners of a box
// touches as the box does, over the seams too.
func TestHullOnTrianglesIsLikeTheBox(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	tris := []shape{
		{tri: true, a: vec3{-2, 0, -2}, b: vec3{-2, 0, 2}, c: vec3{2, 0, -2}},
		{tri: true, a: vec3{2, 0, -2}, b: vec3{-2, 0, 2}, c: vec3{2, 0, 2}},
		{tri: true, a: vec3{2, 0, -2}, b: vec3{2, 0, 2}, c: vec3{4, 1, 0}}, // a ramp up
	}
	for i := range tris {
		tris[i].bounds()
	}
	run := trail{shapes: tris, idx: []int32{0, 1, 2}}
	agree := 0
	for trial := range 400 {
		rot := randomQuat(r)
		if trial%2 == 0 {
			rot = normQuat(quat{W: 1, V: vec3{0, r.Float32()*.2 - .1, 0}})
		}
		half := vec3{.3 + r.Float32()*.3, .2 + r.Float32()*.3, .3}
		center := vec3{r.Float32()*5 - 2, r.Float32() * .8, r.Float32()*3 - 1.5}
		b, h := solidBox(center, rot, half), boxHull(t, center, rot, half)
		var pb, ph patches
		pb.collide(&b, run, .02)
		ph.collide(&h, run, .02)
		db, nb, _ := deepestPoint(&pb)
		dh, nh, _ := deepestPoint(&ph)
		if (pb.count == 0) != (ph.count == 0) {
			if min(db, dh) < -.02 {
				t.Fatalf("trial %d: box %d patches (%v), hull %d (%v)", trial, pb.count, db, ph.count, dh)
			}
			continue
		}
		if pb.count > 0 && (abs(db-dh) > .01 || dot(nb, nh) < .9) {
			t.Fatalf("trial %d: box %v along %v, hull %v along %v", trial, db, nb, dh, nh)
		}
		agree++
		for i := range tris {
			if shapesOverlap(&tris[i], &b) != shapesOverlap(&tris[i], &h) || shapesOverlap(&h, &tris[i]) != shapesOverlap(&b, &tris[i]) {
				t.Fatalf("trial %d: overlap of triangle %d differs", trial, i)
			}
		}
	}
	if agree < 350 {
		t.Errorf("only %d of 400 agree", agree)
	}
}

// A compound is as near as its nearest part.
func TestCompoundDistance(t *testing.T) {
	a := solidBox(vec3{-1, 0, 0}, quat{W: 1}, vec3{.5, .5, .5})
	b := boxHull(t, vec3{1, 0, 0}, quat{W: 1}, vec3{.5, .5, .5})
	parts, err := compoundOf([]shape{a, b})
	if err != nil {
		t.Fatal(err)
	}
	s := shape{parts: parts, center: vec3{0, 1, 0}, rot: quat{W: 1}}
	s.bounds()
	for _, c := range []struct {
		p    vec3
		dist float32
	}{{vec3{1, 3, 0}, 1.5}, {vec3{-1, 1.7, 0}, .2}, {vec3{0, 1, 0}, .5}, {vec3{1.2, 1, 0}, -.3}} {
		if got := s.distance(c.p, c.p, 0); !near(got.dist, c.dist) {
			t.Errorf("from %v: %v, want %v", c.p, got.dist, c.dist)
		}
	}
}
