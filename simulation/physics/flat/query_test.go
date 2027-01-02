package flat

import (
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

func TestShapeErrors(t *testing.T) {
	nan, inf := float32(math.NaN()), float32(math.Inf(1))
	polygon := func(pts ...v2) func() (Shape, error) { return func() (Shape, error) { return Polygon(pts...) } }
	star := make([]v2, 5)
	for i := range star {
		s, c := math.Sincos(float64(i) * 4 * math.Pi / 5)
		star[i] = v2{float32(c), float32(s)}
	}
	for want, f := range map[string]func() (Shape, error){
		"3 to 8 points, not 2":                 polygon(v2{0, 0}, v2{1, 0}),
		"3 to 8 points, not 9":                 polygon(make([]v2, 9)...),
		"clockwise":                            polygon(v2{0, 0}, v2{0, 1}, v2{1, 0}),
		"point 0 is outside the edge":          polygon(v2{0, 0}, v2{2, 0}, v2{2, 2}, v2{1.5, .5}),
		"not convex":                           polygon(star...),
		"points 0, 1 and 2 are on one line":    polygon(v2{0, 0}, v2{1, 0}, v2{2, 0}, v2{1, 1}),
		"points 1 and 2 are under":             polygon(v2{0, 0}, v2{1, 0}, v2{1, 0}, v2{1, 1}),
		"point 1 [NaN 0] is not finite":        polygon(v2{0, 0}, v2{nan, 0}, v2{1, 1}),
		"radius 0 is under":                    func() (Shape, error) { return Circle(0), nil },
		"radius -1 is not from 0":              func() (Shape, error) { return Circle(-1), nil },
		"radius NaN is not from 0":             func() (Shape, error) { return Capsule(v2{}, v2{1, 0}, nan), nil },
		"are the same point":                   func() (Shape, error) { return Capsule(v2{}, v2{1e-6, 0}, 1), nil },
		"box is 0 by 2":                        func() (Shape, error) { return Box(v2{0, 1}), nil },
		"box is -2 by 2":                       func() (Shape, error) { return Box(v2{-1, 1}), nil },
		"point 0 [-Inf -1] is not finite":      func() (Shape, error) { return Box(v2{inf, 1}), nil },
		"no shape":                             func() (Shape, error) { return Shape{}, nil },
		"points 0 and 1 are under 0.001 apart": polygon(v2{}, v2{}, v2{}),
	} {
		s, err := f()
		if err == nil {
			err = (&Space{}).Add(with(7, s, v2{}))
			if err != nil && !strings.Contains(err.Error(), id(7).String()) {
				t.Errorf("%v does not name the collider", err)
			}
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
	if Capsule(v2{1, 2}, v2{1, 2}, 3) != Circle(3).Offset(v2{1, 2}) {
		t.Error("a capsule of one point is not a circle")
	}
}

func TestSpaceErrors(t *testing.T) {
	nan := float32(math.NaN())
	box := Box(v2{1, 1})
	s := space(t, with(1, box, v2{}))
	for want, c := range map[string]Collider{
		"taken":            with(1, box, v2{}),
		"has no ID":        {Shape: box},
		"position [NaN 0]": with(2, box, v2{nan, 0}),
		"rotation NaN":     with(2, box, v2{}, rotated(nan)),
		"unknown motion 9": with(2, box, v2{}, func(c *Collider) { c.Motion = 9 }),
		"one-way":          with(2, box, v2{}, trigger, oneWay),
	} {
		if err := s.Add(c); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
	if err := s.Move(id(9), v2{}, 0); err == nil {
		t.Error("moved a collider that is not there")
	}
	if err := s.Move(id(1), v2{nan, 0}, 0); err == nil || !strings.Contains(err.Error(), id(1).String()) {
		t.Errorf("moved to NaN: %v", err)
	}
	if s.Remove(id(9)) || !s.Remove(id(1)) || s.Remove(id(1)) || s.Len() != 0 {
		t.Error("Remove")
	}
	if _, ok := s.Collider(id(1)); ok {
		t.Error("removed, and still there")
	}
	if err := s.Add(with(1, box, v2{})); err != nil {
		t.Errorf("the ID of a removed collider: %v", err)
	}
}

func TestStepErrors(t *testing.T) {
	nan := float32(math.NaN())
	s := space(t, rect(1, 0, 0, 1, 1))
	change := func(f func(*Character)) []Character {
		c := hero(v2{0, 5})
		f(&c)
		good := hero(v2{3, 5})
		good.ID, good.Velocity = id(50), v2{1, 0}
		return []Character{good, c}
	}
	for want, cs := range map[string][]Character{
		"has no ID":              change(func(c *Character) { c.ID = uuid.UUID{} }),
		"a collider has that ID": change(func(c *Character) { c.ID = id(1) }),
		"listed twice":           change(func(c *Character) { c.ID = id(50) }),
		"no shape":               change(func(c *Character) { c.Shape = Shape{} }),
		"not a polygon":          change(func(c *Character) { c.Shape = poly3(t, v2{0, 0}, v2{1, 0}, v2{0, 1}) }),
		"position":               change(func(c *Character) { c.Position[1] = nan }),
		"velocity":               change(func(c *Character) { c.Velocity[0] = float32(math.Inf(1)) }),
		"step height -1":         change(func(c *Character) { c.StepHeight = -1 }),
		"max slope 2":            change(func(c *Character) { c.MaxSlope = 2 }),
		"snap length NaN":        change(func(c *Character) { c.SnapLength = nan }),
	} {
		before := slices.Clone(cs)
		if err := s.Step(dt, cs); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
		if want != "position" && !slices.EqualFunc(cs, before, func(a, b Character) bool { return a.ID == b.ID && a.Position == b.Position }) || len(s.chars) != 0 {
			t.Errorf("%s: a failed step moved something", want)
		}
	}
	for _, bad := range []float32{0, -1, nan, float32(math.Inf(1))} {
		if s.Step(bad, nil) == nil {
			t.Errorf("a step of %v seconds", bad)
		}
	}
}

func TestRayCast(t *testing.T) {
	wedge := poly3(t, v2{0, 0}, v2{2, 0}, v2{2, 2})
	s := space(t,
		rect(1, 2, -1, 4, 1),
		with(2, Circle(1), v2{0, 5}),
		with(3, Capsule(v2{-1, 0}, v2{1, 0}, .5), v2{0, -5}),
		with(4, Box(v2{1, 1}), v2{-5, 0}, rotated(math.Pi/4)),
		with(5, wedge, v2{10, 0}),
		rect(6, 1, -1, 1.5, 1, trigger),
		rect(7, 1.6, -1, 1.8, 1, layer(2)))
	r2 := float32(math.Sqrt2)
	for _, tc := range []struct {
		name     string
		from, d  v2
		hit      int
		dist     float32
		n, point v2
	}{
		{"box", v2{0, 0}, v2{1, 0}, 1, 2, v2{-1, 0}, v2{2, 0}},
		{"box, long direction", v2{0, 0}, v2{50, 0}, 1, 2, v2{-1, 0}, v2{2, 0}},
		{"circle", v2{0, 0}, v2{0, 1}, 2, 4, v2{0, -1}, v2{0, 4}},
		{"circle, off centre", v2{.6, 0}, v2{0, 1}, 2, 4.2, v2{.6, -.8}, v2{.6, 4.2}},
		{"capsule side", v2{.3, 0}, v2{0, -1}, 3, 4.5, v2{0, 1}, v2{.3, -4.5}},
		{"capsule end", v2{-9, -5}, v2{1, 0}, 3, 7.5, v2{-1, 0}, v2{-1.5, -5}},
		{"rotated box", v2{-5.5, 5}, v2{0, -1}, 4, 5 - (r2 - .5), v2{-r2 / 2, r2 / 2}, v2{-5.5, r2 - .5}},
		{"polygon", v2{11, 5}, v2{0, -1}, 5, 4, v2{-r2 / 2, r2 / 2}, v2{11, 1}},
		{"inside", v2{3, 0}, v2{1, 0}, 1, 0, v2{-1, 0}, v2{3, 0}},
		{"miss", v2{0, 0}, v2{-3, 5}, 0, 0, v2{}, v2{}},
		{"too far", v2{-40, 0}, v2{1, 0}, 0, 0, v2{}, v2{}},
		{"zero direction", v2{3, 0}, v2{}, 0, 0, v2{}, v2{}},
		{"away from what it touches", v2{2, 0}, v2{-1, 0}, 4, 7 - r2, v2{r2 / 2, r2 / 2}, v2{-5 + r2, 0}},
	} {
		h, ok := s.RayCast(tc.from, tc.d, 20, 1)
		if ok != (tc.hit != 0) {
			t.Errorf("%s: hit %v: %+v", tc.name, ok, h)
			continue
		}
		if !ok {
			continue
		}
		if tc.name == "away from what it touches" { // a corner: either face will do
			h.Normal[1] = abs(h.Normal[1])
		}
		if h.ID != id(tc.hit) || !near(h.Distance, tc.dist, 1e-5) || !nearV(h.Normal, tc.n, 1e-5) || !nearV(h.Point, tc.point, 1e-5) {
			t.Errorf("%s: %+v, want %+v", tc.name, h, tc)
		}
	}
	if h, ok := s.RayCast(v2{}, v2{1, 0}, float32(math.Inf(1)), 3); !ok || h.ID != id(7) {
		t.Errorf("on both layers: %+v", h)
	}
	// A distance of exactly the surface hits.
	if _, ok := s.RayCast(v2{}, v2{1, 0}, 2, 1); !ok {
		t.Error("stops short of a surface at the end of the ray")
	}
	got := s.RayCastAll(v2{}, v2{1, 0}, 20, physics.Filter{Mask: 3, Triggers: true}, nil)
	var order []uuid.UUID
	for _, h := range got {
		order = append(order, h.ID)
	}
	if !slices.Equal(order, []uuid.UUID{id(6), id(7), id(1), id(5)}) {
		t.Errorf("all hits: %+v", got)
	}
}

// A ray down the seam between two tiles hits one, the lower ID.
func TestRayDownSeam(t *testing.T) {
	s := space(t, tiles(1, 0, .3, 9)...)
	for x := range 8 {
		h, ok := s.RayCast(v2{float32(x + 1), 4}, v2{0, -1}, 9, 1)
		if !ok || h.ID != id(x+1) || !near(h.Distance, 3.7, 1e-5) || h.Normal != (v2{0, 1}) {
			t.Fatalf("seam %d: %v %+v", x+1, ok, h)
		}
	}
}

func TestCastNearlyParallelToEdge(t *testing.T) {
	s := space(t, rect(1, 2, .5, 6, 1.5))
	h, ok := s.Cast(Box(v2{.5, .5}), v2{}, 0, v2{1, 5e-6}, 5, 1)
	if !ok || !near(h.Distance, 1.5, 1e-5) || h.Normal != (v2{-1, 0}) {
		t.Fatalf("hit = %v, %+v", ok, h)
	}
}

func TestShapeCast(t *testing.T) {
	s := space(t, rect(1, 2, -1, 4, 1), rect(2, -10, -3, 10, -2))
	r2 := float32(math.Sqrt2)
	for _, tc := range []struct {
		name  string
		shape Shape
		rot   float32
		from  v2
		d     v2
		hit   int
		dist  float32
		n     v2
		point v2
	}{
		{"circle", Circle(.5), 0, v2{0, 0}, v2{1, 0}, 1, 1.5, v2{-1, 0}, v2{2, 0}},
		{"circle on a corner", Circle(.5), 0, v2{0, 1.3}, v2{1, 0}, 1, 1.6, v2{-.8, .6}, v2{2, 1}},
		{"circle past the corner", Circle(.5), 0, v2{0, 1.5}, v2{1, 0}, 0, 0, v2{}, v2{}},
		{"capsule lying", Capsule(v2{-1, 0}, v2{1, 0}, .5), 0, v2{0, 0}, v2{1, 0}, 1, .5, v2{-1, 0}, v2{2, 0}},
		{"capsule standing", Capsule(v2{-1, 0}, v2{1, 0}, .5), math.Pi / 2, v2{0, 0}, v2{1, 0}, 1, 1.5, v2{-1, 0}, v2{2, 0}},
		{"box", Box(v2{.5, .25}), 0, v2{0, 1}, v2{1, 0}, 1, 1.5, v2{-1, 0}, v2{2, .875}},
		{"box on its corner", Box(v2{.5, .5}), math.Pi / 4, v2{0, 0}, v2{1, 0}, 1, 2 - r2/2, v2{-1, 0}, v2{2, 0}},
		{"box onto the floor", Box(v2{1, 1}), 0, v2{0, 3}, v2{0, -1}, 2, 4, v2{0, 1}, v2{0, -2}},
		{"box along the floor", Box(v2{1, 1}), 0, v2{0, -1}, v2{-1, 0}, 0, 0, v2{}, v2{}},
		{"into the floor it touches", Box(v2{1, 1}), 0, v2{0, -1}, v2{0, -1}, 2, 0, v2{0, 1}, v2{0, -2}},
		{"inside", Circle(.5), 0, v2{3, .8}, v2{0, -1}, 1, 0, v2{0, 1}, v2{3, 1}},
	} {
		h, ok := s.Cast(tc.shape, tc.from, tc.rot, tc.d, 20, 1)
		if ok != (tc.hit != 0) {
			t.Errorf("%s: hit %v: %+v", tc.name, ok, h)
		} else if ok && (h.ID != id(tc.hit) || !near(h.Distance, tc.dist, 1e-5) || !nearV(h.Normal, tc.n, 1e-5) || !nearV(h.Point, tc.point, 1e-5)) {
			t.Errorf("%s: %+v, want %+v", tc.name, h, tc)
		}
	}
	if _, ok := s.Cast(Shape{}, v2{}, 0, v2{1, 0}, 9, 1); ok {
		t.Error("cast nothing")
	}
	if got := s.CastAll(Shape{}, v2{}, 0, v2{1, 0}, 9, all, nil); got != nil {
		t.Error("cast nothing at all")
	}
}

func TestOverlap(t *testing.T) {
	s := space(t, rect(3, 0, 0, 1, 1), rect(2, 1, 0, 2, 1), rect(1, 2, 0, 3, 1, trigger), with(4, Circle(.5), v2{.5, 2}))
	for _, tc := range []struct {
		name  string
		shape Shape
		pos   v2
		rot   float32
		f     physics.Filter
		want  []int
	}{
		{"point", Circle(0), v2{.5, .5}, 0, all, []int{3}},
		{"point on a seam touches both", Circle(0), v2{1, .5}, 0, all, nil},
		{"across", Box(v2{1, .1}), v2{1.5, .5}, 0, all, []int{1, 2, 3}},
		{"no triggers", Box(v2{1, .1}), v2{1.5, .5}, 0, physics.Filter{Mask: 1}, []int{2, 3}},
		{"other layer", Box(v2{1, .1}), v2{1.5, .5}, 0, physics.Filter{Mask: 2}, nil},
		{"touching above", Box(v2{1, .5}), v2{2, 1.5}, 0, all, nil},
		{"touching circle", Circle(.5), v2{1.5, 2}, 0, all, nil},
		{"turned", Box(v2{.5, .5}), v2{1.5, 1.6}, math.Pi / 4, all, []int{2, 4}},
		{"capsule", Capsule(v2{0, 0}, v2{0, 2}, .1), v2{.5, .5}, 0, all, []int{3, 4}},
		{"bad shape", Circle(-1), v2{.5, .5}, 0, all, nil},
	} {
		var want []uuid.UUID
		for _, n := range tc.want {
			want = append(want, id(n))
		}
		if got := s.Overlap(tc.shape, tc.pos, tc.rot, tc.f, nil); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", tc.name, got, want)
		}
	}
}

// Casts and overlaps agree with the brute-force distance on random shapes,
// and the tree misses nothing while colliders come, move and go.
func TestQueriesMatchBruteForce(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	pos := func() v2 { return v2{r.Float32()*30 - 15, r.Float32()*30 - 15} }
	s := &Space{}
	live := map[int]bool{}
	hits := 0
	for k := range 1000 {
		n := 1 + r.IntN(150)
		switch {
		case !live[n]:
			c := with(n, randomShape(r, 2), pos(), rotated(r.Float32()*7-3))
			c.Motion = Motion(r.IntN(2))
			if err := s.Add(c); err != nil {
				t.Fatal(err)
			}
			live[n] = true
		case r.IntN(3) == 0:
			s.Remove(id(n))
			delete(live, n)
		default:
			move(t, s, n, pos(), r.Float32()*7-3)
		}
		if s.Len() != len(live) {
			t.Fatalf("%d colliders, want %d", s.Len(), len(live))
		}
		shape, at, rot := randomShape(r, 1.5), pos(), r.Float32()*7-3
		var in []uuid.UUID
		for n := range live {
			c, _ := s.Collider(id(n))
			g := gap(shape, at, rot, c.Shape, c.Position, c.Rotation)
			if math.Abs(g+graze) < 1e-5 {
				g = 1 // too close to call
			}
			if g < 0 {
				in = append(in, c.ID)
			}
		}
		slices.SortFunc(in, uuid.UUID.Compare)
		if got := s.Overlap(shape, at, rot, all, nil); !slices.Equal(got, in) {
			t.Fatalf("round %d: overlaps %v, want %v", k, got, in)
		}

		a := r.Float64() * 7
		d := v2{float32(math.Cos(a)), float32(math.Sin(a))}
		got := s.CastAll(shape, at, rot, d, 12, all, nil)
		first, ok := s.Cast(shape, at, rot, d, 12, 1)
		if ok != (len(got) > 0) || ok && first != got[0] {
			t.Fatalf("round %d: the nearest is %+v, of %+v", k, first, got)
		}
		dist := map[uuid.UUID]float32{}
		for i, h := range got {
			dist[h.ID] = h.Distance
			if i > 0 && byDistance(got[i-1], h) >= 0 {
				t.Fatalf("round %d: not sorted: %+v", k, got)
			}
			hits++
		}
		for n := range live {
			c, _ := s.Collider(id(n))
			stop, hit := dist[c.ID]
			if !hit {
				stop = 12
			} else if stop == 0 {
				continue
			}
			// Clear all the way to the hit, and touching there.
			for i := range 24 {
				f := float32(i) / 24 * stop
				if g := gap(shape, at.Add(d.Mul(f)), rot, c.Shape, c.Position, c.Rotation); g < -1e-4 {
					t.Fatalf("round %d: collider %d is hit at %v (%v), and overlaps by %v at %v", k, n, stop, hit, -g, f)
				}
			}
			if hit {
				if g := gap(shape, at.Add(d.Mul(stop)), rot, c.Shape, c.Position, c.Rotation); math.Abs(g) > 1e-4 {
					t.Fatalf("round %d: collider %d is %v away at the hit", k, n, g)
				}
			}
		}
	}
	if hits < 500 {
		t.Fatalf("only %d hits", hits)
	}
}

func TestTreeStaysBalanced(t *testing.T) {
	s := &Space{}
	for i := range 4096 {
		if err := s.Add(rect(i+1, float32(i), 0, float32(i+1), 1)); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 4096; i += 3 {
		s.Remove(id(i + 1))
	}
	var check func(i, parent int32) int32
	check = func(i, parent int32) int32 {
		n := s.tree.at(i)
		if n.parent != parent {
			t.Fatalf("node %d has the wrong parent", i)
		}
		if n.left == 0 {
			return 0
		}
		l, r := check(n.left, i), check(n.right, i)
		if n.height != 1+max(l, r) {
			t.Fatalf("node %d has the wrong height", i)
		}
		return n.height
	}
	if h := check(s.tree.root, 0); h > 20 {
		t.Fatalf("%d levels for %d colliders", h, s.Len())
	}
}

func TestQueriesAllocateNothing(t *testing.T) {
	s := space(t, tiles(1, -20, 0, 40)...)
	hits, ids := make([]Hit, 0, 64), make([]uuid.UUID, 0, 64)
	if n := testing.AllocsPerRun(100, func() {
		s.RayCast(v2{-30, 2}, v2{3, -.2}, 50, 1)
		hits = s.RayCastAll(v2{-30, -.5}, v2{1, 0}, 50, all, hits[:0])
		s.Cast(Circle(.4), v2{0, 5}, 0, v2{0, -1}, 50, 1)
		hits = s.CastAll(Box(v2{.4, .4}), v2{0, 5}, .3, v2{0, -1}, 50, all, hits[:0])
		ids = s.Overlap(Capsule(v2{}, v2{3, 0}, .2), v2{}, 0, all, ids[:0])
	}); n != 0 {
		t.Fatalf("%v allocations", n)
	}
	if len(hits) == 0 || len(ids) == 0 {
		t.Fatal("found nothing")
	}
}
