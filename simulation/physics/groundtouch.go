//god3:sim

package physics

import (
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// mark is where a shape touches a ground, the point given from soil.base.
type mark struct {
	contact
	at int32 // the ground
}

// pace is added around a query's box so that rounding loses nothing.
const pace = 4 * rim

func (s *soil) mark(dist float32, n, y vec3, at int32) {
	s.marks = append(s.marks, mark{contact: contact{dist: dist, normal: n, point: y}, at: at})
}

// slack is how far beside a facet a sphere of radius r may touch its plane.
func slack(r float32) float32 { return rim + float32(2*flatness*r) }

// round fills in s.marks: every place where the rounded segment p-q of
// radius r touches what was gathered, or comes within reach of it.
func (sp *space) round(p, q vec3, r, reach float32) {
	s := &sp.soil
	s.marks = s.marks[:0]
	ends := [2]vec3{p, q}
	core := ends[:1]
	if p != q {
		core = ends[:]
	}
	far := r + reach
	var sunk [2]bool
	for k, e := range core {
		var m mark
		if m, sunk[k] = sp.under(e); sunk[k] {
			m.dist -= r
			s.marks = append(s.marks, m)
			continue
		}
		for i := range s.facets {
			f := &s.facets[i]
			// A little behind the plane is rounding: what is under the surface
			// was found above.
			if d := dot(sub(e, f.a), f.n); d >= -1e-4 && d <= far {
				if y := madd(e, f.n, -d); f.holds(y, slack(r)) {
					s.mark(d-r, f.n, y, f.at)
				}
			}
		}
	}
	along := sub(q, p)
	span := dot(along, along)
	for i := range s.creases {
		c := &s.creases[i]
		edge := sub(c.b, c.a)
		ll := dot(edge, edge)
		for k, e := range core {
			if sunk[k] {
				continue
			}
			t := dot(sub(e, c.a), edge) / ll
			if !(t > 0 && t < 1) {
				continue
			}
			y := madd(c.a, edge, t)
			n, d := normalize(sub(e, y))
			if d == 0 || d > far || !c.allows(n) {
				continue
			}
			if k == 0 && dot(n, along) < 0 && beyond(n, along, span) || k == 1 && dot(n, along) > 0 && beyond(n, along, span) {
				continue // the segment's inside is nearer
			}
			s.mark(d-r, n, y, c.at)
		}
		if span == 0 {
			continue
		}
		// The segment across the edge. It may have come through it.
		if n, d, u, v, ok := c.across(p, along, edge, 1e-3); ok && d <= far && (d >= 0 || sp.passed(c, p, along, u)) {
			s.mark(d-r, n, madd(c.a, edge, v), c.at)
		}
	}
	for i := range s.peaks {
		k := &s.peaks[i]
		x := p
		if span > 0 {
			x = madd(p, along, clamp(dot(sub(k.p, p), along)/span, 0, 1))
		}
		if n, d := normalize(sub(x, k.p)); d > 0 && d <= far && k.allows(n) {
			s.mark(d-r, n, k.p, k.at)
		}
	}
	if span > 0 && !sunk[0] && !sunk[1] {
		s.pierced(p, along, r)
	}
}

// pierced adds the way out for a segment with both ends outside that goes
// through the ground, such as under a peak, if no edge gave one: off the
// face where that is the shorter.
func (s *soil) pierced(p, along vec3, r float32) {
	for i := range s.marks {
		if s.marks[i].dist < -r {
			return
		}
	}
	var out mark
	for i := range s.facets {
		f := &s.facets[i]
		d := dot(sub(p, f.a), f.n)
		e := d + dot(along, f.n)
		if d*e >= 0 || !f.holds(madd(p, along, d/(d-e)), rim) {
			continue
		}
		if deep := min(d, e) - r; out.dist == 0 || deep > out.dist {
			out = mark{contact: contact{dist: deep, normal: f.n, point: madd(p, along, d/(d-e))}, at: f.at}
		}
	}
	if out.dist < 0 {
		s.marks = append(s.marks, out)
	}
}

// passed reports whether the line from p along the given way went through
// the crease c, to which it is nearest at u: it then is in the ground there,
// and not behind the hill. Under a crest of less than a right angle that
// place can be in the air beside it, and what counts is the piece of the
// line between the two faces.
func (sp *space) passed(c *crease, p, along vec3, u float32) bool {
	edge := sub(c.b, c.a)
	from, to := float32(0), float32(1)
	for _, f := range [2][2]vec3{{c.u, c.v}, {c.v, c.u}} {
		n := cross(edge, f[0])
		if dot(n, f[1]) > 0 {
			n = neg(n)
		}
		d, v := dot(sub(p, c.a), n), dot(along, n)
		switch {
		case v > 0:
			to = min(to, -d/v)
		case v < 0:
			from = max(from, -d/v)
		case d > 0:
			return false
		}
	}
	if from > to {
		return false
	}
	if u < from || u > to {
		u = float32((from + to) * 0.5)
	}
	_, ok := sp.under(madd(p, along, u))
	return ok
}

// beyond reports whether n leans along the segment by more than a little.
func beyond(n, along vec3, span float32) bool {
	d := dot(n, along)
	return float32(d*d) > float32(4e-4*span)
}

// across returns how a line p + along*u passes the crease: the normal n
// across both that the crease allows, how far in front of the crease the
// line is along it, and where they are nearest, u on the line and v on the
// edge. It is not ok if that is not on both, or if they are as good as
// parallel: the sine of their angle less than least.
func (c *crease) across(p, along, edge vec3, least float32) (n vec3, d, u, v float32, ok bool) {
	x := cross(along, edge)
	n, l := normalize(x)
	if l == 0 || float32(l*l) < float32(least*least*dot(along, along))*dot(edge, edge) {
		return n, 0, 0, 0, false
	}
	if !c.allows(n) {
		n, l = neg(n), -l
		if !c.allows(n) {
			return n, 0, 0, 0, false
		}
	}
	w := sub(p, c.a)
	u, v = -dot(cross(w, edge), n)/l, -dot(cross(w, along), n)/l
	return n, dot(w, n), u, v, u >= 0 && u <= 1 && v >= 0 && v <= 1
}

// nearest returns the mark with the least distance.
func (s *soil) nearest() (mark, bool) {
	if len(s.marks) == 0 {
		return mark{}, false
	}
	m := &s.marks[0]
	for i := range s.marks {
		if s.marks[i].dist < m.dist {
			m = &s.marks[i]
		}
	}
	return *m, true
}

// column returns the lower end for both if the segment p-q is upright: what
// is solid all the way down is never nearer to the rest of it.
func column(p, q vec3) (vec3, vec3) {
	if p[0] != q[0] || p[2] != q[2] {
		return p, q
	}
	if q[1] < p[1] {
		p = q
	}
	return p, p
}

// groundDistance is [shape.distance] for the grounds on a layer in mask. It
// is not ok if they are more than reach away.
func (sp *space) groundDistance(p, q vec3, r, reach float32, mask uint32) (contact, uuid.UUID, bool) {
	p, q = column(p, q)
	pad := r + reach + pace
	to := sub(q, p)
	if !sp.around(p, sub(vmin(vec3{}, to), vec3{pad, pad, pad}), add(vmax(vec3{}, to), vec3{pad, pad, pad}), mask, -1) {
		return contact{}, uuid.UUID{}, false
	}
	sp.gather()
	sp.round(vec3{}, to, r, reach)
	m, ok := sp.soil.nearest()
	if !ok {
		return contact{}, uuid.UUID{}, false
	}
	m.point = add(m.point, p)
	return m.contact, sp.grounds[m.at].id, true
}

// overlapGrounds appends the grounds that overlap q, each on its own.
func (sp *space) overlapGrounds(q *shape, mask uint32, dst []uuid.UUID) []uuid.UUID {
	for i := range sp.grounds {
		if sp.inGround(q, mask, i) {
			dst = append(dst, sp.grounds[i].id)
		}
	}
	return dst
}

func (sp *space) inGround(q *shape, mask uint32, i int) bool {
	s := &sp.soil
	if !q.box {
		a, b := column(q.a, q.b)
		pad := vec3{q.radius + pace, q.radius + pace, q.radius + pace}
		to := sub(b, a)
		if !sp.around(a, sub(vmin(vec3{}, to), pad), add(vmax(vec3{}, to), pad), mask, i) {
			return false
		}
		if _, ok := sp.under(vec3{}); ok {
			return true
		}
		sp.gather()
		sp.round(vec3{}, to, q.radius, 0)
		m, ok := s.nearest()
		return ok && m.dist < 0
	}
	if !sp.around(q.center, sub(sub(q.lo, q.center), vec3{pace, pace, pace}), add(sub(q.hi, q.center), vec3{pace, pace, pace}), mask, i) {
		return false
	}
	here := shape{box: true, rot: q.rot, half: q.half}
	h := frame(&here)
	for k := range 8 {
		if _, ok := sp.under(h.corner(k)); ok {
			return true
		}
	}
	sp.gather()
	for k := range s.facets {
		f := &s.facets[k]
		if triangleInBox(&here, &shape{a: f.a, b: f.b, c: f.c}) || (f.kind == wallFacet && triangleInBox(&here, &shape{a: f.b, b: f.d, c: f.c})) {
			return true
		}
	}
	return false
}

// corner returns the k-th of the box's corners: bit i is the side of axis i.
func (h *hull) corner(k int) vec3 {
	x := h.c
	for i := range 3 {
		if k>>i&1 == 1 {
			x = madd(x, h.ax[i], h.h[i])
		} else {
			x = madd(x, h.ax[i], -h.h[i])
		}
	}
	return x
}

// rayGroundsAll appends the hit of each ground on the ray.
func (sp *space) rayGroundsAll(o, d vec3, maxDist float32, mask uint32, dst []physics.Hit) []physics.Hit {
	w := wayOf(o, d, maxDist, 0)
	for i := range sp.grounds {
		g := &sp.grounds[i]
		if g.Layer&mask == 0 || !w.crosses(g) {
			continue
		}
		if t, n, ok := g.rayCast(o, d, maxDist); ok {
			dst = append(dst, physics.Hit{Entity: g.id, Point: madd(o, d, t), Normal: n, Distance: t})
		}
	}
	return dst
}
