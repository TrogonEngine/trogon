//god3:sim

package flat

import "math"

// The solver is the 3D one's in the plane: sequential impulses over small
// substeps ("soft step"). Each substep adds gravity and forces, applies the
// impulses of the last one (warm starting), solves joints and contacts with
// a soft push that takes out what they are off by, moves the bodies, and
// solves again without the push, so that it leaves no speed behind. All go
// in the order of IDs.

const (
	substeps = 4

	maxPush     = 3  // m/s, how fast penetration is taken out
	bounceSpeed = 1  // m/s, impacts below it do not bounce
	contactRate = 30 // Hz, the stiffness of the soft push
	contactDamp = 10 // and its damping ratio
	jointRate   = 60 // Hz, of joints
	jointDamp   = 5
	maxHaul     = 4 // m/s and rad/s, how fast a joint takes out what it is off by
)

// slot is a body during a step, or something with infinite mass that moves
// at v and w.
type slot struct {
	v, dp  vec
	w, da  float64
	im, ii float64
	dq     rotation // the rotation by da
	at     vec      // the centre, at the start of the step
}

// push applies an impulse j at r from the centre.
func (s *slot) push(j, r vec) {
	s.v = madd(s.v, j, s.im)
	s.w += float64(cross(r, j) * s.ii)
}

// speed returns the velocity of the point at r from the centre.
func (s *slot) speed(r vec) vec { return add(s.v, spin(s.w, r)) }

// soft is a spring and damper as the solver uses it.
type soft struct{ rate, mass, impulse float64 }

func softness(hertz, damp, h float64) soft {
	omega := 2 * math.Pi * hertz
	a1 := float64(2*damp) + float64(h*omega)
	a2 := float64(h * omega * a1)
	a3 := 1 / (1 + a2)
	return soft{rate: omega / a1, mass: a2 * a3, impulse: a3}
}

func inverse(k float64) float64 {
	if k > 0 {
		return 1 / k
	}
	return 0
}

// prepare fills in the solver's part of a manifold. ratio is that of this
// step's duration to the last one's.
func (m *manifold) prepare(a, b *slot, ratio float64) {
	for i := range m.count {
		c := &m.pts[i]
		m.arms(c, a, b, c.ra, c.rb)
		c.approach = dot(sub(a.speed(c.ra), b.speed(c.rb)), m.n)
		c.normal, c.tangent = c.normal*ratio, c.tangent*ratio
	}
	if m.limit > 0 && m.drive > 0 {
		m.shove = min(m.shove*ratio, m.limit)
		m.shoveAt, m.shoveGap = m.pts[0].p, m.pts[0].gap
		if m.count == 2 { // in the middle when the sides lie flat on each other
			k := clamp(0.5+(m.pts[0].gap-m.pts[1].gap)/(4*slop), 0, 1)
			m.shoveAt = madd(m.shoveAt, sub(m.pts[1].p, m.pts[0].p), k)
			m.shoveGap += float64(k * (m.pts[1].gap - m.pts[0].gap))
		}
		m.shoveArm = cross(sub(m.shoveAt, a.at), m.n)
		m.shoveMass = inverse(a.im + float64(m.shoveArm*m.shoveArm*a.ii))
	} else {
		m.shove, m.limit = 0, 0
	}
	m.pair(a, b)
}

// arms sets where a point's impulses act, from each side's centre.
func (m *manifold) arms(c *touchPoint, a, b *slot, ra, rb vec) {
	n, t := m.n, vec{-m.n[1], m.n[0]}
	c.na, c.nb, c.ta, c.tb = cross(ra, n), cross(rb, n), cross(ra, t), cross(rb, t)
	im := a.im + b.im
	c.massN = inverse(im + float64(c.na*c.na*a.ii) + float64(c.nb*c.nb*b.ii))
	c.massT = inverse(im + float64(c.ta*c.ta*a.ii) + float64(c.tb*c.tb*b.ii))
}

// pair readies two points to be solved at once, when they are far enough
// apart for that.
func (m *manifold) pair(a, b *slot) {
	m.both = false
	if m.count < 2 || m.yields || m.limit > 0 {
		return
	}
	p, q := &m.pts[0], &m.pts[1]
	k11, k22 := 1/p.massN, 1/q.massN
	k12 := a.im + b.im + float64(p.na*q.na*a.ii) + float64(p.nb*q.nb*b.ii)
	det := float64(k11*k22) - float64(k12*k12)
	if m.both = det > float64(1e-3*k11*k22); m.both {
		m.inv = [3]float64{k22 / det, -k12 / det, k11 / det}
	}
}

// brace readies the points that are about to stop an impact. The solver
// takes a contact's points where the step began; by now the two sides may
// have come far, and a hard blow must hit both in one place, or it would
// turn them out of nothing.
func (m *manifold) brace(a, b *slot) {
	struck := false
	for i := range m.count {
		c := &m.pts[i]
		if c.struck = m.speed(a, b, c) < -bounceSpeed; c.struck {
			struck = true
			m.meetHere(c, a, b)
		}
	}
	if struck {
		m.pair(a, b)
	}
}

// meetHere moves a point's arms to where its two sides are now. The point
// goes with the corner it belongs to, and along a flat side. The radius
// does not turn with the body: a ball is hit under its centre.
func (m *manifold) meetHere(c *touchPoint, a, b *slot) {
	ra, rb := madd(a.dq.apply(c.ca), m.n, -m.ra), madd(b.dq.apply(c.cb), m.n, m.rb)
	between := add(sub(c.rb, c.ra), sub(a.dp, b.dp)) // from B's centre to A's
	switch {
	case !c.ofB:
		rb = add(ra, between)
	case !c.ofA:
		ra = sub(rb, between)
	}
	m.arms(c, a, b, ra, rb)
}

// speed returns how fast the two sides part at a point.
func (m *manifold) speed(a, b *slot, c *touchPoint) float64 {
	return dot(sub(a.v, b.v), m.n) + float64(c.na*a.w) - float64(c.nb*b.w)
}

func (m *manifold) warmStart(a, b *slot) {
	t := vec{-m.n[1], m.n[0]}
	for i := range m.count {
		c := &m.pts[i]
		m.push(a, b, c, c.normal)
		a.v, a.w = madd(a.v, t, float64(c.tangent*a.im)), a.w+float64(c.tangent*c.ta*a.ii)
		b.v, b.w = madd(b.v, t, -float64(c.tangent*b.im)), b.w-float64(c.tangent*c.tb*b.ii)
	}
	if m.shove > 0 {
		a.v, a.w = madd(a.v, m.n, float64(m.shove*a.im)), a.w+float64(m.shove*m.shoveArm*a.ii)
	}
}

// push applies a normal impulse at a point.
func (m *manifold) push(a, b *slot, c *touchPoint, j float64) {
	a.v, a.w = madd(a.v, m.n, float64(j*a.im)), a.w+float64(j*c.na*a.ii)
	b.v, b.w = madd(b.v, m.n, -float64(j*b.im)), b.w-float64(j*c.nb*b.ii)
}

// solve is one pass over the manifold: normal impulses, then friction
// within its cone. With push it also takes out penetration.
func (m *manifold) solve(a, b *slot, s soft, h float64, push bool) {
	n, t := m.n, vec{-m.n[1], m.n[0]}
	va, wa, vb, wb := a.v, a.w, b.v, b.w
	shift := dot(sub(a.dp, b.dp), n)
	// A point takes mass*(speed+bias)/k + keep*normal off its impulse, for k
	// the inverse of its massN.
	var gap, bias, mass, keep [2]float64
	for i := range m.count {
		c := &m.pts[i]
		g := c.gap + shift + dot(sub(a.dq.apply(c.ra), c.ra), n)
		if b.da != 0 {
			g -= dot(sub(b.dq.apply(c.rb), c.rb), n)
		}
		gap[i], mass[i] = g, 1
		if g > 0 {
			bias[i] = g / h // not yet touching: may close the gap, no more
		} else if push {
			bias[i] = max(float64(s.rate*min(0, g+slop)), -maxPush)
			if !c.struck { // a blow is not soft
				mass[i], keep[i] = s.mass, s.impulse
			}
		}
	}
	solved := false
	if m.both { // if both points press, that is the exact answer
		p, q := &m.pts[0], &m.pts[1]
		v := dot(sub(va, vb), n)
		x := mass[0] * (v + float64(p.na*wa) - float64(p.nb*wb) + bias[0])
		y := mass[1] * (v + float64(q.na*wa) - float64(q.nb*wb) + bias[1])
		j := -float64(m.inv[0]*x) - float64(m.inv[1]*y) - float64(keep[0]*p.normal)
		k := -float64(m.inv[1]*x) - float64(m.inv[2]*y) - float64(keep[1]*q.normal)
		if solved = p.normal+j >= 0 && q.normal+k >= 0; solved {
			p.normal, q.normal = p.normal+j, q.normal+k
			p.largest, q.largest = max(p.largest, p.normal), max(q.largest, q.normal)
			va, wa = madd(va, n, float64((j+k)*a.im)), wa+float64((float64(j*p.na)+float64(k*q.na))*a.ii)
			vb, wb = madd(vb, n, -float64((j+k)*b.im)), wb-float64((float64(j*p.nb)+float64(k*q.nb))*b.ii)
		}
	}
	for i := 0; i < m.count && !solved && !m.yields; i++ {
		c := &m.pts[i]
		speed := dot(sub(va, vb), n) + float64(c.na*wa) - float64(c.nb*wb)
		total := max(0, c.normal-float64(c.massN*mass[i]*(speed+bias[i]))-float64(keep[i]*c.normal))
		j := total - c.normal
		c.normal = total
		c.largest = max(c.largest, total)
		va, wa = madd(va, n, float64(j*a.im)), wa+float64(j*c.na*a.ii)
		vb, wb = madd(vb, n, -float64(j*b.im)), wb-float64(j*c.nb*b.ii)
	}
	if m.limit > 0 { // of a character, which has no speed to change
		speed := dot(sub(va, vb), n) + float64(m.shoveArm*wa)
		g := m.shoveGap + shift + dot(sub(a.dq.apply(sub(m.shoveAt, a.at)), sub(m.shoveAt, a.at)), n)
		total := clamp(m.shove-float64(m.shoveMass*(speed-m.drive+max(0, g)/h)), 0, m.limit)
		j := total - m.shove
		m.shove = total
		va, wa = madd(va, n, float64(j*a.im)), wa+float64(j*m.shoveArm*a.ii)
	}
	if m.friction > 0 {
		for i := range m.count {
			c := &m.pts[i]
			speed := dot(sub(va, vb), t) + float64(c.ta*wa) - float64(c.tb*wb)
			most := float64(m.friction * c.normal)
			total := clamp(c.tangent-float64(c.massT*speed), -most, most)
			j := total - c.tangent
			c.tangent = total
			va, wa = madd(va, t, float64(j*a.im)), wa+float64(j*c.ta*a.ii)
			vb, wb = madd(vb, t, -float64(j*b.im)), wb-float64(j*c.tb*b.ii)
		}
	}
	a.v, a.w, b.v, b.w = va, wa, vb, wb
}

// rebound gives back the bounce of the impacts of this step.
func (m *manifold) rebound(a, b *slot) {
	for i := range m.count {
		c := &m.pts[i]
		if c.approach > -bounceSpeed || c.largest == 0 {
			continue
		}
		total := max(0, c.normal-float64(c.massN*(m.speed(a, b, c)+float64(m.bounce*c.approach))))
		m.push(a, b, c, total-c.normal)
		c.sum += total - c.normal
		c.normal = total
	}
}

// solve runs the substeps over the awake bodies, their joints and their
// contacts.
func (s *Space) solve(dt float64) {
	d := s.dyn
	h := dt / substeps
	rate := min(contactRate, 0.25/h)
	moving, still := softness(rate, contactDamp, h), softness(2*rate, contactDamp, h)
	ratio := 1.0
	if d.h > 0 {
		ratio = h / d.h
	}
	d.h = h
	for i := range d.cache {
		m := &d.cache[i]
		m.prepare(&d.slots[m.a], &d.slots[m.b], ratio)
	}
	joints := s.prepareJoints(h, ratio)
	rests := int32(len(d.awake))
	bouncy := false
	pass := func(push bool) {
		if joints {
			d.solveJoints(push)
		}
		for i := range d.cache {
			m := &d.cache[i]
			k := moving
			if m.b >= rests {
				k = still
			}
			m.solve(&d.slots[m.a], &d.slots[m.b], k, h, push)
		}
	}
	for range substeps {
		for i := range d.cache {
			m := &d.cache[i]
			m.brace(&d.slots[m.a], &d.slots[m.b])
		}
		for k, i := range d.awake {
			b := &d.bodies[i]
			sl := &d.slots[k]
			sl.v = madd(madd(sl.v, d.gravity, float64(float64(b.GravityScale)*h)), b.force, float64(b.im*h))
			sl.v = scale(sl.v, 1/(1+float64(float64(b.LinearDamping)*h)))
			sl.w = (sl.w + float64(b.torque*b.ii*h)) / (1 + float64(float64(b.AngularDamping)*h))
		}
		if joints {
			d.warmJoints()
		}
		for i := range d.cache {
			m := &d.cache[i]
			m.warmStart(&d.slots[m.a], &d.slots[m.b])
		}
		pass(true)
		for k := range d.slots {
			sl := &d.slots[k]
			if k < int(rests) {
				if l := length(sl.v); l > maxSpeed {
					sl.v = scale(sl.v, maxSpeed/l)
				}
				sl.w = clamp(sl.w, -maxTurn/dt, maxTurn/dt)
			}
			sl.dp = madd(sl.dp, sl.v, h)
			if sl.w != 0 {
				sl.da += float64(sl.w * h)
				sl.dq = spun(math.Remainder(sl.da, 2*math.Pi))
			}
		}
		for i := range d.cache {
			m := &d.cache[i]
			m.shoveGap -= float64(m.drive * h) // the character walks on
		}
		pass(false)
		for i := range d.cache {
			m := &d.cache[i]
			for k := range m.count {
				c := &m.pts[k]
				c.sum += c.normal
				if c.struck {
					c.normal, c.tangent = 0, 0
				}
			}
			m.shoveSum += m.shove
			bouncy = bouncy || m.bounce > 0
		}
		if joints {
			d.sumJoints()
		}
	}
	for k := range substeps { // a flat landing has several points to agree
		if !bouncy {
			break
		}
		for i := range d.cache {
			m := &d.cache[i]
			if m.bounce == 0 {
				continue
			}
			a, b := &d.slots[m.a], &d.slots[m.b]
			for j := 0; k == 0 && j < m.count; j++ {
				m.meetHere(&m.pts[j], a, b)
			}
			m.rebound(a, b)
		}
	}
	for i := range d.cache {
		m := &d.cache[i]
		m.touching = m.shoveSum > 0
		for k := range m.count {
			m.touching = m.touching || m.pts[k].sum > 0 || m.pts[k].gap <= 0
		}
	}
}
