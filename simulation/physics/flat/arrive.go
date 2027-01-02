//god3:sim

package flat

import (
	"math"
	"uuid"
)

// arrive puts the bodies where the solver took them. The solver only knows
// what was near a body at the start of the step; one that went farther than
// that is run along its way and stops at what it would pass through, as
// does one that is being pressed into something. It keeps its velocity: the
// next step has the impact.
func (s *Space) arrive(dt float64) {
	d := s.dyn
	d.sweeps = d.sweeps[:0]
	lost := false
	for k, i := range d.awake {
		b := &d.bodies[i]
		if b.pressed || length(d.slots[k].dp) > b.small/2 {
			d.sweeps = append(d.sweeps, i)
		}
	}
	for k, i := range d.awake {
		b, sl := &d.bodies[i], &d.slots[k]
		if !sane(length(sl.v) + math.Abs(sl.w) + length(sl.dp) + math.Abs(sl.da)) {
			// The solver was asked for too much. The body stays where it is.
			lost = true
			*sl = slot{im: sl.im, ii: sl.ii, dq: rotation{1, 0}, at: sl.at}
		}
		it := &s.items[b.item]
		it.prior, it.was, it.moved = it.pos, it.angle, true
		b.angle = math.Remainder(b.angle+sl.da, 2*math.Pi)
		b.rot = spun(b.angle)
		b.com = add(b.com, sl.dp)
		b.stopped = false
		b.v, b.w, b.force, b.torque = sl.v, sl.w, vec{}, 0
		b.place(it)
	}
	if lost {
		d.mend()
	}
	if len(d.sweeps) > 0 {
		// The tree holds the whole way of the fast ones, so that two find
		// each other.
		for _, i := range d.sweeps {
			b := &d.bodies[i]
			s.fit(b.item, length(d.slots[b.slot].dp))
		}
		for _, i := range d.sweeps {
			s.stop(&d.bodies[i])
		}
	}
	for _, i := range d.awake {
		b := &d.bodies[i]
		it := &s.items[b.item]
		if far := max(math.Abs(b.com[0]), math.Abs(b.com[1])); far > maxCoord-b.reach {
			// The world ends here.
			edge := max(0, maxCoord-b.reach)
			b.com = vec{clamp(b.com[0], -edge, edge), clamp(b.com[1], -edge, edge)}
			b.v = vec{}
			b.place(it)
		}
		b.publish()
		s.fit(b.item, 0)
	}
}

// sane reports whether x is a number, and not out of all proportion.
func sane(x float64) bool { return math.Abs(x) <= maxMass }

// mend forgets the impulses that the solver lost itself in: joints that
// pull against each other across many metres can do that.
func (d *dynamics) mend() {
	for i := range d.cache {
		m := &d.cache[i]
		sum := m.shove + m.shoveSum
		for k := range m.count {
			c := &m.pts[k]
			sum += math.Abs(c.normal) + math.Abs(c.tangent) + math.Abs(c.sum)
		}
		if sane(sum) {
			continue
		}
		m.shove, m.shoveSum = 0, 0
		for k := range m.count {
			c := &m.pts[k]
			c.normal, c.tangent, c.sum = 0, 0, 0
		}
	}
	for i := range d.joints {
		j := &d.joints[i]
		if !sane(length(j.point) + math.Abs(j.along) + math.Abs(j.motor) + j.lower + j.upper + math.Abs(j.angle)) {
			j.point, j.along, j.motor, j.lower, j.upper, j.angle = vec{}, 0, 0, 0, 0, j.tilt
			j.state = JointState{}
		}
	}
}

// stop shortens the way of fast body b to where it meets something. The
// hulls have their rotation at the end, so that what stops a body short
// leaves it outside.
func (s *Space) stop(b *body) {
	d := s.dyn
	it := &s.items[b.item]
	way := &d.slots[b.slot].dp
	from := sub(it.pos, *way)
	best, other := 1.0, int32(-1)
	first := func(i int32) {
		t := s.meets(b, it, i, from, *way)
		if t < best || (t == best && other >= 0 && t < 1 && s.items[i].ID.Compare(s.items[other].ID) < 0) {
			best, other = t, i
		}
	}
	lo, hi := add(vmin(from, it.pos), it.hull.lo), add(vmax(from, it.pos), it.hull.hi)
	var w walk
	w.over(&s.tree, lo, hi)
	for i, ok := w.next(); ok; i, ok = w.next() {
		first(i)
	}
	// What moved may have been on the way and not be there any more.
	for k := range d.movers {
		if o := &d.movers[k]; !o.character {
			first(o.item)
		}
	}
	if best == 1 {
		return
	}
	s.shorten(b, best)
	if k := s.items[other].body; k > 0 {
		if o := &d.bodies[k-1]; !o.Sleeping && !o.stopped && length(d.slots[o.slot].dp) > o.small/2 {
			s.shorten(o, best) // or it would go on through b
		}
	}
}

// shorten takes a body back to the part t of its way.
func (s *Space) shorten(b *body, t float64) {
	way := &s.dyn.slots[b.slot].dp
	b.com = madd(b.com, *way, t-1)
	*way = scale(*way, t)
	b.stopped = true
	b.place(&s.items[b.item])
}

// meets returns the part of its way that body b goes before it runs into
// item i, or 1.
func (s *Space) meets(b *body, it *item, i int32, from, way vec) float64 {
	d := s.dyn
	o := &s.items[i]
	if i == b.item || o.Trigger || d.apart(b.item, i) {
		return 1
	}
	at, margin := o.pos, 0.0
	switch {
	case o.body > 0:
		other := &d.bodies[o.body-1]
		if !b.collides(other) {
			return 1
		}
		if !other.Sleeping && !other.stopped {
			at = sub(at, d.slots[other.slot].dp)
			way = sub(way, d.slots[other.slot].dp)
		}
	case o.Layer&b.Mask == 0:
		return 1
	case o.character:
		margin = skin
	case o.moved:
		way = sub(way, sub(o.pos, o.prior))
		at = o.prior
	}
	dir, l := normalize(way)
	if l < 1e-9 {
		return 1
	}
	var p poly
	p.between(&o.hull, at, &it.hull, from)
	im := p.cast(dir, l, margin, 2*slop)
	if o.OneWay {
		if im.hit && !im.inside && im.deep <= l && blocks(o, im.sep, im.n, false) {
			return im.t / l
		}
		return 1
	}
	// To end a little deep in something is for the next step to solve.
	if im.hit && !im.inside && im.deep <= l {
		return im.t / l
	}
	// It was already in contact, or only turned into it. The solver has
	// that; but its core must not pass.
	core := hull{n: 1, r: b.small / 2}
	p.between(&o.hull, at, &core, add(from, b.rot.apply(b.center)))
	im = p.cast(dir, l, 0, 0)
	switch {
	case !im.hit:
		return 1
	case !im.inside:
		return im.t / l
	case o.body == 0 && dot(dir, im.n) < 0:
		return 0
	}
	return 1
}

// obstacles lists what moves as it wants: the kinematic colliders that
// moved since the last step, then the characters. It wakes what sleeps near
// a character that changed.
func (s *Space) obstacles(dt float64, characters []Character) {
	d := s.dyn
	d.movers = d.movers[:0]
	for _, i := range s.moved {
		it := &s.items[i]
		if it.Trigger {
			continue
		}
		o := obstacle{item: i, hull: it.hull, pos: it.prior, move: sub(it.pos, it.prior)}
		if it.was != it.angle {
			o.hull.place(&it.Shape, rotate(it.was))
		}
		d.movers = append(d.movers, o)
	}

	old := 0
	d.crowd = d.crowd[:0]
	for k, i := range s.chars {
		c, it := &characters[s.order[k]], &s.items[i]
		now := person{id: c.ID, lo: add(it.pos, it.hull.lo), hi: add(it.pos, it.hull.hi), velocity: c.Velocity, push: c.Push, layer: c.Layer, mask: c.Mask}
		d.crowd = append(d.crowd, now)
		for old < len(d.people) && d.people[old].id.Compare(c.ID) < 0 {
			s.stir(d.people[old].lo, d.people[old].hi)
			old++
		}
		if old < len(d.people) && d.people[old].id == c.ID {
			if was := d.people[old]; was != now {
				s.stir(was.lo, was.hi)
				s.stir(now.lo, now.hi)
			}
			old++
		} else {
			s.stir(now.lo, now.hi)
		}

		o := obstacle{item: i, character: true, hull: it.hull, pos: it.pos, drive: wide(c.Velocity), push: float64(c.Push)}
		// Bodies keep the skin's distance, so that a character does not find
		// one inside itself and back away from it.
		const gap = skin + slop
		o.hull.r += gap
		o.hull.lo, o.hull.hi = sub(o.hull.lo, vec{gap, gap}), add(o.hull.hi, vec{gap, gap})
		o.move, o.floor = s.carried(c, it, dt)
		o.pad = min(float64(length(add(o.drive, scale(o.move, 1/dt)))*dt), c.Shape.inradius())
		d.movers = append(d.movers, o)
	}
	for ; old < len(d.people); old++ {
		s.stir(d.people[old].lo, d.people[old].hi)
	}
	d.people, d.crowd = d.crowd, d.people
}

// carried returns how far the floor and the kinematic colliders are about
// to take a character, and the body it stands on.
func (s *Space) carried(c *Character, it *item, dt float64) (move vec, floor uuid.UUID) {
	if i, ok := s.byID[c.Floor]; ok && !c.TopDown {
		f := &s.items[i]
		foot := vec{it.pos[0] + float64((it.hull.lo[0]+it.hull.hi[0])/2), it.pos[1] + it.hull.lo[1]}
		switch {
		case f.body > 0:
			b := &s.dyn.bodies[f.body-1]
			floor = b.ID
			move = scale(add(b.v, spin(b.w, sub(foot, b.com))), dt)
		case f.moved && !f.Trigger:
			arm := sub(foot, f.prior)
			move = add(sub(f.pos, f.prior), sub(rotate(turn(f.was, f.angle)).apply(arm), arm))
		}
	}
	for _, i := range s.moved {
		o := &s.items[i]
		if o.Trigger || o.OneWay || o.Layer&c.Mask == 0 || o.angle != o.was {
			continue
		}
		dir, l := normalize(sub(move, sub(o.pos, o.prior)))
		if l < 1e-9 {
			continue
		}
		var p poly
		p.between(&o.hull, o.prior, &it.hull, it.pos)
		if im := p.cast(dir, l, skin, slop/2); im.hit && im.sep >= 0 {
			move = madd(move, im.n, -float64(dot(dir, im.n)*(l-im.t)))
		}
	}
	return move, floor
}
