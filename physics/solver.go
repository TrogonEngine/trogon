//god3:sim

package physics

import (
	"math"
	"uuid"
)

// The contact solver: sequential impulses over small substeps ("soft
// step"). Each substep adds gravity, applies the impulses of the last one
// (warm starting), solves the contacts with a soft push that takes out
// penetration, moves the bodies, and solves again without the push, so
// that the push leaves no speed behind. Contacts are solved in stable-ID
// order, after the joints (pin.go).

const (
	substeps = 4

	slop        = 0.005 // penetration left alone, so that a resting contact stays one
	ahead       = 0.02  // how early a slow body's contacts are found
	maxPush     = 3     // m/s, how fast penetration is taken out
	bounceSpeed = 1     // m/s, impacts below it do not bounce
	contactRate = 30    // Hz, the stiffness of the soft push
	contactDamp = 10    // and its damping ratio
)

// contactPoint is one point of a manifold. What is above the line lasts
// from tick to tick.
type contactPoint struct {
	onA, onB vec3    // the point in each side's frame, to find it again
	normal   float32 // the normal impulse of a substep
	friction vec3    // the friction impulse of a substep, world space

	p            vec3 // where it is, world space
	ra, rb       vec3 // from each side's centre
	gap          float32
	currentGap   float32 // separation at the last integrated pose
	approach     float32 // the normal speed before the solve
	along        [3]row  // the normal and the two tangents
	f1, f2       float32 // the friction impulse, along the tangents
	largest, sum float32 // of the normal impulse over the tick
	taken        bool    // a point of the next tick inherited its impulses
}

// manifold is the contact of a body with an entity in one direction. The
// cache keeps them from tick to tick, grouped by body.
type manifold struct {
	a, b     uuid.UUID
	ia, ib   int32 // solver slots, this tick's
	n        vec3  // from b towards a
	t1, t2   vec3
	friction float32
	bounce   float32
	pts      [maxPoints]contactPoint
	count    int32
	paired   bool // b is a rigid body
	touching bool
}

// slot is one side of a contact for the solver: a body, or something with
// infinite mass that moves at v and w.
type slot struct {
	v, w, dp vec3
	dq       quat
	im       float32
	inv      [3]vec3 // world inverse inertia

	gravity         vec3    // velocity increment per substep
	linear, angular float32 // damping multipliers
}

func (s *slot) turned(a vec3) vec3 {
	return vec3{dot(s.inv[0], a), dot(s.inv[1], a), dot(s.inv[2], a)}
}

// row is what an impulse along one direction at one point does: its arms,
// what they turn, and the mass the pair shows to it.
type row struct {
	xa, xb vec3 // the arms: the offsets crossed with the direction
	ia, ib vec3 // through the inverse inertias
	mass   float32
}

func newRow(a, b *slot, ra, rb, u vec3) row {
	var r row
	r.set(a, b, &ra, &rb, &u)
	return r
}

// Fill each contact row in place. The order of the mass terms and the
// float32 rounding points match cross, turned and dot.
func (r *row) set(a, b *slot, ra, rb, u *vec3) {
	ka := a.arm(ra, u, &r.xa, &r.ia)
	kb := b.arm(rb, u, &r.xb, &r.ib)
	r.mass = 0
	if k := a.im + b.im + ka + kb; k > 0 {
		r.mass = 1 / k
	}
}

func (s *slot) arm(offset, u, arm, turn *vec3) float32 {
	x := float32(offset[1]*u[2]) - float32(offset[2]*u[1])
	y := float32(offset[2]*u[0]) - float32(offset[0]*u[2])
	z := float32(offset[0]*u[1]) - float32(offset[1]*u[0])
	*arm = vec3{x, y, z}
	ix := float32(s.inv[0][0]*x) + float32(s.inv[0][1]*y) + float32(s.inv[0][2]*z)
	iy := float32(s.inv[1][0]*x) + float32(s.inv[1][1]*y) + float32(s.inv[1][2]*z)
	iz := float32(s.inv[2][0]*x) + float32(s.inv[2][1]*y) + float32(s.inv[2][2]*z)
	*turn = vec3{ix, iy, iz}
	return float32(x*ix) + float32(y*iy) + float32(z*iz)
}

// duo is the velocities of a pair while its contacts are solved.
type duo struct {
	va, wa, vb, wb vec3
	ima, imb       float32
}

func load(a, b *slot) duo { return duo{a.v, a.w, b.v, b.w, a.im, b.im} }

func (d *duo) store(a, b *slot) {
	a.v, a.w = d.va, d.wa
	if b.im > 0 {
		b.v, b.w = d.vb, d.wb
	}
}

// speed and push are written out: they are most of a step, and the compiler
// keeps the vectors of the helpers in memory.

// speed is the relative speed at a point along u.
func (d *duo) speed(r *row, u *vec3) float32 {
	return float32(u[0]*(d.va[0]-d.vb[0])) + float32(u[1]*(d.va[1]-d.vb[1])) + float32(u[2]*(d.va[2]-d.vb[2])) +
		float32(r.xa[0]*d.wa[0]) + float32(r.xa[1]*d.wa[1]) + float32(r.xa[2]*d.wa[2]) -
		float32(r.xb[0]*d.wb[0]) - float32(r.xb[1]*d.wb[1]) - float32(r.xb[2]*d.wb[2])
}

// push applies an impulse j along u.
func (d *duo) push(r *row, u *vec3, j float32) {
	k := float32(j * d.ima)
	d.va[0] += float32(u[0] * k)
	d.va[1] += float32(u[1] * k)
	d.va[2] += float32(u[2] * k)
	d.wa[0] += float32(r.ia[0] * j)
	d.wa[1] += float32(r.ia[1] * j)
	d.wa[2] += float32(r.ia[2] * j)
	if d.imb == 0 {
		return
	}
	k = float32(j * d.imb)
	d.vb[0] -= float32(u[0] * k)
	d.vb[1] -= float32(u[1] * k)
	d.vb[2] -= float32(u[2] * k)
	d.wb[0] -= float32(r.ib[0] * j)
	d.wb[1] -= float32(r.ib[1] * j)
	d.wb[2] -= float32(r.ib[2] * j)
}

// soft is a spring and damper as the solver uses it.
type soft struct{ rate, mass, impulse float32 }

// softness is a spring of a frequency and a damping ratio, for steps of h.
func softness(hertz, damp, h float32) soft {
	omega := float32(2 * math.Pi * hertz)
	a1 := float32(2*damp) + float32(h*omega)
	a2 := float32(h * omega * a1)
	a3 := 1 / (1 + a2)
	return soft{rate: omega / a1, mass: a2 * a3, impulse: a3}
}

// prepare fills in the solver's part of a manifold.
func (m *manifold) prepare(a, b *slot) {
	// Any two tangents will do, if the same normal always gives the same.
	if abs(m.n[0]) < 0.6 {
		m.t1, _ = normalize(cross(m.n, vec3{1, 0, 0}))
	} else {
		m.t1, _ = normalize(cross(m.n, vec3{0, 1, 0}))
	}
	m.t2 = cross(m.n, m.t1)
	d := load(a, b)
	for i := range m.count {
		c := &m.pts[i]
		c.along[0].set(a, b, &c.ra, &c.rb, &m.n)
		c.along[1].set(a, b, &c.ra, &c.rb, &m.t1)
		c.along[2].set(a, b, &c.ra, &c.rb, &m.t2)
		if m.bounce != 0 {
			c.approach = d.speed(&c.along[0], &m.n)
		}
		c.currentGap = c.gap // every slot starts with zero motion
		c.largest, c.sum = 0, 0
		c.f1, c.f2 = dot(c.friction, m.t1), dot(c.friction, m.t2) // last tick's, on this tick's plane
	}
}

func (m *manifold) warmStart(a, b *slot) {
	d := load(a, b)
	for i := range m.count {
		c := &m.pts[i]
		d.push(&c.along[0], &m.n, c.normal)
		d.push(&c.along[1], &m.t1, c.f1)
		d.push(&c.along[2], &m.t2, c.f2)
	}
	d.store(a, b)
}

// solve is one pass over the manifold: normal impulses, then friction
// within its cone. With push it also takes out penetration.
func (m *manifold) solve(a, b *slot, s soft, h float32, push bool) {
	d := load(a, b)
	// Only the pass after integration sees a new pose. Gravity, warm
	// starting and joint impulses change velocities alone, so the next
	// push pass can reuse the exact separation from this pass.
	var shift float32
	if !push {
		shift = dot(sub(a.dp, b.dp), m.n)
	}
	for i := range m.count {
		c := &m.pts[i]
		gap := c.currentGap
		if !push {
			gap = c.gap + shift + swingAlong(&a.dq, &c.ra, &m.n)
			if b.dq.W != 1 {
				gap -= swingAlong(&b.dq, &c.rb, &m.n)
			}
			c.currentGap = gap
		}
		bias, mass, keep := float32(0), float32(1), float32(0)
		if gap > 0 {
			bias = gap / h // not yet touching: may close the gap, no more
		} else if push {
			bias = max(float32(s.rate*min(0, gap+slop)), -maxPush)
			mass, keep = s.mass, s.impulse
		}
		r := &c.along[0]
		total := max(0, c.normal-float32(r.mass*mass*(d.speed(r, &m.n)+bias))-float32(keep*c.normal))
		d.push(r, &m.n, total-c.normal)
		c.normal = total
		c.largest = max(c.largest, total)
		if !push {
			// Friction and joint feedback do not modify the normal impulse.
			c.sum += total
		}
	}
	if m.friction > 0 {
		for i := range m.count {
			c := &m.pts[i]
			r1, r2 := &c.along[1], &c.along[2]
			f1 := c.f1 - float32(r1.mass*d.speed(r1, &m.t1))
			f2 := c.f2 - float32(r2.mass*d.speed(r2, &m.t2))
			most := float32(m.friction * c.normal)
			if l := float32(f1*f1) + float32(f2*f2); l > float32(most*most) {
				k := most / sqrt(l)
				f1, f2 = f1*k, f2*k
			}
			d.push(r1, &m.t1, f1-c.f1)
			d.push(r2, &m.t2, f2-c.f2)
			c.f1, c.f2 = f1, f2
		}
	}
	d.store(a, b)
}

// swing is how far a rotation moves r.
func swing(q quat, r vec3) vec3 {
	t := scale(cross(q.V, r), 2)
	return add(scale(t, q.W), cross(q.V, t))
}

// swingAlong is dot(swing(q, r), n) without passing two intermediate
// vectors through the stack. Retain both cross products' rounding points.
func swingAlong(q *quat, r, n *vec3) float32 {
	x, y, z := q.V[0], q.V[1], q.V[2]
	tx := 2 * (float32(y*r[2]) - float32(z*r[1]))
	ty := 2 * (float32(z*r[0]) - float32(x*r[2]))
	tz := 2 * (float32(x*r[1]) - float32(y*r[0]))
	dx := float32(tx*q.W) + (float32(y*tz) - float32(z*ty))
	dy := float32(ty*q.W) + (float32(z*tx) - float32(x*tz))
	dz := float32(tz*q.W) + (float32(x*ty) - float32(y*tx))
	return float32(dx*n[0]) + float32(dy*n[1]) + float32(dz*n[2])
}

// rebound gives back the bounce of the impacts of this tick.
func (m *manifold) rebound(a, b *slot) {
	if m.bounce == 0 {
		return
	}
	d := load(a, b)
	for i := range m.count {
		c := &m.pts[i]
		if c.approach > -bounceSpeed || c.largest == 0 {
			continue
		}
		r := &c.along[0]
		total := max(0, c.normal-float32(r.mass*(d.speed(r, &m.n)+float32(m.bounce*c.approach))))
		d.push(r, &m.n, total-c.normal)
		c.sum += total - c.normal
		c.normal = total
	}
	d.store(a, b)
}

// solve runs the substeps over the awake bodies and their contacts.
func (d *dynamics) solve(dt float32) {
	h := dt / substeps
	rate := min(contactRate, 0.25/h)
	moving, still := softness(rate, contactDamp, h), softness(2*rate, contactDamp, h)
	hasBounce := false
	for _, i := range d.active {
		m := &d.cache[i]
		m.prepare(&d.slots[m.ia], &d.slots[m.ib])
		hasBounce = hasBounce || m.bounce != 0
	}
	d.aim()
	pass := func(push bool) {
		for i := range d.pins {
			k := &d.pins[i]
			k.solve(&d.joints[k.j], &d.slots[k.s[0]], &d.slots[k.s[1]], h, push)
		}
		for _, i := range d.active {
			m := &d.cache[i]
			s := moving
			if !m.paired {
				s = still
			}
			m.solve(&d.slots[m.ia], &d.slots[m.ib], s, h, push)
		}
	}
	for range substeps {
		for i := range d.bodies {
			b := &d.bodies[i]
			if b.asleep || b.fixed {
				continue
			}
			s := &d.slots[i]
			s.v = add(s.v, s.gravity)
			if len(d.pushed) > 0 {
				w := &d.pushed[i]
				if w.force != (vec3{}) {
					s.v = madd(s.v, w.force, float32(s.im*h))
				}
				if w.torque != (vec3{}) {
					s.w = madd(s.w, s.turned(w.torque), h)
				}
			}
			s.v = scale(s.v, s.linear)
			s.w = scale(s.w, s.angular)
		}
		for i := range d.pins {
			k := &d.pins[i]
			k.warmStart(&d.joints[k.j], &d.slots[k.s[0]], &d.slots[k.s[1]])
		}
		for _, i := range d.active {
			m := &d.cache[i]
			m.warmStart(&d.slots[m.ia], &d.slots[m.ib])
		}
		pass(true)
		for i := range d.slots {
			s := &d.slots[i]
			if i < len(d.bodies) && (d.bodies[i].asleep || d.bodies[i].fixed) {
				continue
			}
			s.dp[0] += float32(s.v[0] * h)
			s.dp[1] += float32(s.v[1] * h)
			s.dp[2] += float32(s.v[2] * h)
			if s.w == (vec3{}) {
				continue
			}
			if i < len(d.bodies) {
				d.bodies[i].turn(s, h)
				if d.bodies[i].joined {
					d.bodies[i].refresh(s)
				}
			} else {
				s.dq = spin(s.dq, s.w, h)
			}
		}
		d.aim()
		pass(false)
		for i := range d.pins {
			d.pins[i].feel(&d.joints[d.pins[i].j])
		}
	}
	if hasBounce {
		for range substeps { // a flat landing has several points to agree
			for _, i := range d.active {
				m := &d.cache[i]
				m.rebound(&d.slots[m.ia], &d.slots[m.ib])
			}
		}
	}
	for _, i := range d.active {
		m := &d.cache[i]
		for k := range m.count {
			c := &m.pts[k]
			c.friction = madd(scale(m.t1, c.f1), m.t2, c.f2)
		}
	}
}

// aim brings the joints to where the bodies are.
func (d *dynamics) aim() {
	for i := range d.pins {
		k := &d.pins[i]
		k.aim(&d.joints[k.j], &d.slots[k.s[0]], &d.slots[k.s[1]])
	}
}

// turn rotates the body for a time h. A free body keeps its angular
// momentum, so its velocity changes as its inertia turns under it.
func (b *body) turn(s *slot, h float32) {
	if l := length(s.w); l > maxSpin {
		s.w = scale(s.w, maxSpin/l)
	}
	was := s.dq
	s.dq = spin(s.dq, s.w, h)
	if dot(s.w, s.w) < 0.01 || b.def.LockRotation != 0 || (b.products == (vec3{}) && b.inertia[0] == b.inertia[1] && b.inertia[1] == b.inertia[2]) {
		return
	}
	before, after := mulQuat(was, b.frame()), mulQuat(s.dq, b.frame())
	l := rotate(before, tensorMul(b.inertia, b.products, unrotate(before, s.w)))
	s.w = rotate(after, tensorMul(b.invInertia, b.invProducts, unrotate(after, l)))
}
