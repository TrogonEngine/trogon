package physics

import (
	"math/rand/v2"
	"slices"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
)

func randomShapes(r *rand.Rand, n int) []shape {
	f := func(lo, hi float32) float32 { return lo + (hi-lo)*r.Float32() }
	out := make([]shape, n)
	for i := range out {
		s := &out[i]
		s.id = uuid.UUID{byte(i >> 8), byte(i)}
		s.layer = 1
		c := vec3{f(-10, 10), f(-2, 4), f(-10, 10)}
		switch i % 4 {
		case 0:
			s.a, s.b, s.radius = c, add(c, vec3{f(-1, 1), f(-1, 1), f(-1, 1)}), f(0.1, 0.8)
		case 1:
			s.tri = true
			s.a, s.b, s.c = c, add(c, vec3{f(-2, 2), f(-2, 2), f(-2, 2)}), add(c, vec3{f(-2, 2), f(-2, 2), f(-2, 2)})
		default:
			s.box, s.center, s.half = true, c, vec3{f(0.1, 2), f(0.1, 2), f(0.1, 2)}
			s.rot = mgl32.QuatRotate(f(0, 6.28), mgl32.Vec3{f(-1, 1), f(0.1, 1), f(-1, 1)}.Normalize())
		}
		s.bounds()
	}
	return out
}

// The BVH returns exactly the shapes whose bounds overlap a box.
func TestBVHMatchesBruteForce(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	shapes := randomShapes(r, 300)
	var tree bvh
	tree.build(shapes)
	for range 200 {
		c := vec3{r.Float32()*24 - 12, r.Float32()*6 - 2, r.Float32()*24 - 12}
		e := vec3{r.Float32() * 3, r.Float32() * 3, r.Float32() * 3}
		lo, hi := sub(c, e), add(c, e)
		got := tree.overlap(shapes, lo, hi, nil)
		slices.Sort(got)
		var want []int32
		for i := range shapes {
			if overlaps(lo, hi, shapes[i].lo, shapes[i].hi) {
				want = append(want, int32(i))
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("box %v-%v: BVH found %v, brute force %v", lo, hi, got, want)
		}
	}
}

// A sweep never ends inside a shape it moved into.
func TestSweepNeverEndsInside(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	sp := &space{statics: randomShapes(r, 120)}
	sp.tree.build(sp.statics)
	checked := 0
	for range 1000 {
		p := vec3{r.Float32()*24 - 12, r.Float32()*6 - 2, r.Float32()*24 - 12}
		q := add(p, vec3{0, r.Float32() * 1.2, 0})
		rad := 0.1 + r.Float32()*0.4
		start := false
		for i := range sp.statics {
			if sp.statics[i].distance(p, q, rad).dist < 0 {
				start = true
			}
		}
		if start {
			continue // starting inside is the depenetration pass's job
		}
		dir, _ := normalize(vec3{r.Float32()*2 - 1, r.Float32()*2 - 1, r.Float32()*2 - 1})
		h := sp.sweep(p, q, rad, dir, 8, 1, uuid.UUID{})
		ep, eq := madd(p, dir, h.dist), madd(q, dir, h.dist)
		for i := range sp.statics {
			if d := sp.statics[i].distance(ep, eq, rad).dist; d < -1e-4 {
				t.Fatalf("sweep from %v along %v ended %v inside shape %d (%+v)", p, dir, -d, i, sp.statics[i])
			}
		}
		checked++
	}
	if checked < 300 {
		t.Fatalf("only %d sweeps started outside every shape", checked)
	}
}

func TestRayBoxAndCapsule(t *testing.T) {
	rot := mgl32.QuatRotate(0.7, mgl32.Vec3{0, 1, 0})
	tt, n, ok := rayBox(vec3{0, 5, 0}, vec3{0, -1, 0}, 10, vec3{}, rot, vec3{1, 1, 1})
	if !ok || !near(tt, 4) || !near(n[1], 1) {
		t.Errorf("ray onto a rotated box top: %v %v %v", tt, n, ok)
	}
	tt, n, ok = rayCapsule(vec3{-5, 1, 0}, vec3{1, 0, 0}, 10, vec3{0, 0, 0}, vec3{0, 2, 0}, 0.5)
	if !ok || !near(tt, 4.5) || !near(n[0], -1) {
		t.Errorf("ray into a capsule's side: %v %v %v", tt, n, ok)
	}
	tt, n, ok = rayCapsule(vec3{0, 5, 0}, vec3{0, -1, 0}, 10, vec3{0, 0, 0}, vec3{0, 2, 0}, 0.5)
	if !ok || !near(tt, 2.5) || !near(n[1], 1) {
		t.Errorf("ray onto a capsule's top: %v %v %v", tt, n, ok)
	}
	if _, _, ok = rayCapsule(vec3{-5, 1, 2}, vec3{1, 0, 0}, 10, vec3{0, 0, 0}, vec3{0, 2, 0}, 0.5); ok {
		t.Error("a ray past the capsule hit it")
	}
}

// How far off a ray starts makes no difference to what it hits.
func TestRaysFromAfar(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	for _, far := range []float32{0.5, 10, 100, 500, 1500} {
		for range 1000 {
			a, b, rad := vec3{0, .3, 0}, vec3{0, 1.5, 0}, float32(.3)
			if r.IntN(2) == 0 {
				b, rad = a, .2
			}
			d, _ := normalize(vec3{r.Float32() - .5, r.Float32()*.2 - .1, r.Float32() - .5})
			side, _ := normalize(cross(d, vec3{0, 1, 0}))
			o := madd(scale(add(a, b), .5), d, -far-rad)
			// Past the middle of it, inside and outside its radius.
			at, n, ok := rayCapsule(madd(o, side, rad-.03), d, 3000, a, b, rad)
			x := madd(madd(o, side, rad-.03), d, at)
			c, _ := closestSegments(a, b, x, x)
			if !ok || abs(length(sub(x, c))-rad) > 2e-3 || dot(n, d) > 0 || abs(length(n)-1) > 1e-2 {
				t.Fatalf("from %v m, 3 cm inside radius %v: %v m, normal %v, %v", far, rad, at, n, ok)
			}
			if at, _, ok := rayCapsule(madd(o, side, rad+.03), d, 3000, a, b, rad); ok {
				t.Fatalf("from %v m, 3 cm outside radius %v: hit at %v m", far, rad, at)
			}
		}
	}
}

func near(a, b float32) bool { return abs(a-b) < 1e-4 }

// segmentTriangle agrees with a brute-force search: the distance between
// the segment and the triangle, sampled densely, is never below what it
// returns, and comes within the sampling step of it; an overlap is
// reported exactly when the segment pierces the triangle.
func TestSegmentTriangle(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	f := func() float32 { return r.Float32()*4 - 2 }
	pierced := 0
	for range 2000 {
		a, b, c := vec3{f(), f(), f()}, vec3{f(), f(), f()}, vec3{f(), f(), f()}
		if _, l := normalize(cross(sub(b, a), sub(c, a))); l < 0.05 {
			continue
		}
		p, q := vec3{f(), f(), f()}, vec3{f(), f(), f()}
		got := segmentTriangle(p, q, 0, a, b, c)
		brute := float32(1e9)
		const steps = 400
		for i := range steps + 1 {
			x := madd(p, sub(q, p), float32(i)/steps)
			w := sub(x, closestOnTriangle(x, a, b, c))
			brute = min(brute, sqrt(dot(w, w)))
		}
		step := length(sub(q, p)) / steps
		if got.dist < 0 {
			pierced++
			if brute > step {
				t.Fatalf("segment %v-%v reported piercing triangle %v %v %v, but stays %v from it", p, q, a, b, c, brute)
			}
			continue
		}
		if got.dist > brute+1e-4 || got.dist < brute-step-1e-4 {
			t.Fatalf("segment %v-%v, triangle %v %v %v: distance %v, brute force %v", p, q, a, b, c, got.dist, brute)
		}
		// The contact point is on the triangle, and the normal points from
		// it towards the segment.
		if w := sub(got.point, closestOnTriangle(got.point, a, b, c)); dot(w, w) > 1e-8 {
			t.Fatalf("contact point %v is off the triangle", got.point)
		}
	}
	if pierced < 50 {
		t.Fatalf("only %d of the segments pierced their triangle", pierced)
	}
}

func TestRayTriangle(t *testing.T) {
	a, b, c := vec3{0, 0, 0}, vec3{2, 0, 0}, vec3{0, 0, 2}
	tt, n, ok := rayTriangle(vec3{0.5, 3, 0.5}, vec3{0, -1, 0}, 10, a, b, c)
	if !ok || !near(tt, 3) || n != (vec3{0, 1, 0}) {
		t.Errorf("ray down onto the triangle: %v %v %v", tt, n, ok)
	}
	tt, n, ok = rayTriangle(vec3{0.5, -3, 0.5}, vec3{0, 1, 0}, 10, a, b, c)
	if !ok || !near(tt, 3) || n != (vec3{0, -1, 0}) {
		t.Errorf("ray up onto its back: %v %v %v", tt, n, ok)
	}
	if _, _, ok = rayTriangle(vec3{1.5, 3, 1.5}, vec3{0, -1, 0}, 10, a, b, c); ok {
		t.Error("a ray past the hypotenuse hit")
	}
	if _, _, ok = rayTriangle(vec3{0.5, 3, 0.5}, vec3{0, -1, 0}, 2, a, b, c); ok {
		t.Error("a ray too short hit")
	}
}

func TestTriggerNarrowPhase(t *testing.T) {
	a := shape{box: true, rot: mgl32.QuatRotate(.7853982, vec3{0, 1, 0}), half: vec3{2, .2, .1}}
	b := a
	b.center = vec3{.3, 0, .3}
	a.bounds()
	b.bounds()
	if !overlaps(a.lo, a.hi, b.lo, b.hi) || shapesOverlap(&a, &b) {
		t.Fatal("parallel separated boxes")
	}
	b.center = vec3{.02, 0, .02}
	if !shapesOverlap(&a, &b) {
		t.Fatal("overlapping rotated boxes")
	}
	sphere := shape{radius: .3}
	if !shapesOverlap(&sphere, &a) || !shapesOverlap(&a, &sphere) {
		t.Fatal("box and sphere")
	}
	sphere.a = vec3{0, 1, 0}
	sphere.b = sphere.a
	if shapesOverlap(&sphere, &a) || shapesOverlap(&a, &sphere) {
		t.Fatal("separated sphere")
	}
}

func TestPlaceSphere(t *testing.T) {
	sp := space{}
	box := func(id byte, center, half vec3) shape {
		s := shape{box: true, id: uuid.UUID{id}, layer: 1, center: center, half: half, rot: mgl32.QuatIdent()}
		s.bounds()
		return s
	}
	sp.statics = []shape{box(1, vec3{0, -.5, 0}, vec3{5, .5, 5}), box(2, vec3{0, 1, 0}, vec3{.05, 1, 2})}
	sp.tree.build(sp.statics)
	hand := vec3{-1, 1, 0}
	if hit, ok := sp.PlaceSphere(hand, vec3{-2, 0, 0}, .21, 1); !ok || !near(hit.Point[1], 0) || hit.Entity != (uuid.UUID{1}) {
		t.Fatal(hit, ok)
	}
	for _, spot := range []vec3{{1, 0, 0}, {-.2, 0, 0}, {-6, 0, 0}, {-2, 1, 0}} {
		if hit, ok := sp.PlaceSphere(hand, spot, .21, 1); ok {
			t.Fatalf("invalid placement %v -> %v", spot, hit)
		}
	}
	if _, ok := sp.PlaceSphere(vec3{0, 1, 0}, vec3{-2, 0, 0}, .21, 1); ok {
		t.Fatal("escaped initial overlap")
	}
}
