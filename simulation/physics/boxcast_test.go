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

func TestBoxCast(t *testing.T) {
	sp := queryScene()
	cube := vec3{.5, .5, .5}
	down, east, north := vec3{0, -1, 0}, vec3{1, 0, 0}, vec3{0, 0, 1}
	tilted := mgl32.QuatRotate(math.Pi/4, vec3{0, 0, 1})
	reach := float32(.5 * sqrt2) // of the tilted cube, along Y
	for _, tc := range []struct {
		name       string
		from       vec3
		rot        quat
		dir        vec3
		mask       uint32
		ok         bool
		entity     byte
		dist       float32
		normal, at vec3
		tol        vec3 // of the point, per axis
	}{
		{"onto the box", vec3{0, 5, 0}, ident(), down, physics.AllLayers, true, 1, 3.5 - skin, vec3{0, 1, 0}, vec3{0, 1, 0}, vec3{1e-3, 1e-3, 1e-3}},
		{"tilted onto the box", vec3{0, 5, 0}, tilted, down, physics.AllLayers, true, 1, 5 - reach - 1 - skin, vec3{0, 1, 0}, vec3{0, 1, 0}, vec3{1e-2, 1e-2, 1e-2}},
		{"into the box's side", vec3{-5, 0, 0}, ident(), east, physics.AllLayers, true, 1, 3.5 - skin, vec3{-1, 0, 0}, vec3{-1, 0, 0}, vec3{1e-3, 1e-3, 1e-3}},
		{"onto the sphere", vec3{10, 5, 0}, ident(), down, physics.AllLayers, true, 2, 3.5 - skin, vec3{0, 1, 0}, vec3{10, 1, 0}, vec3{1e-3, 1e-3, 1e-3}},
		{"into the sphere's side", vec3{10, 0, -5}, ident(), north, physics.AllLayers, true, 2, 3.5 - skin, vec3{0, 0, -1}, vec3{10, 0, -1}, vec3{1e-3, 1e-3, 1e-3}},
		{"onto the capsule", vec3{20, 5, 0}, ident(), down, physics.AllLayers, true, 3, 2.5 - skin, vec3{0, 1, 0}, vec3{20, 2, 0}, vec3{1e-3, 1e-3, 1e-3}},
		{"into the capsule's side", vec3{20, .5, -5}, ident(), north, physics.AllLayers, true, 3, 3.5 - skin, vec3{0, 0, -1}, vec3{20, .5, -1}, vec3{1e-3, .51, 1e-3}},
		{"onto the mesh", vec3{30, 5, 0}, ident(), down, physics.AllLayers, true, 4, 3.5 - skin, vec3{0, 1, 0}, vec3{30, 1, 0}, vec3{.5, 1e-3, .5}},
		{"into the mesh's side", vec3{30, 0, -5}, ident(), north, physics.AllLayers, true, 4, 3.5 - skin, vec3{0, 0, -1}, vec3{30, 0, -1}, vec3{.5, .5, 1e-3}},
		{"onto the character", vec3{40, 5, 0}, ident(), down, physics.AllLayers, true, 5, 1.5 - skin, vec3{0, 1, 0}, vec3{40, 3, 0}, vec3{1e-3, 1e-3, 1e-3}},
		{"through a trigger", vec3{50, 5, 0}, ident(), down, physics.AllLayers, false, 0, 0, vec3{}, vec3{}, vec3{}},
		{"through a mesh trigger", vec3{60, 5, 0}, ident(), down, physics.AllLayers, false, 0, 0, vec3{}, vec3{}, vec3{}},
		{"layer 2, mask 1", vec3{70, 5, 0}, ident(), down, 1, false, 0, 0, vec3{}, vec3{}, vec3{}},
		{"layer 2, mask 2", vec3{70, 5, 0}, ident(), down, 2, true, 8, 3.5 - skin, vec3{0, 1, 0}, vec3{70, 1, 0}, vec3{1e-3, 1e-3, 1e-3}},
		{"too short", vec3{0, 5, 0}, ident(), down, physics.AllLayers, false, 0, 0, vec3{}, vec3{}, vec3{}},
		// Where the cast starts.
		{"starts in the box, going in", vec3{0, 1.2, 0}, ident(), down, physics.AllLayers, true, 1, 0, vec3{0, 1, 0}, vec3{0, 1, 0}, vec3{9, .2, 9}},
		{"starts in the box, leaving", vec3{0, 1.2, 0}, ident(), vec3{0, 1, 0}, physics.AllLayers, false, 0, 0, vec3{}, vec3{}, vec3{}},
		{"starts in the box, along it", vec3{0, 1.2, 0}, ident(), north, physics.AllLayers, false, 0, 0, vec3{}, vec3{}, vec3{}},
		{"starts on the box, along it", vec3{0, 1.5, 0}, ident(), east, physics.AllLayers, false, 0, 0, vec3{}, vec3{}, vec3{}},
		{"starts on the mesh, along it", vec3{30, 1.5, 0}, ident(), north, physics.AllLayers, false, 0, 0, vec3{}, vec3{}, vec3{}},
		{"starts on the sphere, going in", vec3{10, 1.5, 0}, ident(), down, physics.AllLayers, true, 2, 0, vec3{0, 1, 0}, vec3{10, 1, 0}, vec3{1e-3, 1e-3, 1e-3}},
		{"starts on the sphere, leaving", vec3{10, 1.5, 0}, ident(), vec3{0, 1, 0}, physics.AllLayers, false, 0, 0, vec3{}, vec3{}, vec3{}},
	} {
		most := float32(10)
		if tc.name == "too short" {
			most = 3
		}
		if tc.name == "starts on the box, along it" {
			most = 5 // short of the sphere
		}
		if tc.name == "starts on the mesh, along it" {
			// Short of the edge: at it, the mesh's side is within skin, as
			// it is for SphereCast.
			most = .4
		}
		h, ok := sp.BoxCast(tc.from, tc.rot, cube, tc.dir, most, tc.mask)
		if ok != tc.ok {
			t.Errorf("%s: hit %v %+v", tc.name, ok, h)
			continue
		}
		if !ok {
			continue
		}
		if h.Entity != id(tc.entity) || !near(h.Distance, tc.dist) || h.Normal.Sub(tc.normal).Len() > 1e-3 {
			t.Errorf("%s: %+v, want %d at %v, normal %v", tc.name, h, tc.entity, tc.dist, tc.normal)
		}
		if d := h.Point.Sub(tc.at); abs(d[0]) > tc.tol[0] || abs(d[1]) > tc.tol[1] || abs(d[2]) > tc.tol[2] {
			t.Errorf("%s: point %v, want %v", tc.name, h.Point, tc.at)
		}
	}
	for _, bad := range []struct {
		from, half, dir vec3
		most            float32
	}{
		{vec3{float32(math.NaN()), 5, 0}, cube, down, 10},
		{vec3{0, 5, 0}, vec3{.5, -.1, .5}, down, 10},
		{vec3{0, 5, 0}, vec3{.5, float32(math.Inf(1)), .5}, down, 10},
		{vec3{0, 5, 0}, cube, vec3{}, 10},
		{vec3{0, 5, 0}, cube, down, 0},
		{vec3{0, 5, 0}, cube, down, float32(math.NaN())},
	} {
		if h, ok := sp.BoxCast(bad.from, ident(), bad.half, bad.dir, bad.most, physics.AllLayers); ok {
			t.Errorf("invalid cast %+v hit %+v", bad, h)
		}
	}
	// A zero rotation is the identity; a flat box is a rectangle.
	if h, ok := sp.BoxCast(vec3{0, 5, 0}, quat{}, cube, down, 10, physics.AllLayers); !ok || !near(h.Distance, 3.5-skin) {
		t.Errorf("zero rotation: %+v %v", h, ok)
	}
	if h, ok := sp.BoxCast(vec3{0, 5, 0}, ident(), vec3{.5, 0, .5}, down, 10, physics.AllLayers); !ok || !near(h.Distance, 4-skin) {
		t.Errorf("flat box: %+v %v", h, ok)
	}
}

// The box keeps its rotation: a long plank turned 90 degrees passes between
// two posts that the unturned plank hits.
func TestBoxCastKeepsItsRotation(t *testing.T) {
	sp := newSpace([]shape{boxShape(1, vec3{-1, 0, 5}, vec3{.2, 1, .2}, ident()), boxShape(2, vec3{1, 0, 5}, vec3{.2, 1, .2}, ident())}, nil, nil)
	plank := vec3{1.5, .1, .1}
	if h, ok := sp.BoxCast(vec3{}, ident(), plank, vec3{0, 0, 1}, 10, physics.AllLayers); !ok || !near(h.Distance, 5-.2-.1-skin) {
		t.Errorf("across: %+v %v", h, ok)
	}
	turned := mgl32.QuatRotate(math.Pi/2, vec3{0, 1, 0})
	if h, ok := sp.BoxCast(vec3{}, turned, plank, vec3{0, 0, 1}, 10, physics.AllLayers); ok {
		t.Errorf("along: hit %+v", h)
	}
}

// flatGrid is an n by n grid of 1 m cells at height y, two triangles each,
// all of one mesh.
func flatGrid(n byte, cells int, y float32) []shape {
	var out []shape
	tri := func(a, b, c vec3) {
		s := shape{id: id(n), tri: true, layer: 1, a: a, b: b, c: c}
		s.bounds()
		out = append(out, s)
	}
	for j := range cells {
		for i := range cells {
			x, z := float32(i), float32(j)
			tri(vec3{x, y, z}, vec3{x + 1, y, z + 1}, vec3{x + 1, y, z})
			tri(vec3{x, y, z}, vec3{x, y, z + 1}, vec3{x + 1, y, z + 1})
		}
	}
	return out
}

// A box sliding over a flat mesh does not catch on the edges inside it,
// resting on it, a little above or a little sunk; a wall of the same mesh
// still stops it.
func TestBoxCastFlatMeshHasNoSeams(t *testing.T) {
	floor := flatGrid(1, 8, 0)
	sp := newSpace(floor, nil, nil)
	walled := slices.Clone(floor)
	for _, w := range [2][3]vec3{{{6, 0, 0}, {6, 2, 8}, {6, 0, 8}}, {{6, 0, 0}, {6, 2, 0}, {6, 2, 8}}} {
		s := shape{id: id(1), tri: true, layer: 1, a: w[0], b: w[1], c: w[2]}
		s.bounds()
		walled = append(walled, s)
	}
	wsp := newSpace(walled, nil, nil)
	half := vec3{.3, .3, .3}
	for _, y := range []float32{0, .002, -.001, -.05} {
		for _, dir := range []vec3{{1, 0, 0}, {1, 0, 1}, {1, 0, .3}, {0, 0, 1}} {
			for _, yaw := range []float32{0, .5} {
				rot := mgl32.QuatRotate(yaw, vec3{0, 1, 0})
				from := vec3{1.5, .3 + y, 1.5}
				if h, ok := sp.BoxCast(from, rot, half, dir, 4, physics.AllLayers); ok {
					t.Errorf("at %v, along %v, turned %v: caught at %+v", y, dir, yaw, h)
				}
				if dir != (vec3{1, 0, 0}) || yaw != 0 {
					continue
				}
				if h, ok := wsp.BoxCast(from, rot, half, dir, 6, physics.AllLayers); !ok || !near(h.Distance, 6-1.5-.3-skin) || h.Normal != (vec3{-1, 0, 0}) {
					t.Errorf("at %v: the wall %+v %v", y, h, ok)
				}
			}
		}
	}
	// The edge of a lone plate is not a seam.
	plate := newSpace(flatGrid(2, 1, 0), nil, nil)
	if h, ok := plate.BoxCast(vec3{-2, 0, .5}, ident(), half, vec3{1, 0, 0}, 4, physics.AllLayers); !ok || !near(h.Distance, 2-.3-skin) {
		t.Errorf("the plate's edge: %+v %v", h, ok)
	}
}

func TestBoxCastGround(t *testing.T) {
	sp := quarters(t, 1, func(x, z float64) float64 { return 0 })
	half := vec3{.5, .5, .5}
	if h, ok := sp.BoxCast(vec3{5, 5, 5}, ident(), half, vec3{0, -1, 0}, 10, physics.AllLayers); !ok || !near(h.Distance, 4.5-skin) ||
		h.Normal.Sub(vec3{0, 1, 0}).Len() > 1e-4 || abs(h.Point[1]) > 1e-3 || h.Point.Sub(vec3{5, 0, 5}).Len() > .71 || h.Entity != id(4) {
		t.Errorf("onto the ground: %+v %v", h, ok)
	}
	// Across the seams of its cells and of the four grounds.
	for _, y := range []float32{0, -.001} {
		for _, dir := range []vec3{{1, 0, 0}, {1, 0, 1}, {0, 0, 1}} {
			if h, ok := sp.BoxCast(vec3{5, .5 + y, 5}, mgl32.QuatRotate(.3, vec3{0, 1, 0}), half, dir, 6, physics.AllLayers); ok {
				t.Errorf("at %v along %v: caught at %+v", y, dir, h)
			}
		}
	}
	// Into its side.
	if h, ok := sp.BoxCast(vec3{-5, -1, 5}, ident(), half, vec3{1, 0, 0}, 10, physics.AllLayers); !ok || !near(h.Distance, 4.5-skin) ||
		h.Normal.Sub(vec3{-1, 0, 0}).Len() > 1e-4 {
		t.Errorf("into the side: %+v %v", h, ok)
	}
	// Starting in it.
	if h, ok := sp.BoxCast(vec3{5, 0, 5}, ident(), half, vec3{0, -1, 0}, 10, physics.AllLayers); !ok || h.Distance != 0 || h.Normal[1] < .99 {
		t.Errorf("in it, going deeper: %+v %v", h, ok)
	}
	if h, ok := sp.BoxCast(vec3{5, 0, 5}, ident(), half, vec3{0, 1, 0}, 10, physics.AllLayers); ok {
		t.Errorf("in it, leaving: %+v", h)
	}
	if h, ok := sp.BoxCast(vec3{5, 5, 5}, ident(), half, vec3{0, -1, 0}, 10, 2); ok {
		t.Errorf("off the mask: %+v", h)
	}
}

// On rough grounds, a box cast agrees with one against the same triangles
// as a mesh, but where it passes an edge within skin: one may take that as
// a seam and the other not. Neither goes into the ground or the triangles
// on the way.
func TestBoxCastGroundIsItsTriangles(t *testing.T) {
	casts, differ := 0, 0
	for seed := range uint64(12) {
		r := rand.New(rand.NewPCG(seed, 91))
		sp := quarters(t, 1, rough(seed, 1.5))
		mesh := newSpace(soilTriangles(sp), nil, nil)
		for range 100 {
			from := vec3{r.Float32() * 16, 4 + r.Float32()*2, r.Float32() * 16}
			dir := randomDir(r)
			dir[1] = -abs(dir[1]) - .2
			dir, _ = normalize(dir)
			rot := mgl32.QuatRotate(r.Float32()*6, randomDir(r))
			half := vec3{.1 + r.Float32(), .1 + r.Float32(), .1 + r.Float32()}
			h1, ok1 := sp.BoxCast(from, rot, half, dir, 20, physics.AllLayers)
			h2, ok2 := mesh.BoxCast(from, rot, half, dir, 20, physics.AllLayers)
			casts++
			if ok1 != ok2 || (ok1 && !(abs(h1.Distance-h2.Distance) < 2*skin)) {
				differ++
			}
			for _, h := range []struct {
				name string
				hit  physics.Hit
				ok   bool
			}{{"ground", h1, ok1}, {"triangles", h2, ok2}} {
				end := float32(20)
				if h.ok {
					end = h.hit.Distance
					if on := mesh.OverlapSphere(h.hit.Point, 2*skin, solids, nil); len(on) == 0 {
						t.Fatalf("seed %d, %s: %+v is not on the ground (from %v along %v, %v %v)", seed, h.name, h.hit, from, dir, rot, half)
					}
				}
				for k := range 101 {
					c := madd(from, dir, end*float32(k)/100)
					if in := mesh.OverlapBox(c, rot, half, solids, nil); len(in) > 0 {
						t.Fatalf("seed %d, %s: into the triangles at %v of %v (from %v along %v, %v %v)", seed, h.name, end*float32(k)/100, end, from, dir, rot, half)
					}
					if in := sp.OverlapBox(c, rot, half, solids, nil); len(in) > 0 {
						t.Fatalf("seed %d, %s: into the ground at %v of %v (from %v along %v, %v %v)", seed, h.name, end*float32(k)/100, end, from, dir, rot, half)
					}
				}
			}
		}
	}
	if differ*100 > casts {
		t.Fatalf("%d of %d casts differ", differ, casts)
	}
}

// Wherever it stops, the box overlaps nothing, and it stops within skin of
// what it hit; a cast that misses overlaps nothing all the way.
func TestBoxCastNeverEnters(t *testing.T) {
	r := rand.New(rand.NewPCG(21, 22))
	shapes := randomShapes(r, 200)
	sp := newSpace(shapes, nil, nil)
	at := func(c, half vec3, rot quat) shape {
		s := shape{box: true, center: c, rot: rot, half: half}
		s.bounds()
		return s
	}
	var found []uuid.UUID
	overlapping := func(q shape) (uuid.UUID, bool) {
		found = sp.OverlapBox(q.center, q.rot, q.half, physics.Filter{Mask: physics.AllLayers}, found[:0])
		if len(found) > 0 {
			return found[0], true
		}
		return uuid.UUID{}, false
	}
	hits, casts := 0, 0
	for casts < 400 {
		from := vec3{r.Float32()*24 - 12, r.Float32()*8 - 3, r.Float32()*24 - 12}
		half := vec3{.05 + r.Float32()*.6, .05 + r.Float32()*.6, .05 + r.Float32()*.6}
		rot := mgl32.QuatRotate(r.Float32()*6, randomDir(r))
		if _, in := overlapping(at(from, half, rot)); in {
			continue
		}
		casts++
		dir := randomDir(r)
		h, ok := sp.BoxCast(from, rot, half, dir, 10, physics.AllLayers)
		end := float32(10)
		if ok {
			hits++
			end = h.Distance
			if !(h.Distance >= 0 && h.Distance <= 10) {
				t.Fatalf("distance %v", h.Distance)
			}
			// Grown by twice the skin at the hit, it overlaps what it hit.
			grown := at(madd(from, dir, h.Distance), add(half, vec3{2 * skin, 2 * skin, 2 * skin}), rot)
			near, on := false, false
			for i := range shapes {
				if shapes[i].id == h.Entity {
					near = near || shapesOverlap(&grown, &shapes[i])
					on = on || abs(shapes[i].distance(h.Point, h.Point, 0).dist) < 2*skin
				}
			}
			if !near || !on {
				t.Fatalf("hit %+v, but not near it (%v) or not on it (%v) (from %v along %v, %v %v)", h, near, on, from, dir, rot, half)
			}
		}
		for k := 0; k <= 400; k++ {
			if id, in := overlapping(at(madd(from, dir, end*float32(k)/400), half, rot)); in {
				t.Fatalf("went into %v at %v of %v (hit %v %+v; from %v along %v, %v %v)", id, end*float32(k)/400, end, ok, h, from, dir, rot, half)
			}
		}
	}
	if hits < 100 {
		t.Fatalf("only %d of %d casts hit", hits, casts)
	}
}

// The same casts on a space built from the shapes in another order give
// the same answers, bit for bit, and allocate nothing.
func TestBoxCastDeterministic(t *testing.T) {
	r := rand.New(rand.NewPCG(23, 24))
	shapes := randomShapes(r, 300)
	shuffled := slices.Clone(shapes)
	r.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
	// A mesh keeps the order of its triangles.
	grid := flatGrid(250, 6, -2)
	a := newSpace(append(shapes, grid...), nil, nil)
	b := newSpace(append(shuffled, grid...), nil, nil)
	for range 300 {
		o := vec3{r.Float32()*24 - 12, r.Float32()*6 - 2, r.Float32()*24 - 12}
		rot := mgl32.QuatRotate(r.Float32()*6, randomDir(r))
		half := vec3{r.Float32(), r.Float32(), r.Float32()}
		d := randomDir(r)
		h1, k1 := a.BoxCast(o, rot, half, d, 10, physics.AllLayers)
		h2, k2 := b.BoxCast(o, rot, half, d, 10, physics.AllLayers)
		if h1 != h2 || k1 != k2 {
			t.Fatalf("%+v %v / %+v %v", h1, k1, h2, k2)
		}
	}
	sp := queryScene()
	allocs := testing.AllocsPerRun(100, func() {
		sp.BoxCast(vec3{0, 5, 0}, ident(), vec3{.5, .5, .5}, vec3{0, -1, 0}, 10, physics.AllLayers)
		sp.BoxCast(vec3{30, 5, 0}, ident(), vec3{.5, .5, .5}, vec3{0, -1, 0}, 10, physics.AllLayers)
		sp.BoxCast(vec3{10, 5, 0}, ident(), vec3{.5, .5, .5}, vec3{0, -1, 0}, 10, physics.AllLayers)
	})
	if allocs != 0 {
		t.Fatalf("%v allocations per run", allocs)
	}
}

func BenchmarkBoxCast(b *testing.B) {
	sp, pts := benchScene()
	rot := mgl32.QuatRotate(.4, vec3{0, 1, 0})
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		sp.BoxCast(pts[i%len(pts)], rot, vec3{.3, .6, .3}, vec3{1, -.2, .5}, 5, physics.AllLayers)
	}
}
