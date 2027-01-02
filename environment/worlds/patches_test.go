package worlds

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/environment/procedural"
)

func generate(t testing.TB, seed uint64, size int32, r procedural.Region, workers int) *Patches {
	t.Helper()
	g, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	p, err := g.Patches(seed, size, r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Update(context.Background(), workers); err != nil {
		t.Fatal(err)
	}
	return p
}

func mesh(t testing.TB, p *Patches, c procedural.Cell, lod int, seams Seams) Mesh {
	t.Helper()
	m, err := p.Mesh(c, lod, seams)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// key compares vertices bit for bit, so -0 and 0 differ.
type key [7]uint32

func bitsOf(v Vertex) key {
	var k key
	for i := range 3 {
		k[i], k[3+i] = math.Float32bits(v.Position[i]), math.Float32bits(v.Normal[i])
	}
	k[6] = uint32(v.Biome)
	return k
}

// seam lists the triangle edges that lie on the line where Position[axis]
// equals at, ordered along the line, as bit patterns of their end vertices.
func seam(m Mesh, axis int, at float32) [][2]key {
	along := 2 - axis
	var out [][2]key
	for t := 0; t < len(m.Indices); t += 3 {
		for e := range 3 {
			a, b := m.Vertices[m.Indices[t+e]], m.Vertices[m.Indices[t+(e+1)%3]]
			if a.Position[axis] != at || b.Position[axis] != at {
				continue
			}
			if a.Position[along] > b.Position[along] {
				a, b = b, a
			}
			out = append(out, [2]key{bitsOf(a), bitsOf(b)})
		}
	}
	pos := func(k key) float32 { return math.Float32frombits(k[along]) }
	slices.SortFunc(out, func(a, b [2]key) int {
		if pos(a[0]) < pos(b[0]) {
			return -1
		}
		if pos(a[0]) > pos(b[0]) {
			return 1
		}
		return 0
	})
	return out
}

// checkSeams meets patch c with its neighbour across +X (axis 0) or +Z
// (axis 2) at every pair of detail levels. Both build the same edges, bit
// for bit with normals and biomes, and the edges run unbroken from one
// corner to the other on the coarser level's vertices, so the seam
// cannot crack.
func checkSeams(t *testing.T, p *Patches, c procedural.Cell, axis int) {
	t.Helper()
	size := p.size
	next, lSide, rSide := procedural.Cell{X: c.X + 1, Z: c.Z}, 1, 0
	at, start := float32((c.X+1)*size), float32(c.Z*size)
	if axis == 2 {
		next, lSide, rSide = procedural.Cell{X: c.X, Z: c.Z + 1}, 3, 2
		at, start = float32((c.Z+1)*size), float32(c.X*size)
	}
	levels := p.Levels()
	for a := range levels {
		for b := range levels {
			var ls, rs Seams
			ls[lSide], rs[rSide] = b, a
			left := seam(mesh(t, p, c, a, ls), axis, at)
			right := seam(mesh(t, p, next, b, rs), axis, at)
			if !slices.Equal(left, right) {
				t.Fatalf("patch %v levels %d|%d axis %d: seams differ\n%v\n%v", c, a, b, axis, left, right)
			}
			along, step := 2-axis, float32(int(1)<<max(a, b))
			if len(left) != int(size)>>max(a, b) {
				t.Fatalf("patch %v levels %d|%d axis %d: %d seam edges", c, a, b, axis, len(left))
			}
			end := start
			for _, e := range left {
				from, to := math.Float32frombits(e[0][along]), math.Float32frombits(e[1][along])
				if from != end || to != from+step {
					t.Fatalf("patch %v levels %d|%d axis %d: gap at %v", c, a, b, axis, from)
				}
				end = to
			}
		}
	}
}

// checkCorner finds the lowest corner of patch c, which it shares with
// the patches before it on X and Z, as the same vertex in all four at
// every detail level.
func checkCorner(t *testing.T, p *Patches, c procedural.Cell) {
	t.Helper()
	x, z := float32(c.X*p.size), float32(c.Z*p.size)
	var corner []key
	for _, d := range []procedural.Cell{{X: -1, Z: -1}, {X: 0, Z: -1}, {X: -1, Z: 0}, {X: 0, Z: 0}} {
		for lod := range p.Levels() {
			for _, v := range mesh(t, p, procedural.Cell{X: c.X + d.X, Z: c.Z + d.Z}, lod, Seams{lod, lod, lod, lod}).Vertices {
				if v.Position[0] == x && v.Position[2] == z {
					corner = append(corner, bitsOf(v))
				}
			}
		}
	}
	if len(corner) != 4*p.Levels() || len(slices.Compact(corner)) != 1 {
		t.Fatalf("corner of %v: %v", c, corner)
	}
}

func TestPatchSeamsMatchAtEveryLevel(t *testing.T) {
	p := generate(t, 7, 16, procedural.Region{MinX: -16, MinZ: -16, MaxX: 16, MaxZ: 16}, 0)
	if levels := p.Levels(); levels != 5 {
		t.Fatal(levels)
	}
	// Patch -1,-1 meets 0,-1 across X = 0 and -1,0 across Z = 0, where
	// the path runs. The corner shared by four patches is the same vertex
	// in each.
	checkSeams(t, p, procedural.Cell{X: -1, Z: -1}, 0)
	checkSeams(t, p, procedural.Cell{X: -1, Z: -1}, 2)
	checkCorner(t, p, procedural.Cell{})
	// Patches with the same level and coarser seams share index buffers;
	// finer neighbours do not change them.
	a := mesh(t, p, procedural.Cell{X: -1, Z: -1}, 1, Seams{0, 1, 0, 3})
	b := mesh(t, p, procedural.Cell{X: 0, Z: 0}, 1, Seams{1, 1, 1, 3})
	if &a.Indices[0] != &b.Indices[0] {
		t.Fatal("index buffers are not shared")
	}
}

func TestPatchTrianglesTileTheSquare(t *testing.T) {
	for _, n := range []int{1, 2, 8} {
		levels := bitsLen(n)
		for lod := range levels {
			grid := n >> lod
			for code := range levels * levels * levels * levels {
				s := Seams{code % levels, code / levels % levels, code / levels / levels % levels, code / levels / levels / levels}
				ix := triangles(grid, lod, s)
				area := 0
				for t0 := 0; t0 < len(ix); t0 += 3 {
					var x, z [3]int
					for k := range 3 {
						x[k], z[k] = int(ix[t0+k])%(grid+1), int(ix[t0+k])/(grid+1)
					}
					// Counter-clockwise seen from +Y means a positive
					// cross product of (b-a) and (c-a) in Z, X order.
					cross := (z[1]-z[0])*(x[2]-x[0]) - (x[1]-x[0])*(z[2]-z[0])
					if cross <= 0 {
						t.Fatalf("n %d lod %d seams %v: triangle %v winds %d", n, lod, s, ix[t0:t0+3], cross)
					}
					area += cross
				}
				if area != 2*grid*grid {
					t.Fatalf("n %d lod %d seams %v: area %d, want %d", n, lod, s, area, 2*grid*grid)
				}
			}
		}
	}
}

func bitsLen(n int) int {
	l := 1
	for ; n > 1; n >>= 1 {
		l++
	}
	return l
}

func TestPatchesFollowTheGraph(t *testing.T) {
	r := procedural.Region{MinX: -24, MinZ: -24, MaxX: 40, MaxZ: 8}
	want := generate(t, 42, 8, r, 1)
	for _, workers := range []int{2, 3, 16} {
		got := generate(t, 42, 8, r, workers)
		first, last := want.Range()
		for z := first.Z; z <= last.Z; z++ {
			for x := first.X; x <= last.X; x++ {
				c := procedural.Cell{X: x, Z: z}
				for lod := range want.Levels() {
					s := Seams{lod, lod, lod, lod}
					a, b := mesh(t, want, c, lod, s), mesh(t, got, c, lod, s)
					if !slices.EqualFunc(a.Vertices, b.Vertices, func(u, v Vertex) bool { return bitsOf(u) == bitsOf(v) }) || !slices.Equal(a.Indices, b.Indices) {
						t.Fatalf("workers %d: patch %v level %d differs", workers, c, lod)
					}
				}
			}
		}
	}
	// Full-detail vertices carry the heights Walk reports, and the path and
	// water biomes agree with its materials.
	g, _ := New(DefaultConfig())
	heights := map[[2]int32]Cell{}
	err := g.Walk(t.Context(), 42, procedural.Region{MinX: -24, MinZ: -24, MaxX: 41, MaxZ: 9}, func(c Cell) error {
		heights[[2]int32{c.X, c.Z}] = c
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[Biome]int{}
	first, last := want.Range()
	for z := first.Z; z <= last.Z; z++ {
		for x := first.X; x <= last.X; x++ {
			for _, v := range mesh(t, want, procedural.Cell{X: x, Z: z}, 0, Seams{}).Vertices {
				c := heights[[2]int32{int32(v.Position[0]), int32(v.Position[2])}]
				if v.Position[1] != float32(float64(c.HeightCM)/100) || (c.Material == "path") != (v.Biome == Path) || (c.Material == "water") != (v.Biome == Water) {
					t.Fatalf("%+v against %+v", v, c)
				}
				n := v.Normal
				if l := n[0]*n[0] + n[1]*n[1] + n[2]*n[2]; math.Abs(float64(l)-1) > 1e-6 || n[1] <= 0 {
					t.Fatalf("normal %v", n)
				}
				seen[v.Biome]++
			}
		}
	}
	if len(seen) != len(biomes) {
		t.Fatalf("biomes %v", seen)
	}
}

// level stamps every cell of r at heightCM.
func level(r procedural.Region, heightCM int32) []Stamp {
	var out []Stamp
	for z := r.MinZ; z < r.MaxZ; z++ {
		for x := r.MinX; x < r.MaxX; x++ {
			out = append(out, Stamp{Cell: procedural.Cell{X: x, Z: z}, HeightCM: heightCM})
		}
	}
	return out
}

func TestStampRegeneratesOnlyTouchedPatches(t *testing.T) {
	r := procedural.Region{MinX: 0, MinZ: 0, MaxX: 64, MaxZ: 64}
	p := generate(t, 3, 16, r, 0)
	before := snapshot(t, p)
	for _, tc := range []struct {
		zone []Stamp
		want []procedural.Cell
	}{
		// Inside patch 1,1 and more than a metre from its edges.
		{level(procedural.Region{MinX: 20, MinZ: 20, MaxX: 28, MaxZ: 28}, 1000), []procedural.Cell{{X: 1, Z: 1}}},
		// Moving the zone restores 1,1 and crosses the seam at X = 32.
		{level(procedural.Region{MinX: 30, MinZ: 20, MaxX: 34, MaxZ: 24}, 1000), []procedural.Cell{{X: 1, Z: 1}, {X: 2, Z: 1}}},
		// X = 33 is the normal ring of patch 1,2 and a vertex of 2,2.
		{level(procedural.Region{MinX: 33, MinZ: 40, MaxX: 34, MaxZ: 41}, 1000), []procedural.Cell{{X: 1, Z: 1}, {X: 2, Z: 1}, {X: 1, Z: 2}, {X: 2, Z: 2}}},
		// 15,15 is a vertex of 0,0 and in the normal ring of 1,0 and 0,1,
		// but 1,1 reads no diagonal sample.
		{level(procedural.Region{MinX: 15, MinZ: 15, MaxX: 16, MaxZ: 16}, 1000), []procedural.Cell{{X: 0, Z: 0}, {X: 1, Z: 0}, {X: 0, Z: 1}, {X: 1, Z: 2}, {X: 2, Z: 2}}},
		// Two zones at once, in different patches and at different
		// heights: the kept zone changes nothing.
		{slices.Concat(level(procedural.Region{MinX: 15, MinZ: 15, MaxX: 16, MaxZ: 16}, 1000), level(procedural.Region{MinX: 52, MinZ: 4, MaxX: 56, MaxZ: 8}, -300)),
			[]procedural.Cell{{X: 3, Z: 0}}},
	} {
		if err := p.Stamp(tc.zone); err != nil {
			t.Fatal(err)
		}
		got, err := p.Update(t.Context(), 0)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, sortCells(tc.want)) {
			t.Fatalf("stamp %v: changed %v, want %v", tc.zone, got, tc.want)
		}
	}
	if v := mesh(t, p, procedural.Cell{X: 3}, 0, Seams{}).Vertices[5*17+5]; v.Position != [3]float32{53, -3, 5} || v.Biome != Water {
		t.Fatal(v)
	}
	m := mesh(t, p, procedural.Cell{}, 0, Seams{})
	if v := m.Vertices[15*17+15]; v.Position != [3]float32{15, 10, 15} {
		t.Fatal(v)
	}
	if err := p.Stamp(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Update(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	if after := snapshot(t, p); !slices.Equal(before, after) {
		t.Fatal("clearing the zone did not restore the terrain")
	}
}

func sortCells(cs []procedural.Cell) []procedural.Cell {
	cs = slices.Clone(cs)
	slices.SortFunc(cs, func(a, b procedural.Cell) int {
		if a.Z != b.Z {
			return int(a.Z - b.Z)
		}
		return int(a.X - b.X)
	})
	return cs
}

func snapshot(t *testing.T, p *Patches) []key {
	var out []key
	first, last := p.Range()
	for z := first.Z; z <= last.Z; z++ {
		for x := first.X; x <= last.X; x++ {
			for _, v := range mesh(t, p, procedural.Cell{X: x, Z: z}, 0, Seams{}).Vertices {
				out = append(out, bitsOf(v))
			}
		}
	}
	return out
}

func TestPatchErrors(t *testing.T) {
	g, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	r := procedural.Region{MaxX: 8, MaxZ: 8}
	if _, err := (*Terrain)(nil).Patches(1, 8, r); err == nil {
		t.Fatal("nil terrain")
	}
	for _, size := range []int32{0, 1, 3, 12, 256} {
		if _, err := g.Patches(1, size, r); err == nil {
			t.Fatal(size)
		}
	}
	for _, bad := range []procedural.Region{{}, {MinX: 4, MaxX: 4, MaxZ: 8}, {MinX: math.MinInt32, MaxX: 0, MaxZ: 8}, {MaxX: math.MaxInt32, MaxZ: 8}} {
		if _, err := g.Patches(1, 8, bad); err == nil {
			t.Fatal(bad)
		}
	}
	if _, err := g.Patches(1, 2, procedural.Region{MaxX: 1024, MaxZ: 1024}); err == nil {
		t.Fatal("too many cells")
	}
	p, err := g.Patches(1, 8, r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Mesh(procedural.Cell{}, 0, Seams{}); err == nil {
		t.Fatal("mesh before update")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.Update(ctx, 1); err == nil {
		t.Fatal("cancelled update")
	}
	if _, err := p.Mesh(procedural.Cell{}, 0, Seams{}); err == nil {
		t.Fatal("mesh after failed update")
	}
	if _, err := p.Update(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []struct {
		c     procedural.Cell
		lod   int
		seams Seams
	}{{procedural.Cell{X: 1}, 0, Seams{}}, {procedural.Cell{Z: -1}, 0, Seams{}}, {procedural.Cell{}, 4, Seams{}}, {procedural.Cell{}, -1, Seams{}}, {procedural.Cell{}, 0, Seams{0, 4}}} {
		if _, err := p.Mesh(bad.c, bad.lod, bad.seams); err == nil {
			t.Fatal(bad)
		}
	}
	if err := p.Stamp([]Stamp{{HeightCM: math.MaxInt32, Path: true}}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]Stamp{
		{{Cell: procedural.Cell{X: 3, Z: 1}}, {Cell: procedural.Cell{X: 2, Z: 2}}, {Cell: procedural.Cell{X: 3, Z: 1}, HeightCM: 5}},
		{{Cell: procedural.Cell{X: -2}}},
		{{Cell: procedural.Cell{X: 11}}},
	} {
		if err := p.Stamp(bad); err == nil {
			t.Fatal(bad)
		}
	}
	if Biome(9).String() != "biome(9)" || Forest.String() != "forest" {
		t.Fatal(Biome(9), Forest)
	}
	tall, err := New(Config{PathHeightCM: math.MaxInt32 + 1})
	if err != nil {
		t.Fatal(err)
	}
	if p, err = tall.Patches(1, 8, r); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Update(t.Context(), 1); err == nil {
		t.Fatal("height beyond int32")
	}
}

// Example_patchCosts prints the CPU-side size of one 32 m patch at each
// detail level, with every seam at the patch's own level.
func Example_patchCosts() {
	g, _ := New(DefaultConfig())
	p, _ := g.Patches(42, 32, procedural.Region{MaxX: 32, MaxZ: 32})
	if _, err := p.Update(context.Background(), 0); err != nil {
		panic(err)
	}
	fmt.Printf("vertex %d B, index 2 B\n", reflect.TypeFor[Vertex]().Size())
	for lod := range p.Levels() {
		m, _ := p.Mesh(procedural.Cell{}, lod, Seams{lod, lod, lod, lod})
		vb := len(m.Vertices) * int(reflect.TypeFor[Vertex]().Size())
		fmt.Printf("level %d: %4d vertices %5d B, %4d triangles %5d B\n", lod, len(m.Vertices), vb, len(m.Indices)/3, 2*len(m.Indices))
	}
	m, _ := p.Mesh(procedural.Cell{}, 0, Seams{1, 1, 1, 1})
	fmt.Printf("level 0 meeting level 1 on all sides: %d triangles\n", len(m.Indices)/3)
	// Output:
	// vertex 28 B, index 2 B
	// level 0: 1089 vertices 30492 B, 2048 triangles 12288 B
	// level 1:  289 vertices  8092 B,  512 triangles  3072 B
	// level 2:   81 vertices  2268 B,  128 triangles   768 B
	// level 3:   25 vertices   700 B,   32 triangles   192 B
	// level 4:    9 vertices   252 B,    8 triangles    48 B
	// level 5:    4 vertices   112 B,    2 triangles    12 B
	// level 0 meeting level 1 on all sides: 1984 triangles
}

func BenchmarkPatchesUpdate(b *testing.B) {
	g, _ := New(DefaultConfig())
	for b.Loop() {
		p, _ := g.Patches(42, 32, procedural.Region{MaxX: 256, MaxZ: 256})
		if _, err := p.Update(b.Context(), 0); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPatchesStamp(b *testing.B) {
	p := generate(b, 42, 32, procedural.Region{MaxX: 256, MaxZ: 256}, 0)
	i := int32(0)
	for b.Loop() {
		i++
		if err := p.Stamp(level(procedural.Region{MinX: 100, MinZ: 100, MaxX: 108, MaxZ: 108}, i%2*500)); err != nil {
			b.Fatal(err)
		}
		if _, err := p.Update(b.Context(), 0); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPatchMesh(b *testing.B) {
	p := generate(b, 42, 32, procedural.Region{MaxX: 96, MaxZ: 96}, 0)
	for b.Loop() {
		mesh(b, p, procedural.Cell{X: 1, Z: 1}, 0, Seams{})
	}
}
