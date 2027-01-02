//god3:sim

package physics

import (
	"math"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// A box cast moves a box, without turning it, until it would come nearer
// than skin to a shape. Against a box or a triangle the separating axes
// give the time of the first touch outright: along each axis the two
// overlap for a span of time, they meet where all the spans do, and the
// axis whose span begins last is the normal. The edge between two
// triangles of a flat mesh is a seam that a box sliding over the one does
// not catch on.
// A cast that starts on a shape asks the contact points the solver would
// find there whether it goes into the shape or only along it. Against a
// rounded shape the cast steps up to where the gap is skin, as
// [shape.stop] does. The distance between two convex shapes is a convex
// function of the way one of them moves, so a shape that the box touches
// and does not go into, by more than graze, is never met.

// boxScratch is what BoxCast keeps between calls.
type boxScratch struct {
	idx   []int32 // a mesh's triangles among the candidates
	tris  []shape // the facets of the grounds near the cast, from soil.base
	solid []vec3  // and their normals
	found patches
}

// boxCast is a BoxCast under way, and its first hit so far.
type boxCast struct {
	q    shape // the box where it starts
	dir  vec3
	most float32

	hit           bool
	dist          float32
	normal, point vec3
	id            uuid.UUID
}

// BoxCast implements [physics.Space].
func (sp *space) BoxCast(center mgl32.Vec3, rot mgl32.Quat, halfExtents mgl32.Vec3, dir mgl32.Vec3, maxDist float32, mask uint32) (physics.Hit, bool) {
	d, l := normalize(dir)
	if l == 0 || !(maxDist > 0) || !finite3(center) || !finite3(d) || !finite3(halfExtents) ||
		!(halfExtents[0] >= 0 && halfExtents[1] >= 0 && halfExtents[2] >= 0) {
		return physics.Hit{}, false
	}
	c := boxCast{q: shape{box: true, center: center, rot: normQuat(rot), half: halfExtents}, dir: d, most: maxDist}
	c.q.bounds()
	end := scale(d, maxDist)
	pad := vec3{skin, skin, skin}
	lo, hi := sub(vmin(c.q.lo, add(c.q.lo, end)), pad), add(vmax(c.q.hi, add(c.q.hi, end)), pad)
	if !finite3(lo) || !finite3(hi) {
		return physics.Hit{}, false
	}
	sp.candidates(lo, hi, mask, uuid.UUID{})
	// In index order a mesh's triangles are together, as covered wants them.
	slices.Sort(sp.cand)
	n := int32(len(sp.statics))
	for k := 0; k < len(sp.cand); {
		i := sp.cand[k]
		id := sp.at(i).id
		run, off := trail{shapes: sp.statics}, int32(0)
		if i >= n {
			run.shapes, off = sp.dyn, n
		}
		idx := sp.boxing.idx[:0]
		for ; k < len(sp.cand) && (sp.cand[k] >= n) == (i >= n) && sp.at(sp.cand[k]).id == id; k++ {
			switch s := sp.at(sp.cand[k]); {
			case s.tri:
				idx = append(idx, sp.cand[k]-off)
			case len(sp.parts(s)) > 0:
				m := hullMotion{sh: c.q, delta: end}
				if hit := m.cast(&hullMotion{sh: *s, parts: sp.parts(s)}, 1, false); hit.hit {
					c.offer(float32(hit.dist*maxDist), hit.normal, hit.point, s.id)
				}
			case s.box || s.cvx != nil:
				c.meet(sp, &c.q, s, trail{}, nil, 0, 0, vec3{})
			case s.parts != nil:
				for j := range s.parts.parts {
					if p := s.partOf(j); p.round() {
						c.round(&p)
					} else {
						c.meet(sp, &c.q, &p, trail{}, nil, 0, 0, vec3{})
					}
				}
			default:
				c.round(s)
			}
		}
		sp.boxing.idx, run.idx = idx, idx
		for j := range idx {
			c.meet(sp, &c.q, &run.shapes[idx[j]], run, nil, j, 0, vec3{})
		}
	}
	if len(sp.grounds) > 0 {
		c.grounds(sp, mask)
	}
	if !c.hit {
		return physics.Hit{}, false
	}
	return physics.Hit{Entity: c.id, Point: c.point, Normal: c.normal, Distance: c.dist}, true
}

// limit is the farthest a hit may still be.
func (c *boxCast) limit() float32 {
	if c.hit {
		return c.dist
	}
	return c.most
}

// offer takes a hit if it is the first so far; between entities hit at
// once, the lower ID.
func (c *boxCast) offer(t float32, n, p vec3, id uuid.UUID) {
	if !c.hit || t < c.dist || (t == c.dist && uuidLess(id, c.id)) {
		c.hit, c.dist, c.normal, c.point, c.id = true, t, n, p, id
	}
}

// round casts the box against a rounded segment. As the distance is convex
// in the way the box goes, it is never less than along its tangent, which
// gives the next step: Newton's, which never goes too far, and is quicker
// than advancing by the gap where the box goes past at a slant.
func (c *boxCast) round(s *shape) {
	t := float32(0)
	for range 32 {
		x := segmentBox(s.a, s.b, s.radius, madd(c.q.center, c.dir, t), c.q.rot, c.q.half)
		closing := dot(c.dir, x.normal) // x.normal goes from the box to the shape
		if x.dist <= float32(skin*1.5) {
			if closing > 1e-4 {
				back := neg(c.dir) // as the shape comes to the box
				if !c.q.entered(madd(s.a, back, t), madd(s.b, back, t), s.radius, back, x) {
					return
				}
				c.offer(t, neg(x.normal), madd(x.point, x.normal, x.dist), s.id)
			}
			return
		}
		if !(closing > 0) {
			return // going away: it only gets farther
		}
		t += (x.dist - skin) / closing
		if !(t <= c.limit()) {
			return
		}
	}
}

// meet casts the box q, which is where the cast is at the time from,
// against o: a box, a hull, or the k-th triangle of run. The triangles of grounds
// have their facets' normals in solids, those of a mesh none. base is
// added to the point of a hit.
func (c *boxCast) meet(sp *space, q, o *shape, run trail, solids []vec3, k int, from float32, base vec3) {
	var solid vec3
	if solids != nil {
		solid = solids[run.idx[k]]
	}
	t, n, ok := c.enter(q, o, c.limit()-from)
	if !ok {
		return
	}
	start := t <= 0
	t = max(t, 0)
	moved := *q
	moved.center = madd(q.center, c.dir, t)
	h := frame(&moved)
	switch {
	case start && solid != (vec3{}):
		// A ground is solid below its surface, whichever side of a facet
		// the box's centre is on.
		if !(dot(c.dir, solid) < -1e-4) {
			return
		}
		n, start = solid, false
	case o.tri && !start:
		// Over a seam of a flat mesh the separating axes find the next
		// triangle's edge, which the box slides over.
		fn, _ := normalize(cross(sub(o.b, o.a), sub(o.c, o.a)))
		if abs(dot(n, fn)) >= samePlane {
			break
		}
		x := support(&h, neg(n)) // the box's point nearest the edge
		if c.seam(run, solids, k, closestOnTriangle(x, o.a, o.b, o.c), &h) {
			return
		}
	}
	// The contact points the solver would see there. Where the cast starts
	// on the shape they also say whether it goes into it.
	ps := &sp.boxing.found
	ps.count, ps.flip = 0, false
	const margin = 2 * skin // each separating axis is within skin
	if o.tri {
		ps.boxTriangle(&moved, run, k, margin)
	} else {
		ps.pair(&moved, o, margin)
	}
	best := -1
	for i := range ps.count {
		if p := &ps.list[i]; (!start || dot(c.dir, p.n) < -1e-4) && (best < 0 || p.deep < ps.list[best].deep) {
			best = i
		}
	}
	if best < 0 {
		if start {
			return // along it or away
		}
		// The solver sees none, as over what it takes for a seam: the
		// point of the shape nearest to the box's corner that leads.
		c.offer(from+t, n, add(base, nearestOn(o, support(&h, neg(n)))), o.id)
		return
	}
	p := &ps.list[best]
	if start {
		n = p.n
	}
	var at vec3
	for j := range p.count {
		at = add(at, madd(p.pts[j].p, p.n, -0.5*p.pts[j].sep)) // on o
	}
	// The points are midway over the face that the solver clipped to:
	// where the corners of two boxes meet, that may be beside the shape.
	c.offer(from+t, n, add(base, nearestOn(o, scale(at, 1/float32(p.count)))), o.id)
}

// nearestOn returns the point of o, a box, a hull or a triangle, nearest
// to x.
func nearestOn(o *shape, x vec3) vec3 {
	if o.tri {
		return closestOnTriangle(x, o.a, o.b, o.c)
	}
	if o.cvx != nil {
		return segmentHull(x, x, 0, o).point
	}
	return add(o.center, rotate(o.rot, clampBox(unrotate(o.rot, sub(x, o.center)), o.half)))
}

// support returns the corner of the box farthest along u.
func support(h *hull, u vec3) vec3 {
	x := h.c
	for i := range 3 {
		if dot(h.ax[i], u) < 0 {
			x = madd(x, h.ax[i], -h.h[i])
		} else {
			x = madd(x, h.ax[i], h.h[i])
		}
	}
	return x
}

// seamDepth is how far a box may be sunk into a face it slides over.
const seamDepth = 0.06

// seam reports whether the box h touches the edge of the k-th triangle of
// run at p only as it slides over it: it goes along, or away from, a
// triangle of the mesh at p whose face it is on, and the k-th triangle
// goes on from p level with that face. Beyond an edge that bends, the box
// meets the edge, as a sphere does.
func (c *boxCast) seam(run trail, solids []vec3, k int, p vec3, h *hull) bool {
	o := &run.shapes[run.idx[k]]
	for i, j := range run.idx {
		u := &run.shapes[j]
		if i == k {
			continue
		}
		if d := sub(p, closestOnTriangle(p, u.a, u.b, u.c)); dot(d, d) > samePoint*samePoint {
			continue
		}
		var un vec3
		if solids != nil {
			un = solids[j]
		} else {
			n, l := normalize(cross(sub(u.b, u.a), sub(u.c, u.a)))
			if l == 0 {
				continue
			}
			un = n
			if dot(sub(h.c, p), un) < 0 {
				un = neg(un)
			}
		}
		if dot(c.dir, un) < -1e-4 {
			continue // into it
		}
		if gap := dot(sub(h.c, p), un) - h.reach(un); gap < -seamDepth || gap > 2*skin {
			continue // not on it
		}
		level := true
		for _, v := range [3]vec3{o.a, o.b, o.c} {
			d := sub(v, p)
			up := dot(d, un)
			level = level && abs(up) <= float32(0.05*length(madd(d, un, -up)))+samePoint
		}
		if level {
			return true
		}
	}
	return false
}

// enter returns when the box q, going along dir, first comes within skin
// of o, a box or a triangle, if that is before limit, and the axis that
// separates them until then, from o towards the box. A time at or below 0
// is an overlap where the cast starts.
func (c *boxCast) enter(q, o *shape, limit float32) (float32, vec3, bool) {
	h := frame(q)
	in, out := float32(math.Inf(-1)), float32(math.Inf(1))
	// The spans of a box that is smaller by graze: if they do not meet, the
	// box only slides along o.
	deep := in
	var n vec3
	// span narrows [in, out] to when the two overlap along the unit axis u,
	// where o reaches from lo to hi relative to the box's centre. It
	// reports whether they still may.
	span := func(u vec3, lo, hi float32) bool {
		r := h.reach(u) + skin
		lo, hi = lo-r, hi+r
		low, high := lo+graze, hi-graze
		switch s := dot(c.dir, u); {
		case s == 0:
			if !(low < 0 && 0 < high) {
				out = float32(math.Inf(-1)) // never
			}
		case s > 0: // towards o's low side
			if a := lo / s; a > in {
				in, n = a, neg(u)
			}
			deep, out = max(deep, low/s), min(out, high/s)
		default:
			if a := hi / s; a > in {
				in, n = a, u
			}
			deep, out = max(deep, high/s), min(out, low/s)
		}
		return deep < out && in <= limit && out > 0
	}
	if o.tri {
		va, vb, vc := sub(o.a, h.c), sub(o.b, h.c), sub(o.c, h.c)
		tri := func(u vec3) bool {
			x, y, z := dot(va, u), dot(vb, u), dot(vc, u)
			return span(u, min(x, y, z), max(x, y, z))
		}
		edges := [3]vec3{sub(o.b, o.a), sub(o.c, o.b), sub(o.a, o.c)}
		if u, l := normalize(cross(edges[0], edges[1])); l > 0 && !tri(u) {
			return 0, n, false
		}
		for i := range 3 {
			if !tri(h.ax[i]) {
				return 0, n, false
			}
		}
		for i := range 3 {
			for j := range 3 {
				if u, l := normalize(cross(h.ax[i], edges[j])); l >= minEdgeSine && !tri(u) {
					return 0, n, false
				}
			}
		}
		return in, n, true
	}
	if o.cvx != nil {
		var g solid
		g.place(o, h.c, quat{W: 1})
		along := func(u vec3) bool {
			lo, hi := g.span(u)
			return span(u, lo, hi)
		}
		for i := range 3 {
			if !along(h.ax[i]) {
				return 0, n, false
			}
		}
		for i := range g.faceCount() {
			if !along(g.n[i]) {
				return 0, n, false
			}
		}
		for i := range 3 {
			for _, e := range g.edges() {
				if u, l := normalize(cross(h.ax[i], sub(g.v[e.b], g.v[e.a]))); l >= float32(minEdgeSine*length(sub(g.v[e.b], g.v[e.a]))) && !along(u) {
					return 0, n, false
				}
			}
		}
		return in, n, true
	}
	g := frame(o)
	d := sub(g.c, h.c)
	box := func(u vec3) bool {
		m, r := dot(d, u), g.reach(u)
		return span(u, m-r, m+r)
	}
	for i := range 3 {
		if !box(h.ax[i]) || !box(g.ax[i]) {
			return 0, n, false
		}
	}
	for i := range 3 {
		for j := range 3 {
			if u, l := normalize(cross(h.ax[i], g.ax[j])); l >= minEdgeSine && !box(u) {
				return 0, n, false
			}
		}
	}
	return in, n, true
}

// grounds casts the box against the grounds on a layer in mask, a stride
// at a time as [space.sweepGrounds] does, until one is hit.
func (c *boxCast) grounds(sp *space, mask uint32) {
	ext := sub(c.q.hi, c.q.center)
	pad := vec3{skin + pace, skin + pace, skin + pace}
	lo, hi := sub(neg(ext), pad), add(ext, pad)
	from, to, step := sp.overGrounds(c.q.center, c.dir, lo, hi, float64(c.limit()), mask)
	if !(from <= to) {
		return
	}
	stride := max(strideCells*step, float64(4*max(ext[0], ext[1], ext[2])), (to-from)/mostStrides)
	// A cell more around, for the facets beyond a seam.
	cell := float32(step)
	lo, hi = sub(lo, vec3{cell, cell, cell}), add(hi, vec3{cell, cell, cell})
	b := &sp.boxing
	for {
		base := madd(c.q.center, c.dir, float32(from))
		far := float32(min(stride, to-from))
		way := scale(c.dir, far)
		if sp.around(base, add(lo, vmin(vec3{}, way)), add(hi, vmax(vec3{}, way)), mask, -1) {
			sp.gather()
			q := c.q
			q.center = vec3{}
			if from == 0 {
				// One that starts in the ground and goes deeper stops at once.
				h := frame(&q)
				for k := range 8 {
					if m, ok := sp.under(h.corner(k)); ok && dot(c.dir, m.normal) < -1e-4 {
						c.offer(0, m.normal, add(base, m.point), sp.grounds[m.at].id)
					}
				}
			}
			b.tris, b.idx, b.solid = b.tris[:0], b.idx[:0], b.solid[:0]
			for _, f := range sp.soil.facets {
				id := sp.grounds[f.at].id
				b.tris, b.solid = append(b.tris, shape{id: id, tri: true, a: f.a, b: f.b, c: f.c}), append(b.solid, f.n)
				if f.kind == wallFacet {
					b.tris, b.solid = append(b.tris, shape{id: id, tri: true, a: f.b, b: f.d, c: f.c}), append(b.solid, f.n)
				}
			}
			for i := range b.tris {
				b.idx = append(b.idx, int32(i))
			}
			run := trail{shapes: b.tris, idx: b.idx}
			for k := range b.tris {
				c.meet(sp, &q, &b.tris[k], run, b.solid, k, float32(from), base)
			}
		}
		if c.hit && c.dist <= float32(from)+far {
			return
		}
		from += stride
		if !(from < to) {
			return
		}
	}
}
