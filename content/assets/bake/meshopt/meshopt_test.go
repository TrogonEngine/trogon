package meshopt

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

// mesh is a test mesh.
type mesh struct {
	pos    []float32
	stride int
	idx    []uint32
}

func (m mesh) nv() int { return len(m.pos) / m.stride }

func (m mesh) p(v uint32) vec3 { return at(m.pos, m.stride, v) }

// normal returns the unnormalized normal of the triangle at index i.
func (m mesh) normal(idx []uint32, i int) vec3 {
	p0 := m.p(idx[i])
	return m.p(idx[i+1]).sub(p0).cross(m.p(idx[i+2]).sub(p0))
}

// uvSphere is a UV sphere of radius r with cols segments around and rows
// from pole to pole. Each vertex holds xyz and uv (stride 5); the u=0 and
// u=1 columns are separate vertices at the same positions (a UV seam);
// each pole is one vertex. Triangles wind counter-clockwise seen from
// outside.
func uvSphere(cols, rows int, r float32) mesh {
	m := mesh{stride: 5}
	vert := func(x, y, z, u, v float64) uint32 {
		m.pos = append(m.pos, float32(x), float32(y), float32(z), float32(u), float32(v))
		return uint32(len(m.pos)/5 - 1)
	}
	top := vert(0, float64(r), 0, 0.5, 0)
	ring := func(i, j int) uint32 { return uint32(1 + (i-1)*(cols+1) + j) }
	for i := 1; i < rows; i++ {
		th := math.Pi * float64(i) / float64(rows)
		for j := 0; j <= cols; j++ {
			ph := 2 * math.Pi * float64(j%cols) / float64(cols)
			vert(float64(r)*math.Sin(th)*math.Cos(ph), float64(r)*math.Cos(th), float64(r)*math.Sin(th)*math.Sin(ph),
				float64(j)/float64(cols), float64(i)/float64(rows))
		}
	}
	bottom := vert(0, -float64(r), 0, 0.5, 1)
	for j := range cols {
		m.idx = append(m.idx, top, ring(1, j+1), ring(1, j))
		m.idx = append(m.idx, bottom, ring(rows-1, j), ring(rows-1, j+1))
	}
	for i := 1; i < rows-1; i++ {
		for j := range cols {
			a, b := ring(i, j), ring(i, j+1)
			c, d := ring(i+1, j), ring(i+1, j+1)
			m.idx = append(m.idx, a, b, d, a, d, c)
		}
	}
	return m
}

// grid is an n by n quad grid over [0, size]² in the xy plane, facing +z,
// with height h(x, y) (nil for flat). Stride 3.
func grid(n int, size float32, h func(x, y float64) float64) mesh {
	m := mesh{stride: 3}
	for y := 0; y <= n; y++ {
		for x := 0; x <= n; x++ {
			fx := float64(size) * float64(x) / float64(n)
			fy := float64(size) * float64(y) / float64(n)
			z := 0.0
			if h != nil {
				z = h(fx, fy)
			}
			m.pos = append(m.pos, float32(fx), float32(fy), float32(z))
		}
	}
	id := func(x, y int) uint32 { return uint32(y*(n+1) + x) }
	for y := range n {
		for x := range n {
			a, b, c, d := id(x, y), id(x+1, y), id(x, y+1), id(x+1, y+1)
			m.idx = append(m.idx, a, b, d, a, d, c)
		}
	}
	return m
}

func wavy(x, y float64) float64 { return 0.05 * math.Sin(3*x) * math.Cos(2*y) }

// checkTriangles checks that idx is a triangle list of m's vertices with
// no degenerate triangle (repeated vertex, shared position or zero area).
func checkTriangles(t *testing.T, m mesh, idx []uint32) {
	t.Helper()
	if len(idx)%3 != 0 {
		t.Fatalf("%d indices is not a triangle list", len(idx))
	}
	for i := 0; i < len(idx); i += 3 {
		a, b, c := idx[i], idx[i+1], idx[i+2]
		if int(max(a, b, c)) >= m.nv() {
			t.Fatalf("triangle %d: index out of range", i/3)
		}
		if a == b || b == c || a == c || m.p(a) == m.p(b) || m.p(b) == m.p(c) || m.p(a) == m.p(c) {
			t.Fatalf("triangle %d (%d %d %d) is degenerate", i/3, a, b, c)
		}
		if n := m.normal(idx, i); n.length() == 0 {
			t.Fatalf("triangle %d has zero area", i/3)
		}
	}
}

// checkClosed checks that every edge, with vertices joined by position,
// is used by exactly two triangles, once in each direction.
func checkClosed(t *testing.T, m mesh, idx []uint32) {
	t.Helper()
	vpid, _, _ := weld(m.pos, m.stride, m.nv())
	type dir struct{ a, b int32 }
	edges := map[dir]int{}
	for i := 0; i < len(idx); i += 3 {
		for k := range 3 {
			edges[dir{vpid[idx[i+k]], vpid[idx[i+(k+1)%3]]}]++
		}
	}
	for e, n := range edges {
		if n != 1 || edges[dir{e.b, e.a}] != 1 {
			t.Fatalf("edge %v used %d times, reverse %d times: surface not closed", e, n, edges[dir{e.b, e.a}])
		}
	}
}

func area(m mesh, idx []uint32) float64 {
	s := 0.0
	for i := 0; i < len(idx); i += 3 {
		s += m.normal(idx, i).length() / 2
	}
	return s
}

func TestInputMeshes(t *testing.T) {
	s := uvSphere(64, 32, 2)
	checkTriangles(t, s, s.idx)
	checkClosed(t, s, s.idx)
	for i := 0; i < len(s.idx); i += 3 {
		if s.normal(s.idx, i).dot(s.p(s.idx[i])) <= 0 {
			t.Fatalf("sphere triangle %d faces inward", i/3)
		}
	}
	g := grid(8, 1, nil)
	checkTriangles(t, g, g.idx)
	for i := 0; i < len(g.idx); i += 3 {
		if g.normal(g.idx, i)[2] <= 0 {
			t.Fatalf("grid triangle %d faces down", i/3)
		}
	}
}

func TestSimplify(t *testing.T) {
	const r = 2
	sphere := uvSphere(64, 32, r)
	wave := grid(48, 2, wavy)
	cases := []struct {
		name   string
		m      mesh
		closed bool
		// outward reports whether triangle i of idx faces the right way.
		outward func(m mesh, idx []uint32, i int) bool
	}{
		{"sphere", sphere, true, func(m mesh, idx []uint32, i int) bool {
			c := m.p(idx[i]).add(m.p(idx[i+1])).add(m.p(idx[i+2]))
			return m.normal(idx, i).dot(c) > 0
		}},
		{"wavy grid", wave, false, func(m mesh, idx []uint32, i int) bool {
			return m.normal(idx, i)[2] > 0
		}},
	}
	for _, tc := range cases {
		tris := len(tc.m.idx) / 3
		for _, frac := range []float64{0.5, 0.25} {
			target := 3 * int(float64(tris)*frac)
			out, e := Simplify(tc.m.pos, tc.m.stride, tc.m.idx, target, 0, nil)
			t.Logf("%s %.0f%%: %d -> %d triangles, error %g", tc.name, 100*frac, tris, len(out)/3, e)
			checkTriangles(t, tc.m, out)
			if len(out) > target {
				t.Errorf("%s %.0f%%: %d indices, want at most %d", tc.name, 100*frac, len(out), target)
			}
			if !(e > 0) {
				t.Errorf("%s %.0f%%: error %g, want > 0", tc.name, 100*frac, e)
			}
			if frac == 0.5 && e > 0.01*r {
				t.Errorf("%s 50%%: error %g is not small next to the size %d", tc.name, e, r)
			}
			for i := 0; i < len(out); i += 3 {
				if !tc.outward(tc.m, out, i) {
					t.Fatalf("%s %.0f%%: triangle %d flipped", tc.name, 100*frac, i/3)
				}
			}
			if tc.closed {
				checkClosed(t, tc.m, out)
				for _, v := range out {
					if d := tc.m.p(v).length(); math.Abs(d-r) > 1e-5 {
						t.Fatalf("vertex %d off the sphere: |p| = %g", v, d)
					}
				}
			}
		}
	}
}

func TestSimplifyFlatPlane(t *testing.T) {
	const n, size = 32, 4
	g := grid(n, size, nil)
	onBorder := func(v uint32) bool {
		x, y := int(v)%(n+1), int(v)/(n+1)
		return x == 0 || y == 0 || x == n || y == n
	}
	corners := []uint32{0, n, n * (n + 1), (n+1)*(n+1) - 1}

	t.Run("seam locks", func(t *testing.T) {
		lock := SeamLocks(g.pos, g.stride, g.idx)
		out, e := Simplify(g.pos, g.stride, g.idx, 0, 0, lock)
		t.Logf("%d -> %d triangles, error %g", len(g.idx)/3, len(out)/3, e)
		checkTriangles(t, g, out)
		if e > 1e-6 {
			t.Errorf("error %g on a flat plane, want about 0", e)
		}
		// Only the 4n border vertices remain: a fan of 4n-2 triangles.
		if want := 4*n - 2; len(out)/3 > want {
			t.Errorf("%d triangles, want at most %d", len(out)/3, want)
		}
		seen := map[uint32]bool{}
		for _, v := range out {
			seen[v] = true
		}
		for v := range uint32(g.nv()) {
			if onBorder(v) && !seen[v] {
				t.Errorf("border vertex %d removed", v)
			}
		}
		if a := area(g, out); math.Abs(a-size*size) > 1e-4 {
			t.Errorf("area %g, want %d", a, size*size)
		}
	})

	t.Run("no locks", func(t *testing.T) {
		out, e := Simplify(g.pos, g.stride, g.idx, 0, 1e-5, nil)
		t.Logf("%d -> %d triangles, error %g", len(g.idx)/3, len(out)/3, e)
		checkTriangles(t, g, out)
		if e > 1e-5 {
			t.Errorf("error %g, want at most 1e-5", e)
		}
		if len(out)/3 > 8 {
			t.Errorf("%d triangles, want a handful", len(out)/3)
		}
		seen := map[uint32]bool{}
		for _, v := range out {
			seen[v] = true
		}
		for _, c := range corners {
			if !seen[c] {
				t.Errorf("corner %d removed", c)
			}
		}
		if a := area(g, out); math.Abs(a-size*size) > 1e-4 {
			t.Errorf("area %g, want %d: the outline moved", a, size*size)
		}
		for i := 0; i < len(out); i += 3 {
			if g.normal(out, i)[2] <= 0 {
				t.Fatalf("triangle %d flipped", i/3)
			}
		}
	})
}

func TestSimplifyMaxError(t *testing.T) {
	s := uvSphere(64, 32, 1)
	const limit = 0.002
	out, e := Simplify(s.pos, s.stride, s.idx, 0, limit, nil)
	t.Logf("%d -> %d triangles, error %g", len(s.idx)/3, len(out)/3, e)
	checkTriangles(t, s, out)
	if e > limit {
		t.Errorf("error %g over the limit %g", e, limit)
	}
	if len(out) >= len(s.idx) || len(out) < 100*3 {
		t.Errorf("%d triangles: the limit should stop part way", len(out)/3)
	}
}

func TestSimplifyLock(t *testing.T) {
	s := uvSphere(32, 16, 1)
	lock := make([]bool, s.nv())
	rng := rand.New(rand.NewPCG(1, 2))
	for v := range lock {
		lock[v] = rng.IntN(10) == 0
	}
	out, _ := Simplify(s.pos, s.stride, s.idx, 0, 0, lock)
	checkTriangles(t, s, out)
	checkClosed(t, s, out)
	seen := map[uint32]bool{}
	for _, v := range out {
		seen[v] = true
	}
	for v, l := range lock {
		if l && !seen[uint32(v)] {
			t.Errorf("locked vertex %d removed", v)
		}
	}
}

func TestSimplifyKeepsSeams(t *testing.T) {
	s := uvSphere(32, 16, 1)
	out, _ := Simplify(s.pos, s.stride, s.idx, 3*100, 0, nil)
	// No vertex at a seam position may vanish, or the seam would crack.
	vpid, _, count := weld(s.pos, s.stride, s.nv())
	seen := map[uint32]bool{}
	for _, v := range out {
		seen[v] = true
	}
	for v, p := range vpid {
		if count[p] > 1 && !seen[uint32(v)] {
			t.Errorf("seam vertex %d removed", v)
		}
	}
}

func TestSeamLocks(t *testing.T) {
	const cols, rows = 16, 8
	s := uvSphere(cols, rows, 1)
	lock := SeamLocks(s.pos, s.stride, s.idx)
	for v := 1; v < s.nv()-1; v++ {
		j := (v - 1) % (cols + 1)
		if want := j == 0 || j == cols; lock[v] != want {
			t.Errorf("sphere vertex %d (column %d): lock %v, want %v", v, j, lock[v], want)
		}
	}
	if lock[0] || lock[s.nv()-1] {
		t.Error("sphere poles locked")
	}
	const n = 6
	g := grid(n, 1, nil)
	lock = SeamLocks(g.pos, g.stride, g.idx)
	for v := range g.nv() {
		x, y := v%(n+1), v/(n+1)
		if want := x == 0 || y == 0 || x == n || y == n; lock[v] != want {
			t.Errorf("grid vertex (%d, %d): lock %v, want %v", x, y, lock[v], want)
		}
	}
}

func TestLODChain(t *testing.T) {
	s := uvSphere(64, 32, 1)
	const minTris = 200
	levels := LODChain(s.pos, s.stride, s.idx, minTris, 16)
	if !slices.Equal(levels[0].Indices, s.idx) || levels[0].Error != 0 {
		t.Fatal("level 0 is not the input")
	}
	if len(levels) < 3 {
		t.Fatalf("%d levels, want several", len(levels))
	}
	for i, l := range levels {
		n := len(l.Indices) / 3
		t.Logf("level %d: %d triangles, error %g", i, n, l.Error)
		checkTriangles(t, s, l.Indices)
		checkClosed(t, s, l.Indices)
		if n < minTris {
			t.Errorf("level %d: %d triangles, under minTris %d", i, n, minTris)
		}
		if i == 0 {
			continue
		}
		prev := levels[i-1]
		if n >= len(prev.Indices)/3 {
			t.Errorf("level %d: %d triangles, not fewer than %d", i, n, len(prev.Indices)/3)
		}
		if l.Error < prev.Error {
			t.Errorf("level %d: error %g below level %d's %g", i, l.Error, i-1, prev.Error)
		}
	}
	// It stopped because halving the last level would go under minTris.
	if last := len(levels[len(levels)-1].Indices) / 3; last/2 >= minTris {
		t.Errorf("stopped at %d triangles; halving it stays over minTris", last)
	}

	if l := LODChain(s.pos, s.stride, s.idx, 1, 2); len(l) != 2 {
		t.Errorf("maxLevels 2 gave %d levels", len(l))
	}
	if l := LODChain(s.pos, s.stride, s.idx, len(s.idx), 8); len(l) != 1 {
		t.Errorf("minTris over the input gave %d levels", len(l))
	}
}

// One run makes the whole chain. Each level must be what a run of its own
// from the full mesh gives, or a cached bake would differ from a new one.
func TestLODChainMatchesSimplify(t *testing.T) {
	for name, m := range map[string]mesh{"sphere": uvSphere(64, 48, 1), "grid": grid(60, 1, wavy)} {
		lock := SeamLocks(m.pos, m.stride, m.idx)
		levels := LODChain(m.pos, m.stride, m.idx, 30, 12)
		if len(levels) < 4 {
			t.Fatalf("%s: %d levels, want several", name, len(levels))
		}
		for i, l := range levels[1:] {
			target := len(levels[i].Indices) / 3 / 2
			want, err := Simplify(m.pos, m.stride, m.idx, 3*target, 0, lock)
			if !slices.Equal(l.Indices, want) || l.Error != max(err, levels[i].Error) {
				t.Errorf("%s level %d: %d indices with error %g, want %d with %g", name, i+1, len(l.Indices), l.Error, len(want), err)
			}
		}
	}
}

// canonTri rotates a triangle so its smallest index comes first, keeping
// the winding.
func canonTri(a, b, c uint32) [3]uint32 {
	switch {
	case b <= a && b <= c:
		return [3]uint32{b, c, a}
	case c <= a && c <= b:
		return [3]uint32{c, a, b}
	}
	return [3]uint32{a, b, c}
}

func sortedTris(idx []uint32) [][3]uint32 {
	var tris [][3]uint32
	for i := 0; i < len(idx); i += 3 {
		tris = append(tris, canonTri(idx[i], idx[i+1], idx[i+2]))
	}
	slices.SortFunc(tris, func(a, b [3]uint32) int { return slices.Compare(a[:], b[:]) })
	return tris
}

func TestBuildMeshlets(t *testing.T) {
	sphere := uvSphere(64, 32, 1)
	meshes := []struct {
		name string
		m    mesh
	}{
		{"sphere", sphere},
		{"wavy grid", grid(40, 2, wavy)},
		{"simplified sphere", mesh{sphere.pos, sphere.stride, func() []uint32 {
			out, _ := Simplify(sphere.pos, sphere.stride, sphere.idx, len(sphere.idx)/4, 0, nil)
			return out
		}()}},
	}
	limits := []struct{ verts, tris int }{{64, 124}, {16, 20}, {3, 1}}
	for _, tc := range meshes {
		for _, lim := range limits {
			m := tc.m
			re, ms := BuildMeshlets(m.pos, m.stride, m.idx, lim.verts, lim.tris)
			if !slices.Equal(sortedTris(re), sortedTris(m.idx)) {
				t.Fatalf("%s %v: reordered triangles differ from the input", tc.name, lim)
			}
			next := uint32(0)
			for i, ml := range ms {
				if ml.FirstIndex != next || ml.IndexCount == 0 || ml.IndexCount%3 != 0 {
					t.Fatalf("%s %v: meshlet %d range [%d,+%d) after %d", tc.name, lim, i, ml.FirstIndex, ml.IndexCount, next)
				}
				next += ml.IndexCount
				r := re[ml.FirstIndex : ml.FirstIndex+ml.IndexCount]
				distinct := map[uint32]bool{}
				for _, v := range r {
					distinct[v] = true
				}
				if len(distinct) > lim.verts || int(ml.IndexCount/3) > lim.tris || int(ml.VertexCount) != len(distinct) {
					t.Fatalf("%s %v: meshlet %d has %d vertices (says %d), %d triangles", tc.name, lim, i, len(distinct), ml.VertexCount, ml.IndexCount/3)
				}
				c := vec3{float64(ml.Center[0]), float64(ml.Center[1]), float64(ml.Center[2])}
				for v := range distinct {
					if d := m.p(v).sub(c).length(); d > float64(ml.Radius) {
						t.Fatalf("%s %v: meshlet %d: vertex %d at %g outside radius %g", tc.name, lim, i, v, d, ml.Radius)
					}
				}
			}
			if next != uint32(len(re)) {
				t.Fatalf("%s %v: meshlets cover %d of %d indices", tc.name, lim, next, len(re))
			}
			if lim.verts == 64 {
				t.Logf("%s: %d triangles in %d meshlets (%.1f per meshlet)", tc.name, len(re)/3, len(ms), float64(len(re)/3)/float64(len(ms)))
			}
			checkCones(t, tc.name, m, re, ms)
		}
	}
}

// checkCones checks with random eyes that a meshlet the cone tests call
// back-facing has no triangle facing the eye.
func checkCones(t *testing.T, name string, m mesh, re []uint32, ms []Meshlet) {
	t.Helper()
	rng := rand.New(rand.NewPCG(3, 4))
	f64 := func(v [3]float32) vec3 { return vec3{float64(v[0]), float64(v[1]), float64(v[2])} }
	culled, tested := 0, 0
	for i, ml := range ms {
		if ml.ConeCutoff >= 1 {
			if ml.ConeAxis != [3]float32{} {
				t.Errorf("%s: meshlet %d has no cone but axis %v", name, i, ml.ConeAxis)
			}
			continue
		}
		axis, apex, c := f64(ml.ConeAxis), f64(ml.ConeApex), f64(ml.Center)
		cut := float64(ml.ConeCutoff)
		for range 200 {
			// Eyes all around, some close to the surface.
			eye := vec3{rng.Float64()*8 - 4, rng.Float64()*8 - 4, rng.Float64()*8 - 4}
			if rng.IntN(2) == 0 {
				eye = c.add(vec3{rng.Float64() - 0.5, rng.Float64() - 0.5, rng.Float64() - 0.5}.scale(4 * float64(ml.Radius)))
			}
			tested++
			d, _, _ := apex.sub(eye).normalize()
			byApex := d.dot(axis) >= cut
			dc := c.sub(eye)
			bySphere := dc.dot(axis) >= cut*dc.length()+float64(ml.Radius)
			if bySphere && !byApex {
				t.Errorf("%s: meshlet %d: sphere test culls where the apex test does not", name, i)
			}
			if !byApex {
				continue
			}
			culled++
			r := re[ml.FirstIndex : ml.FirstIndex+ml.IndexCount]
			for k := 0; k < len(r); k += 3 {
				n, _, ok := m.normal(r, k).normalize()
				if !ok {
					continue
				}
				if s := eye.sub(m.p(r[k])).dot(n); s > 1e-9 {
					t.Fatalf("%s: meshlet %d culled from %v but triangle %d faces the eye (%g)", name, i, eye, k/3, s)
				}
			}
		}
	}
	if tested > 0 && culled == 0 {
		t.Errorf("%s: no meshlet was ever culled", name)
	}
}

func TestDeterminism(t *testing.T) {
	s := uvSphere(48, 24, 1)
	a, ea := Simplify(s.pos, s.stride, s.idx, len(s.idx)/3, 0, nil)
	b, eb := Simplify(s.pos, s.stride, s.idx, len(s.idx)/3, 0, nil)
	if !slices.Equal(a, b) || ea != eb {
		t.Error("Simplify differs between runs")
	}
	la := LODChain(s.pos, s.stride, s.idx, 50, 8)
	lb := LODChain(s.pos, s.stride, s.idx, 50, 8)
	if len(la) != len(lb) {
		t.Fatal("LODChain level counts differ between runs")
	}
	for i := range la {
		if !slices.Equal(la[i].Indices, lb[i].Indices) || la[i].Error != lb[i].Error {
			t.Errorf("LODChain level %d differs between runs", i)
		}
	}
	ra, ma := BuildMeshlets(s.pos, s.stride, s.idx, 64, 124)
	rb, mb := BuildMeshlets(s.pos, s.stride, s.idx, 64, 124)
	if !slices.Equal(ra, rb) || !slices.Equal(ma, mb) {
		t.Error("BuildMeshlets differs between runs")
	}
}

func TestMalformedInputPanics(t *testing.T) {
	s := uvSphere(8, 4, 1)
	for name, f := range map[string]func(){
		"stride":  func() { Simplify(s.pos, 2, s.idx, 0, 0, nil) },
		"partial": func() { Simplify(s.pos, s.stride, s.idx[:4], 0, 0, nil) },
		"range":   func() { BuildMeshlets(s.pos, s.stride, []uint32{0, 1, uint32(s.nv())}, 64, 124) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: no panic", name)
				}
			}()
			f()
		}()
	}
}

func TestEmpty(t *testing.T) {
	if out, e := Simplify(nil, 3, nil, 0, 0, nil); len(out) != 0 || e != 0 {
		t.Error("Simplify of nothing returned something")
	}
	if re, ms := BuildMeshlets(nil, 3, nil, 64, 124); len(re) != 0 || len(ms) != 0 {
		t.Error("BuildMeshlets of nothing returned something")
	}
	if l := LODChain(nil, 3, nil, 1, 4); len(l) != 1 {
		t.Errorf("LODChain of nothing gave %d levels", len(l))
	}
}

// sphere100k is a UV sphere of about 100,000 triangles.
func sphere100k() mesh { return uvSphere(256, 196, 1) }

func BenchmarkSimplify(b *testing.B) {
	s := sphere100k()
	b.ReportMetric(float64(len(s.idx)/3), "tris")
	for b.Loop() {
		Simplify(s.pos, s.stride, s.idx, len(s.idx)/2, 0, nil)
	}
}

// BenchmarkSimplifySizes halves spheres from about 1,000 to 100,000
// triangles, where the edge queue dominates the cost.
func BenchmarkSimplifySizes(b *testing.B) {
	for _, sz := range []struct{ cols, rows int }{{32, 16}, {128, 96}, {256, 196}} {
		s := uvSphere(sz.cols, sz.rows, 1)
		b.Run(fmt.Sprintf("tris=%d", len(s.idx)/3), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				Simplify(s.pos, s.stride, s.idx, len(s.idx)/2, 0, nil)
			}
		})
	}
}

func BenchmarkLODChain(b *testing.B) {
	s := sphere100k()
	for b.Loop() {
		LODChain(s.pos, s.stride, s.idx, 256, 16)
	}
}

func BenchmarkBuildMeshlets(b *testing.B) {
	s := sphere100k()
	for b.Loop() {
		BuildMeshlets(s.pos, s.stride, s.idx, 64, 124)
	}
}

// A flat-shaded mesh shares no vertices between triangles: meshlets still
// fill up from nearby triangles instead of holding one each.
func TestBuildMeshletsFlatShaded(t *testing.T) {
	g := grid(32, 1, wavy)
	var flat mesh
	flat.stride = 3
	for _, i := range g.idx {
		flat.pos = append(flat.pos, g.pos[3*i:3*i+3]...)
		flat.idx = append(flat.idx, uint32(len(flat.idx)))
	}
	re, ml := BuildMeshlets(flat.pos, 3, flat.idx, 64, 124)
	if len(re) != len(flat.idx) {
		t.Fatalf("%d indices reordered of %d", len(re), len(flat.idx))
	}
	tris := len(flat.idx) / 3
	if per := float64(tris) / float64(len(ml)); per < 14 {
		t.Errorf("%d meshlets for %d triangles (%.1f each), want at least 14 (at most 21: 64 vertices / 3)", len(ml), tris, per)
	}
	for k, m := range ml {
		if m.VertexCount > 64 || m.IndexCount > 3*124 {
			t.Errorf("meshlet %d: %d vertices, %d indices", k, m.VertexCount, m.IndexCount)
		}
		// Compact: a meshlet of nearby triangles is small next to the grid.
		if m.Radius > 0.35 {
			t.Errorf("meshlet %d has radius %v", k, m.Radius)
		}
	}
}
