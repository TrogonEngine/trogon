//god3:sim

package physics

const (
	// flatness is how little the surface may bend at an edge, per metre of
	// spacing, for the edge to be no feature: the faces beside it reach over
	// it by rim, which is more than that leaves open.
	flatness = 2e-4
	rim      = 1e-3 // m
	lean     = 1e-3 // how far a normal may lean off the arc an edge allows
	hopeless = 1e9  // m, so that absurd heights push by something finite
)

// soil is the surface of the grounds near a query, without the edges that
// nothing can catch on. Everything is relative to base, a place near the
// query, so that it is as exact far from the world's origin as at it.
//
// What a shape touches is a face, an edge or a peak, and the normal there
// must be one that the solid ground allows: the face's own; for an edge,
// one between those of its two faces; for a peak, one that no edge from it
// rises against. A flat or a hollow edge allows none. That is what keeps
// the seams of the grid, and of neighbouring grounds, from being felt.
type soil struct {
	base    vec3
	x, y, z float64 // base
	lo, hi  vec3
	near    []int32 // the grounds, by ID
	facets  []facet
	creases []crease
	peaks   []peak
	marks   []mark // scratch of touching
	kept    []mark // and of a compound's parts
}

type facetKind uint8

const (
	rightFacet facetKind = iota // the triangle on the +X side of a cell
	leftFacet
	wallFacet // a piece of a side: a-b on top, c under a and d under b
)

// facet is a flat piece of the surface.
type facet struct {
	a, b, c, d vec3 // d in a wall only
	n          vec3
	kind       facetKind
	at         int32 // the ground
}

// crease is an edge that sticks out. u and v go from it into its faces.
type crease struct {
	a, b, u, v vec3
	give       float32
	at         int32
}

// peak is a corner that sticks out, with the edges from it.
type peak struct {
	p     vec3
	edges [7]vec3
	count int
	give  float32
	at    int32
}

// allows reports whether the ground can push along n at the crease, for an
// n across it.
func (c *crease) allows(n vec3) bool { return dot(n, c.u) <= c.give && dot(n, c.v) <= c.give }

func (p *peak) allows(n vec3) bool {
	for i := range p.count {
		if dot(n, p.edges[i]) > p.give {
			return false
		}
	}
	return true
}

// holds reports whether the point x of the facet's plane is on the facet,
// or at most about eps beside it.
func (f *facet) holds(x vec3, eps float32) bool {
	switch f.kind {
	case rightFacet: // a is the lower corner, b the higher
		return x[0] <= f.b[0]+eps && x[2] >= f.a[2]-eps && (x[0]-f.a[0])-(x[2]-f.a[2]) >= -eps
	case leftFacet: // a is the lower corner, c the higher
		return x[0] >= f.a[0]-eps && x[2] <= f.c[2]+eps && (x[2]-f.a[2])-(x[0]-f.a[0]) >= -eps
	}
	axis := 0
	if f.a[0] == f.b[0] {
		axis = 2
	}
	t := (x[axis] - f.a[axis]) / (f.b[axis] - f.a[axis])
	if over := eps / abs(f.b[axis]-f.a[axis]); !(t >= -over && t <= 1+over) {
		return false
	}
	return x[1] <= f.a[1]+float32((f.b[1]-f.a[1])*t)+eps && x[1] >= f.c[1]+float32((f.d[1]-f.c[1])*t)-eps
}

// around finds the grounds on a layer in mask near the box lo-hi, which is
// relative to base: all of them, or only the one given. It reports whether
// there are any; facets and the rest are left to gather.
func (sp *space) around(base, lo, hi vec3, mask uint32, only int) bool {
	s := &sp.soil
	s.base, s.lo, s.hi = base, lo, hi
	s.x, s.y, s.z = float64(base[0]), float64(base[1]), float64(base[2])
	s.near, s.facets, s.creases, s.peaks = s.near[:0], s.facets[:0], s.creases[:0], s.peaks[:0]
	x0, x1 := s.x+float64(lo[0]), s.x+float64(hi[0])
	z0, z1 := s.z+float64(lo[2]), s.z+float64(hi[2])
	y0 := s.y + float64(lo[1])
	first, end := 0, len(sp.grounds)
	if only >= 0 {
		first, end = only, only+1
	}
	for i := first; i < end; i++ {
		g := &sp.grounds[i]
		// A cell farther, for the neighbours of what is near.
		if x1 >= g.x-g.step && x0 <= g.endX+g.step && z1 >= g.z-g.step && z0 <= g.endZ+g.step && y0 <= g.top &&
			g.Layer&mask != 0 {
			s.near = append(s.near, int32(i))
		}
	}
	return len(s.near) > 0
}

// gather fills in the facets, creases and peaks in the box of around.
func (sp *space) gather() {
	s := &sp.soil
	for _, at := range s.near {
		g := &sp.grounds[at]
		p := plot{ground: g, s: s, all: sp.grounds, at: at, dx: g.x - s.x, dy: g.y - s.y, dz: g.z - s.z}
		i0, i1, okX := p.reach(float64(s.lo[0])-p.dx, float64(s.hi[0])-p.dx, g.Width)
		j0, j1, okZ := p.reach(float64(s.lo[2])-p.dz, float64(s.hi[2])-p.dz, g.Depth)
		if !okX || !okZ || p.below(i0, j0, i1, j1) {
			continue
		}
		for j := j0; j <= j1; j++ {
			for i := i0; i <= i1; i++ {
				p.cell(i, j)
			}
		}
	}
}

// plot is a ground while its surface is gathered.
type plot struct {
	*ground
	s          *soil
	all        []ground
	at         int32
	dx, dy, dz float64 // the origin from base
}

// reach returns the samples at or before the stretch lo-hi of a row of n:
// each stands for the cell after it, and the last for the edge.
func (p *plot) reach(lo, hi float64, n int) (first, last int, ok bool) {
	lo, hi = lo/p.step, hi/p.step
	if !(hi >= 0 && lo <= float64(n-1)) {
		return 0, 0, false
	}
	return int(max(lo, 0)), int(min(hi, float64(n-1))), true
}

// below reports whether all of those cells are under the box.
func (p *plot) below(i0, j0, i1, j1 int) bool {
	lo := float64(p.s.lo[1]) - p.dy
	for j := min(j0, p.Depth-2) / bandCells; j <= min(j1, p.Depth-2)/bandCells; j++ {
		for i := min(i0, p.Width-2) / bandCells; i <= min(i1, p.Width-2)/bandCells; i++ {
			if float64(p.bands[j*p.across+i].hi) >= lo {
				return false
			}
		}
	}
	return true
}

func (p *plot) sample(i, j int) vec3 {
	return vec3{
		float32(p.dx + float64(float64(i)*p.step)),
		float32(p.dy + float64(p.Heights[j*p.Width+i])),
		float32(p.dz + float64(float64(j)*p.step)),
	}
}

// cell gathers the cell from sample i, j on: its two triangles, the edges
// from the sample on and the sample.
func (p *plot) cell(i, j int) {
	s := p.s
	inX, inZ := i < p.Width-1, j < p.Depth-1
	var a, b, c, d vec3
	a = p.sample(i, j)
	if inX {
		b = p.sample(i+1, j)
	}
	if inZ {
		c = p.sample(i, j+1)
	}
	bend := float32(flatness * p.step)
	if inX && inZ {
		d = p.sample(i+1, j+1)
		if max(a[1], b[1], c[1], d[1]) >= s.lo[1] && min(a[1], b[1], c[1], d[1]) <= s.hi[1] {
			step := float32(p.step)
			s.facets = append(s.facets,
				facet{a: a, b: d, c: b, n: slopeNormal((b[1]-a[1])/step, (d[1]-b[1])/step), kind: rightFacet, at: p.at},
				facet{a: a, b: c, c: d, n: slopeNormal((d[1]-c[1])/step, (c[1]-a[1])/step), kind: leftFacet, at: p.at})
			if (a[1]+d[1])-(b[1]+c[1]) > bend {
				p.crease(a, d, b, c)
			}
		}
	}
	// An edge and the corners opposite it, one on each side, make a
	// parallelogram seen from above: it sticks out if its ends are higher.
	if inX && max(a[1], b[1]) >= s.lo[1] {
		switch {
		case j == 0:
			p.border([2]int{i, j}, [2]int{i + 1, j}, [2]int{i, -1}, d, 0, -1)
		case !inZ:
			p.border([2]int{i, j}, [2]int{i + 1, j}, [2]int{i + 1, j + 1}, p.sample(i, j-1), 0, 1)
		case min(a[1], b[1]) <= s.hi[1]:
			if e := p.sample(i, j-1); (a[1]+b[1])-(d[1]+e[1]) > bend {
				p.crease(a, b, d, e)
			}
		}
	}
	if inZ && max(a[1], c[1]) >= s.lo[1] {
		switch {
		case i == 0:
			p.border([2]int{i, j}, [2]int{i, j + 1}, [2]int{-1, j}, d, -1, 0)
		case !inX:
			p.border([2]int{i, j}, [2]int{i, j + 1}, [2]int{i + 1, j + 1}, p.sample(i-1, j), 1, 0)
		case min(a[1], c[1]) <= s.hi[1]:
			if e := p.sample(i-1, j); (a[1]+c[1])-(d[1]+e[1]) > bend {
				p.crease(a, c, d, e)
			}
		}
	}
	if a[1] >= s.lo[1] {
		p.corner(i, j, a, bend)
	}
}

// slopeNormal is upright in float32.
func slopeNormal(sx, sz float32) vec3 {
	if sx == 0 && sz == 0 {
		return vec3{0, 1, 0}
	}
	return upright(float64(sx), float64(sz))
}

// crease adds the edge a-b between the triangles with the corners u and v.
func (p *plot) crease(a, b, u, v vec3) {
	p.s.creases = append(p.s.creases, crease{a: a, b: b, u: sub(u, a), v: sub(v, a), give: float32(lean * p.step), at: p.at})
}

// corner adds the sample i, j if it is a peak, and what there is under it
// at a corner of the ground.
func (p *plot) corner(i, j int, a vec3, bend float32) {
	// Where the edges from a sample go, in pairs along one line.
	ringAt := [6][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}, {1, 1}, {-1, -1}}
	s := p.s
	k := peak{p: a, give: float32(lean * p.step), at: p.at}
	if i > 0 && j > 0 && i < p.Width-1 && j < p.Depth-1 {
		if a[1] > s.hi[1] {
			return
		}
		out := false
		at := j*p.Width + i
		h := p.Heights[at]
		for n := 0; n < len(ringAt); n += 2 {
			o := ringAt[n][1]*p.Width + ringAt[n][0]
			rise := (p.Heights[at+o] - h) + (p.Heights[at-o] - h)
			if rise > bend {
				return // a hollow or a saddle
			}
			out = out || rise < -bend
		}
		if !out {
			return
		}
		for n, r := range ringAt {
			k.edges[n] = sub(p.sample(i+r[0], j+r[1]), a)
		}
		k.count = len(ringAt)
		s.peaks = append(s.peaks, k)
		return
	}
	if (i == 0 || i == p.Width-1) && (j == 0 || j == p.Depth-1) {
		p.post(i, j, a)
	}
	if a[1] > s.hi[1] {
		return
	}
	x, z := p.x+float64(float64(i)*p.step), p.z+float64(float64(j)*p.step)
	bare := false
	for _, r := range ringAt {
		if n, m := i+r[0], j+r[1]; n >= 0 && m >= 0 && n < p.Width && m < p.Depth {
			k.edges[k.count] = sub(p.sample(n, m), a)
			k.count++
			continue
		}
		o, y := p.beside(x, z, float64(r[0]), float64(r[1]))
		switch {
		case o < 0 || y < a[1]-seam:
			bare = true
			continue
		case y > a[1]+seam || o < p.at: // at the foot of a wall, or the other ground's
			return
		}
		far, _, _ := p.all[o].at(x+float64(float64(r[0])*p.step), z+float64(float64(r[1])*p.step))
		k.edges[k.count] = vec3{float32(float64(r[0]) * p.step), float32(far-s.y) - y, float32(float64(r[1]) * p.step)}
		k.count++
	}
	if !bare { // all six, in pairs
		flat := true
		for n := 0; n < k.count; n += 2 {
			rise := k.edges[n][1] + k.edges[n+1][1]
			if rise > bend {
				return
			}
			flat = flat && rise >= -bend
		}
		if flat {
			return
		}
	} else {
		k.edges[k.count] = vec3{0, float32(-p.step), 0}
		k.count++
	}
	s.peaks = append(s.peaks, k)
}

// beside returns the ground that goes on from the place x, z of this one's
// edge in the direction ox, oz, the highest if there are more, and its
// height at x, z from base; or -1.
func (p *plot) beside(x, z, ox, oz float64) (at int32, y float32) {
	at = -1
	fx, fz := x+float64(ox*p.step*rim), z+float64(oz*p.step*rim)
	best := 0.0
	for _, i := range p.s.near {
		o := &p.all[i]
		if i == p.at || !o.covers(fx, fz) {
			continue
		}
		if h, _, _ := o.at(x, z); at < 0 || h > best {
			at, best = i, h
		}
	}
	return at, float32(best - p.s.y)
}

// border gathers the edge a-b of the ground's rectangle, with the outside
// towards ox, oz. in is the corner opposite it, and out the sample where the
// one on the other side would be.
func (p *plot) border(a, b, out [2]int, in vec3, ox, oz float64) {
	s := p.s
	va, vb := p.sample(a[0], a[1]), p.sample(b[0], b[1])
	xa, za := p.x+float64(float64(a[0])*p.step), p.z+float64(float64(a[1])*p.step)
	xb, zb := p.x+float64(float64(b[0])*p.step), p.z+float64(float64(b[1])*p.step)
	floor := min(s.lo[1], va[1], vb[1]) - 1
	la, lb := floor, floor
	if o, _ := p.beside((xa+xb)/2, (za+zb)/2, ox, oz); o >= 0 {
		g := &p.all[o]
		ha, _, _ := g.at(xa, za)
		hb, _, _ := g.at(xb, zb)
		la, lb = float32(ha-s.y), float32(hb-s.y)
		if abs(va[1]-la) <= seam && abs(vb[1]-lb) <= seam {
			if o < p.at {
				return // the edge is the other ground's
			}
			x, z := p.x+float64(float64(out[0])*p.step), p.z+float64(float64(out[1])*p.step)
			h, _, _ := g.at(x, z)
			far := vec3{float32(x - s.x), float32(h - s.y), float32(z - s.z)}
			if (va[1]+vb[1])-(in[1]+far[1]) > float32(flatness*p.step) {
				p.crease(va, vb, in, far)
			}
			return
		}
		if va[1]-la <= seam && vb[1]-lb <= seam {
			return // at the foot of the other one's wall
		}
	}
	la, lb = min(max(la, floor), va[1]), min(max(lb, floor), vb[1])
	c, d := va, vb
	c[1], d[1] = la, lb
	s.facets = append(s.facets, facet{a: va, b: vb, c: c, d: d, n: vec3{float32(ox), 0, float32(oz)}, kind: wallFacet, at: p.at})
	p.crease(va, vb, in, add(va, vec3{0, float32(-p.step), 0}))
}

// post gathers the upright edge under a corner of the rectangle where two
// walls meet.
func (p *plot) post(i, j int, a vec3) {
	ox, oz := float64(1), float64(1)
	if i == 0 {
		ox = -1
	}
	if j == 0 {
		oz = -1
	}
	x, z := p.x+float64(float64(i)*p.step), p.z+float64(float64(j)*p.step)
	low := min(p.s.lo[1], a[1]) - 1
	for _, o := range [2][2]float64{{ox, 0}, {0, oz}} {
		if at, y := p.beside(x, z, o[0], o[1]); at >= 0 {
			low = max(low, y)
		}
	}
	if a[1]-low <= seam {
		return
	}
	b := a
	b[1] = low
	p.crease(a, b, add(a, vec3{float32(-ox * p.step), 0, 0}), add(a, vec3{0, 0, float32(-oz * p.step)}))
}

// under returns the way out for a point in the ground, given from base: up
// to the surface over it, along the surface's normal, or straight up if it
// is deeper than a cell; or out through a wall that is nearer. The
// distance is negative.
func (sp *space) under(x vec3) (mark, bool) {
	s := &sp.soil
	wx, wy, wz := s.x+float64(x[0]), s.y+float64(x[1]), s.z+float64(x[2])
	m, best := mark{}, 0.0
	for _, i := range s.near {
		g := &sp.grounds[i]
		if wy >= g.top || !g.covers(wx, wz) {
			continue
		}
		y, sx, sz := g.at(wx, wz)
		deep := min(y-wy, hopeless)
		if !(deep > best) {
			continue
		}
		best = deep
		n := upright(sx, sz)
		depth := float32(deep * float64(n[1]))
		if depth > float32(g.step) {
			n, depth = vec3{0, 1, 0}, float32(deep)
		}
		m = mark{contact: contact{dist: -depth, normal: n, point: madd(x, n, depth)}, at: i}
	}
	if best == 0 {
		return m, false
	}
	for i := range s.facets {
		f := &s.facets[i]
		if f.kind != wallFacet {
			continue
		}
		if d := dot(sub(x, f.a), f.n); d < 0 && d > m.dist {
			if y := madd(x, f.n, -d); f.holds(y, 0) {
				m = mark{contact: contact{dist: d, normal: f.n, point: y}, at: f.at}
			}
		}
	}
	return m, true
}
