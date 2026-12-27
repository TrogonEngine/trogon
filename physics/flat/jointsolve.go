//god3:sim

package flat

import "math"

// prepareJoints readies the joints of the awake bodies, and reports
// whether there are any.
func (s *Space) prepareJoints(h, ratio float64) bool {
	d := s.dyn
	rests := int32(len(d.awake))
	any := false
	d.stiff = softness(min(jointRate, 0.25/h), jointDamp, h)
	d.inverseH = 1 / h
	for i := range d.joints {
		j := &d.joints[i]
		a := &d.bodies[s.items[j.a].body-1]
		if j.on = !a.Sleeping; !j.on {
			continue
		}
		any = true
		j.sa, j.sb = a.slot, rests
		rotB, held := rotation{1, 0}, 0.0
		if j.b >= 0 {
			it := &s.items[j.b]
			held = s.heldAt(j.b)
			switch {
			case it.body > 0:
				j.sb, rotB = d.bodies[it.body-1].slot, d.bodies[it.body-1].rot
			default:
				if it.moved { // it starts where it was
					held = math.Remainder(it.was, 2*math.Pi)
					for k := range d.movers {
						if d.movers[k].item == j.b {
							j.sb = rests + 1 + int32(k)
							break
						}
					}
				}
				rotB = spun(held)
			}
		}
		j.anchor(s)
		j.ra, j.rb = a.rot.apply(j.la), rotB.apply(j.lb)
		centre := d.slots[j.sb].at
		if j.sb == rests && j.b >= 0 {
			centre = s.items[j.b].pos // the slot of all that rests has no place
		}
		j.d0 = add(sub(a.com, centre), sub(j.ra, j.rb))
		j.axis = rotB.apply(j.dir)
		j.angle += turn(j.angle, a.angle-held-float64(j.Angle))
		j.tilt = j.angle
		j.force, j.torque = vec{}, 0
		j.point, j.along = scale(j.point, ratio), j.along*ratio
		j.motor, j.lower, j.upper = j.motor*ratio, j.lower*ratio, j.upper*ratio
		if !j.Motor {
			j.motor = 0
		}
		if !j.Limits {
			j.lower, j.upper = 0, 0
		} else if j.Frequency == 0 {
			j.along = 0 // neither a rod nor a spring
		}
	}
	return any
}

// frame is a joint where its ends are in this substep.
type frame struct {
	a, b   *slot
	ra, rb vec     // the anchors from the centres
	d      vec     // A's anchor from B's
	angle  float64 // of A against B
}

func (d *dynamics) frame(j *joint) frame {
	f := frame{a: &d.slots[j.sa], b: &d.slots[j.sb]}
	f.ra, f.rb = f.a.dq.apply(j.ra), f.b.dq.apply(j.rb)
	f.d = add(j.d0, add(sub(f.a.dp, f.b.dp), sub(sub(f.ra, j.ra), sub(f.rb, j.rb))))
	f.angle = j.tilt + f.a.da - f.b.da
	return f
}

// line is a direction u along which a joint acts on both ends, and the
// arms at which it does. On B it acts at A's anchor, so that a force that
// is not along the line between the anchors turns both.
type line struct {
	u, at  vec // at is from B's centre
	xa, xb float64
	mass   float64
}

func (f *frame) along(u, at vec) line {
	l := line{u: u, at: at, xa: cross(f.ra, u), xb: cross(at, u)}
	l.mass = inverse(f.a.im + f.b.im + float64(l.xa*l.xa*f.a.ii) + float64(l.xb*l.xb*f.b.ii))
	return l
}

func (f *frame) speed(l *line) float64 {
	return dot(l.u, sub(f.a.v, f.b.v)) + float64(l.xa*f.a.w) - float64(l.xb*f.b.w)
}

func (f *frame) push(l *line, j float64) {
	f.a.v, f.a.w = madd(f.a.v, l.u, float64(j*f.a.im)), f.a.w+float64(j*l.xa*f.a.ii)
	f.b.v, f.b.w = madd(f.b.v, l.u, -float64(j*f.b.im)), f.b.w-float64(j*l.xb*f.b.ii)
}

// twist turns the two ends against each other.
func (f *frame) twist(j float64) {
	f.a.w += float64(j * f.a.ii)
	f.b.w -= float64(j * f.b.ii)
}

// line returns the line of a slider or of a distance joint.
func (j *joint) line(f *frame) line {
	if j.Kind == Slider {
		return f.along(f.b.dq.apply(j.axis), add(f.rb, f.d))
	}
	u, l := normalize(f.d)
	if l == 0 {
		u = vec{0, 1}
	}
	return f.along(u, f.rb)
}

// astray reports whether the two ends are so far from where the joint wants
// them that it is still hauling them in. The impulses of one substep are
// then no guess for the next: along such arms they would stir things up.
func (j *joint) astray(f *frame) bool {
	const far = 0.2
	switch {
	case j.Kind == Pin:
		return length(f.d) > far
	case j.Kind == Slider:
		return math.Abs(cross(f.b.dq.apply(j.axis), f.d)) > far
	}
	return !j.Limits && j.Frequency == 0 && math.Abs(length(f.d)-float64(j.Length)) > far
}

func (d *dynamics) warmJoints() {
	for i := range d.joints {
		j := &d.joints[i]
		if !j.on {
			continue
		}
		f := d.frame(j)
		if j.astray(&f) {
			j.point, j.along, j.motor, j.lower, j.upper = vec{}, 0, 0, 0, 0
			continue
		}
		if j.Kind == Pin {
			f.twist(j.motor + j.lower - j.upper)
			f.a.push(j.point, f.ra)
			f.b.push(neg(j.point), f.rb)
			continue
		}
		l := j.line(&f)
		f.push(&l, j.along+j.motor+j.lower-j.upper)
		if j.Kind == Slider {
			across := f.along(vec{-l.u[1], l.u[0]}, l.at)
			f.push(&across, j.point[0])
			f.twist(j.point[1])
		}
	}
}

// sumJoints adds up what the joints did in a substep.
func (d *dynamics) sumJoints() {
	for i := range d.joints {
		j := &d.joints[i]
		if !j.on {
			continue
		}
		f := d.frame(j)
		free := j.motor + j.lower - j.upper
		if j.Kind == Pin {
			j.force, j.torque = add(j.force, j.point), j.torque+free
			continue
		}
		l := j.line(&f)
		j.force = madd(j.force, l.u, j.along+free)
		if j.Kind == Slider {
			j.force = madd(j.force, vec{-l.u[1], l.u[0]}, j.point[0])
			j.torque += j.point[1]
		}
	}
}

// limit keeps x, which changes at speed, from going under 0, and returns
// the impulse to add to acc.
func (d *dynamics) limit(x, speed, mass, acc float64, push bool) float64 {
	bias, m, keep := 0.0, 1.0, 0.0
	if x > 0 {
		bias = x * d.inverseH
	} else if push {
		bias, m, keep = max(float64(d.stiff.rate*x), -maxHaul), d.stiff.mass, d.stiff.impulse
	}
	return max(0, acc-float64(mass*m*(speed+bias))-float64(keep*acc)) - acc
}

// solveJoints is one pass over the joints.
func (d *dynamics) solveJoints(push bool) {
	for i := range d.joints {
		j := &d.joints[i]
		if !j.on {
			continue
		}
		f := d.frame(j)
		if j.Kind == Pin {
			d.solvePin(j, &f, push)
			continue
		}
		l := j.line(&f)
		x := dot(l.u, f.d)
		if j.Frequency > 0 {
			k := softness(float64(j.Frequency), float64(j.Damping), 1/d.inverseH)
			n := -float64(l.mass*k.mass*(f.speed(&l)+float64(k.rate*(x-float64(j.Length))))) - float64(k.impulse*j.along)
			j.along += n
			f.push(&l, n)
		}
		if j.Motor {
			most := float64(j.MotorMax) / d.inverseH
			n := clamp(j.motor-float64(l.mass*(f.speed(&l)-float64(j.MotorSpeed))), -most, most) - j.motor
			j.motor += n
			f.push(&l, n)
		}
		if j.Limits {
			n := d.limit(x-float64(j.Lower), f.speed(&l), l.mass, j.lower, push)
			j.lower += n
			f.push(&l, n)
			n = d.limit(float64(j.Upper)-x, -f.speed(&l), l.mass, j.upper, push)
			j.upper += n
			f.push(&l, -n)
		}
		switch {
		case j.Kind == Slider:
			d.solveAcross(j, &f, &l, push)
		case !j.Limits && j.Frequency == 0:
			off, m, keep := d.hold(vec{x - float64(j.Length), 0}, push)
			n := -float64(l.mass*m*(f.speed(&l)+off[0])) - float64(keep*j.along)
			j.along += n
			f.push(&l, n)
		}
	}
}

// hold returns how a joint takes out x, what it is off by: in a pass
// without the push, not at all.
func (d *dynamics) hold(x vec, push bool) (bias vec, mass, keep float64) {
	if !push {
		return vec{}, 1, 0
	}
	bias = scale(x, d.stiff.rate)
	if l := length(bias); l > maxHaul {
		bias = scale(bias, maxHaul/l)
	}
	return bias, d.stiff.mass, d.stiff.impulse
}

func (d *dynamics) solvePin(j *joint, f *frame, push bool) {
	axial := inverse(f.a.ii + f.b.ii)
	if j.Motor {
		most := float64(j.MotorMax) / d.inverseH
		n := clamp(j.motor-float64(axial*(f.a.w-f.b.w-float64(j.MotorSpeed))), -most, most) - j.motor
		j.motor += n
		f.twist(n)
	}
	if j.Limits {
		n := d.limit(f.angle-float64(j.Lower), f.a.w-f.b.w, axial, j.lower, push)
		j.lower += n
		f.twist(n)
		n = d.limit(float64(j.Upper)-f.angle, f.b.w-f.a.w, axial, j.upper, push)
		j.upper += n
		f.twist(-n)
	}
	bias, m, keep := d.hold(f.d, push)
	im := f.a.im + f.b.im
	k11 := im + float64(f.ra[1]*f.ra[1]*f.a.ii) + float64(f.rb[1]*f.rb[1]*f.b.ii)
	k12 := -float64(f.ra[0]*f.ra[1]*f.a.ii) - float64(f.rb[0]*f.rb[1]*f.b.ii)
	k22 := im + float64(f.ra[0]*f.ra[0]*f.a.ii) + float64(f.rb[0]*f.rb[0]*f.b.ii)
	n := solve2(k11, k12, k22, add(sub(f.a.speed(f.ra), f.b.speed(f.rb)), bias))
	n = madd(scale(n, -m), j.point, -keep)
	j.point = add(j.point, n)
	f.a.push(n, f.ra)
	f.b.push(neg(n), f.rb)
}

// solveAcross keeps a slider on its axis and from turning.
func (d *dynamics) solveAcross(j *joint, f *frame, l *line, push bool) {
	c := f.along(vec{-l.u[1], l.u[0]}, l.at)
	bias, m, keep := d.hold(vec{dot(c.u, f.d), f.angle}, push)
	k11 := f.a.im + f.b.im + float64(c.xa*c.xa*f.a.ii) + float64(c.xb*c.xb*f.b.ii)
	k12 := float64(c.xa*f.a.ii) + float64(c.xb*f.b.ii)
	k22 := f.a.ii + f.b.ii
	if k22 == 0 {
		k22 = 1 // neither can turn
	}
	speed := vec{f.speed(&c), f.a.w - f.b.w}
	n := solve2(k11, k12, k22, add(speed, bias))
	n = madd(scale(n, -m), j.point, -keep)
	j.point = add(j.point, n)
	f.push(&c, n[0])
	f.twist(n[1])
}

// solve2 returns x of the symmetric K x = b.
func solve2(k11, k12, k22 float64, b vec) vec {
	det := float64(k11*k22) - float64(k12*k12)
	if math.Abs(det) < 1e-300 {
		return vec{}
	}
	return vec{(float64(k22*b[0]) - float64(k12*b[1])) / det, (float64(k11*b[1]) - float64(k12*b[0])) / det}
}

// runs reports whether the joint's motor is at work: what it moves slowly is
// not at rest.
func (j *joint) runs() bool {
	return j.Motor && j.MotorSpeed != 0 && j.state.Speed/j.MotorSpeed > 0.5
}

// settleJoints records where the joints ended and what they did.
func (s *Space) settleJoints(dt float64) {
	d := s.dyn
	for i := range d.joints {
		j := &d.joints[i]
		if !j.on {
			continue
		}
		f := d.frame(j)
		j.angle = f.angle
		j.state = JointState{Force: scale(j.force, 1/dt).narrow(), Torque: float32(j.torque / dt)}
		if j.Kind == Pin {
			j.state.Position, j.state.Speed = float32(f.angle), float32(f.a.w-f.b.w)
			continue
		}
		l := j.line(&f)
		j.state.Position, j.state.Speed = float32(dot(l.u, f.d)), float32(f.speed(&l))
	}
}
