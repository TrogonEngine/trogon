//god3:sim

package physics

import (
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/exact"
)

// The joints in the contact solver. They are solved before the contacts in
// each pass, in stable-ID order, with the same soft push: a joint that is
// apart closes like a stiff, damped spring, and leaves no speed behind.
//
// The frame of a joint on each side has X along the axis; at rest the two
// coincide. Their directions and the arms follow the bodies from substep to
// substep, unlike those of a contact, for a joint turns a long way.

const (
	jointRate = 60 // Hz, the stiffness of the soft push; less where joints meet
	jointDamp = 2  // and its damping ratio
	maxPull   = 10 // m/s or rad/s, how fast a joint that is apart closes
	maxDamp   = 1e3
)

// pin is a joint for the solver.
type pin struct {
	j int32    // in dynamics.joints
	s [2]int32 // solver slots

	// At the start of the step: from B's anchor to A's, the arms, the frames.
	apart0, ra0, rb0 vec3
	fa0, fb0         quat
	hard, held       soft // of the limits, and of what holds the two together
	spring           spring
	most             float32 // the motor's impulse in a substep
	framed, pointed  bool    // the frames and the anchors count
	driven, equal    bool    // it has a motor or a spring; Min is Max

	// Now.
	ra, rb   vec3
	off      vec3    // from B's anchor to A's
	point    sym3    // what holds the anchors together
	lock     sym3    // what holds the frames together
	err      vec3    // how far A is turned from B
	u        [3]vec3 // B's frame
	sides    plane   // what keeps a slider on its axis or a hinge's axes together
	axis     row     // the degree of freedom along or about the axis
	way      vec3    // its direction; zero for a turn
	x        float32 // and where it is
	tip      row     // a ball joint's lean
	tipAxis  vec3
	tipGap   float32
	twisting vec3 // the direction of the impulse about the axis

	force, torque vec3 // the impulses of the tick
}

// sym3 is a symmetric positive semi-definite matrix as L·D·Lᵀ.
type sym3 struct{ l10, l20, l21, d0, d1, d2 float32 } // d inverted

// factor takes the lower triangle. A direction in which nothing moves gets
// no impulse.
func factor(a00, a10, a11, a20, a21, a22 float32) sym3 {
	pivot := func(d, of float32) float32 {
		if d > float32(of*1e-6) {
			return 1 / d
		}
		return 0
	}
	var f sym3
	f.d0 = pivot(a00, 0)
	f.l10, f.l20 = a10*f.d0, a20*f.d0
	f.d1 = pivot(a11-float32(f.l10*a10), a11)
	b21 := a21 - float32(f.l20*a10)
	f.l21 = b21 * f.d1
	f.d2 = pivot(a22-float32(f.l20*a20)-float32(f.l21*b21), a22)
	return f
}

func (f *sym3) solve(b vec3) vec3 {
	y1 := b[1] - float32(f.l10*b[0])
	y2 := b[2] - float32(f.l20*b[0]) - float32(f.l21*y1)
	x2 := y2 * f.d2
	x1 := float32(y1*f.d1) - float32(f.l21*x2)
	return vec3{float32(b[0]*f.d0) - float32(f.l10*x1) - float32(f.l20*x2), x1, x2}
}

// plane is two rows solved together.
type plane struct {
	u    [2]vec3
	r    [2]row
	mass sym3
	err  [2]float32
}

func (p *plane) factor(a, b *slot) {
	k := func(i, j int) float32 {
		return float32((a.im+b.im)*dot(p.u[i], p.u[j])) + dot(p.r[i].xa, p.r[j].ia) + dot(p.r[i].xb, p.r[j].ib)
	}
	p.mass = factor(k(0, 0), k(1, 0), k(1, 1), 0, 0, 0)
}

func (p *plane) solve(d *duo, s soft, acc *vec3) {
	var v vec3
	for i := range p.r {
		v[i] = d.speed(&p.r[i], &p.u[i]) + clamp(float32(s.rate*p.err[i]), -maxPull, maxPull)
	}
	j := p.mass.solve(v)
	for i := range p.r {
		x := -float32(s.mass*j[i]) - float32(s.impulse*acc[i])
		d.push(&p.r[i], &p.u[i], x)
		acc[i] += x
	}
}

// turnRow is a row that turns the pair about u.
func turnRow(a, b *slot, u vec3) row {
	r := row{xa: u, xb: u, ia: a.turned(u), ib: b.turned(u)}
	if k := dot(u, r.ia) + dot(u, r.ib); k > 0 {
		r.mass = 1 / k
	}
	return r
}

// drive moves the speed along a row to -bias with at most a given impulse.
func (d *duo) drive(r *row, u *vec3, bias, most float32, s soft, acc *float32) {
	total := clamp(*acc-float32(r.mass*s.mass*(d.speed(r, u)+bias))-float32(s.impulse**acc), -most, most)
	d.push(r, u, total-*acc)
	*acc = total
}

// spring is a spring and damper that is there for itself: what it does to a
// speed and to a stretch, and how much of its last impulse it drops.
type spring struct{ speed, stretch, drop float32 }

// springOf is softness, but for the damping that the steps themselves add
// to a slow spring.
func springOf(hertz, damp, h float32) spring {
	turn := float32(float32(2*math.Pi*hertz) * h)
	a := float32(turn * (float32(2*damp) + turn - min(turn, 0.1)))
	return spring{speed: a / (1 + a), stretch: float32(turn*turn) / (h * (1 + a)), drop: 1 / (1 + a)}
}

// pull applies the spring, x from its rest, with at most a given impulse.
func (d *duo) pull(r *row, u *vec3, x, most float32, s spring, acc *float32) {
	total := clamp(*acc-float32(r.mass*(float32(s.speed*d.speed(r, u))+float32(s.stretch*x)))-float32(s.drop**acc), -most, most)
	d.push(r, u, total-*acc)
	*acc = total
}

// servo is the speed at which a motor of a given force goes to something x
// away: the fastest from which it can stop in time with half its force.
func servo(r *row, x, force, h float32) float32 {
	v := min(float32(abs(x)*0.25)/h, sqrt(float32(force*abs(x)/r.mass)))
	if x < 0 {
		return -v
	}
	return v
}

// stop keeps a gap along a row, or against it with sign -1, from closing.
func (d *duo) stop(r *row, u *vec3, sign, gap, h float32, s soft, acc *float32) {
	bias := max(float32(s.rate*gap), -maxPull)
	if gap > 0 {
		bias, s = gap/h, soft{mass: 1} // may close the gap, no more
	}
	total := max(0, *acc-float32(r.mass*s.mass*(float32(sign*d.speed(r, u))+bias))-float32(s.impulse**acc))
	d.push(r, u, float32(sign*(total-*acc)))
	*acc = total
}

// weigh finds what the pair shows to a pull at the anchors.
func (k *pin) weigh(a, b *slot) {
	if k.pointed {
		var m [6]float32
		m[0] = a.im + b.im
		m[2], m[5] = m[0], m[0]
		for e, r := range [2]vec3{k.ra, k.rb} {
			s := a
			if e == 1 {
				s = b
			}
			if s.im == 0 {
				continue
			}
			x, y, z := vec3{0, r[2], -r[1]}, vec3{-r[2], 0, r[0]}, vec3{r[1], -r[0], 0}
			ix, iy, iz := s.turned(x), s.turned(y), s.turned(z)
			m[0] += dot(x, ix)
			m[1] += dot(y, ix)
			m[2] += dot(y, iy)
			m[3] += dot(z, ix)
			m[4] += dot(z, iy)
			m[5] += dot(z, iz)
		}
		k.point = factor(m[0], m[1], m[2], m[3], m[4], m[5])
	}
}

// prepare fills in what holds for the whole step.
func (k *pin) prepare(d *dynamics, j *joint, h float32) {
	def := &j.def
	var arm [2]vec3
	for e := range j.ends {
		end := &j.ends[e]
		if end.i >= 0 {
			b := &d.bodies[end.i]
			arm[e] = sub(add(sub(end.at, b.pos), end.arm), rotate(b.rot, b.off))
		}
	}
	a, b := &j.ends[0].from, &j.ends[1].from
	k.ra0, k.rb0 = arm[0], arm[1]
	k.apart0 = add(sub(a.at, b.at), sub(a.arm, b.arm))
	// Where more than two joints meet, a pass leaves more of the push behind
	// than the next one takes back, and a tree of bodies would speed up.
	meet := int32(2)
	for e := range j.ends {
		if i := j.ends[e].i; i >= 0 {
			meet = max(meet, d.knots[i])
		}
	}
	k.hard = softness(min(jointRate, 0.25/h), jointDamp, h)
	k.held = softness(min(jointRate*2/float32(meet), 0.25/h), jointDamp, h)
	k.most = float32(def.MaxForce * h)
	mid := float32(0)
	k.pointed = def.Kind == physics.JointFixed || def.Kind == physics.JointBall || def.Kind == physics.JointHinge
	k.framed = def.Kind != physics.JointDistance && (def.Kind != physics.JointBall || def.Limited)
	switch def.Kind {
	case physics.JointBall:
		k.equal = def.Limited && def.Min == def.Max
	case physics.JointHinge, physics.JointSlider:
		k.driven = def.Motor != physics.MotorOff
		k.equal = def.Limited && def.Min == def.Max
	case physics.JointDistance:
		k.driven, k.most = def.Frequency > 0, math.MaxFloat32
		k.equal = def.Min == def.Max
	}
	if k.driven && def.Frequency > 0 {
		k.spring = springOf(min(def.Frequency, jointRate, 0.25/h), min(def.Damping, maxDamp), h)
	}
	// What was turned off no longer pushes.
	if !k.driven {
		j.motor = 0
	}
	if def.Kind == physics.JointDistance {
		if def.Min == 0 {
			j.low = 0
		}
	} else if !def.Limited {
		j.low, j.high, j.lean = 0, 0, vec3{}
	}
	if def.Limited {
		mid = float32(0.5 * (def.Min + def.Max))
	} else if k.driven && def.Motor == physics.MotorPosition {
		mid = def.Target
	}
	k.x = mid
	if k.framed {
		to := towards(def.Axis)
		k.fa0 = mulQuat(a.rot, to)
		k.fb0 = mulQuat(mulQuat(b.rot, normQuat(def.Rest)), to)
	}
}

// towards returns the shortest rotation that takes X to a direction.
func towards(a vec3) quat {
	u, l := normalize(a)
	switch {
	case l == 0:
		return quat{W: 1}
	case u[0] < -0.99999:
		return quat{V: vec3{0, 1, 0}}
	}
	return normQuat(quat{W: 1 + u[0], V: vec3{0, -u[2], u[1]}})
}

// aim brings the geometry to where the substeps have taken the bodies.
func (k *pin) aim(j *joint, a, b *slot) {
	def := &j.def
	k.ra, k.rb = k.ra0, k.rb0
	if a.im > 0 {
		k.ra = add(k.ra0, swing(a.dq, k.ra0))
	}
	if b.im > 0 {
		k.rb = add(k.rb0, swing(b.dq, k.rb0))
	}
	k.off = add(add(k.apart0, sub(a.dp, b.dp)), sub(sub(k.ra, k.ra0), sub(k.rb, k.rb0)))
	k.weigh(a, b)
	var rel quat
	var to vec3 // A's axis
	if k.framed {
		fa, fb := mulQuat(a.dq, k.fa0), mulQuat(b.dq, k.fb0)
		if rel = mulQuat(conj(fb), fa); rel.W < 0 {
			rel = quat{W: -rel.W, V: neg(rel.V)}
		}
		k.u = axes(fb)
		to = rotate(fa, vec3{1, 0, 0})
		k.err = rotate(fb, scale(rel.V, 2))
	}
	u := k.u[0]
	switch def.Kind {
	case physics.JointFixed:
		k.lock = turning(a, b)
	case physics.JointSlider:
		k.lock = turning(a, b)
		rb := add(k.rb, k.off)
		for i := range 2 {
			k.sides.u[i] = k.u[1+i]
			k.sides.r[i] = newRow(a, b, k.ra, rb, k.u[1+i])
			k.sides.err[i] = dot(k.off, k.u[1+i])
		}
		k.sides.factor(a, b)
		k.axis, k.way, k.x = newRow(a, b, k.ra, rb, u), u, dot(k.off, u)
	case physics.JointHinge:
		e := cross(u, to)
		if dot(u, to) < 0 { // the long way round
			if n, l := normalize(e); l > 1e-6 {
				e = n
			} else {
				e = k.u[1]
			}
		}
		for i := range 2 {
			k.sides.r[i] = turnRow(a, b, k.u[1+i])
			k.sides.err[i] = dot(e, k.u[1+i])
		}
		k.sides.factor(a, b)
		k.axis, k.twisting = turnRow(a, b, u), u
		k.x = wrap(twist(rel), k.x)
	case physics.JointBall:
		if !def.Limited {
			return
		}
		c := dot(u, to)
		n, l := normalize(cross(u, to))
		k.tip, k.tipAxis = turnRow(a, b, n), n
		k.tipGap = def.Swing - float32(exact.Atan2(float64(l), float64(c)))
		if l < 1e-6 {
			k.tip.mass = 0
		}
		j.lean = scale(n, min(0, dot(j.lean, n)))
		// The twist changes by this much for a turn of the pair; upside down
		// there is none.
		k.axis, k.twisting = row{}, vec3{}
		if c > -0.99 {
			k.twisting = scale(add(u, to), 1/(1+c))
			k.axis = turnRow(a, b, k.twisting)
		}
		k.x = wrap(twist(rel), float32(0.5*(def.Min+def.Max)))
	case physics.JointDistance:
		n, l := normalize(k.off)
		if l == 0 {
			n = vec3{0, 1, 0}
		}
		k.axis, k.way, k.x = newRow(a, b, k.ra, k.rb, n), n, l
	}
}

// twist is the angle of a rotation about X, from minus to plus half a turn.
func twist(q quat) float32 {
	return float32(2 * exact.Atan2(float64(q.V[0]), float64(q.W)))
}

// turning is what a pair shows to a turn in any direction.
func turning(a, b *slot) sym3 {
	at := func(i, j int) float32 { return a.inv[i][j] + b.inv[i][j] }
	return factor(at(0, 0), at(1, 0), at(1, 1), at(2, 0), at(2, 1), at(2, 2))
}

// tug applies an impulse at the anchors.
func (k *pin) tug(d *duo, a, b *slot, p vec3) {
	d.va = madd(d.va, p, d.ima)
	d.wa = add(d.wa, a.turned(cross(k.ra, p)))
	if d.imb != 0 {
		d.vb = madd(d.vb, p, -d.imb)
		d.wb = sub(d.wb, b.turned(cross(k.rb, p)))
	}
}

// wring applies an impulse that turns.
func wring(d *duo, a, b *slot, p vec3) {
	d.wa = add(d.wa, a.turned(p))
	if d.imb != 0 {
		d.wb = sub(d.wb, b.turned(p))
	}
}

// keep is duo.store for a pair in which either side may have no body.
func (d *duo) keep(a, b *slot) {
	if d.ima > 0 {
		a.v, a.w = d.va, d.wa
	}
	if d.imb > 0 {
		b.v, b.w = d.vb, d.wb
	}
}

// along is the impulse along or about the axis.
func (j *joint) along() float32 { return j.motor + j.low - j.high }

func (k *pin) warmStart(j *joint, a, b *slot) {
	d := load(a, b)
	if k.pointed {
		k.tug(&d, a, b, j.pull)
	} else if j.def.Kind == physics.JointSlider {
		k.sides.push(&d, j.pull)
	}
	if k.framed {
		if j.def.Kind == physics.JointHinge {
			k.sides.push(&d, j.turn)
		} else {
			wring(&d, a, b, add(j.turn, j.lean))
		}
	}
	d.push(&k.axis, &k.way, j.along())
	d.keep(a, b)
}

func (p *plane) push(d *duo, acc vec3) {
	for i := range p.r {
		d.push(&p.r[i], &p.u[i], acc[i])
	}
}

// solve is one pass over the joint: the motor, the limits, then what holds
// it together. With push it also closes it.
func (k *pin) solve(j *joint, a, b *slot, h float32, push bool) {
	def := &j.def
	s := soft{mass: 1}
	if push {
		s = k.hard
	}
	d := load(a, b)
	if k.driven {
		r, m := &k.axis, &j.motor
		switch {
		case def.Kind == physics.JointDistance || (def.Motor == physics.MotorPosition && def.Frequency > 0):
			// Once a substep: it already looks one ahead.
			if rest := def.Target; push {
				if def.Kind == physics.JointDistance {
					rest = def.Length
				}
				d.pull(r, &k.way, k.x-rest, k.most, k.spring, m)
			}
		case def.Motor == physics.MotorSpeed:
			d.drive(r, &k.way, -def.Target, k.most, soft{mass: 1}, m)
		default:
			d.drive(r, &k.way, servo(r, k.x-def.Target, def.MaxForce, h), k.most, soft{mass: 1}, m)
		}
	}
	if k.equal {
		d.drive(&k.axis, &k.way, clamp(float32(s.rate*(k.x-def.Min)), -maxPull, maxPull), math.MaxFloat32, s, &j.low)
	} else if def.Limited && def.Kind != physics.JointFixed || def.Kind == physics.JointDistance {
		if def.Kind != physics.JointDistance || def.Min > 0 {
			d.stop(&k.axis, &k.way, 1, k.x-def.Min, h, s, &j.low)
		}
		d.stop(&k.axis, &k.way, -1, def.Max-k.x, h, s, &j.high)
	}
	held := s
	if push {
		held = k.held
	}
	switch def.Kind {
	case physics.JointBall:
		if def.Limited {
			acc := -dot(j.lean, k.tipAxis)
			d.stop(&k.tip, &vec3{}, -1, k.tipGap, h, s, &acc)
			j.lean = scale(k.tipAxis, -acc)
		}
	case physics.JointHinge:
		k.sides.solve(&d, held, &j.turn)
	case physics.JointFixed, physics.JointSlider:
		c := add(sub(d.wa, d.wb), atMost(scale(k.err, held.rate), maxPull))
		p := sub(scale(k.lock.solve(c), -held.mass), scale(j.turn, held.impulse))
		j.turn = add(j.turn, p)
		wring(&d, a, b, p)
	}
	switch {
	case k.pointed:
		c := sub(add(d.va, cross(d.wa, k.ra)), add(d.vb, cross(d.wb, k.rb)))
		c = add(c, atMost(scale(k.off, held.rate), maxPull))
		p := sub(scale(k.point.solve(c), -held.mass), scale(j.pull, held.impulse))
		j.pull = add(j.pull, p)
		k.tug(&d, a, b, p)
	case def.Kind == physics.JointSlider:
		k.sides.solve(&d, held, &j.pull)
	}
	d.keep(a, b)
}

// atMost returns v, no longer than l.
func atMost(v vec3, l float32) vec3 {
	if n, was := normalize(v); was > l {
		return scale(n, l)
	}
	return v
}

// feel adds the impulses of a substep to the tick's.
func (k *pin) feel(j *joint) {
	x := j.along()
	pair := func(p vec3) vec3 { return madd(scale(k.u[1], p[0]), k.u[2], p[1]) }
	var f, t vec3
	switch j.def.Kind {
	case physics.JointFixed:
		f, t = j.pull, j.turn
	case physics.JointBall:
		f, t = j.pull, madd(j.lean, k.twisting, x)
	case physics.JointHinge:
		f, t = j.pull, madd(pair(j.turn), k.twisting, x)
	case physics.JointSlider:
		f, t = madd(pair(j.pull), k.way, x), j.turn
	case physics.JointDistance:
		f = scale(k.way, x)
	}
	k.force, k.torque = add(k.force, f), add(k.torque, t)
}

// runs reports whether a speed motor is at work: what it turns slowly is
// not at rest.
func (k *pin) runs(j *joint, a, b *slot) bool {
	if !k.driven || j.def.Motor != physics.MotorSpeed || j.def.Kind == physics.JointDistance || j.def.Target == 0 {
		return false
	}
	d := load(a, b)
	return d.speed(&k.axis, &k.way)/j.def.Target > 0.5
}

// refresh turns the inverse inertia of a joined body with it.
func (b *body) refresh(s *slot) {
	i := b.invInertia
	if b.invProducts != (vec3{}) {
		rot := mulQuat(s.dq, b.rot)
		for r := range 3 {
			var axis vec3
			axis[r] = 1
			s.inv[r] = rotate(rot, tensorProduct(i, b.invProducts, unrotate(rot, axis)))
		}
		return
	}
	if i[0] == i[1] && i[1] == i[2] {
		return
	}
	u := axes(mulQuat(s.dq, b.frame()))
	for r := range 3 {
		s.inv[r] = madd(madd(scale(u[0], float32(i[0]*u[0][r])), u[1], float32(i[1]*u[1][r])), u[2], float32(i[2]*u[2][r]))
	}
}

// axes returns where a rotation takes X, Y and Z.
func axes(q quat) [3]vec3 {
	x, y, z := 2*q.V[0], 2*q.V[1], 2*q.V[2]
	xx, yy, zz := float32(x*q.V[0]), float32(y*q.V[1]), float32(z*q.V[2])
	xy, xz, yz := float32(x*q.V[1]), float32(x*q.V[2]), float32(y*q.V[2])
	wx, wy, wz := float32(x*q.W), float32(y*q.W), float32(z*q.W)
	return [3]vec3{{1 - yy - zz, xy + wz, xz - wy}, {xy - wz, 1 - xx - zz, yz + wx}, {xz + wy, yz - wx, 1 - xx - yy}}
}
