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

// land is a ground of the heights h(x, z) in world coordinates.
func land(x, z, step float32, w, d int, h func(x, z float64) float64) physics.Ground {
	g := physics.Ground{Origin: vec3{x, 0, z}, Spacing: step, Width: w, Depth: d, Layer: 1}
	for j := range d {
		for i := range w {
			g.Heights = append(g.Heights, float32(h(float64(x)+float64(i)*float64(step), float64(z)+float64(j)*float64(step))))
		}
	}
	return g
}

func rough(seed uint64, size float64) func(x, z float64) float64 {
	return func(x, z float64) float64 {
		// The same at the same place whichever ground asks.
		k := uint64(int64(math.Round(x*64)))*0x9E3779B185EBCA87 ^ uint64(int64(math.Round(z*64)))*0xC2B2AE3D27D4EB4F
		return size * (rand.New(rand.NewPCG(seed, k)).Float64() - .5)
	}
}

func setGround(t testing.TB, sp *space, n byte, g physics.Ground) {
	t.Helper()
	if err := sp.SetGround(id(n), g); err != nil {
		t.Fatal(err)
	}
}

// triangles is every triangle of the grounds of sp, with the walls that the
// outline of a 16 m square starting at 0, 0 has, far down.
func soilTriangles(sp *space) []shape {
	const deep = -200
	var out []shape
	tri := func(n uuid.UUID, a, b, c vec3) {
		s := shape{id: n, tri: true, layer: 1, a: a, b: b, c: c}
		s.bounds()
		out = append(out, s)
	}
	for k := range sp.grounds {
		g := &sp.grounds[k]
		at := func(i, j int) vec3 {
			return vec3{g.Origin[0] + float32(i)*g.Spacing, g.Origin[1] + g.Heights[j*g.Width+i], g.Origin[2] + float32(j)*g.Spacing}
		}
		for j := range g.Depth - 1 {
			for i := range g.Width - 1 {
				tri(g.id, at(i, j), at(i+1, j+1), at(i+1, j))
				tri(g.id, at(i, j), at(i, j+1), at(i+1, j+1))
			}
		}
		wall := func(a, b vec3) {
			if (a[0] != b[0] || (a[0] != 0 && a[0] != 16)) && (a[2] != b[2] || (a[2] != 0 && a[2] != 16)) {
				return
			}
			c, d := a, b
			c[1], d[1] = deep, deep
			tri(g.id, a, b, c)
			tri(g.id, b, d, c)
		}
		for i := range g.Width - 1 {
			wall(at(i, 0), at(i+1, 0))
			wall(at(i, g.Depth-1), at(i+1, g.Depth-1))
		}
		for j := range g.Depth - 1 {
			wall(at(0, j), at(0, j+1))
			wall(at(g.Width-1, j), at(g.Width-1, j+1))
		}
	}
	return out
}

// quarters is a 16 m square of four grounds that share their edges.
func quarters(t testing.TB, step float32, h func(x, z float64) float64) *space {
	sp := &space{}
	n := int(8/step) + 1
	for k := range 4 {
		setGround(t, sp, byte(4-k), land(float32(k%2)*8, float32(k/2)*8, step, n, n, h))
	}
	return sp
}

func surface(sp *space, x, z float32) (y float32, inside bool) {
	y = -math.MaxFloat32
	for i := range sp.grounds {
		if g := &sp.grounds[i]; g.covers(float64(x), float64(z)) {
			h, _, _ := g.at(float64(x), float64(z))
			y, inside = max(y, float32(h)), true
		}
	}
	return y, inside
}

func randomDir(r *rand.Rand) vec3 {
	for {
		if d, l := normalize(vec3{r.Float32()*2 - 1, r.Float32()*2 - 1, r.Float32()*2 - 1}); l > .1 {
			return d
		}
	}
}

// checkGroundQueries compares the queries of grounds with every triangle of
// them, for one seed.
func checkGroundQueries(t *testing.T, seed uint64) {
	r := rand.New(rand.NewPCG(seed, 77))
	step := []float32{.5, 1, 2}[r.IntN(3)]
	size := []float64{0, .2, 1, 4}[r.IntN(4)] * float64(step)
	sp := quarters(t, step, rough(seed, size))
	tris := soilTriangles(sp)
	nearest := func(p, q vec3, rad float32) float32 {
		d := float32(math.MaxFloat32)
		for i := range tris {
			d = min(d, tris[i].distance(p, q, rad).dist)
		}
		return d
	}
	under := func(p vec3) bool {
		y, in := surface(sp, p[0], p[2])
		return in && p[1] < y
	}
	for range 60 {
		p := vec3{r.Float32()*20 - 2, (r.Float32() - .3) * 4, r.Float32()*20 - 2}
		if r.IntN(4) == 0 { // over a seam
			p[0] = 8
		}
		if r.IntN(8) == 0 {
			p[2] = float32(r.IntN(9))
		}
		d := randomDir(r)
		dist := r.Float32() * 20

		// Rays.
		best, hit := dist, false
		if under(p) {
			best, hit = 0, true
		} else {
			for i := range tris {
				if at, _, ok := tris[i].rayCast(p, d, best); ok {
					best, hit = at, true
				}
			}
		}
		h, ok := sp.RayCast(p, d, dist, 1)
		if ok != hit || (ok && abs(h.Distance-best) > 2e-3) {
			// A ray along an edge may go either way.
			w, again := sp.RayCast(add(p, vec3{1e-4, 2e-4, 1e-4}), d, dist, 1)
			if v, third := sp.RayCast(sub(p, vec3{1e-4, 2e-4, 1e-4}), d, dist, 1); (again != hit || abs(w.Distance-best) > .02) && (third != hit || abs(v.Distance-best) > .02) {
				t.Errorf("seed %d: ray from %v along %v for %v: %v %v, want %v %v", seed, p, d, dist, h, ok, best, hit)
			}
		}
		if ok && h.Distance > 0 && dot(h.Normal, d) > 0 {
			t.Errorf("seed %d: ray along %v hit a normal %v", seed, d, h.Normal)
		}

		// Distances and overlaps, of spheres, upright capsules and others.
		rad := r.Float32()
		q := p
		switch r.IntN(3) {
		case 1:
			q[1] += r.Float32() * 2
		case 2:
			q = madd(p, randomDir(r), 2*r.Float32())
		}
		want := nearest(p, q, rad)
		in := under(p) || under(q)
		buried := in || want < -rad+1e-3 // or crossing the surface
		c, _, ok := sp.groundDistance(p, q, rad, 1, 1)
		switch {
		case buried:
			if !ok || c.dist >= 0 || (in && c.dist > 1e-3-rad) {
				t.Errorf("seed %d: segment %v-%v r %v in the ground is at %v %v", seed, p, q, rad, c, ok)
			}
		case ok != (want <= 1) && abs(want-1) > 1e-3, ok && abs(c.dist-want) > 1e-3:
			t.Errorf("seed %d: segment %v-%v r %v: %v %v, want %v", seed, p, q, rad, c, ok, want)
		case ok && p == q:
			if e := length(sub(madd(c.point, c.normal, c.dist+rad), p)); e > 1e-3 {
				t.Errorf("seed %d: from %v along %v by %v and %v is %v off %v", seed, c.point, c.normal, c.dist, rad, e, p)
			}
		}
		if got := sp.OverlapCapsule(p, q, rad, solids, nil); (len(got) > 0) != (buried || want < 0) && abs(want) > 1e-3 {
			t.Errorf("seed %d: overlap of %v-%v r %v: %v, want distance %v", seed, p, q, rad, got, want)
		}
		rot := mgl32.QuatRotate(r.Float32()*6, randomDir(r))
		b := shape{box: true, center: p, rot: rot, half: vec3{r.Float32() + .01, r.Float32() + .01, r.Float32() + .01}}
		b.bounds()
		var boxed []uuid.UUID
		for i := range tris {
			if overlaps(b.lo, b.hi, tris[i].lo, tris[i].hi) && shapesOverlap(&b, &tris[i]) {
				boxed = append(boxed, tris[i].id)
			}
		}
		for i := range sp.grounds {
			if g := &sp.grounds[i]; g.covers(float64(p[0]), float64(p[2])) && under(p) {
				boxed = append(boxed, g.id)
			}
		}
		got := sp.OverlapBox(p, rot, b.half, solids, nil)
		for _, n := range boxed {
			if !slices.Contains(got, n) {
				t.Errorf("seed %d: box at %v: %v, want %v", seed, p, got, boxed)
			}
		}
		// Beyond that only those it reaches through an inner side.
		for _, n := range got {
			g := &sp.grounds[slices.IndexFunc(sp.grounds, func(g ground) bool { return g.id == n })]
			if len(boxed) == 0 || float64(b.hi[0]) < g.x || float64(b.lo[0]) > g.endX || float64(b.hi[2]) < g.z || float64(b.lo[2]) > g.endZ {
				t.Errorf("seed %d: box at %v: %v, want %v", seed, p, got, boxed)
			}
		}

		// Sweeps: they end skin short of the ground, not before and not after.
		if buried || want < 2*skin {
			continue
		}
		s := sp.sweep(p, q, rad, d, dist, 1, uuid.UUID{})
		if s.hit != (s.dist < dist) && abs(s.dist-dist) > 1e-4 {
			t.Errorf("seed %d: sweep %+v for %v", seed, s, dist)
		}
		for k := range 21 {
			at := s.dist * float32(k) / 20
			if e := nearest(madd(p, d, at), madd(q, d, at), rad); e < skin-2e-3 {
				t.Errorf("seed %d: sweep of %v-%v r %v along %v for %v: %v in front of the ground at %v of %+v", seed, p, q, rad, d, dist, e, at, s)
				break
			}
		}
		if s.hit {
			if e := nearest(madd(p, d, s.dist), madd(q, d, s.dist), rad); e > skin+2e-3 {
				t.Errorf("seed %d: sweep of %v-%v r %v along %v stopped %v off the ground: %+v", seed, p, q, rad, d, e, s)
			}
		}
	}
}

func TestGroundQueriesMatchBruteForce(t *testing.T) {
	for seed := range uint64(24) {
		checkGroundQueries(t, seed)
	}
}

// Long rays and casts over a big ground, which step over what is far below
// them, hit what every triangle of it says.
func TestLongCastsOverGround(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 5))
	peaks := func(x, z float64) float64 { // low land with a few steep hills
		return 2*math.Sin(x/3)*math.Sin(z/4) + 30*math.Max(0, math.Sin(x/17)*math.Sin(z/13)-.6)
	}
	sp := &space{}
	setGround(t, sp, 1, land(-100, -64, 1, 201, 129, peaks))
	tris := soilTriangles(sp)
	hits := 0
	for range 400 {
		p := vec3{r.Float32()*240 - 120, 3 + r.Float32()*12, r.Float32()*160 - 80}
		if y, in := surface(sp, p[0], p[2]); !in || p[1] < y+.6 {
			p[1] += 14 // from outside and above, over the sides
		}
		d, _ := normalize(vec3{r.Float32()*2 - 1, -.1 * r.Float32(), r.Float32()*2 - 1})
		best, want := float32(300), false
		for i := range tris {
			if at, _, ok := tris[i].rayCast(p, d, best); ok {
				best, want = at, true
			}
		}
		h, ok := sp.RayCast(p, d, 300, 1)
		if ok != want || ok && abs(h.Distance-best) > .01 {
			t.Errorf("ray from %v along %v: %+v %v, want %v %v", p, d, h, ok, best, want)
		}
		if ok {
			hits++
		}
		// A thin sphere goes almost as far as the ray, and never farther.
		s, hit := sp.SphereCast(p, .01, d, 300, 1)
		if want && (!hit || s.Distance > best+1e-3) {
			t.Errorf("sphere from %v along %v: %+v %v, the ray went %v", p, d, s, hit, best)
		}
	}
	if hits < 50 || hits > 350 {
		t.Errorf("%d of 400 rays hit: not much of a test", hits)
	}
}

func FuzzGroundQueries(f *testing.F) {
	for seed := range uint64(2) {
		f.Add(1000 + seed)
	}
	f.Fuzz(checkGroundQueries)
}
