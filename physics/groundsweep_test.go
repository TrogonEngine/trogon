package physics

import (
	"math"
	"math/rand/v2"
	"testing"
	"uuid"
)

// plain is a 16 m square ground at y = 0 from (0, 0) to (16, 16).
func plain(t testing.TB) *space {
	sp := &space{}
	setGround(t, sp, 1, land(0, 0, 1, 17, 17, func(float64, float64) float64 { return 0 }))
	return sp
}

// cast is a sweep of the rounded segment a-b against the grounds alone.
func cast(sp *space, a, b vec3, r float32, dir vec3, maxDist float32, mask uint32) sweepHit {
	d, _ := normalize(dir)
	return sp.sweepGrounds(a, b, r, d, mask, sweepHit{dist: maxDist})
}

func within(a, b, tol float32) bool { return abs(a-b) <= tol }

func closeTo(a, b vec3, tol float32) bool {
	return within(a[0], b[0], tol) && within(a[1], b[1], tol) && within(a[2], b[2], tol)
}

// A ball or capsule dropped on flat ground stops r + skin above it.
func TestSweepGroundsFlatDrop(t *testing.T) {
	sp := plain(t)
	down := vec3{0, -1, 0}
	for _, c := range []struct {
		name string
		a, b vec3
		r    float32
		want float32
	}{
		{"ball", vec3{4, 3, 5}, vec3{4, 3, 5}, .5, 3 - .5 - skin},
		{"point", vec3{4, 3, 5}, vec3{4, 3, 5}, 0, 3 - skin},
		{"lying capsule", vec3{3, 2, 5}, vec3{6, 2, 7}, .25, 2 - .25 - skin},
		{"tilted capsule", vec3{3, 2, 5}, vec3{4, 3, 5}, .25, 2 - .25 - skin},
		// An upright capsule is its lower end.
		{"upright capsule", vec3{4, 4, 5}, vec3{4, 2, 5}, .25, 2 - .25 - skin},
	} {
		h := cast(sp, c.a, c.b, c.r, down, 10, 1)
		if !h.hit || !within(h.dist, c.want, 1e-4) || h.id != id(1) {
			t.Errorf("%s: %+v, want a hit on ground 1 at %v", c.name, h, c.want)
			continue
		}
		if !closeTo(h.normal, vec3{0, 1, 0}, 1e-5) || !within(h.point[1], 0, 1e-4) || h.gap != 0 {
			t.Errorf("%s: normal %v point %v gap %v", c.name, h.normal, h.point, h.gap)
		}
	}
	// The touch point is under the lowest end of the segment.
	if h := cast(sp, vec3{3, 2, 5}, vec3{4, 3, 5}, .25, down, 10, 1); !closeTo(h.point, vec3{3, 0, 5}, 1e-3) {
		t.Errorf("tilted capsule touched at %v, want (3 0 5)", h.point)
	}
}

// Sweeps that never reach the ground, or may not touch it, miss.
func TestSweepGroundsMisses(t *testing.T) {
	sp := plain(t)
	for _, c := range []struct {
		name    string
		p, dir  vec3
		maxDist float32
		mask    uint32
	}{
		{"along it", vec3{2, 1, 2}, vec3{1, 0, 1}, 10, 1},
		{"up", vec3{2, 1, 2}, vec3{0, 1, 0}, 10, 1},
		{"short", vec3{2, 3, 2}, vec3{0, -1, 0}, 2, 1},
		{"other layer", vec3{2, 3, 2}, vec3{0, -1, 0}, 10, 2},
		{"beside it", vec3{20, 3, 2}, vec3{0, -1, 0}, 10, 1},
		{"away from it", vec3{-2, 3, 2}, vec3{-1, -.1, 0}, 10, 1},
	} {
		if h := cast(sp, c.p, c.p, .5, c.dir, c.maxDist, c.mask); h.hit || h.dist != c.maxDist {
			t.Errorf("%s: %+v, want a miss at %v", c.name, h, c.maxDist)
		}
	}
	// Just far enough reaches it. (One that ends exactly at the touch may
	// miss by rounding, as [space.advance] does for the statics.)
	if h := cast(sp, vec3{2, 3, 2}, vec3{2, 3, 2}, .5, vec3{0, -1, 0}, 3-.5-skin+1e-3, 1); !h.hit || !within(h.dist, 3-.5-skin, 1e-5) {
		t.Errorf("a sweep that ends just past the touch: %+v", h)
	}
}

// A ball rolling into a plane slope touches it where the distance to the
// plane is r + skin.
func TestSweepGroundsSlope(t *testing.T) {
	for _, deg := range []float64{10, 30, 45, 60} {
		a := deg * math.Pi / 180
		sp := &space{}
		setGround(t, sp, 1, land(0, 0, .5, 33, 33, func(x, _ float64) float64 { return x * math.Tan(a) }))
		const r, y0, x0 = .25, 3, 1
		sin, cos := math.Sin(a), math.Cos(a)
		// y cos a - x sin a = r + skin
		x := (y0*cos - (r + skin)) / sin
		h := cast(sp, vec3{x0, y0, 4}, vec3{x0, y0, 4}, r, vec3{1, 0, 0}, 20, 1)
		if !h.hit || !within(h.dist, float32(x-x0), 2e-3) {
			t.Errorf("%v°: %+v, want a hit at %v", deg, h, x-x0)
			continue
		}
		if !closeTo(h.normal, vec3{float32(-sin), float32(cos), 0}, 1e-3) {
			t.Errorf("%v°: normal %v", deg, h.normal)
		}
		if want := (vec3{float32(x + (r+skin)*sin), float32(y0 - (r+skin)*cos), 4}); !closeTo(h.point, want, 2e-3) {
			t.Errorf("%v°: point %v, want %v", deg, h.point, want)
		}
	}
}

// A sweep that starts in the ground stops at once if it goes further in,
// and is let out if it leaves.
func TestSweepGroundsStartsBuried(t *testing.T) {
	sp := plain(t)
	p := vec3{5, -.2, 5}
	h := cast(sp, p, p, .5, vec3{0, -1, 0}, 5, 1)
	if !h.hit || h.dist != 0 || !(h.gap < 0) || !closeTo(h.normal, vec3{0, 1, 0}, 1e-5) {
		t.Errorf("going down from inside: %+v, want a hit at 0 with a gap below 0", h)
	}
	if h := cast(sp, p, p, .5, vec3{0, 1, 0}, 5, 1); h.hit {
		t.Errorf("going up out of it: %+v, want a miss", h)
	}
	if h := cast(sp, p, p, .5, vec3{1, .5, 0}, 5, 1); h.hit {
		t.Errorf("going up and along out of it: %+v, want a miss", h)
	}
	// Touching it (within r) and going in.
	q := vec3{5, .3, 5}
	if h := cast(sp, q, q, .5, vec3{0, -1, 0}, 5, 1); !h.hit || h.dist != 0 || !within(h.gap, .3-.5-skin, 1e-4) {
		t.Errorf("going down from within reach: %+v", h)
	}
}

// A ground hit only replaces an earlier hit the sweep already had if it is
// nearer, or as near and deeper, or as near and as deep with a smaller ID.
// The sweep starts within a skin of its touch, so that the touch is found
// in the first stride and "as near" is exact.
func TestSweepGroundsKeepsNearerHit(t *testing.T) {
	sp := plain(t)
	p, dir := vec3{5, .5 + skin + .002, 5}, vec3{0, -1, 0}
	g := sp.sweepGrounds(p, p, .5, dir, 1, sweepHit{dist: 10})
	if !g.hit || !within(g.dist, .002, 1e-6) {
		t.Fatalf("ground hit %+v", g)
	}
	other := func(n byte) uuid.UUID { return uuid.UUID{0: n} }
	for _, c := range []struct {
		name   string
		before sweepHit
		ground bool
	}{
		{"nearer", sweepHit{dist: g.dist - .1, gap: 0, id: other(0xff), hit: true}, false},
		{"as near, shallower", sweepHit{dist: g.dist, gap: .004, id: other(0), hit: true}, true},
		{"as near, deeper", sweepHit{dist: g.dist, gap: -.01, id: other(0xff), hit: true}, false},
		{"as near and deep, smaller ID", sweepHit{dist: g.dist, gap: 0, id: other(0), hit: true}, false},
		{"as near and deep, larger ID", sweepHit{dist: g.dist, gap: 0, id: other(0xff), hit: true}, true},
		{"a miss", sweepHit{dist: g.dist}, true},
	} {
		h := sp.sweepGrounds(p, p, .5, dir, 1, c.before)
		if c.ground && h != g {
			t.Errorf("%s: %+v, want the ground's %+v", c.name, h, g)
		}
		if !c.ground && h != c.before {
			t.Errorf("%s: %+v, want the earlier hit kept", c.name, h)
		}
	}
}

// Through the public cast the nearer of a static and the ground wins.
func TestSweepGroundsAgainstStatics(t *testing.T) {
	sp := newSpace([]shape{boxShape(9, vec3{5, 1, 5}, vec3{.5, .5, .5}, ident())}, nil, nil)
	setGround(t, sp, 1, land(0, 0, 1, 17, 17, func(float64, float64) float64 { return 0 }))
	down := vec3{0, -1, 0}
	if h, ok := sp.SphereCast(vec3{5, 4, 5}, .25, down, 10, 1); !ok || h.Entity != id(9) || !within(h.Distance, 4-1.5-.25-skin, 2e-3) {
		t.Errorf("over the box: %+v %v, want the box", h, ok)
	}
	if h, ok := sp.SphereCast(vec3{8, 4, 5}, .25, down, 10, 1); !ok || h.Entity != id(1) || !within(h.Distance, 4-.25-skin, 1e-4) {
		t.Errorf("beside the box: %+v %v, want the ground", h, ok)
	}
}

// Where two grounds overlap the same sweep hits the same one whatever the
// order they were added in.
func TestSweepGroundsOverlappingGroundsAreOrdered(t *testing.T) {
	flatAt := func(y float64) func(float64, float64) float64 { return func(float64, float64) float64 { return y } }
	build := func(order []byte) *space {
		sp := &space{}
		for _, n := range order {
			setGround(t, sp, n, land(0, 0, 1, 9, 9, flatAt(0)))
		}
		return sp
	}
	p := vec3{4, 2, 4}
	a := cast(build([]byte{1, 2, 3}), p, p, .5, vec3{0, -1, 0}, 10, 1)
	b := cast(build([]byte{3, 1, 2}), p, p, .5, vec3{0, -1, 0}, 10, 1)
	if !a.hit || a != b {
		t.Fatalf("order 1 2 3: %+v; order 3 1 2: %+v", a, b)
	}
	// A higher ground under a lower one is reached first.
	sp := build([]byte{1})
	setGround(t, sp, 2, land(0, 0, 1, 9, 9, flatAt(.5)))
	if h := cast(sp, p, p, .5, vec3{0, -1, 0}, 10, 1); h.id != id(2) || !within(h.dist, 2-.5-.5-skin, 1e-4) {
		t.Fatalf("stacked grounds: %+v, want ground 2", h)
	}
}

// Queries reuse the space's scratch: one never changes the next. The same
// sweeps in any order, on this space or a new one, give the same bits.
func TestSweepGroundsRepeatable(t *testing.T) {
	build := func() *space {
		sp := &space{}
		for k := range 4 {
			setGround(t, sp, byte(k+1), land(float32(k%2)*8, float32(k/2)*8, .5, 17, 17, rough(3, .8)))
		}
		return sp
	}
	type sweepQuery struct {
		a, b, dir vec3
		r, dist   float32
	}
	r := rand.New(rand.NewPCG(21, 22))
	qs := make([]sweepQuery, 300)
	for i := range qs {
		a := vec3{r.Float32() * 16, r.Float32()*3 - .5, r.Float32() * 16}
		b := a
		if i%2 == 1 {
			b = add(a, vec3{r.Float32() - .5, r.Float32(), r.Float32() - .5})
		}
		qs[i] = sweepQuery{a, b, randomDir(r), .05 + r.Float32()*.5, r.Float32() * 12}
	}
	sp := build()
	first := make([]sweepHit, len(qs))
	hits := 0
	for i, q := range qs {
		first[i] = cast(sp, q.a, q.b, q.r, q.dir, q.dist, 1)
		if first[i].hit {
			hits++
		}
	}
	if hits < len(qs)/4 {
		t.Fatalf("only %d of %d sweeps hit: the test does not test much", hits, len(qs))
	}
	fresh := build()
	for i := len(qs) - 1; i >= 0; i-- {
		q := qs[i]
		for _, s := range []*space{sp, fresh} {
			if h := cast(s, q.a, q.b, q.r, q.dir, q.dist, 1); h != first[i] {
				t.Fatalf("sweep %d: %+v, first %+v", i, h, first[i])
			}
		}
	}
}

// A cast without end ends: down at the lowest sample, along at the edge.
func TestSweepGroundsUnbounded(t *testing.T) {
	sp := plain(t)
	inf := float32(math.Inf(1))
	if h := cast(sp, vec3{5, 1e4, 5}, vec3{5, 1e4, 5}, .5, vec3{0, -1, 0}, inf, 1); !h.hit || !within(h.dist, 1e4-.5-skin, 1e-1) {
		t.Errorf("down without end: %+v", h)
	}
	if h := cast(sp, vec3{5, 1, 5}, vec3{5, 1, 5}, .5, vec3{1, 0, 0}, inf, 1); h.hit {
		t.Errorf("along without end: %+v", h)
	}
	if h := cast(sp, vec3{5, 1, 5}, vec3{5, 1, 5}, .5, vec3{0, 1, 0}, inf, 1); h.hit {
		t.Errorf("up without end: %+v", h)
	}
}

// Every touch reported is on the ground and in the way: the sweep does not
// stop on what it moves away from.
func TestSweepGroundsNormalsOpposeMotion(t *testing.T) {
	sp := &space{}
	setGround(t, sp, 1, land(0, 0, .5, 33, 33, rough(5, 1.5)))
	r := rand.New(rand.NewPCG(23, 24))
	for range 500 {
		p := vec3{2 + r.Float32()*12, 1 + r.Float32()*2, 2 + r.Float32()*12}
		dir := randomDir(r)
		h := cast(sp, p, p, .3, dir, 6, 1)
		if !h.hit {
			continue
		}
		if !(dot(dir, h.normal) < 0) || !within(length(h.normal), 1, 1e-4) || !(h.normal[1] > 0) {
			t.Fatalf("sweep from %v along %v: normal %v", p, dir, h.normal)
		}
		if y, ok := surface(sp, h.point[0], h.point[2]); !ok || !within(h.point[1], y, 1e-3) {
			t.Fatalf("sweep from %v along %v: touch %v is off the ground (%v)", p, dir, h.point, y)
		}
	}
}

func BenchmarkSweepGrounds(b *testing.B) {
	sp := &space{}
	for k := range 4 {
		setGround(b, sp, byte(k+1), land(float32(k%2)*16, float32(k/2)*16, 1, 17, 17, rough(7, 1)))
	}
	r := rand.New(rand.NewPCG(25, 26))
	var qs [256][2]vec3
	for i := range qs {
		qs[i] = [2]vec3{{r.Float32() * 32, 1.5, r.Float32() * 32}, randomDir(r)}
	}
	for _, c := range []struct {
		name string
		top  vec3
		dist float32
	}{{"ball_5m", vec3{}, 5}, {"capsule_5m", vec3{0, 1, 0}, 5}, {"ball_40m", vec3{}, 40}} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; b.Loop(); i++ {
				q := &qs[i%len(qs)]
				sp.sweepGrounds(q[0], add(q[0], c.top), .3, q[1], 1, sweepHit{dist: c.dist})
			}
		})
	}
}
