//god3:sim

package physics

import "math"

// Hull shapes in space: bounds, rays, the distance to a rounded segment,
// overlaps, and the contact points of a hull with every other shape. Two
// solids, hulls or boxes, are tested on separating axes in the first one's
// frame: the face normals of each, and the cross products of the edges
// whose arcs on the Gauss map cross (Gregorius, "The Separating Axis Test
// between Convex Polyhedra", GDC 2013). The touching faces are clipped as
// for two boxes.

// solid is a hull or a box seen from a frame: its corners, face normals
// and offsets there. A box takes its faces and edges from boxTopology.
type solid struct {
	c      *convex // nil for a box
	rings  [6][4]uint8
	bedges [12]hullEdge
	v      [maxHullPoints]vec3
	n      [maxHullFaces]vec3
	d      [maxHullFaces]float32
}

// boxTopology is the faces and edges of a box whose corners are in the
// order of hull.corner, and the faces' normals.
func boxTopology() ([6][4]uint8, [12]hullEdge, [6]vec3) {
	return [6][4]uint8{{4, 0, 1, 5}, {2, 0, 4, 6}, {1, 0, 2, 3}, {7, 3, 2, 6}, {1, 3, 7, 5}, {4, 5, 7, 6}},
		[12]hullEdge{{0, 1, 0, 2}, {1, 5, 0, 4}, {0, 4, 1, 0}, {4, 6, 1, 5}, {0, 2, 2, 1}, {2, 3, 2, 3},
			{2, 6, 3, 1}, {6, 7, 3, 5}, {1, 3, 4, 2}, {3, 7, 4, 3}, {4, 5, 5, 0}, {5, 7, 5, 4}},
		[6]vec3{{0, -1, 0}, {-1, 0, 0}, {0, 0, -1}, {0, 1, 0}, {1, 0, 0}, {0, 0, 1}}
}

func (g *solid) corners() int {
	if g.c == nil {
		return 8
	}
	return len(g.c.verts)
}

func (g *solid) faceCount() int {
	if g.c == nil {
		return 6
	}
	return len(g.c.faces)
}

// ring returns the corners of face i.
func (g *solid) ring(i int) []uint8 {
	if g.c == nil {
		return g.rings[i][:]
	}
	f := &g.c.faces[i]
	return g.c.loop[f.at : f.at+f.count]
}

func (g *solid) edges() []hullEdge {
	if g.c == nil {
		return g.bedges[:]
	}
	return g.c.edges
}

// place sets the solid to the hull or box s, seen from the frame at center
// at, turned by turn.
func (g *solid) place(s *shape, at vec3, turn quat) {
	own := s.center == at && s.rot == turn
	rel := mulQuat(conj(turn), s.rot)
	t := unrotate(turn, sub(s.center, at))
	if s.box {
		var normals [6]vec3
		g.c = nil
		g.rings, g.bedges, normals = boxTopology()
		for k := range 8 {
			var x vec3
			for i := range 3 {
				x[i] = s.half[i]
				if k>>i&1 == 0 {
					x[i] = -x[i]
				}
			}
			if !own {
				x = add(rotate(rel, x), t)
			}
			g.v[k] = x
		}
		for i, n := range normals {
			if !own {
				n = rotate(rel, n)
			}
			g.n[i], g.d[i] = n, dot(n, g.v[g.rings[i][0]])
		}
		return
	}
	c := s.cvx
	g.c = c
	if own {
		copy(g.v[:], c.verts)
		for i := range c.faces {
			g.n[i], g.d[i] = c.faces[i].n, c.faces[i].d
		}
		return
	}
	for i, v := range c.verts {
		g.v[i] = add(rotate(rel, v), t)
	}
	for i := range c.faces {
		g.n[i] = rotate(rel, c.faces[i].n)
		g.d[i] = c.faces[i].d + dot(g.n[i], t)
	}
}

// low returns the least of the corners along u.
func (g *solid) low(u vec3) float32 {
	best := dot(g.v[0], u)
	for i := 1; i < g.corners(); i++ {
		best = min(best, dot(g.v[i], u))
	}
	return best
}

// span returns the least and greatest of the corners along u.
func (g *solid) span(u vec3) (float32, float32) {
	lo := dot(g.v[0], u)
	hi := lo
	for i := 1; i < g.corners(); i++ {
		x := dot(g.v[i], u)
		lo, hi = min(lo, x), max(hi, x)
	}
	return lo, hi
}

// faceGap returns the face of g that o is farthest out from, and how far;
// it stops at one farther than margin.
func (g *solid) faceGap(o *solid, margin float32) (float32, int) {
	best, at := float32(0), -1
	for i := range g.faceCount() {
		sep := o.low(g.n[i]) - g.d[i]
		if at < 0 || sep > best {
			best, at = sep, i
		}
		if sep > margin {
			break
		}
	}
	return best, at
}

// facing returns the face of g whose normal is most against n.
func (g *solid) facing(n vec3) int {
	best, at := float32(0), 0
	for i := range g.faceCount() {
		if d := dot(g.n[i], n); i == 0 || d < best {
			best, at = d, i
		}
	}
	return at
}

// edgeGap returns the greatest separation along the cross product of an
// edge of a and an edge of b that make a face of their Minkowski
// difference, the axis out of a, and the edges. apart is set, and the
// search stopped, at one farther than margin.
func edgeGap(a, b *solid, margin float32) (sep float32, u vec3, ea, eb int, found, apart bool) {
	ae, be := a.edges(), b.edges()
	// The arcs of b's edges on the Gauss map of -b, once.
	var arcs [3*maxHullPoints - 6]struct{ c, d, dxc vec3 }
	for j := range be {
		f, g := &be[j], &arcs[j]
		g.c, g.d = neg(b.n[f.f]), neg(b.n[f.g])
		g.dxc = cross(g.d, g.c)
	}
	for i := range ae {
		e := &ae[i]
		pa := a.v[e.a]
		da := sub(a.v[e.b], pa)
		ua, va := a.n[e.f], a.n[e.g]
		bxa := cross(va, ua)
		la := length(da)
		for j := range be {
			g := &arcs[j]
			cba, dba := dot(g.c, bxa), dot(g.d, bxa)
			if !(float32(cba*dba) < 0) {
				continue
			}
			adc, bdc := dot(ua, g.dxc), dot(va, g.dxc)
			if !(float32(adc*bdc) < 0 && float32(cba*bdc) > 0) {
				continue
			}
			f := &be[j]
			pb := b.v[f.a]
			db := sub(b.v[f.b], pb)
			n, l := normalize(cross(da, db))
			if l < float32(minEdgeSine*la)*length(db) {
				continue
			}
			if dot(n, pa) < 0 { // out of a, whose centre is the frame's origin
				n = neg(n)
			}
			s := dot(n, sub(pb, pa))
			if !found || s > sep {
				sep, u, ea, eb, found = s, n, i, j, true
			}
			if s > margin {
				return sep, u, ea, eb, found, true
			}
		}
	}
	return sep, u, ea, eb, found, false
}

// polygon returns face i of g, from the frame at center at turned by turn
// to the world.
func (g *solid) polygon(i int, at vec3, turn quat) polygon {
	p := polygon{n: rotate(turn, g.n[i])}
	for k, v := range g.ring(i) {
		if k == len(p.v) {
			break
		}
		p.v[k] = add(at, rotate(turn, g.v[v]))
		p.count++
	}
	return p
}

// solids adds the contacts of two solids, hulls or boxes, at least one a
// hull.
func (s *patches) solids(a, b *shape, margin float32) {
	var ga, gb solid
	ga.place(a, a.center, a.rot)
	gb.place(b, a.center, a.rot)
	sa, ia := ga.faceGap(&gb, margin)
	if sa > margin {
		return
	}
	sb, ib := gb.faceGap(&ga, margin)
	if sb > margin {
		return
	}
	se, u, ea, eb, edge, apart := edgeGap(&ga, &gb, margin)
	if apart {
		return
	}
	size := min(a.thickness(), b.thickness())
	if edge && clearly(se, max(sa, sb), size) {
		e, f := &ga.edges()[ea], &gb.edges()[eb]
		x, y := closestSegments(ga.v[e.a], ga.v[e.b], gb.v[f.a], gb.v[f.b])
		s.edges(rotate(a.rot, neg(u)), add(a.center, rotate(a.rot, x)), add(a.center, rotate(a.rot, y)), se)
		return
	}
	whole := max(sa, sb) <= 0 && !(edge && se > 0)
	if clearly(sb, sa, size) {
		ref := gb.polygon(ib, a.center, a.rot)
		inc := ga.polygon(ga.facing(gb.n[ib]), a.center, a.rot)
		s.faces(&ref, &inc, true, whole, margin)
		return
	}
	ref := ga.polygon(ia, a.center, a.rot)
	inc := gb.polygon(gb.facing(ga.n[ia]), a.center, a.rot)
	s.faces(&ref, &inc, false, whole, margin)
}

// solidsApart reports whether two solids are apart or only touch.
func solidsApart(a, b *shape) bool {
	var ga, gb solid
	ga.place(a, a.center, a.rot)
	gb.place(b, a.center, a.rot)
	if s, _ := ga.faceGap(&gb, 0); s >= 0 {
		return true
	}
	if s, _ := gb.faceGap(&ga, 0); s >= 0 {
		return true
	}
	s, _, _, _, found, apart := edgeGap(&ga, &gb, 0)
	return apart || (found && s >= 0)
}

// triangleGaps tests the hull g against the triangle t (in g's frame) on
// the triangle's face, toward g's centre, g's faces and each edge of g
// crossed with each of the triangle's. It returns the separation on the
// face, and the greatest on g's faces and on the edges, with that face of
// g, the edges and the axis from the triangle to g. apart is set, and the
// search stopped, at one farther than margin.
type triangleGaps struct {
	st, sb, se float32
	ib, ei, ej int
	fn, en     vec3 // the face's normal, toward g; the edge axis, toward g
	edge       bool
	apart      bool
}

func (r *triangleGaps) test(g *solid, t [3]vec3, margin float32) {
	*r = triangleGaps{}
	n, l := normalize(cross(sub(t[1], t[0]), sub(t[2], t[0])))
	if l == 0 {
		r.apart = true
		return
	}
	if dot(n, t[0]) > 0 { // the origin, g's centre, is below: face it
		n = neg(n)
	}
	r.fn = n
	if r.st = g.low(n) - dot(n, t[0]); r.st > margin {
		r.apart = true
		return
	}
	for i := range g.faceCount() {
		m := g.n[i]
		s := min(dot(m, t[0]), dot(m, t[1]), dot(m, t[2])) - g.d[i]
		if i == 0 || s > r.sb {
			r.sb, r.ib = s, i
		}
		if s > margin {
			r.apart = true
			return
		}
	}
	for i := range g.edges() {
		e := &g.edges()[i]
		de := sub(g.v[e.b], g.v[e.a])
		le := length(de)
		for j := range 3 {
			dt := sub(t[(j+1)%3], t[j])
			u, l := normalize(cross(de, dt))
			if l < float32(minEdgeSine*le)*length(dt) {
				continue
			}
			lo, hi := g.span(u)
			x, y, z := dot(t[0], u), dot(t[1], u), dot(t[2], u)
			above, below := min(x, y, z)-hi, lo-max(x, y, z)
			s, to := above, neg(u)
			if below > above {
				s, to = below, u
			}
			if !r.edge || s > r.se {
				r.se, r.en, r.ei, r.ej, r.edge = s, to, i, j, true
			}
			if s > margin {
				r.apart = true
				return
			}
		}
	}
}

// hullTriangleApart reports whether a hull and a triangle are apart or
// only touch.
func hullTriangleApart(h, tri *shape) bool {
	var g solid
	g.place(h, h.center, h.rot)
	local := func(p vec3) vec3 { return unrotate(h.rot, sub(p, h.center)) }
	t := [3]vec3{local(tri.a), local(tri.b), local(tri.c)}
	var r triangleGaps
	if r.test(&g, t, 0); r.apart {
		return true
	}
	// The triangle has no thickness: the hull is apart if it is wholly on
	// either side.
	if lo, hi := g.span(r.fn); hi <= dot(r.fn, t[0]) || lo >= dot(r.fn, t[0]) {
		return true
	}
	return r.st >= 0 || r.sb >= 0 || (r.edge && r.se >= 0)
}

// hullTriangle takes the hull as A, as boxTriangle does a box.
func (s *patches) hullTriangle(a *shape, run trail, k int, margin float32) {
	b := &run.shapes[run.idx[k]]
	var g solid
	g.place(a, a.center, a.rot)
	local := func(p vec3) vec3 { return unrotate(a.rot, sub(p, a.center)) }
	world := func(p vec3) vec3 { return add(a.center, rotate(a.rot, p)) }
	t := [3]vec3{local(b.a), local(b.b), local(b.c)}
	var r triangleGaps
	if r.test(&g, t, margin); r.apart {
		return
	}
	f := triangleFace(b, a.center)
	size := a.thickness()
	whole := max(r.st, r.sb) <= 0 && !(r.edge && r.se > 0)
	switch {
	case r.edge && clearly(r.se, max(r.st, r.sb), size):
		e := &g.edges()[r.ei]
		x, y := closestSegments(g.v[e.a], g.v[e.b], t[r.ej], t[(r.ej+1)%3])
		x, y = world(x), world(y)
		en := rotate(a.rot, r.en)
		if dot(en, f.n) < samePlane && run.covered(k, y, en, f.n) {
			whole = false
			break
		}
		s.edges(en, x, y, r.se)
		return
	case clearly(r.sb, r.st, size):
		ref := g.polygon(r.ib, a.center, a.rot)
		bn := neg(ref.n)
		inc := f
		if dot(bn, f.n) < samePlane {
			deep := b.a
			for _, v := range [2]vec3{b.b, b.c} {
				if dot(v, bn) > dot(deep, bn) {
					deep = v
				}
			}
			at := inc
			for i := range ref.count {
				at.clip(ref.side(i))
			}
			best := float32(0)
			for i, v := range at.v[:at.count] {
				if x := dot(v, bn); i == 0 || x > best {
					best, deep = x, v
				}
			}
			if run.covered(k, deep, bn, f.n) {
				whole = false
				break
			}
		}
		s.faces(&ref, &inc, false, whole, margin)
		return
	}
	inc := g.polygon(g.facing(unrotate(a.rot, f.n)), a.center, a.rot)
	s.faces(&f, &inc, true, whole, margin)
}

// roundHull takes the round shape as A and the hull as B.
func (s *patches) roundHull(a, b *shape, margin float32) {
	c := b.distance(a.a, a.b, a.radius)
	if c.dist > margin {
		return
	}
	if a.a != a.b {
		n := unrotate(b.rot, c.normal)
		var g solid
		for i := range b.cvx.faces {
			if dot(b.cvx.faces[i].n, n) < samePlane {
				continue
			}
			if g.c == nil {
				g.place(b, b.center, b.rot)
			}
			f := g.polygon(i, b.center, b.rot)
			if low, ok := s.lying(a, &f, margin); ok && low <= c.dist+samePoint {
				return
			}
		}
	}
	s.add(c.normal, madd(c.point, c.normal, c.dist/2), c.dist)
}

// inFace reports whether x, on the plane of face i, is on the face.
func (c *convex) inFace(i int, x vec3) bool {
	f := &c.faces[i]
	ring := c.loop[f.at : f.at+f.count]
	for k, a := range ring {
		p, q := c.verts[a], c.verts[ring[(k+1)%len(ring)]]
		if dot(cross(sub(q, p), f.n), sub(x, p)) > 0 {
			return false
		}
	}
	return true
}

// segmentHull returns the contact between the rounded segment p-q of
// radius r and the hull s.
func segmentHull(p, q vec3, r float32, s *shape) contact {
	c := s.cvx
	lp, lq := unrotate(s.rot, sub(p, s.center)), unrotate(s.rot, sub(q, s.center))
	var hp, hq [maxHullFaces]float32
	t0, t1 := float32(0), float32(1)
	inside := true
	for i := range c.faces {
		f := &c.faces[i]
		a, b := dot(f.n, lp)-f.d, dot(f.n, lq)-f.d
		hp[i], hq[i] = a, b
		switch {
		case a > 0 && b > 0:
			inside = false
		case a > 0:
			t0 = max(t0, a/(a-b))
		case b > 0:
			t1 = min(t1, a/(a-b))
		}
		inside = inside && t0 <= t1
	}
	out := func(n, on vec3, d float32) contact {
		return contact{dist: d - r, normal: rotate(s.rot, n), point: add(s.center, rotate(s.rot, on))}
	}
	if inside {
		// Pushed out across the face that needs least.
		best, at := float32(0), 0
		for i := range c.faces {
			if h := min(hp[i], hq[i]); i == 0 || h > best {
				best, at = h, i
			}
		}
		f := &c.faces[at]
		deep := lp
		if hq[at] < hp[at] {
			deep = lq
		}
		return out(f.n, madd(deep, f.n, -best), best)
	}
	best := float32(math.Inf(1))
	var bs, bt vec3
	try := func(x, y vec3) {
		w := sub(x, y)
		if d := dot(w, w); d < best {
			best, bs, bt = d, x, y
		}
	}
	for i := range c.faces {
		f := &c.faces[i]
		if hp[i] >= 0 {
			if on := madd(lp, f.n, -hp[i]); c.inFace(i, on) {
				try(lp, on)
			}
		}
		if hq[i] >= 0 && lq != lp {
			if on := madd(lq, f.n, -hq[i]); c.inFace(i, on) {
				try(lq, on)
			}
		}
	}
	for i := range c.edges {
		e := &c.edges[i]
		// The nearest point of an edge is nearest only seen from above one
		// of its faces.
		if max(hp[e.f], hq[e.f]) <= 0 && max(hp[e.g], hq[e.g]) <= 0 {
			continue
		}
		x, y := closestSegments(lp, lq, c.verts[e.a], c.verts[e.b])
		try(x, y)
	}
	if math.IsInf(float64(best), 1) {
		for _, v := range c.verts {
			x, _ := closestSegments(lp, lq, v, v)
			try(x, v)
		}
	}
	n, d := normalize(sub(bs, bt))
	if d == 0 {
		at := 0
		for i := range c.faces {
			if max(hp[i], hq[i]) > max(hp[at], hq[at]) {
				at = i
			}
		}
		n = c.faces[at].n
	}
	return out(n, bt, d)
}

// rayHull is rayCast for a hull: the ray is clipped by each face's plane.
func rayHull(o, d vec3, maxDist float32, s *shape) (float32, vec3, bool) {
	c := s.cvx
	lo, ld := unrotate(s.rot, sub(o, s.center)), unrotate(s.rot, d)
	t0, t1 := float32(0), maxDist
	at := -1
	for i := range c.faces {
		f := &c.faces[i]
		h, v := dot(f.n, lo)-f.d, dot(f.n, ld)
		if abs(v) < 1e-12 {
			if h > 0 {
				return 0, vec3{}, false
			}
			continue
		}
		t := -h / v
		if v < 0 {
			if t > t0 {
				t0, at = t, i
			}
		} else {
			t1 = min(t1, t)
		}
		if t0 > t1 {
			return 0, vec3{}, false
		}
	}
	if at < 0 {
		return 0, neg(d), true
	}
	return t0, rotate(s.rot, c.faces[at].n), true
}

// hullBounds sets a hull's world bounds from its reach along each axis.
func (s *shape) hullBounds() {
	for i := range 3 {
		var axis vec3
		axis[i] = 1
		u := unrotate(s.rot, axis)
		lo, hi := dot(s.cvx.verts[0], u), dot(s.cvx.verts[0], u)
		for _, v := range s.cvx.verts[1:] {
			x := dot(v, u)
			lo, hi = min(lo, x), max(hi, x)
		}
		s.lo[i], s.hi[i] = s.center[i]+lo, s.center[i]+hi
	}
}

// partsBounds sets a compound's world bounds from its parts'.
func (s *shape) partsBounds() {
	for i := range s.parts.parts {
		p := s.partOf(i)
		if i == 0 {
			s.lo, s.hi = p.lo, p.hi
		}
		s.lo, s.hi = vmin(s.lo, p.lo), vmax(s.hi, p.hi)
	}
}

// partsDistance is distance for a compound: the nearest part's.
func (s *shape) partsDistance(p, q vec3, r float32) contact {
	var best contact
	for i := range s.parts.parts {
		x := s.partOf(i)
		if c := x.distanceOne(p, q, r); i == 0 || c.dist < best.dist {
			best = c
		}
	}
	return best
}

// partsRay is rayCast for a compound: the nearest part's hit.
func (s *shape) partsRay(o, d vec3, maxDist float32) (float32, vec3, bool) {
	best, bestN, hit := maxDist, vec3{}, false
	for i := range s.parts.parts {
		x := s.partOf(i)
		if t, n, ok := x.rayOne(o, d, best); ok && (!hit || t < best) {
			best, bestN, hit = t, n, true
		}
	}
	return best, bestN, hit
}

// partCount is the number of parts of s, a compound, or 1.
func (s *shape) partCount() int {
	if s.parts != nil {
		return len(s.parts.parts)
	}
	return 1
}

// part is part i of s, a compound, or s itself.
func (s *shape) part(i int) shape {
	if s.parts != nil {
		return s.partOf(i)
	}
	return *s
}

// partsOverlap is shapesOverlap where a or b is a compound.
func partsOverlap(a, b *shape) bool {
	for i := range a.partCount() {
		p := a.part(i)
		if !overlaps(p.lo, p.hi, b.lo, b.hi) {
			continue
		}
		for j := range b.partCount() {
			if q := b.part(j); overlaps(p.lo, p.hi, q.lo, q.hi) && overlapOne(&p, &q) {
				return true
			}
		}
	}
	return false
}

// hullOverlap is shapesOverlap where a is a hull and b no compound.
func hullOverlap(a, b *shape) bool {
	switch {
	case b.tri:
		return !hullTriangleApart(a, b)
	case b.box || b.cvx != nil:
		return !solidsApart(a, b)
	}
	return a.distance(b.a, b.b, b.radius).dist < 0
}

// parts adds the contacts of the parts of a compound a, b or both with
// the other shape or its parts.
func (s *patches) parts(a, b *shape, margin float32) {
	pad := vec3{margin, margin, margin}
	for i := range a.partCount() {
		p := a.part(i)
		lo, hi := sub(p.lo, pad), add(p.hi, pad)
		if !overlaps(lo, hi, b.lo, b.hi) {
			continue
		}
		for j := range b.partCount() {
			if q := b.part(j); overlaps(lo, hi, q.lo, q.hi) {
				s.pairOne(&p, &q, margin)
			}
		}
	}
}

// round reports whether s is a rounded segment: a sphere, a capsule or a
// character.
func (s *shape) round() bool {
	return !s.box && !s.tri && !s.isMesh && s.fromMesh == 0 && s.cvx == nil && s.parts == nil
}
