package physics

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestContactUsesHardestPointAcrossManifolds(t *testing.T) {
	var d dynamics
	m := manifold{count: 2, n: vec3{0, 1, 0}}
	m.pts[0].sum, m.pts[1].sum = 3, 3
	d.feel(&m, true)
	m.count, m.n = 1, vec3{1, 0, 0}
	m.pts[0].sum, m.pts[0].p = 5, vec3{1, 2, 3}
	d.feel(&m, true)
	if c := d.touch[0]; c.normal != m.n || c.point != m.pts[0].p || c.impulse != 11 {
		t.Fatalf("contact = %+v", c)
	}
}

// randomSolid is a box, ball or capsule near the origin.
func randomSolid(r *rand.Rand) shape {
	f := func(lo, hi float32) float32 { return lo + (hi-lo)*r.Float32() }
	at := vec3{f(-1, 1), f(-1, 1), f(-1, 1)}
	rot := mgl32.QuatRotate(f(0, 6), vec3{f(-1, 1), f(-1, 1), f(-1, 1)}.Normalize())
	if r.IntN(4) == 0 {
		rot = ident() // aligned, as in a stack
	}
	switch r.IntN(3) {
	case 0:
		return boxShape(1, at, vec3{f(.1, 1), f(.1, 1), f(.1, 1)}, rot)
	case 1:
		return ballShape(1, at, f(.1, .8))
	}
	arm := rotate(rot, vec3{0, f(.1, 1), 0})
	return capShape(1, sub(at, arm), add(at, arm), f(.1, .5))
}

func shifted(s shape, d vec3) shape {
	s.center, s.a, s.b = add(s.center, d), add(s.a, d), add(s.b, d)
	s.bounds()
	return s
}

func deepest(p *patches) (n vec3, sep float32) {
	sep = float32(math.Inf(1))
	for i := range p.count {
		if p.list[i].deep < sep {
			n, sep = p.list[i].n, p.list[i].deep
		}
	}
	return n, sep
}

// checkPair checks what a contact must say about any two shapes.
func checkPair(t *testing.T, a, b *shape) {
	t.Helper()
	const margin = .1
	var ab, ba patches
	ab.pair(a, b, margin)
	ba.pair(b, a, margin)
	if shapesOverlap(a, b) && ab.count == 0 {
		t.Fatalf("overlapping shapes have no contact: %+v %+v", a, b)
	}
	if ab.count == 0 {
		return
	}
	n, sep := deepest(&ab)
	if sep > 1e-3 && shapesOverlap(a, b) {
		t.Fatalf("overlapping shapes are %v apart: %+v %+v", sep, a, b)
	}
	for i := range ab.count {
		p := &ab.list[i]
		p.reduce()
		if p.count < 1 || p.count > maxPoints || abs(length(p.n)-1) > 1e-3 {
			t.Fatalf("patch %+v", p)
		}
		lo, hi := vmin(a.lo, b.lo), vmax(a.hi, b.hi)
		for _, q := range p.pts[:p.count] {
			if q.sep > margin || !overlaps(sub(q.p, vec3{.01, .01, .01}), add(q.p, vec3{.01, .01, .01}), lo, hi) {
				t.Fatalf("point %+v of %+v %+v", q, a, b)
			}
		}
	}
	// Undoing the penetration along the normal leaves them apart, but for
	// what a capsule lying within 11 degrees of a face rounds off.
	if out := shifted(*a, scale(n, 1.1*max(0, -sep)+.02)); shapesOverlap(&out, b) {
		t.Fatalf("still overlapping after moving %v along %v: %+v %+v", -sep, n, a, b)
	}
	// The other way round says the same, give or take the preference for
	// faces.
	m, back := deepest(&ba)
	if ba.count == 0 || (sep < 0 && abs(back-sep) > .05+.06*abs(sep)) {
		t.Fatalf("a on b is %v deep along %v, b on a %v along %v: %+v %+v", -sep, n, -back, m, a, b)
	}
}

func TestContactsOfPairs(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for range 30000 {
		a, b := randomSolid(r), randomSolid(r)
		checkPair(t, &a, &b)
	}
}

func FuzzContactsOfPairs(f *testing.F) {
	for i := range uint64(8) {
		f.Add(i, i*i)
	}
	f.Fuzz(func(t *testing.T, x, y uint64) {
		r := rand.New(rand.NewPCG(x, y))
		a, b := randomSolid(r), randomSolid(r)
		checkPair(t, &a, &b)
	})
}

func TestRestingContactsHaveAllTheirPoints(t *testing.T) {
	floor := boxShape(1, vec3{0, -1, 0}, vec3{5, 1, 5}, ident())
	turn := func(a float32) quat { return mgl32.QuatRotate(a, vec3{0, 1, 0}) }
	lying := capShape(2, vec3{-1, .2, 0}, vec3{1, .2, 0}, .2)
	top := boxShape(3, vec3{0, .5, 0}, vec3{.5, .5, .5}, ident())
	half := boxShape(3, vec3{5, .5, 0}, vec3{.5, .5, .5}, ident())
	above := boxShape(4, vec3{.2, 1.5, .1}, vec3{.5, .5, .5}, turn(.6))
	other := capShape(5, vec3{-.5, .6, 0}, vec3{2, .6, 0}, .2)
	ball := ballShape(6, vec3{0, .3, 0}, .3)
	upright := capShape(7, vec3{0, .2, 0}, vec3{0, 1, 0}, .2)
	for _, c := range []struct {
		name string
		a, b *shape
		want int
	}{
		{"box on floor", &top, &floor, 4},
		{"floor under box", &floor, &top, 4},
		{"box half over the edge", &half, &floor, 4},
		{"turned box on box", &above, &top, 4},
		{"lying capsule on floor", &lying, &floor, 2},
		{"floor under lying capsule", &floor, &lying, 2},
		{"capsule along a capsule", &other, &lying, 2},
		{"ball on floor", &ball, &floor, 1},
		{"standing capsule", &upright, &floor, 1},
	} {
		var p patches
		p.pair(c.a, c.b, .02)
		if p.count != 1 {
			t.Errorf("%s: %d patches", c.name, p.count)
			continue
		}
		g := &p.list[0]
		g.reduce()
		up := float32(1)
		if c.b != &floor && c.a == &floor {
			up = -1
		}
		if g.count != c.want || abs(g.n[1]-up) > 1e-3 || abs(g.deep) > 1e-3 {
			t.Errorf("%s: %d points, normal %v, separation %v; want %d", c.name, g.count, g.n, g.deep, c.want)
		}
	}
	// On a mesh cube: the same, and nothing from the triangles of its sides
	// or the seam across its top.
	cube := cubeMesh(8, vec3{0, -1, 0}, vec3{1, 1, 1})
	idx := make([]int32, len(cube))
	for i := range idx {
		idx[i] = int32(i)
	}
	for _, c := range []struct {
		s    shape
		want int
	}{
		{boxShape(3, vec3{.1, .495, .2}, vec3{.5, .5, .5}, turn(.3)), 4},
		{boxShape(3, vec3{0, .495, 0}, vec3{2, .5, 2}, ident()), 4},
		{capShape(3, vec3{-.5, .195, .1}, vec3{.5, .195, .1}, .2), 3}, // its ends and the seam
		{ballShape(3, vec3{.05, .295, 0}, .3), 1},
	} {
		var p patches
		p.collide(&c.s, trail{cube, idx}, .02)
		n := 0
		for i := range p.count {
			p.list[i].reduce()
			n += p.list[i].count
		}
		if up, _ := deepest(&p); p.count != 1 || n != c.want || up[1] < .9999 {
			t.Errorf("%+v on a mesh cube: %d patches, %d points, normal %v; want %d points", c.s, p.count, n, up, c.want)
		}
	}
	// Off its edge, the edge is real: the normal leans out.
	ball = ballShape(3, vec3{1.1, .2, 0}, .25)
	var p patches
	p.collide(&ball, trail{cube, idx}, .02)
	if n, _ := deepest(&p); p.count == 0 || n[0] < .3 || n[1] < .7 {
		t.Errorf("a ball over the edge of a mesh: %d patches, normal %v", p.count, n)
	}
}

func TestMassOf(t *testing.T) {
	// Against a sum over a fine grid of points.
	const m, n = 3, 60
	for name, s := range map[string]shape{
		"box":     boxShape(1, vec3{}, vec3{.3, .5, .9}, ident()),
		"ball":    ballShape(1, vec3{}, .7),
		"capsule": capShape(1, vec3{0, -.6, 0}, vec3{0, .6, 0}, .4),
	} {
		inside, sum := 0, [3]float64{}
		for i := range n * n * n {
			var x vec3
			for k, c := range [3]int{i % n, i / n % n, i / n / n} {
				x[k] = s.lo[k] + (s.hi[k]-s.lo[k])*(float32(c)+.5)/n
			}
			if s.distance(x, x, 0).dist > 0 {
				continue
			}
			inside++
			for k := range 3 {
				sum[k] += float64(dot(x, x) - x[k]*x[k])
			}
		}
		im, got, _ := massOf(&s, m, false)
		if abs(im-1./m) > 1e-6 {
			t.Errorf("%s: inverse mass %v", name, im)
		}
		for k := range 3 {
			if want := float32(m * sum[k] / float64(inside)); abs(got[k]-want) > .01*want {
				t.Errorf("%s: moment %d is %v, want %v", name, k, got[k], want)
			}
		}
	}
}

func TestRotationOf(t *testing.T) {
	a := mgl32.QuatRotate(1, vec3{1, 2, 0}.Normalize())
	w := vec3{.3, -2, 1}
	b := a
	for range 100 {
		b = spin(b, w, dt60/100)
	}
	if got := rotationOf(a, b, dt60); length(sub(got, w)) > 1e-3 {
		t.Errorf("turned at %v, measured %v", w, got)
	}
	if got := rotationOf(a, quat{W: -a.W, V: neg(a.V)}, dt60); length(got) > 1e-3 {
		t.Errorf("the same rotation measured as %v", got)
	}
}

const dt60 = float32(1) / 60
