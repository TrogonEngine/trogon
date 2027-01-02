package physics

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

func ident() quat { return mgl32.QuatIdent() }

func id(n byte) uuid.UUID { return uuid.UUID{n} }

func ids(ns ...byte) []uuid.UUID {
	out := []uuid.UUID{}
	for _, n := range ns {
		out = append(out, id(n))
	}
	return out
}

func boxShape(n byte, center, half vec3, rot quat) shape {
	s := shape{id: id(n), box: true, layer: 1, center: center, half: half, rot: rot}
	s.bounds()
	return s
}

func ballShape(n byte, center vec3, r float32) shape {
	return capShape(n, center, center, r)
}

func capShape(n byte, a, b vec3, r float32) shape {
	s := shape{id: id(n), layer: 1, a: a, b: b, radius: r}
	s.bounds()
	return s
}

func charShape(n byte, feet vec3, r, h float32) shape {
	var s shape
	characterShape(&s, &physics.CharacterBody{Radius: r, Height: h, Layer: 1, Mask: physics.AllLayers}, feet)
	s.id = id(n)
	return s
}

// cubeMesh is the 12 triangles of a closed box mesh, each face split along
// a diagonal.
func cubeMesh(n byte, center, half vec3) []shape {
	corner := func(i int) vec3 {
		c := center
		for axis := range 3 {
			if i>>axis&1 == 1 {
				c[axis] += half[axis]
			} else {
				c[axis] -= half[axis]
			}
		}
		return c
	}
	faces := [6][4]int{{0, 2, 6, 4}, {1, 5, 7, 3}, {0, 4, 5, 1}, {2, 3, 7, 6}, {0, 1, 3, 2}, {4, 6, 7, 5}}
	var out []shape
	for _, f := range faces {
		for _, t := range [2][3]int{{f[0], f[1], f[2]}, {f[0], f[2], f[3]}} {
			s := shape{id: id(n), tri: true, layer: 1, a: corner(t[0]), b: corner(t[1]), c: corner(t[2])}
			s.bounds()
			out = append(out, s)
		}
	}
	return out
}

func asTrigger(shapes []shape) []shape {
	for i := range shapes {
		shapes[i].trigger, shapes[i].mask = true, physics.AllLayers
	}
	return shapes
}

// newSpace is a space as the step leaves it: each list in stable-ID
// order, the BVH over the statics.
func newSpace(statics, dyn, trig []shape) *space {
	sp := &space{statics: statics, dyn: dyn, trig: trig}
	slices.SortStableFunc(sp.statics, byID)
	slices.SortStableFunc(sp.dyn, byID)
	slices.SortStableFunc(sp.trig, byID)
	sp.tree.build(sp.statics)
	return sp
}

// queryScene has one entity of each kind, 10 m apart along x: a box (1),
// a sphere (2), a vertical capsule (3), a closed cube mesh (4), a
// character (5), a box trigger (6), a cube mesh trigger (7) and a box on
// layer 2 (8).
func queryScene() *space {
	statics := []shape{
		boxShape(1, vec3{0, 0, 0}, vec3{1, 1, 1}, ident()),
		ballShape(2, vec3{10, 0, 0}, 1),
		capShape(3, vec3{20, -1, 0}, vec3{20, 1, 0}, 1),
	}
	statics = append(statics, cubeMesh(4, vec3{30, 0, 0}, vec3{1, 1, 1})...)
	layer2 := boxShape(8, vec3{70, 0, 0}, vec3{1, 1, 1}, ident())
	layer2.layer = 2
	statics = append(statics, layer2)
	trig := append([]shape{boxShape(6, vec3{50, 0, 0}, vec3{1, 1, 1}, ident())}, cubeMesh(7, vec3{60, 0, 0}, vec3{1, 1, 1})...)
	return newSpace(statics, []shape{charShape(5, vec3{40, -1, 0}, 1, 2)}, asTrigger(trig))
}

var (
	solids = physics.Filter{Mask: physics.AllLayers}
	all    = physics.Filter{Mask: physics.AllLayers, Triggers: true}
	sqrt2  = float32(math.Sqrt2)
)

func TestOverlapSphere(t *testing.T) {
	sp := queryScene()
	for _, tc := range []struct {
		name   string
		center vec3
		r      float32
		f      physics.Filter
		want   []uuid.UUID
	}{
		{"box touching", vec3{2, 0, 0}, 1, solids, ids()},
		{"box overlapping", vec3{1.99, 0, 0}, 1, solids, ids(1)},
		{"inside a box", vec3{0, 0, 0}, .1, solids, ids(1)},
		{"point inside a box", vec3{.5, .5, .5}, 0, solids, ids(1)},
		{"point on a box face", vec3{1, .5, .5}, 0, solids, ids()},
		{"sphere touching", vec3{12, 0, 0}, 1, solids, ids()},
		{"sphere overlapping", vec3{11.99, 0, 0}, 1, solids, ids(2)},
		{"capsule side touching", vec3{22, 0, 0}, 1, solids, ids()},
		{"capsule side overlapping", vec3{21.99, .5, 0}, 1, solids, ids(3)},
		{"capsule cap touching", vec3{20, 3, 0}, 1, solids, ids()},
		{"capsule cap overlapping", vec3{20, 2.99, 0}, 1, solids, ids(3)},
		{"mesh face touching", vec3{32, 0, 0}, 1, solids, ids()},
		{"mesh face overlapping", vec3{31.99, .3, .2}, 1, solids, ids(4)},
		{"wholly inside a mesh", vec3{30, 0, 0}, .5, solids, ids()},
		{"around a mesh", vec3{30, 0, 0}, 1.8, solids, ids(4)},
		{"character touching", vec3{42, 1, 0}, 1, solids, ids()},
		{"character overlapping", vec3{41.99, 1, 0}, 1, solids, ids(5)},
		{"box trigger, triggers off", vec3{50, 0, 0}, 1, solids, ids()},
		{"box trigger, triggers on", vec3{50, 0, 0}, 1, all, ids(6)},
		{"mesh trigger, triggers off", vec3{61, 0, 0}, .5, solids, ids()},
		{"mesh trigger, triggers on", vec3{61, 0, 0}, .5, all, ids(7)},
		{"inside a mesh trigger", vec3{60, 0, 0}, .5, all, ids()},
		{"trigger off the mask", vec3{50, 0, 0}, 1, physics.Filter{Mask: 2, Triggers: true}, ids()},
		{"layer 2, mask 1", vec3{70, 0, 0}, 1, physics.Filter{Mask: 1}, ids()},
		{"layer 2, mask 2", vec3{70, 0, 0}, 1, physics.Filter{Mask: 2}, ids(8)},
		{"several, sorted", vec3{5, 0, 0}, 4.5, solids, ids(1, 2)},
		{"negative radius", vec3{0, 0, 0}, -1, solids, ids()},
		{"NaN centre", vec3{float32(math.NaN()), 0, 0}, 1, solids, ids()},
	} {
		if got := sp.OverlapSphere(tc.center, tc.r, tc.f, []uuid.UUID{}); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestOverlapCapsule(t *testing.T) {
	sp := queryScene()
	for _, tc := range []struct {
		name string
		a, b vec3
		r    float32
		f    physics.Filter
		want []uuid.UUID
	}{
		{"box touching an end", vec3{2.5, 0, 0}, vec3{5, 0, 0}, 1.5, solids, ids()},
		{"box overlapping an end", vec3{2.49, 0, 0}, vec3{5, 0, 0}, 1.5, solids, ids(1)},
		{"box touching the side", vec3{-3, 2.5, 0}, vec3{3, 2.5, 0}, 1.5, solids, ids()},
		{"box overlapping the side", vec3{-3, 2.49, 0}, vec3{3, 2.49, 0}, 1.5, solids, ids(1)},
		{"through a box", vec3{0, -5, 0}, vec3{0, 5, 0}, 0, solids, ids(1)},
		{"sphere touching", vec3{10, 2, 0}, vec3{10, 5, 0}, 1, solids, ids()},
		{"sphere overlapping", vec3{10, 1.99, 0}, vec3{10, 5, 0}, 1, solids, ids(2)},
		{"parallel capsule touching", vec3{22, -5, 0}, vec3{22, 5, 0}, 1, solids, ids()},
		{"crossed capsule overlapping", vec3{21.5, 0, -3}, vec3{21.5, 0, 3}, .6, solids, ids(3)},
		{"through a mesh", vec3{28, 0, 0}, vec3{32, 0, 0}, .1, solids, ids(4)},
		{"wholly inside a mesh", vec3{29.5, 0, 0}, vec3{30.5, 0, 0}, .2, solids, ids()},
		{"character head touching", vec3{38, 5, 0}, vec3{42, 5, 0}, 2, solids, ids()},
		{"character head overlapping", vec3{38, 5, 0}, vec3{42, 5, 0}, 2.01, solids, ids(5)},
		{"triggers on", vec3{50, 0, 0}, vec3{61, 0, 0}, .5, all, ids(6, 7)},
		{"triggers off", vec3{50, 0, 0}, vec3{61, 0, 0}, .5, solids, ids()},
		{"along every entity", vec3{-5, 0, 0}, vec3{75, 0, 0}, .5, all, ids(1, 2, 3, 4, 5, 6, 7, 8)},
	} {
		if got := sp.OverlapCapsule(tc.a, tc.b, tc.r, tc.f, nil); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestOverlapBox(t *testing.T) {
	sp := queryScene()
	y45 := mgl32.QuatRotate(math.Pi/4, vec3{0, 1, 0})
	z45 := mgl32.QuatRotate(math.Pi/4, vec3{0, 0, 1})
	one := vec3{1, 1, 1}
	for _, tc := range []struct {
		name   string
		center vec3
		rot    quat
		half   vec3
		f      physics.Filter
		want   []uuid.UUID
	}{
		{"box touching", vec3{1.5, 0, 0}, ident(), vec3{.5, .5, .5}, solids, ids()},
		{"box overlapping", vec3{1.49, 0, 0}, ident(), vec3{.5, .5, .5}, solids, ids(1)},
		{"rotated box apart", vec3{1 + sqrt2 + .01, 0, 0}, y45, one, solids, ids()},
		{"rotated box overlapping", vec3{1 + sqrt2 - .01, 0, 0}, y45, one, solids, ids(1)},
		{"rotated edge by a corner, apart", vec3{1 + sqrt2/2 + .01, 1 + sqrt2/2 + .01, 0}, z45, one, solids, ids()},
		{"rotated edge by a corner, overlapping", vec3{1 + sqrt2/2 - .01, 1 + sqrt2/2 - .01, 0}, z45, one, solids, ids(1)},
		{"zero quaternion is the identity", vec3{1.49, 0, 0}, quat{}, vec3{.5, .5, .5}, solids, ids(1)},
		{"sphere apart", vec3{9 - sqrt2 - .01, 0, 0}, z45, one, solids, ids()},
		{"sphere overlapping", vec3{9 - sqrt2 + .01, 0, 0}, z45, one, solids, ids(2)},
		{"capsule touching", vec3{20, 2.5, 0}, ident(), vec3{3, .5, 3}, solids, ids()},
		{"capsule overlapping", vec3{20, 2.49, 0}, ident(), vec3{3, .5, 3}, solids, ids(3)},
		{"wholly inside a mesh", vec3{30, 0, 0}, y45, vec3{.5, .5, .5}, solids, ids()},
		{"around a mesh", vec3{30, 0, 0}, ident(), vec3{1.2, 1.2, 1.2}, solids, ids(4)},
		{"across a mesh face", vec3{31, 0, 0}, z45, vec3{.2, .2, .2}, solids, ids(4)},
		{"character overlapping", vec3{40, 3.4, 0}, ident(), vec3{.5, .5, .5}, solids, ids(5)},
		{"character touching", vec3{40, 3.5, 0}, ident(), vec3{.5, .5, .5}, solids, ids()},
		{"mesh trigger", vec3{60, 1, 0}, ident(), vec3{.5, .5, .5}, all, ids(7)},
		{"inside a mesh trigger", vec3{60, 0, 0}, ident(), vec3{.5, .5, .5}, all, ids()},
		{"negative extent", vec3{0, 0, 0}, ident(), vec3{-1, 1, 1}, solids, ids()},
	} {
		if got := sp.OverlapBox(tc.center, tc.rot, tc.half, tc.f, nil); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

// An overlap query appends, keeps what dst held, sorts by ID across the
// statics, the dynamic list and the triggers, and names an entity with a
// collider and a character once.
func TestOverlapAppendsSortedOnce(t *testing.T) {
	statics := []shape{boxShape(9, vec3{}, vec3{1, 1, 1}, ident()), boxShape(3, vec3{.5, 0, 0}, vec3{1, 1, 1}, ident())}
	statics = append(statics, cubeMesh(6, vec3{}, vec3{.8, .8, .8})...)
	dyn := []shape{charShape(1, vec3{0, -1, 0}, .5, 1), charShape(9, vec3{0, -1, 0}, .5, 1), boxShape(7, vec3{}, vec3{2, 2, 2}, ident())}
	trig := asTrigger([]shape{boxShape(2, vec3{}, vec3{1, 1, 1}, ident()), boxShape(8, vec3{}, vec3{1, 1, 1}, ident())})
	sp := newSpace(statics, dyn, trig)
	dst := []uuid.UUID{id(200)}
	got := sp.OverlapSphere(vec3{}, 1, all, dst)
	if want := ids(200, 1, 2, 3, 6, 7, 8, 9); !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// Every overlap query agrees with testing every shape, over random scenes.
func TestOverlapMatchesBruteForce(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	shapes := randomShapes(r, 400)
	for i := range shapes {
		shapes[i].id = id(byte(i % 97)) // some entities are several shapes
	}
	sp := newSpace(slices.Clone(shapes), nil, nil)
	f := func(lo, hi float32) float32 { return lo + (hi-lo)*r.Float32() }
	var got []uuid.UUID
	nonEmpty := 0
	for range 500 {
		c := vec3{f(-10, 10), f(-2, 4), f(-10, 10)}
		var q shape
		switch r.IntN(3) {
		case 0:
			q = ballShape(0, c, f(0, 2))
			got = sp.OverlapSphere(q.a, q.radius, solids, got[:0])
		case 1:
			q = capShape(0, c, add(c, vec3{f(-2, 2), f(-2, 2), f(-2, 2)}), f(0, 1))
			got = sp.OverlapCapsule(q.a, q.b, q.radius, solids, got[:0])
		default:
			rot := mgl32.QuatRotate(f(0, 6.28), mgl32.Vec3{f(-1, 1), f(0.1, 1), f(-1, 1)}.Normalize())
			q = boxShape(0, c, vec3{f(0, 2), f(0, 2), f(0, 2)}, rot)
			got = sp.OverlapBox(q.center, rot, q.half, solids, got[:0])
		}
		var want []uuid.UUID
		for i := range shapes {
			if shapesOverlap(&q, &shapes[i]) {
				want = append(want, shapes[i].id)
			}
		}
		slices.SortFunc(want, compareUUID)
		want = slices.Compact(want)
		if !slices.Equal(got, want) {
			t.Fatalf("query %+v: got %v, brute force %v", q, got, want)
		}
		if len(want) > 0 {
			nonEmpty++
		}
	}
	if nonEmpty < 100 {
		t.Fatalf("only %d queries overlapped anything", nonEmpty)
	}
}

func TestRayCastAll(t *testing.T) {
	sp := queryScene()
	got := sp.RayCastAll(vec3{-5, 0, 0}, vec3{2, 0, 0}, 100, solids, nil)
	want := []struct {
		id   byte
		dist float32
	}{{1, 4}, {2, 14}, {3, 24}, {4, 34}, {5, 44}, {8, 74}}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i, w := range want {
		h := got[i]
		if h.Entity != id(w.id) || !near(h.Distance, w.dist) || !near(h.Point[0], w.dist-5) || !near(h.Normal[0], -1) {
			t.Errorf("hit %d: %+v, want entity %d at %v", i, h, w.id, w.dist)
		}
	}
	// Triggers on: the box trigger and the mesh trigger, once each.
	got = sp.RayCastAll(vec3{-5, 0, 0}, vec3{1, 0, 0}, 100, all, got[:0])
	if len(got) != 8 || got[5].Entity != id(6) || !near(got[5].Distance, 54) || got[6].Entity != id(7) || !near(got[6].Distance, 64) {
		t.Errorf("with triggers: %v", got)
	}
	// maxDist, the mask, and an append keep what dst held.
	got = sp.RayCastAll(vec3{-5, 0, 0}, vec3{1, 0, 0}, 14, physics.Filter{Mask: 1}, []physics.Hit{{Distance: -1}})
	if len(got) != 3 || got[0].Distance != -1 || got[1].Entity != id(1) || got[2].Entity != id(2) {
		t.Errorf("within 14 m: %v", got)
	}
	// Starting inside a box hits it at 0, facing back along the ray.
	got = sp.RayCastAll(vec3{0, 0, 0}, vec3{1, 0, 0}, 5, solids, got[:0])
	if len(got) != 1 || got[0].Entity != id(1) || got[0].Distance != 0 || got[0].Normal != (vec3{-1, 0, 0}) {
		t.Errorf("from inside: %v", got)
	}
	// Starting inside a closed mesh hits it where the ray leaves.
	got = sp.RayCastAll(vec3{30, 0, 0}, vec3{0, 1, 0}, 5, solids, got[:0])
	if len(got) != 1 || got[0].Entity != id(4) || !near(got[0].Distance, 1) || got[0].Normal != (vec3{0, -1, 0}) {
		t.Errorf("from inside a mesh: %v", got)
	}
	for _, bad := range []struct {
		dir  vec3
		dist float32
	}{{vec3{}, 10}, {vec3{1, 0, 0}, 0}, {vec3{1, 0, 0}, -1}, {vec3{float32(math.Inf(1)), 0, 0}, 10}} {
		if got = sp.RayCastAll(vec3{-5, 0, 0}, bad.dir, bad.dist, all, got[:0]); len(got) != 0 {
			t.Errorf("dir %v, maxDist %v: %v", bad.dir, bad.dist, got)
		}
	}
}

// Hits at the same distance sort by entity ID.
func TestRayCastAllTies(t *testing.T) {
	sp := newSpace([]shape{ballShape(30, vec3{5, 0, 0}, 1), ballShape(10, vec3{5, 0, 0}, 1), ballShape(20, vec3{8, 0, 0}, 1)},
		[]shape{ballShape(15, vec3{5, 0, 0}, 1)}, nil)
	got := sp.RayCastAll(vec3{}, vec3{1, 0, 0}, 20, solids, nil)
	if len(got) != 4 || got[0].Entity != id(10) || got[1].Entity != id(15) || got[2].Entity != id(30) || got[3].Entity != id(20) {
		t.Fatal(got)
	}
	if h, _ := sp.RayCast(vec3{}, vec3{1, 0, 0}, 20, physics.AllLayers); h != got[0] {
		t.Fatalf("RayCast %v, RayCastAll's first %v", h, got[0])
	}
}

// RayCastAll's first hit is RayCast's, and every hit is the nearest of its
// entity, over random scenes with entities of several shapes.
func TestRayCastAllMatchesRayCast(t *testing.T) {
	r := rand.New(rand.NewPCG(9, 10))
	shapes := randomShapes(r, 300)
	for i := range shapes {
		shapes[i].id = id(byte(i % 61))
	}
	statics := append(slices.Clone(shapes), cubeMesh(100, vec3{}, vec3{3, 1, 3})...)
	sp := newSpace(statics, []shape{charShape(101, vec3{2, 0, 2}, .4, 1)}, nil)
	var got []physics.Hit
	hits := 0
	for range 1000 {
		o := vec3{r.Float32()*30 - 15, r.Float32()*8 - 3, r.Float32()*30 - 15}
		d := vec3{r.Float32()*2 - 1, r.Float32()*2 - 1, r.Float32()*2 - 1}
		got = sp.RayCastAll(o, d, 25, solids, got[:0])
		h, ok := sp.RayCast(o, d, 25, physics.AllLayers)
		if ok != (len(got) > 0) || (ok && got[0] != h) {
			t.Fatalf("ray %v %v: RayCast %v %v, RayCastAll %v", o, d, h, ok, got)
		}
		if !slices.IsSortedFunc(got, byDistanceThenEntity) {
			t.Fatalf("unsorted: %v", got)
		}
		u, _ := normalize(d)
		for i, g := range got {
			for j := range i {
				if got[j].Entity == g.Entity {
					t.Fatalf("entity %v twice: %v", g.Entity, got)
				}
			}
			for k := range sp.statics {
				s := &sp.statics[k]
				if s.id != g.Entity {
					continue
				}
				if tt, _, ok := s.rayCast(o, u, 25); ok && tt < g.Distance {
					t.Fatalf("entity %v hit at %v, but a shape of it at %v", g.Entity, g.Distance, tt)
				}
			}
		}
		hits += len(got)
	}
	if hits < 500 {
		t.Fatalf("only %d hits", hits)
	}
}

func TestCapsuleCast(t *testing.T) {
	sp := queryScene()
	// A horizontal capsule dropped onto the box: stops skin above its top.
	h, ok := sp.CapsuleCast(vec3{-.5, 5, 0}, vec3{.5, 5, 0}, .5, vec3{0, -1, 0}, 10, physics.AllLayers)
	if !ok || h.Entity != id(1) || !near(h.Distance, 3.5-skin) || !near(h.Normal[1], 1) || !near(h.Point[1], 1) {
		t.Fatal("onto the box", h, ok)
	}
	// Tilted, its lower end leads: the end sphere meets the sphere.
	h, ok = sp.CapsuleCast(vec3{10, 4, 0}, vec3{12, 6, 0}, .5, vec3{0, -1, 0}, 10, physics.AllLayers)
	if !ok || h.Entity != id(2) || !near(h.Distance, 4-1.5-skin) || !near(h.Point[1], 1) {
		t.Fatal("onto the sphere", h, ok)
	}
	// Only part of it is over the mesh: the top face stops that part.
	h, ok = sp.CapsuleCast(vec3{29.5, 3, 0}, vec3{35, 3, 0}, .25, vec3{0, -1, 0}, 10, physics.AllLayers)
	if !ok || h.Entity != id(4) || !near(h.Distance, 2-.25-skin) {
		t.Fatal("onto the mesh", h, ok)
	}
	// Triggers do not stop it, nor does missing everything.
	if h, ok = sp.CapsuleCast(vec3{50, 5, 0}, vec3{50, 6, 0}, .5, vec3{0, -1, 0}, 10, physics.AllLayers); ok {
		t.Fatal("hit a trigger", h)
	}
	for _, bad := range [][2]vec3{{{float32(math.NaN()), 0, 0}, {}}, {{}, {0, float32(math.Inf(-1)), 0}}} {
		if _, ok = sp.CapsuleCast(bad[0], bad[1], .5, vec3{0, -1, 0}, 10, physics.AllLayers); ok {
			t.Fatal("non-finite capsule hit")
		}
	}
	if _, ok = sp.CapsuleCast(vec3{0, 5, 0}, vec3{0, 6, 0}, -1, vec3{0, -1, 0}, 10, physics.AllLayers); ok {
		t.Fatal("negative radius hit")
	}
}

// A cast at a shallow angle, or between walls it hardly nears, ends where
// geometry says.
func TestCastsAtShallowAngles(t *testing.T) {
	const r = .2
	yaw := mgl32.QuatRotate(math.Pi/6, vec3{0, 1, 0})
	at := func(x, y, z float32) vec3 { return rotate(yaw, vec3{x, y, z}) }
	floor := []shape{boxShape(1, vec3{0, -1, 0}, vec3{400, 1, 400}, ident())}
	mesh := cubeMesh(1, vec3{0, -1, 0}, vec3{400, 1, 400})
	for name, statics := range map[string][]shape{"box": floor, "mesh": mesh} {
		sp := newSpace(statics, nil, nil)
		for _, y := range []float32{.5, 1.5, 3} {
			for _, deg := range []float64{1, 2, 5, 8, 20, 45, 90} {
				s, c := math.Sincos(deg * math.Pi / 180)
				d, o := vec3{float32(c), -float32(s), 0}, vec3{.3, y, .1}
				want := (y - r - skin) / float32(s)
				for _, h := range []float32{0, 1} {
					hit, ok := sp.CapsuleCast(o, add(o, vec3{0, h, 0}), r, d, 300, physics.AllLayers)
					if !ok || abs(hit.Distance-want) > .0002/float32(s) || !near(hit.Normal[1], 1) {
						t.Errorf("%s from %v m at %v degrees, %v m tall: %+v %v, want %v m", name, y, deg, h, hit, ok, want)
					}
				}
			}
		}
	}
	corridor := newSpace([]shape{
		boxShape(1, at(-1.5, 0, 0), vec3{.5, 3, 60}, yaw), boxShape(2, at(1.5, 0, 0), vec3{.5, 3, 60}, yaw),
		boxShape(3, at(0, 0, -40), vec3{1, 3, .2}, yaw),
	}, nil, nil)
	if h, ok := corridor.SphereCast(vec3{}, .3, at(0, 0, -1), 100, physics.AllLayers); !ok || h.Entity != id(3) || abs(h.Distance-(39.5-skin)) > 1e-3 {
		t.Errorf("down a corridor: %+v %v", h, ok)
	}
}

// A capsule whose ends meet is a sphere: CapsuleCast is SphereCast.
func TestCapsuleCastIsSphereCast(t *testing.T) {
	r := rand.New(rand.NewPCG(11, 12))
	sp := newSpace(randomShapes(r, 200), nil, nil)
	for range 300 {
		o := vec3{r.Float32()*24 - 12, r.Float32()*6 - 2, r.Float32()*24 - 12}
		d := vec3{r.Float32()*2 - 1, r.Float32()*2 - 1, r.Float32()*2 - 1}
		rad := r.Float32()
		h1, ok1 := sp.SphereCast(o, rad, d, 10, physics.AllLayers)
		h2, ok2 := sp.CapsuleCast(o, o, rad, d, 10, physics.AllLayers)
		if h1 != h2 || ok1 != ok2 {
			t.Fatalf("SphereCast %v %v, CapsuleCast %v %v", h1, ok1, h2, ok2)
		}
	}
}

// The same queries on spaces built from colliders listed in another order
// give the same answers, bit for bit.
func TestQueriesDeterministic(t *testing.T) {
	r := rand.New(rand.NewPCG(13, 14))
	shapes := randomShapes(r, 300)
	shuffled := slices.Clone(shapes)
	r.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
	a, b := newSpace(shapes, nil, nil), newSpace(shuffled, nil, nil)
	var ha, hb []physics.Hit
	var oa, ob []uuid.UUID
	for range 300 {
		o := vec3{r.Float32()*24 - 12, r.Float32()*6 - 2, r.Float32()*24 - 12}
		d := vec3{r.Float32()*2 - 1, r.Float32()*2 - 1, r.Float32()*2 - 1}
		ha, hb = a.RayCastAll(o, d, 20, solids, ha[:0]), b.RayCastAll(o, d, 20, solids, hb[:0])
		oa, ob = a.OverlapCapsule(o, add(o, d), 1, solids, oa[:0]), b.OverlapCapsule(o, add(o, d), 1, solids, ob[:0])
		c1, k1 := a.CapsuleCast(o, add(o, d), .3, vec3{0, -1, 0}, 5, 1)
		c2, k2 := b.CapsuleCast(o, add(o, d), .3, vec3{0, -1, 0}, 5, 1)
		if !slices.Equal(ha, hb) || !slices.Equal(oa, ob) || c1 != c2 || k1 != k2 {
			t.Fatalf("order changed a result: %v / %v, %v / %v, %v / %v", ha, hb, oa, ob, c1, c2)
		}
	}
}

// With dst big enough, the queries allocate nothing.
func TestQueriesAllocateNothing(t *testing.T) {
	sp := queryScene()
	hits := make([]physics.Hit, 0, 16)
	found := make([]uuid.UUID, 0, 16)
	allocs := testing.AllocsPerRun(100, func() {
		hits = sp.RayCastAll(vec3{-5, 0, 0}, vec3{1, 0, 0}, 100, all, hits[:0])
		found = sp.OverlapSphere(vec3{5, 0, 0}, 4.5, all, found[:0])
		found = sp.OverlapCapsule(vec3{-5, 0, 0}, vec3{75, 0, 0}, .5, all, found[:0])
		found = sp.OverlapBox(vec3{30, 0, 0}, mgl32.QuatRotate(.3, vec3{0, 1, 0}), vec3{1.2, 1.2, 1.2}, all, found[:0])
		sp.CapsuleCast(vec3{-.5, 5, 0}, vec3{.5, 5, 0}, .5, vec3{0, -1, 0}, 10, physics.AllLayers)
	})
	if allocs != 0 {
		t.Fatalf("%v allocations per run", allocs)
	}
	if len(hits) != 8 || len(found) != 1 {
		t.Fatalf("queries found %v and %v", hits, found)
	}
}

func TestTrianglesOverlap(t *testing.T) {
	tri := func(a, b, c vec3) shape { return shape{tri: true, a: a, b: b, c: c} }
	ground := tri(vec3{-2, 0, -2}, vec3{2, 0, -2}, vec3{0, 0, 2})
	for _, tc := range []struct {
		name string
		t    shape
		want bool
	}{
		{"piercing", tri(vec3{0, -1, 0}, vec3{.5, 1, 0}, vec3{-.5, 1, 0}), true},
		{"above", tri(vec3{0, .1, 0}, vec3{.5, 1, 0}, vec3{-.5, 1, 0}), false},
		{"touching at a vertex", tri(vec3{0, 0, 0}, vec3{.5, 1, 0}, vec3{-.5, 1, 0}), false},
		{"sharing an edge", tri(vec3{-2, 0, -2}, vec3{2, 0, -2}, vec3{0, 2, -2}), false},
		{"coplanar, overlapping", tri(vec3{-1, 0, -1}, vec3{1, 0, -1}, vec3{0, 0, 1}), false},
		{"beside, plane crossing", tri(vec3{5, -1, 0}, vec3{6, 1, 0}, vec3{4, 1, 0}), false},
		{"edge through the middle", tri(vec3{-3, -1, 0}, vec3{3, -1, 0}, vec3{0, 1, 0}), true},
	} {
		if got := trianglesOverlap(&ground, &tc.t); got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
		if got := shapesOverlap(&tc.t, &ground); got != tc.want {
			t.Errorf("%s, swapped: %v", tc.name, got)
		}
	}
}

// A mesh trigger reports a character while it crosses the mesh's
// triangles, not while it is wholly inside the mesh.
func TestMeshTriggerEvents(t *testing.T) {
	sp := newSpace(nil, nil, asTrigger(cubeMesh(7, vec3{}, vec3{2, 2, 2})))
	for i, tc := range []struct {
		feet  vec3
		phase physics.TriggerPhase // 0: no event
	}{
		{vec3{10, 0, 0}, 0},
		{vec3{2.2, -.5, 0}, physics.TriggerEnter},
		{vec3{2, -.5, 0}, physics.TriggerStay},
		{vec3{0, -1, 0}, physics.TriggerExit}, // inside: the capsule spans y -1 to .8
		{vec3{0, 1, 0}, physics.TriggerEnter}, // through the top face
		{vec3{0, 4, 0}, physics.TriggerExit},
		{vec3{0, 2.01, 0}, 0}, // just above the top
	} {
		sp.dyn = append(sp.dyn[:0], charShape(5, tc.feet, .3, 1.2))
		sp.triggers()
		ev := sp.Events()
		if tc.phase == 0 {
			if len(ev) != 0 {
				t.Fatalf("step %d: %v", i, ev)
			}
			continue
		}
		if len(ev) != 1 || ev[0] != (physics.TriggerEvent{Trigger: id(7), Other: id(5), Phase: tc.phase}) {
			t.Fatalf("step %d: %v, want %v", i, ev, tc.phase)
		}
	}
}

// Moving meshes are reported by mesh and box triggers once per pair, in
// trigger-then-other order, and a trigger's mask is honoured.
func TestMeshTriggerPairs(t *testing.T) {
	trig := asTrigger(append(cubeMesh(9, vec3{}, vec3{2, 2, 2}), boxShape(3, vec3{3, 0, 0}, vec3{.5, .5, .5}, ident())))
	masked := asTrigger(cubeMesh(4, vec3{}, vec3{2, 2, 2}))
	for i := range masked {
		masked[i].mask = 2
	}
	trig = append(trig, masked...)
	// Mesh 8 crosses mesh 9's face and box 3; character 1 is in box 3,
	// character 6 crosses mesh 9's face; both are inside mesh 4.
	dyn := append(cubeMesh(8, vec3{2, 0, 0}, vec3{1, 1, 1}), charShape(1, vec3{2.6, -.5, 0}, .3, 1), charShape(6, vec3{-2, 0, 0}, .3, 1))
	sp := newSpace(nil, dyn, trig)
	sp.triggers()
	want := []physics.TriggerEvent{
		{Trigger: id(3), Other: id(1), Phase: physics.TriggerEnter},
		{Trigger: id(3), Other: id(8), Phase: physics.TriggerEnter},
		{Trigger: id(9), Other: id(6), Phase: physics.TriggerEnter},
		{Trigger: id(9), Other: id(8), Phase: physics.TriggerEnter},
	}
	if !slices.Equal(sp.Events(), want) {
		t.Fatalf("got %v, want %v", sp.Events(), want)
	}
}
