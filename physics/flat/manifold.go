//god3:sim

package flat

import (
	"math"
	"uuid"
)

const (
	slop  = 0.005 // penetration left alone, so that a resting contact stays one
	ahead = 0.02  // how early a slow body's contacts are found

	flush = 0.9998 // the cosine of about a degree: two sides that lie on each other
)

// touchPoint is one point of a manifold. What is above the line lasts from
// step to step.
type touchPoint struct {
	onA, onB vec     // the point in each side's frame, to find it again
	normal   float64 // the normal impulse of a substep
	tangent  float64 // the friction impulse of a substep

	p            vec // where it is, in the world
	gap          float64
	ra, rb       vec     // from each side's centre
	ca, cb       vec     // the corners it belongs to, from there and without the radius
	ofA, ofB     bool    // which of the two there are: one at least
	na, nb       float64 // the arms of the normal and of the tangent
	ta, tb       float64
	massN, massT float64
	approach     float64 // the normal speed before the solve
	largest, sum float64 // of the normal impulse over the step
	struck       bool    // this substep began with an impact
	taken        bool    // a point of the next step inherited its impulses
}

// manifold is where a body touches something: one point, or the two ends
// of a shared stretch.
type manifold struct {
	idA, idB uuid.UUID
	a, b     int32 // slots, this step's
	item     int32 // what the body touches, this step
	n        vec   // from b towards a
	pts      [2]touchPoint
	count    int
	first    float64 // about how far the body goes before it touches
	friction float64
	bounce   float64
	ra, rb   float64 // the radii of the two sides
	face     bool    // the normal is that of a side of b
	touching bool
	touched  bool // at the end of the last step
	taken    bool // the next step found the pair again
	// A character pushes with up to limit, in N·s a substep, to make the
	// body go at drive. One that stands on it yields: it does nothing else.
	drive, limit float64
	yields       bool
	shove        float64 // the impulse of that, of a substep
	shoveAt      vec     // where it acts: between the points
	shoveArm     float64
	shoveGap     float64
	shoveMass    float64
	shoveSum     float64 // over the step

	both bool       // the two points are solved at once
	inv  [3]float64 // with the inverse of what they do to each other
}

// extent is how far a hull at p reaches along n.
func (h *hull) extent(p, n vec) float64 {
	best := math.Inf(-1)
	for i := range h.n {
		best = max(best, dot(h.v[i], n))
	}
	return best + h.r + dot(p, n)
}

// facing returns the side of the hull whose normal is closest to n, and
// the cosine between the two.
func (h *hull) facing(n vec) (int, float64) {
	best, at := math.Inf(-1), 0
	if h.n == 1 {
		return 0, best
	}
	for i := range h.n {
		if d := dot(h.m[i], n); d > best {
			best, at = d, i
		}
	}
	return at, best
}

// meet sets the points in which hull a at ap touches hull b at bp along n,
// from b towards a, those more than margin apart left out. sep is the
// distance between the two along n.
func (m *manifold) meet(b *hull, bp vec, a *hull, ap vec, n vec, sep, margin float64) {
	m.n, m.count, m.face = n, 0, false
	m.ra, m.rb = a.r, b.r
	eb, cb := b.facing(n)
	ea, ca := a.facing(neg(n))
	m.face = cb > flush
	if a.n > 1 && b.n > 1 && max(ca, cb) > flush {
		// The side that the normal belongs to, b's when both are as good,
		// cuts the other's.
		ref, inc, rp, ip, e, side := b, a, bp, ap, eb, 1.0
		if ca > cb+1e-4 {
			ref, inc, rp, ip, e, side = a, b, ap, bp, ea, -1
		}
		f, _ := inc.facing(neg(ref.m[e]))
		r0, r1 := add(rp, ref.v[e]), add(rp, ref.v[(e+1)%ref.n])
		i0, i1 := add(ip, inc.v[f]), add(ip, inc.v[(f+1)%inc.n])
		t, l := normalize(sub(r1, r0))
		s0, s1 := dot(t, sub(i0, r0)), dot(t, sub(i1, r0))
		if max(s0, s1) > 0 && min(s0, s1) < l {
			whole := sub(i1, i0)
			for k, at := range [2]float64{s0, s1} {
				p := [2]vec{i0, i1}[k]
				corner, ofA := p, side > 0
				if cut := clamp(at, 0, l); cut != at {
					p = madd(i0, whole, (cut-s0)/(s1-s0))
					corner, ofA = madd(r0, t, cut), !ofA
				}
				gap := dot(ref.m[e], sub(p, r0)) - ref.r - inc.r
				if gap > margin || (m.count == 1 && s0 == s1) {
					continue
				}
				// Halfway between the two surfaces.
				m.pts[m.count] = touchPoint{p: madd(p, n, -side*(inc.r+float64(gap/2))), gap: gap, ca: corner, cb: corner, ofA: ofA, ofB: !ofA}
				m.count++
			}
		}
		if m.count > 0 {
			return
		}
	}
	// A corner or a round side of one: of a, unless only b has one. Of two
	// flat sides that are yet to come over each other, the shorter's middle.
	p, q := a.support(neg(n))
	u, w := b.support(n)
	ofA, ofB := p == q, u == w
	if !ofA && !ofB {
		ofA = length(sub(q, p)) <= length(sub(w, u))
		ofB = !ofA
	}
	cornerA, cornerB := add(ap, scale(add(p, q), 0.5)), add(bp, scale(add(u, w), 0.5))
	at, side, r := cornerA, 1.0, a.r
	if !ofA {
		at, side, r = cornerB, -1, b.r
	}
	m.pts[0] = touchPoint{p: madd(at, n, -side*(r+float64(sep/2))), gap: sep, ca: cornerA, cb: cornerB, ofA: ofA, ofB: ofB}
	m.count = 1
}

// meetAll finds what the awake bodies touch, or may touch during the step.
func (s *Space) meetAll(dt float64) {
	d := s.dyn
	d.was, d.cache = d.cache, d.was[:0]
	near := d.near
	for k, i := range d.awake {
		b := &d.bodies[i]
		it := &s.items[b.item]
		d.found = d.found[:0]
		b.pressed = false
		rests := int32(len(d.awake))
		var w walk
		pad := vec{b.margin, b.margin}
		w.over(&s.tree, add(it.pos, sub(it.hull.lo, pad)), add(it.pos, add(it.hull.hi, pad)))
		for j, ok := w.next(); ok; j, ok = w.next() {
			o := &s.items[j]
			switch {
			case o.body > 0: // the one with the lower ID has the contact
				if n := o.body - 1; n > i && !d.bodies[n].Sleeping && b.collides(&d.bodies[n]) {
					d.found = append(d.found, candidate{i, j, d.bodies[n].slot})
				}
			case !o.Trigger && !o.character && !o.moved && o.Layer&b.Mask != 0:
				d.found = append(d.found, candidate{i, j, rests})
			}
		}
		for len(near) > 0 && near[0].body <= i {
			if near[0].body == i && s.items[near[0].item].Layer&b.Mask != 0 {
				d.found = append(d.found, near[0])
			}
			near = near[1:]
		}
		s.byOther(d.found)
		first := len(d.cache)
		for _, c := range d.found {
			if !d.apart(b.item, c.item) {
				s.touch(b, it, c, dt)
			}
		}
		s.smooth(d.cache[first:])
		// What smooth emptied goes: a contact of the last step then ends.
		keep := first
		for j := first; j < len(d.cache); j++ {
			if d.cache[j].count == 0 {
				if old := d.before(b, d.cache[j].idB); old != nil {
					old.taken = false
				}
				continue
			}
			if keep != j {
				d.cache[keep] = d.cache[j]
			}
			d.cache[keep].a = int32(k)
			keep++
		}
		d.cache = d.cache[:keep]
		b.first, b.count = int32(first), int32(keep-first)
	}
}

// before returns the last step's contact of body b with other, or nil. It
// works until meetAll has done b.
func (d *dynamics) before(b *body, other uuid.UUID) *manifold {
	for j := b.first; j < b.first+b.count; j++ {
		if d.was[j].idB == other {
			return &d.was[j]
		}
	}
	return nil
}

// byOther sorts a few candidates by ID.
func (s *Space) byOther(c []candidate) {
	for i := 1; i < len(c); i++ {
		for j := i; j > 0 && s.items[c[j].item].ID.Compare(s.items[c[j-1].item].ID) < 0; j-- {
			c[j], c[j-1] = c[j-1], c[j]
		}
	}
}

// touch adds the contact of body b, item it, with a candidate, if the two
// may touch during the step.
func (s *Space) touch(b *body, it *item, c candidate, dt float64) {
	d := s.dyn
	o := &s.items[c.item]
	h, at := &o.hull, o.pos
	margin := b.margin
	var mv *obstacle
	switch rests := int32(len(d.awake)); {
	case c.slot < rests:
		margin += d.bodies[o.body-1].margin
	case c.slot > rests:
		mv = &d.movers[c.slot-rests-1]
		h, at = &mv.hull, mv.pos
		margin += mv.pad
	}
	var p poly
	p.between(h, at, &it.hull, it.pos)
	sep, n := p.separation()
	first := max(0, sep)
	if sep >= margin && (mv == nil || mv.character) {
		return
	}
	if sep > slop {
		// Not there yet. The nearest side need not be the one that a fast
		// body is going to hit, and it may well pass.
		way := d.heading(b, dt)
		if o.body > 0 {
			way = sub(way, d.heading(&d.bodies[o.body-1], dt))
		} else if mv != nil {
			way = sub(way, mv.move)
		}
		if dir, l := normalize(way); sep >= margin || l > ahead {
			im := p.cast(dir, l+slop, 0, 2*slop)
			if !im.hit {
				return
			}
			n, first = im.n, im.t
			sep = -it.hull.extent(it.pos, neg(n)) - h.extent(at, n)
			margin = max(margin, sep+slop)
		}
	}

	b.pressed = b.pressed || (o.body == 0 && sep < -b.small/4)

	old := d.before(b, o.ID) // to go on from
	if o.OneWay && !blocks(o, sep, n, old != nil) {
		return
	}
	d.cache = append(d.cache, manifold{idA: b.ID, idB: o.ID, item: c.item, a: b.slot, b: c.slot, first: first, friction: float64(b.Friction), bounce: float64(b.Restitution)})
	m := &d.cache[len(d.cache)-1]
	m.meet(h, at, &it.hull, it.pos, n, sep, margin)
	rotB := rotation{1, 0}
	switch {
	case o.body > 0:
		other := &d.bodies[o.body-1]
		rotB = other.rot
		m.friction = math.Sqrt(float64(m.friction * float64(other.Friction)))
		m.bounce = max(m.bounce, float64(other.Restitution))
	case mv != nil && mv.character:
		m.friction = 0
		m.drive = max(0, dot(mv.drive, n))
		m.limit = float64(mv.push * dt / substeps)
		// It stands on the body: then it goes where the body goes, unless
		// it did not get away.
		m.yields = mv.floor == b.ID && n[1] < -0.5 && sep > -6*slop
	case mv != nil:
		rotB = spun(math.Remainder(o.was, 2*math.Pi))
	default:
		rotB = spun(math.Remainder(o.angle, 2*math.Pi))
	}
	centre := d.slots[c.slot].at
	for k := range m.count {
		t := &m.pts[k]
		t.ra, t.rb = sub(t.p, b.com), sub(t.p, centre)
		t.ca, t.cb = sub(t.ca, b.com), sub(t.cb, centre)
		t.onA, t.onB = b.rot.back(t.ra), rotB.back(t.rb)
	}
	if old == nil {
		return
	}
	old.taken = true
	m.touched = old.touching
	if dot(old.n, n) > 0.9 {
		m.shove = old.shove
		if !m.yields {
			m.inherit(old, b.small/4)
		}
	}
}

// heading is where a body goes in a step if nothing stops it.
func (d *dynamics) heading(b *body, dt float64) vec {
	return scale(madd(b.v, d.gravity, float64(b.GravityScale)*dt), dt)
}

// blocks reports whether a one-way collider stops a body that is sep away
// from it and meets a surface with normal n.
func blocks(it *item, sep float64, n vec, before bool) bool {
	return dot(n, it.up) > 0.5 && (before || sep > -2*slop)
}

// inherit takes over the impulses of the last step's points that are still
// there: at most near away, in the frame of either side. A single point
// that stays single is the same one, as under a ball that rolls.
func (m *manifold) inherit(old *manifold, near float64) {
	for k := range m.count {
		t := &m.pts[k]
		best, at := math.Inf(1), -1
		for j := range old.count {
			o := &old.pts[j]
			if o.taken {
				continue
			}
			da, db := sub(o.onA, t.onA), sub(o.onB, t.onB)
			if e := min(dot(da, da), dot(db, db)); e < best {
				best, at = e, j
			}
		}
		if at < 0 || (best > float64(near*near) && (m.count > 1 || old.count > 1)) {
			continue
		}
		o := &old.pts[at]
		o.taken = true
		t.normal = o.normal
		if m.friction > 0 { // nothing would take it back
			t.tangent = o.tangent
		}
	}
}

// smooth takes out the contacts of a body with the inner sides of a
// surface made of several colliders. When the body meets a side of one, the
// solver keeps it above that side for the whole step. So another that rises
// above the side by next to nothing cannot be in its way, though the body's
// corner is in front of it, or its way leads there through the first.
func (s *Space) smooth(ms []manifold) {
	if len(ms) < 2 {
		return
	}
	rests := int32(len(s.dyn.awake))
	// In the order in which the body meets them: an inner side comes after
	// what covers it, and once out it covers nothing.
	last := -1
	for range ms {
		next := -1
		for i := range ms {
			if last >= 0 && (ms[i].first < ms[last].first || (ms[i].first == ms[last].first && i <= last)) {
				continue
			}
			if next < 0 || ms[i].first < ms[next].first {
				next = i
			}
		}
		if last = next; last < 0 {
			return
		}
		if o := &ms[last]; o.count > 0 && o.b >= rests && o.face {
			s.cover(ms, o)
		}
	}
}

// cover empties those of ms that lie behind the side that o touches.
func (s *Space) cover(ms []manifold, o *manifold) {
	d := s.dyn
	rests := int32(len(d.awake))
	for i := range ms {
		m := &ms[i]
		if m == o || m.count == 0 || m.b < rests || (dot(m.n, o.n) > flush && !m.corners()) ||
			d.slots[m.b].v != d.slots[o.b].v || d.slots[m.b].w != d.slots[o.b].w {
			continue
		}
		if s.height(m, o.n)-s.height(o, o.n) < 2*slop {
			m.count = 0
		}
	}
}

// corners reports whether only two corners meet.
func (m *manifold) corners() bool { return m.count == 1 && m.pts[0].ofA && m.pts[0].ofB }

// height returns how far what the body touches in m reaches along n.
func (s *Space) height(m *manifold, n vec) float64 {
	d := s.dyn
	if k := int(m.b) - len(d.awake) - 1; k >= 0 {
		return d.movers[k].hull.extent(d.movers[k].pos, n)
	}
	it := &s.items[m.item]
	return it.hull.extent(it.pos, n)
}
