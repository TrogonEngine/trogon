//god3:sim

package physics

// Where two shapes touch: up to four points per surface direction, for the
// contact solver. Box against box and box against triangle use separating
// axes and clip the touching faces; everything round uses the distance
// queries of the sweeps. Shapes less than a margin apart touch ahead of
// time, with a positive separation.

const (
	maxPatches  = 6     // surface directions kept per pair of entities
	maxPoints   = 4     // points kept per direction
	samePlane   = 0.996 // the cosine (5 degrees) that makes normals one direction
	samePoint   = 1e-3
	minEdgeSine = 1e-3 // edges more parallel than this have no cross axis
)

// touchPoint is one point of contact, midway between the two surfaces.
type touchPoint struct {
	p   vec3
	sep float32
}

// patch is the points of one surface direction n, from B towards A.
type patch struct {
	n     vec3
	deep  float32 // the least separation
	pts   [12]touchPoint
	count int
}

// patches collects the contact points of a pair (A, B).
type patches struct {
	list  [maxPatches]patch
	count int
	flip  bool // the test under way takes the shapes as (B, A)
}

// add records a point with normal n.
func (s *patches) add(n, p vec3, sep float32) {
	if s.flip {
		n = neg(n)
	}
	for i := range s.count {
		t := &s.list[i]
		if dot(t.n, n) < samePlane {
			continue
		}
		for k := range t.count {
			if d := sub(t.pts[k].p, p); dot(d, d) < samePoint*samePoint {
				if sep < t.pts[k].sep {
					t.pts[k] = touchPoint{p, sep}
				}
				t.lean(n, sep)
				return
			}
		}
		if t.count == len(t.pts) {
			t.reduce()
		}
		t.pts[t.count] = touchPoint{p, sep}
		t.count++
		t.lean(n, sep)
		return
	}
	i := s.count
	if i == maxPatches { // keep the deepest
		i = 0
		for k := range s.list {
			if s.list[k].deep > s.list[i].deep {
				i = k
			}
		}
		if s.list[i].deep <= sep {
			return
		}
	} else {
		s.count++
	}
	t := &s.list[i]
	t.n, t.deep, t.count = n, sep, 1
	t.pts[0] = touchPoint{p, sep}
}

// lean makes n the patch's normal if its point is the deepest so far.
func (t *patch) lean(n vec3, sep float32) {
	if sep < t.deep {
		t.n, t.deep = n, sep
	}
}

// reduce keeps the four points that support the most: the deepest, the one
// farthest from it, the one farthest from their line, and the one farthest
// out on the other side.
func (t *patch) reduce() {
	if t.count <= maxPoints {
		return
	}
	pts := t.pts[:t.count]
	pick := func(k int, score func(q vec3) float32) {
		best, at := float32(0), k
		for i := k; i < len(pts); i++ {
			if s := score(pts[i].p); i == k || s > best {
				best, at = s, i
			}
		}
		pts[k], pts[at] = pts[at], pts[k]
	}
	for i := range pts {
		if pts[i].sep < pts[0].sep {
			pts[0], pts[i] = pts[i], pts[0]
		}
	}
	a := pts[0].p
	pick(1, func(q vec3) float32 { d := sub(q, a); return dot(d, d) })
	side := cross(t.n, sub(pts[1].p, a))
	pick(2, func(q vec3) float32 { return abs(dot(sub(q, a), side)) })
	if dot(sub(pts[2].p, a), side) > 0 {
		side = neg(side)
	}
	pick(3, func(q vec3) float32 { return dot(sub(q, a), side) })
	t.count = maxPoints
}

// trail is a run of shapes of one entity: the triangles of a mesh.
type trail struct {
	shapes []shape
	idx    []int32
}

// collide adds the contacts of a with each shape of an entity.
func (s *patches) collide(a *shape, run trail, margin float32) {
	if a.parts != nil {
		pad := vec3{margin, margin, margin}
		for i := range a.parts.parts {
			p := a.partOf(i)
			lo, hi := sub(p.lo, pad), add(p.hi, pad)
			for k, j := range run.idx {
				if b := &run.shapes[j]; overlaps(lo, hi, b.lo, b.hi) {
					s.one(&p, run, k, margin)
				}
			}
		}
		return
	}
	for k := range run.idx {
		s.one(a, run, k, margin)
	}
}

// one adds the contacts of a, no compound, with the k-th shape of run.
func (s *patches) one(a *shape, run trail, k int, margin float32) {
	switch b := &run.shapes[run.idx[k]]; {
	case !b.tri:
		s.pair(a, b, margin)
	case a.cvx != nil:
		s.hullTriangle(a, run, k, margin)
	case a.box:
		s.boxTriangle(a, run, k, margin)
	default:
		s.roundTriangle(a, run, k, margin)
	}
}

// pair adds the contacts of two shapes, neither a triangle.
func (s *patches) pair(a, b *shape, margin float32) {
	if a.parts != nil || b.parts != nil {
		s.parts(a, b, margin)
		return
	}
	s.pairOne(a, b, margin)
}

// pairOne is pair where neither shape is a compound.
func (s *patches) pairOne(a, b *shape, margin float32) {
	switch {
	case a.round() && b.cvx != nil:
		s.roundHull(a, b, margin)
	case a.cvx != nil && b.round():
		s.flip = !s.flip
		s.roundHull(b, a, margin)
		s.flip = !s.flip
	case a.cvx != nil || b.cvx != nil:
		s.solids(a, b, margin)
	case !a.box && !b.box:
		s.roundRound(a, b, margin)
	case !a.box:
		s.roundBox(a, b, margin)
	case !b.box:
		s.flip = true
		s.roundBox(b, a, margin)
		s.flip = false
	default:
		s.boxBox(a, b, margin)
	}
}

func (s *patches) roundRound(a, b *shape, margin float32) {
	c := b.distance(a.a, a.b, a.radius)
	if c.dist > margin {
		return
	}
	da, la := normalize(sub(a.b, a.a))
	db, lb := normalize(sub(b.b, b.a))
	if la > 0 && lb > 0 && abs(dot(da, db)) > samePlane {
		// Side by side: two points, at the ends of the shared stretch.
		t0, t1 := dot(sub(a.a, b.a), db), dot(sub(a.b, b.a), db)
		lo, hi := max(0, min(t0, t1)), min(lb, max(t0, t1))
		if hi-lo > samePoint && abs(dot(c.normal, db)) < 0.1 {
			for _, t := range [2]float32{lo, hi} {
				q := madd(b.a, db, t)
				p := madd(a.a, da, dot(sub(q, a.a), da))
				sep := dot(sub(p, q), c.normal) - a.radius - b.radius
				if sep <= margin {
					s.add(c.normal, madd(q, c.normal, b.radius+float32(sep*0.5)), sep)
				}
			}
			if s.count > 0 {
				return
			}
		}
	}
	s.add(c.normal, madd(c.point, c.normal, c.dist/2), c.dist)
}

// roundBox takes the round shape as A and the box as B.
func (s *patches) roundBox(a, b *shape, margin float32) {
	c := b.distance(a.a, a.b, a.radius)
	if c.dist > margin {
		return
	}
	if a.a != a.b {
		h := frame(b)
		for i := range 3 {
			d := dot(h.ax[i], c.normal)
			if abs(d) < samePlane {
				continue
			}
			f := h.face(i, d)
			if low, ok := s.lying(a, &f, margin); ok && low <= c.dist+samePoint {
				return
			}
		}
	}
	s.add(c.normal, madd(c.point, c.normal, c.dist/2), c.dist)
}

// lying adds the two ends of a capsule's segment that lies flat on the
// polygon f, and returns the lesser separation and whether it found any.
func (s *patches) lying(a *shape, f *polygon, margin float32) (low float32, found bool) {
	d := sub(a.b, a.a)
	if abs(dot(d, f.n)) > 0.2*length(d) {
		return 0, false
	}
	t0, t1 := float32(0), float32(1)
	for i := range f.count {
		n, at := f.side(i)
		e0, e1 := dot(sub(a.a, at), n), dot(sub(a.b, at), n)
		switch {
		case e0 > 0 && e1 > 0:
			return 0, false
		case e0 > 0:
			t0 = max(t0, e0/(e0-e1))
		case e1 > 0:
			t1 = min(t1, e0/(e0-e1))
		}
	}
	if float32((t1-t0)*length(d)) < samePoint {
		return 0, false
	}
	for _, t := range [2]float32{t0, t1} {
		x := madd(a.a, d, t)
		sep := dot(sub(x, f.v[0]), f.n) - a.radius
		if sep <= margin {
			s.add(f.n, madd(x, f.n, -(a.radius+float32(sep*0.5))), sep)
			if !found || sep < low {
				low, found = sep, true
			}
		}
	}
	return low, found
}

func (s *patches) roundTriangle(a *shape, run trail, k int, margin float32) {
	b := &run.shapes[run.idx[k]]
	c := b.distance(a.a, a.b, a.radius)
	if c.dist > margin {
		return
	}
	f := triangleFace(b, scale(add(a.a, a.b), 0.5))
	if dot(c.normal, f.n) >= samePlane {
		if a.a != a.b {
			if low, ok := s.lying(a, &f, margin); ok && low <= c.dist+samePoint {
				return
			}
		}
		s.add(c.normal, madd(c.point, c.normal, c.dist/2), c.dist)
		return
	}
	if run.covered(k, c.point, c.normal, f.n) {
		return // the neighbour's own contact is the real one
	}
	s.add(c.normal, madd(c.point, c.normal, c.dist/2), c.dist)
}

// covered reports whether a contact at p, on an edge of the k-th triangle
// and with a normal n that leans off the face's normal fn, is on a seam: a
// triangle of the same mesh goes on from there, level or rising. Without
// this a shape sliding over a flat mesh trips on the edges inside it.
func (t trail) covered(k int, p, n, fn vec3) bool {
	out, l := normalize(madd(n, fn, -dot(n, fn)))
	if l == 0 {
		return false
	}
	for i, j := range t.idx {
		u := &t.shapes[j]
		if i == k {
			continue
		}
		if d := sub(p, closestOnTriangle(p, u.a, u.b, u.c)); dot(d, d) > samePoint*samePoint {
			continue
		}
		for _, v := range [3]vec3{u.a, u.b, u.c} {
			d := sub(v, p)
			if o := dot(d, out); o > samePoint && dot(d, fn) > -0.05*o {
				return true
			}
		}
	}
	return false
}

// hull is a box's frame.
type hull struct {
	c  vec3
	ax [3]vec3
	h  vec3
}

func frame(s *shape) hull {
	x, y, z, w := s.rot.V[0], s.rot.V[1], s.rot.V[2], s.rot.W
	xx, yy, zz := float32(x*x), float32(y*y), float32(z*z)
	xy, xz, yz := float32(x*y), float32(x*z), float32(y*z)
	wx, wy, wz := float32(w*x), float32(w*y), float32(w*z)
	return hull{c: s.center, h: s.half, ax: [3]vec3{
		{1 - float32(2*(yy+zz)), 2 * (xy + wz), 2 * (xz - wy)},
		{2 * (xy - wz), 1 - float32(2*(xx+zz)), 2 * (yz + wx)},
		{2 * (xz + wy), 2 * (yz - wx), 1 - float32(2*(xx+yy))},
	}}
}

// reach is the box's half length along the direction u.
func (h *hull) reach(u vec3) float32 {
	return float32(h.h[0]*abs(dot(h.ax[0], u))) + float32(h.h[1]*abs(dot(h.ax[1], u))) + float32(h.h[2]*abs(dot(h.ax[2], u)))
}

// polygon is a convex polygon, anticlockwise about its normal.
type polygon struct {
	n     vec3
	v     [2 * maxHullPoints]vec3
	count int
}

// face returns the box's face across axis i, on the side of sign.
func (h *hull) face(i int, sign float32) polygon {
	j, k := (i+1)%3, (i+2)%3
	n, u, v := h.ax[i], scale(h.ax[j], h.h[j]), scale(h.ax[k], h.h[k])
	if sign < 0 {
		n, u, v = neg(n), v, u
	}
	c := madd(h.c, n, h.h[i])
	f := polygon{n: n, count: 4}
	f.v[0], f.v[1] = sub(sub(c, u), v), sub(add(c, u), v)
	f.v[2], f.v[3] = add(add(c, u), v), add(sub(c, u), v)
	return f
}

// facing returns the box's face that faces most against n.
func (h *hull) facing(n vec3) polygon {
	best, at, sign := float32(-1), 0, float32(1)
	for i := range 3 {
		if d := dot(h.ax[i], n); abs(d) > best {
			best, at, sign = abs(d), i, -d
		}
	}
	return h.face(at, sign)
}

// triangleFace returns a triangle's face on the side of p.
func triangleFace(t *shape, p vec3) polygon {
	f := polygon{count: 3}
	f.n, _ = normalize(cross(sub(t.b, t.a), sub(t.c, t.a)))
	f.v[0], f.v[1], f.v[2] = t.a, t.b, t.c
	if dot(sub(p, t.a), f.n) < 0 {
		f.n = neg(f.n)
		f.v[1], f.v[2] = f.v[2], f.v[1]
	}
	return f
}

// side returns the outward normal of edge i, in the polygon's plane, and a
// point of the edge.
func (f *polygon) side(i int) (vec3, vec3) {
	a, b := f.v[i], f.v[(i+1)%f.count]
	n, _ := normalize(cross(sub(b, a), f.n))
	return n, a
}

// clip cuts off what is beyond the plane through at with normal n.
func (f *polygon) clip(n, at vec3) {
	var out [2 * maxHullPoints]vec3
	k := 0
	for i := range f.count {
		a, b := f.v[i], f.v[(i+1)%f.count]
		da, db := dot(sub(a, at), n), dot(sub(b, at), n)
		if da <= 0 && k < len(out) {
			out[k] = a
			k++
		}
		if (da < 0 && db > 0 || da > 0 && db < 0) && k < len(out) {
			out[k] = madd(a, sub(b, a), da/(da-db))
			k++
		}
	}
	f.v, f.count = out, k
}

// faces adds the points of the polygon inc that are over the face ref,
// within margin of it. The normal from B to A is ref's if ref is B's face.
// If none is, as where an edge crosses a corner, whole takes the deepest
// point beside the face. That is for shapes that overlap: two that are apart
// may only pass beside each other, and a contact there would brake them.
func (s *patches) faces(ref, inc *polygon, refIsB, whole bool, margin float32) bool {
	low := inc.v[0]
	for _, x := range inc.v[:inc.count] {
		if dot(x, ref.n) < dot(low, ref.n) {
			low = x
		}
	}
	for i := range ref.count {
		inc.clip(ref.side(i))
	}
	if inc.count == 0 && whole {
		inc.v[0], inc.count = low, 1
	}
	n := ref.n
	if !refIsB {
		n = neg(n)
	}
	hit := false
	for _, x := range inc.v[:inc.count] {
		if sep := dot(sub(x, ref.v[0]), ref.n); sep <= margin {
			s.add(n, madd(x, ref.n, float32(-0.5*sep)), sep)
			hit = true
		}
	}
	return hit
}

// edge returns the box's edge along axis i that is farthest towards n.
func (h *hull) edge(i int, n vec3) (vec3, vec3) {
	c := h.c
	for k := range 3 {
		if k == i {
			continue
		}
		if dot(h.ax[k], n) < 0 {
			c = madd(c, h.ax[k], -h.h[k])
		} else {
			c = madd(c, h.ax[k], h.h[k])
		}
	}
	return madd(c, h.ax[i], -h.h[i]), madd(c, h.ax[i], h.h[i])
}

// A face is preferred to an edge, and A's face to B's, unless the other is
// clearly better: that keeps a resting contact from changing its kind.
func clearly(sep, than, size float32) bool {
	return float32(0.95*sep) > than+min(0.01, float32(0.1*size))
}

// edges adds the point where the nearest points x and y of two edges face
// each other, sep apart along n. Where they do not, the shapes are apart
// past the end of an edge, and may only pass beside each other.
func (s *patches) edges(n, x, y vec3, sep float32) {
	d := sub(x, y)
	if off := madd(d, n, -dot(d, n)); sep > 0 && dot(off, off) > samePoint*samePoint {
		return
	}
	s.add(n, scale(add(x, y), 0.5), sep)
}

func (s *patches) boxBox(a, b *shape, margin float32) {
	ha, hb := frame(a), frame(b)
	d := sub(ha.c, hb.c)
	var sa, sb float32
	ia, ib := 0, 0
	for i := range 3 {
		x := abs(dot(d, ha.ax[i])) - ha.h[i] - hb.reach(ha.ax[i])
		y := abs(dot(d, hb.ax[i])) - hb.h[i] - ha.reach(hb.ax[i])
		if x > margin || y > margin {
			return
		}
		if i == 0 || x > sa {
			sa, ia = x, i
		}
		if i == 0 || y > sb {
			sb, ib = y, i
		}
	}
	size := min(ha.h[0], ha.h[1], ha.h[2], hb.h[0], hb.h[1], hb.h[2])
	var se float32
	var en vec3
	ea, eb, edge := 0, 0, false
	for i := range 3 {
		for j := range 3 {
			u, l := normalize(cross(ha.ax[i], hb.ax[j]))
			if l < minEdgeSine {
				continue
			}
			along := dot(d, u)
			x := abs(along) - ha.reach(u) - hb.reach(u)
			if x > margin {
				return
			}
			if !edge || x > se {
				se, en, ea, eb, edge = x, u, i, j, true
				if along < 0 {
					en = neg(u)
				}
			}
		}
	}
	if edge && clearly(se, max(sa, sb), size) {
		p1, q1 := ha.edge(ea, neg(en))
		p2, q2 := hb.edge(eb, en)
		x, y := closestSegments(p1, q1, p2, q2)
		s.edges(en, x, y, se)
		return
	}
	whole := max(sa, sb) <= 0 && !(edge && se > 0)
	if clearly(sb, sa, size) {
		ref := hb.face(ib, dot(d, hb.ax[ib]))
		inc := ha.facing(ref.n)
		s.faces(&ref, &inc, true, whole, margin)
		return
	}
	ref := ha.face(ia, -dot(d, ha.ax[ia]))
	inc := hb.facing(ref.n)
	s.faces(&ref, &inc, false, whole, margin)
}

// boxTriangle takes the box as A.
func (s *patches) boxTriangle(a *shape, run trail, k int, margin float32) {
	b := &run.shapes[run.idx[k]]
	h := frame(a)
	f := triangleFace(b, h.c)
	st := dot(sub(h.c, b.a), f.n) - h.reach(f.n)
	if st > margin {
		return
	}
	va, vb, vc := sub(b.a, h.c), sub(b.b, h.c), sub(b.c, h.c)
	// apart is the gap along u and the direction from the triangle to the
	// box.
	apart := func(u vec3, reach float32) (float32, vec3) {
		x, y, z := dot(va, u), dot(vb, u), dot(vc, u)
		above, below := min(x, y, z)-reach, -max(x, y, z)-reach
		if above > below {
			return above, neg(u)
		}
		return below, u
	}
	var sb float32
	var bn vec3
	ib := 0
	for i := range 3 {
		x, n := apart(h.ax[i], h.h[i])
		if x > margin {
			return
		}
		if i == 0 || x > sb {
			sb, bn, ib = x, n, i
		}
	}
	var se float32
	var en vec3
	ea, eb, edge := 0, 0, false
	ends := [4]vec3{b.a, b.b, b.c, b.a}
	for i := range 3 {
		for j := range 3 {
			u, l := normalize(cross(h.ax[i], sub(ends[j+1], ends[j])))
			if l < minEdgeSine {
				continue
			}
			x, n := apart(u, h.reach(u))
			if x > margin {
				return
			}
			if !edge || x > se {
				se, en, ea, eb, edge = x, n, i, j, true
			}
		}
	}
	size := a.smallest()
	whole := max(st, sb) <= 0 && !(edge && se > 0)
	switch {
	case edge && clearly(se, max(st, sb), size):
		p1, q1 := h.edge(ea, neg(en))
		x, y := closestSegments(p1, q1, ends[eb], ends[eb+1])
		if dot(en, f.n) < samePlane && run.covered(k, y, en, f.n) {
			whole = false
			break
		}
		s.edges(en, x, y, se)
		return
	case clearly(sb, st, size):
		ref := h.face(ib, -dot(bn, h.ax[ib]))
		inc := f
		if dot(bn, f.n) < samePlane {
			// The triangle's point deepest in the box says where it touches.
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
	inc := h.facing(f.n)
	s.faces(&f, &inc, true, whole, margin)
}

// smallest is a box's least half extent.
func (s *shape) smallest() float32 { return min(s.half[0], s.half[1], s.half[2]) }
