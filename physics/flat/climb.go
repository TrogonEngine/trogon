//god3:sim

package flat

import "math"

// step tries to carry the rest of the motion over a ledge: up by at most
// StepHeight, across, and down onto a floor. It leaves in rem what it did
// not use. It reports false, and the character stays where it is, when
// that does not land on a floor or makes no headway.
func (m *mover) step(rem *vec) bool {
	if m.c.StepHeight <= 0 || rem[0] == 0 {
		return false
	}
	from := m.pos
	m.pos[1] += m.sweep(vec{0, 1}, float64(m.c.StepHeight), -1).t
	up := m.pos[1] - from[1]
	across := vec{math.Copysign(1, rem[0]), 0}
	l := math.Abs(rem[0])
	// The character stands a skin away from the ledge. Reach over it even
	// when it walks slower than a skin per step, or it never would.
	const over = 2.5 * skin
	fw := m.sweep(across, max(l, over), -1)
	m.pos = madd(m.pos, across, fw.t)
	down := m.sweep(vec{0, -1}, up+2*skin, -1)
	m.pos[1] -= down.t
	feet := from[1] + m.hull.lo[1]
	ok := down.hit && fw.t > skin && (m.pos[1] > from[1]+skin/2 || fw.t > over)
	if !ok || (m.floor(down.n) && m.contact(down.item, down.n)[1] > feet+float64(m.c.StepHeight)+skin) ||
		(!m.floor(down.n) && !m.ledge(down.item, down.n, feet)) {
		m.pos = from
		return false
	}
	*rem = scale(across, max(0, l-fw.t))
	m.snap = true
	return true
}

// ledge reports whether the character, touching item i with the steep
// normal n, rests on the edge of something it could step onto: there is a
// floor just past the edge, and it is no higher than a step above feet.
func (m *mover) ledge(i int32, n vec, feet float64) bool {
	if n[1] <= 0 || m.c.StepHeight <= 0 {
		return false
	}
	at := m.contact(i, n)
	if at[1] > feet+float64(m.c.StepHeight)+skin {
		return false
	}
	const past, above = 0.02, 0.05
	fn, ok := m.down(vec{at[0] - math.Copysign(past, n[0]), at[1] + above}, 2*above)
	return ok && m.floor(fn)
}

// contact returns the point where the character touches item i.
func (m *mover) contact(i int32, n vec) vec {
	it := &m.s.items[i]
	return contactPoint(&it.hull, it.pos, m.hull, m.pos, n)
}

// down casts a ray down from a point and returns the normal of what
// blocks the character there. A point inside something finds nothing.
func (m *mover) down(from vec, dist float64) (vec, bool) {
	dot := hull{n: 1}
	d := vec{0, -1}
	best := impact{t: math.Inf(1)}
	var w walk
	w.along(&m.s.tree, from, from, d, dist)
	for i, ok := w.next(); ok; i, ok = w.next() {
		it := &m.s.items[i]
		if i == m.self || it.Trigger || it.Layer&m.c.Mask == 0 {
			continue
		}
		m.p.between(&it.hull, it.pos, &dot, from)
		im := m.p.cast(d, dist, 0, -graze/10)
		if !im.hit || (it.OneWay && !m.lands(it, im.sep, im.n)) {
			continue
		}
		if im.inside {
			return vec{}, false
		}
		// Of two surfaces at one height, the flatter one counts.
		if im.t < best.t || (im.t == best.t && im.n[1] > best.n[1]) {
			best = im
		}
	}
	return best.n, best.hit
}

// wedge reports whether the character, touching a slope too steep to
// stand on with normal n, cannot slide down it because something else
// holds it up: a floor, or a slope that faces the other way. It returns
// the normal to stand on.
func (m *mover) wedge(n vec) (vec, bool) {
	if n[1] < 1e-3 {
		return vec{}, false
	}
	downhill := scale(vec{n[1], -n[0]}, math.Copysign(1, n[0]))
	h := m.sweep(downhill, 2*skin, -1)
	switch {
	case !h.hit:
		return vec{}, false
	case m.floor(h.n):
		return h.n, true
	case h.n[1] > 1e-3 && float64(h.n[0]*n[0]) < 0:
		return vec{0, 1}, true
	}
	return vec{}, false
}
