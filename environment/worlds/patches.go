package worlds

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"math/bits"
	"slices"
	"sync"

	"github.com/trogonengine/trogon/environment/procedural"
)

// Biome is the ground layer of a terrain vertex.
type Biome uint8

const (
	Water Biome = iota
	Grass
	Forest
	Rock
	Path
)

var biomes = [...]string{"water", "grass", "forest", "rock", "path"}

func (b Biome) String() string {
	if int(b) < len(biomes) {
		return biomes[b]
	}
	return fmt.Sprintf("biome(%d)", uint8(b))
}

// classify maps the height, the moisture and whether a path runs there to a
// biome.
func classify(heightCM, moisture int64, path bool) Biome {
	switch {
	case path:
		return Path
	case heightCM <= 0:
		return Water
	case heightCM > 350:
		return Rock
	case moisture > 600:
		return Forest
	default:
		return Grass
	}
}

// ground samples the terrain at every whole metre of the area that the
// cell window covers. Each sample is an instance of its biome at its height
// in centimetres. A stamp instance on a sample replaces its height with
// the stamp's Y; a stamp whose asset is "path" also makes it path.
func (t *Terrain) ground() procedural.Op {
	return procedural.Op{
		Name: "ground",
		In:   []procedural.Pin{{Name: "area", Type: procedural.Bounds}, {Name: "stamp", Type: procedural.Instances}},
		Out:  procedural.Instances,
		Eval: func(c procedural.Context, in []procedural.Value) (procedural.Value, error) {
			a := in[0].Box
			if w, ok := c.Window(); ok {
				for _, i := range []int{0, 2} {
					a.Min[i], a.Max[i] = max(a.Min[i], w.Min[i]), min(a.Max[i], w.Max[i])
				}
			}
			out := procedural.Value{Type: procedural.Instances}
			if a.Min[0] >= a.Max[0] || a.Min[2] >= a.Max[2] {
				return out, nil
			}
			r := procedural.Region{MinX: a.Min[0], MinZ: a.Min[2], MaxX: a.Max[0], MaxZ: a.Max[2]}
			height, biome, err := t.samples(context.Background(), c.Seed, r, in[1].Instances)
			if err != nil {
				return out, err
			}
			out.Instances = make([]procedural.Instance, 0, len(height))
			w := int(r.MaxX - r.MinX)
			for i, h := range height {
				at := procedural.Point{X: r.MinX + int32(i%w), Y: h, Z: r.MinZ + int32(i/w)}
				out.Instances = append(out.Instances, procedural.Instance{Point: at, Asset: biomes[biome[i]]})
			}
			return out, nil
		},
	}
}

// samples returns the height and biome of every sample of r, row by row,
// with the stamps that lie on them.
func (t *Terrain) samples(ctx context.Context, seed uint64, r procedural.Region, stamps []procedural.Instance) ([]int32, []Biome, error) {
	w := int(r.MaxX - r.MinX)
	// stamp[i] is one more than the index of the stamp on sample i.
	var stamp []int32
	if len(stamps) > 0 {
		stamp = make([]int32, w*int(r.MaxZ-r.MinZ))
		for k, s := range stamps {
			if s.X >= r.MinX && s.X < r.MaxX && s.Z >= r.MinZ && s.Z < r.MaxZ {
				stamp[int(s.Z-r.MinZ)*w+int(s.X-r.MinX)] = int32(k) + 1
			}
		}
	}
	// The lattice corners around r, row by row.
	c := procedural.Region{MinX: r.MinX >> 3, MinZ: r.MinZ >> 3, MaxX: (r.MaxX-1)>>3 + 2, MaxZ: (r.MaxZ-1)>>3 + 2}
	row := int(c.MaxX - c.MinX)
	elevation, moisture := make([]int64, 0, row*int(c.MaxZ-c.MinZ)), make([]int64, 0, row*int(c.MaxZ-c.MinZ))
	if err := t.field.Walk(ctx, seed, c, func(_, _ int32, v []int64) error {
		elevation, moisture = append(elevation, v[0]), append(moisture, v[1])
		return nil
	}); err != nil {
		return nil, nil, err
	}
	n := w * int(r.MaxZ-r.MinZ)
	height, biome := make([]int32, 0, n), make([]Biome, 0, n)
	for z := r.MinZ; z < r.MaxZ; z++ {
		onPath := z == t.cfg.PathZ
		first, az := int(z>>3-c.MinZ)*row, int64(z&7)
		for x := r.MinX; x < r.MaxX; {
			// Along the row a blend changes by the same step at each metre of
			// a lattice cell, and is exact until its division.
			i := first + int(x>>3-c.MinX)
			e, eStep := slope(elevation, i, row, int64(x&7), az)
			m, mStep := slope(moisture, i, row, int64(x&7), az)
			for end := min(int64(x|7)+1, int64(r.MaxX)); int64(x) < end; x, e, m = x+1, e+eStep, m+mStep {
				h, path := e/64, onPath
				if path {
					h = t.cfg.PathHeightCM
				}
				if stamp != nil {
					if k := stamp[len(height)]; k > 0 {
						s := stamps[k-1]
						h, path = int64(s.Y), path || s.Asset == biomes[Path]
					}
				}
				if h != int64(int32(h)) {
					return nil, nil, fmt.Errorf("height %d cm at %d,%d exceeds int32", h, x, z)
				}
				if t.paint != nil {
					if paint, ok := t.paint[procedural.Cell{X: x, Z: z}]; ok {
						height, biome = append(height, paint.HeightCM), append(biome, paint.Biome)
						continue
					}
				}
				height, biome = append(height, int32(h)), append(biome, classify(h, m/64, path))
			}
		}
	}
	return height, biome, nil
}

// slope returns 64 times the blend of the lattice cell whose lowest corner
// is v[i], in rows of row corners, at ax, az metres from that corner, and
// how much it grows with each metre on X.
func slope(v []int64, i, row int, ax, az int64) (at, step int64) {
	low := v[i]*(8-az) + v[i+row]*az
	high := v[i+1]*(8-az) + v[i+row+1]*az
	return low*(8-ax) + high*ax, high - low
}

// Patches holds square terrain patches, one per procedural cell. A patch
// reads the heights of its own cell and of a one-metre ring around it, so
// neighbouring patches build their shared edges and normals from the same
// samples. A Patches is not safe for concurrent use.
type Patches struct {
	cells     *procedural.Cells
	size      int32
	area      procedural.Box // the samples the patches hold
	first     procedural.Cell
	last      procedural.Cell
	tiles     map[procedural.Cell]*tile
	indices   indices
	generated bool
	evaluated []procedural.Cell // by the last Update, for tests
}

// shape selects an index buffer.
type shape struct {
	lod   int
	seams Seams
}

// tile holds the samples of one cell, clipped to the sampled area.
type tile struct {
	x0, z0, w int32
	height    []int32
	biome     []Biome
}

// Patches covers every patch of size metres that overlaps r. Size is a
// power of two from 2 to 128: each detail level halves the vertex grid.
// All patches start empty; call Update to generate them.
func (t *Terrain) Patches(seed uint64, size int32, r procedural.Region) (*Patches, error) {
	if t == nil || t.field == nil {
		return nil, fmt.Errorf("missing terrain")
	}
	if err := checkSize(size); err != nil {
		return nil, err
	}
	if r.MinX >= r.MaxX || r.MinZ >= r.MaxZ {
		return nil, fmt.Errorf("empty region")
	}
	p := &Patches{
		size:  size,
		first: procedural.Cell{X: floorDiv(r.MinX, size), Z: floorDiv(r.MinZ, size)},
		last:  procedural.Cell{X: floorDiv(r.MaxX-1, size), Z: floorDiv(r.MaxZ-1, size)},
		tiles: map[procedural.Cell]*tile{},
	}
	lo := func(c int32) int64 { return int64(c)*int64(size) - 1 }
	hi := func(c int32) int64 { return (int64(c)+1)*int64(size) + 2 }
	if lo(p.first.X) < math.MinInt32 || lo(p.first.Z) < math.MinInt32 || hi(p.last.X) > math.MaxInt32 || hi(p.last.Z) > math.MaxInt32 {
		return nil, fmt.Errorf("region too close to the int32 limits")
	}
	area := procedural.Box{
		Min: [3]int32{int32(lo(p.first.X)), 0, int32(lo(p.first.Z))},
		Max: [3]int32{int32(hi(p.last.X)), 1, int32(hi(p.last.Z))},
	}
	plan, err := procedural.CompileLayout(procedural.Layout{
		Ops: []procedural.Op{t.ground()},
		Nodes: []procedural.Call{
			{ID: "area", Value: procedural.Value{Type: procedural.Bounds, Box: area}},
			{ID: "stamp", Value: procedural.Value{Type: procedural.Instances}},
			{ID: "ground", Op: "ground", Inputs: []string{"area", "stamp"}},
		},
		Outputs: []string{"ground"},
	})
	if err != nil {
		return nil, err
	}
	p.area = area
	if p.cells, err = plan.Cells(seed, size, area); err != nil {
		return nil, err
	}
	return p, nil
}

func checkSize(size int32) error {
	if size < 2 || size > 128 || size&(size-1) != 0 {
		return fmt.Errorf("patch size %d is not a power of two from 2 to 128", size)
	}
	return nil
}

func floorDiv(a, b int32) int32 {
	q := int32(int64(a) / int64(b))
	if a%b != 0 && a < 0 {
		q--
	}
	return q
}

// Range returns the first and last patch, inclusive. Patch X/Z spans
// X*size to (X+1)*size metres.
func (p *Patches) Range() (first, last procedural.Cell) { return p.first, p.last }

// Levels returns the number of detail levels. Level l spaces vertices
// 1<<l metres apart, so the last level is a single quad.
func (p *Patches) Levels() int { return levels(p.size) }

func levels(size int32) int { return bits.TrailingZeros32(uint32(size)) + 1 }

// Stamp sets the height of one ground sample, a one-metre cell.
type Stamp struct {
	Cell     procedural.Cell
	HeightCM int32
	// Path makes the sample path. Otherwise its biome follows from the
	// graph at the new height, as for generated ground.
	Path bool
}

// Stamp replaces the previous stamps with s, which may cover any number
// of cells in any shape, each at most once. Nil restores the generated
// heights. The change applies at the next Update, which regenerates only
// the patches that hold a stamped cell, old or new, and returns those
// whose meshes change: the patches that hold a changed sample on their
// vertex grid or in the ring of samples their normals read.
func (p *Patches) Stamp(s []Stamp) error {
	for _, st := range s {
		if c := st.Cell; c.X < p.area.Min[0] || c.X >= p.area.Max[0] || c.Z < p.area.Min[2] || c.Z >= p.area.Max[2] {
			return fmt.Errorf("stamp at %d,%d outside the patches", c.X, c.Z)
		}
	}
	in, err := stampInstances(s)
	if err != nil {
		return err
	}
	return p.cells.Set("stamp", procedural.Value{Type: procedural.Instances, Instances: in})
}

// stampInstances turns stamps into what the ground op reads, in row order.
func stampInstances(s []Stamp) ([]procedural.Instance, error) {
	in := make([]procedural.Instance, len(s))
	for i, st := range s {
		in[i] = procedural.Instance{Point: procedural.Point{X: st.Cell.X, Y: st.HeightCM, Z: st.Cell.Z}}
		if st.Path {
			in[i].Asset = biomes[Path]
		}
	}
	slices.SortFunc(in, func(a, b procedural.Instance) int {
		return cmp.Or(cmp.Compare(a.Z, b.Z), cmp.Compare(a.X, b.X))
	})
	for i := 1; i < len(in); i++ {
		if in[i].X == in[i-1].X && in[i].Z == in[i-1].Z {
			return nil, fmt.Errorf("cell %d,%d stamped twice", in[i].X, in[i].Z)
		}
	}
	return in, nil
}

// Update regenerates the dirty cells on workers goroutines, or one per CPU
// when workers is below 1. It returns the patches whose samples changed,
// in cell order. On error, including cancellation, the previous patches
// stay in place.
func (p *Patches) Update(ctx context.Context, workers int) ([]procedural.Cell, error) {
	done, err := p.cells.Update(ctx, workers)
	if err != nil {
		return nil, err
	}
	p.evaluated = done
	next := make(map[procedural.Cell]*tile, len(done))
	for _, c := range done {
		if next[c], err = p.decode(c); err != nil {
			return nil, err
		}
	}
	changed := map[procedural.Cell]bool{}
	for _, c := range done {
		old, t := p.tiles[c], next[c]
		for i := range t.height {
			if old != nil && old.height[i] == t.height[i] && old.biome[i] == t.biome[i] {
				continue
			}
			p.touch(changed, t.x0+int32(i)%t.w, t.z0+int32(i)/t.w)
		}
		p.tiles[c] = t
	}
	p.generated = true
	out := make([]procedural.Cell, 0, len(changed))
	for c := range changed {
		out = append(out, c)
	}
	slices.SortFunc(out, compareCells)
	return out, nil
}

// decode turns the ground samples of a cell into a dense tile.
func (p *Patches) decode(c procedural.Cell) (*tile, error) {
	in := p.cells.At(c)[0].Instances
	if len(in) == 0 {
		return nil, fmt.Errorf("cell %d,%d: no samples", c.X, c.Z)
	}
	t := &tile{x0: in[0].X, z0: in[0].Z, w: in[len(in)-1].X - in[0].X + 1}
	t.height = make([]int32, len(in))
	t.biome = make([]Biome, len(in))
	for i, s := range in {
		b := slices.Index(biomes[:], s.Asset)
		if s.X != t.x0+int32(i)%t.w || s.Z != t.z0+int32(i)/t.w || b < 0 {
			return nil, fmt.Errorf("cell %d,%d: unexpected sample %v", c.X, c.Z, s)
		}
		t.height[i], t.biome[i] = s.Y, Biome(b)
	}
	return t, nil
}

// touch marks the patches that read the sample at x, z.
func (p *Patches) touch(set map[procedural.Cell]bool, x, z int32) {
	cx, cz := floorDiv(x, p.size), floorDiv(z, p.size)
	for px := max(cx-1, p.first.X); px <= min(cx+1, p.last.X); px++ {
		for pz := max(cz-1, p.first.Z); pz <= min(cz+1, p.last.Z); pz++ {
			x0, z0 := px*p.size, pz*p.size
			x1, z1 := x0+p.size, z0+p.size
			grid := x >= x0 && x <= x1 && z >= z0 && z <= z1
			ringX := (x == x0-1 || x == x1+1) && z >= z0 && z <= z1
			ringZ := (z == z0-1 || z == z1+1) && x >= x0 && x <= x1
			if grid || ringX || ringZ {
				set[procedural.Cell{X: px, Z: pz}] = true
			}
		}
	}
}

func (p *Patches) sample(x, z int32) (int32, Biome) {
	t := p.tiles[procedural.Cell{X: floorDiv(x, p.size), Z: floorDiv(z, p.size)}]
	i := (z-t.z0)*t.w + x - t.x0
	return t.height[i], t.biome[i]
}

// Vertex is a terrain vertex in world metres, Y up, with a unit normal.
type Vertex struct {
	Position [3]float32
	Normal   [3]float32
	Biome    Biome
}

// Mesh is one patch at one detail level. Vertices form a row-major grid
// in increasing Z, then X; the grid depends only on the patch and level.
// Indices list triangles that wind counter-clockwise seen from above.
// They depend only on the level and seams, so patches share them: do not
// modify them.
type Mesh struct {
	Vertices []Vertex
	Indices  []uint16
}

// Seams holds the detail levels of the neighbouring patches in the order
// -X, +X, -Z, +Z. An edge facing a coarser neighbour leaves its extra
// vertices out of the triangles, so both patches meet on the same
// vertices and the seam cannot crack.
type Seams [4]int

// Mesh builds a patch at detail level lod. Normals come from central
// differences of the full-resolution heights, so a vertex has the same
// position and normal in every patch and level that contains it.
func (p *Patches) Mesh(c procedural.Cell, lod int, seams Seams) (Mesh, error) {
	if !p.generated {
		return Mesh{}, fmt.Errorf("patches not generated: call Update")
	}
	if c.X < p.first.X || c.X > p.last.X || c.Z < p.first.Z || c.Z > p.last.Z {
		return Mesh{}, fmt.Errorf("patch %d,%d outside the range", c.X, c.Z)
	}
	return buildMesh(p.size, c, lod, seams, p.sample, &p.indices, nil)
}

// buildMesh is Mesh over any source of samples, with the vertices in dst.
func buildMesh(size int32, c procedural.Cell, lod int, seams Seams, sample func(x, z int32) (int32, Biome), ix *indices, dst []Vertex) (Mesh, error) {
	levels := levels(size)
	if lod < 0 || lod >= levels || slices.ContainsFunc(seams[:], func(s int) bool { return s < 0 || s >= levels }) {
		return Mesh{}, fmt.Errorf("detail levels must be 0..%d", levels-1)
	}
	step := int32(1) << lod
	n := size >> lod
	x0, z0 := c.X*size, c.Z*size
	vs := slices.Grow(dst[:0], int((n+1)*(n+1)))
	for j := range n + 1 {
		for i := range n + 1 {
			x, z := x0+i*step, z0+j*step
			h, b := sample(x, z)
			e, _ := sample(x+1, z)
			w, _ := sample(x-1, z)
			s, _ := sample(x, z+1)
			nn, _ := sample(x, z-1)
			// The slope across two metres, in centimetres per 200 cm.
			dx, dz := float64(e)-float64(w), float64(s)-float64(nn)
			l := math.Sqrt(float64(dx*dx) + 200*200 + float64(dz*dz))
			vs = append(vs, Vertex{
				Position: [3]float32{float32(x), float32(float64(h) / 100), float32(z)},
				Normal:   [3]float32{float32(-dx / l), float32(200 / l), float32(-dz / l)},
				Biome:    b,
			})
		}
	}
	// A finer neighbour meets this patch on its own vertices.
	for i := range seams {
		seams[i] = max(seams[i], lod)
	}
	return Mesh{Vertices: vs, Indices: ix.get(int(n), lod, seams)}, nil
}

// indices caches the index buffers by shape. The zero value is empty.
type indices struct {
	mu  sync.Mutex
	buf map[shape][]uint16
}

func (c *indices) get(n, lod int, seams Seams) []uint16 {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := shape{lod, seams}
	ix, ok := c.buf[key]
	if !ok {
		if c.buf == nil {
			c.buf = map[shape][]uint16{}
		}
		ix = triangles(n, lod, seams)
		c.buf[key] = ix
	}
	return ix
}

// triangles indexes an n by n quad grid. Each edge vertex that a coarser
// neighbour lacks collapses onto the nearest vertex it shares, ties going
// to the lower one, and triangles that collapse are dropped. Vertices only
// slide along their edge, so no triangle flips.
func triangles(n, lod int, seams Seams) []uint16 {
	ratio := func(side int) int { return 1 << (max(seams[side], lod) - lod) }
	snap := func(k, r int) int {
		if r == 1 {
			return k
		}
		return (k + r/2 - 1) / r * r
	}
	at := func(i, j int) uint16 {
		switch {
		case i == 0 && j > 0 && j < n:
			j = snap(j, ratio(0))
		case i == n && j > 0 && j < n:
			j = snap(j, ratio(1))
		case j == 0 && i > 0 && i < n:
			i = snap(i, ratio(2))
		case j == n && i > 0 && i < n:
			i = snap(i, ratio(3))
		}
		return uint16(j*(n+1) + i)
	}
	out := make([]uint16, 0, n*n*6)
	add := func(a, b, c uint16) {
		if a != b && b != c && a != c {
			out = append(out, a, b, c)
		}
	}
	for j := range n {
		for i := range n {
			v00, v10, v01, v11 := at(i, j), at(i+1, j), at(i, j+1), at(i+1, j+1)
			add(v00, v01, v11)
			add(v00, v11, v10)
		}
	}
	return slices.Clip(out)
}
