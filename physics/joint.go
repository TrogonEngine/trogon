//god3:sim

package physics

import (
	"log/slog"
	"math"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/trogon/core/contracts/world"
)

// Joints: what one is, from its component, from step to step and to the
// solver. The rows it solves are in pin.go.

const (
	maxReach = 100    // m, from a body to its anchor
	halfTurn = 3.1416 // rad, with room for what rounds up from 180 degrees
)

// joint is one joint. The space keeps the last step's list, with its
// impulses, so that the next one goes on from them.
type joint struct {
	id   uuid.UUID
	def  physics.Joint // the component, unbroken
	ends [2]jointEnd   // the joint's entity and Other

	// The impulses of a substep: at the anchor and against turning, in world
	// space or along a plane's two directions, and along the axis.
	pull, turn, lean vec3
	motor, low, high float32
}

// jointEnd is one side of a joint.
type jointEnd struct {
	id, body uuid.UUID // the entity, and the body it is on; zero for none
	pose               // where it is at the start of the step, or where it goes to without a body
	from     pose      // where it starts the step
	v, w     vec3      // how it gets from there to pose, without a body
	i        int32     // the body, or -1
}

// pose is where an end is: its entity, the anchor from there, and the
// entity's rotation.
type pose struct {
	at, arm vec3
	rot     quat
}

// jointed lists the entities with a joint.
func (p *Plugin) jointed(e world.Entity) bool {
	p.hinged = append(p.hinged, charRef{id: p.store.ID(e), e: e})
	return true
}

// syncJoints reads the joints into space.d.next, in stable-ID order, and
// keeps p.hinged parallel to it.
func (p *Plugin) syncJoints() {
	d := &p.sp.d
	d.next = d.next[:0]
	d.loose, d.looseWas = d.looseWas[:0], d.loose
	p.hinged = p.hinged[:0]
	p.store.Each(p.withJoints, p.visitJoint)
	p.sp.jointOrder.sort(p.hinged)
	others := p.sp.others
	if len(others) < len(p.hinged) {
		others = append(others, make([]jointOther, len(p.hinged)-len(others))...)
		p.sp.others = others
	}
	n := 0
	for k, r := range p.hinged {
		def := *p.joints.Get(r.e)
		if def.Broken {
			continue
		}
		d.next = append(d.next, joint{id: r.id, def: def})
		if why := p.hang(r.e, &d.next[n], &others[k]); why != "" {
			d.next = d.next[:n]
			d.loose = append(d.loose, physics.RefusedJoint{Joint: r.id, Other: def.Other, Reason: why})
			continue
		}
		p.hinged[n] = r
		n++
	}
	p.hinged = p.hinged[:n]
	for _, r := range d.loose {
		i, ok := slices.BinarySearchFunc(d.looseWas, r, func(a, b physics.RefusedJoint) int { return compareUUID(a.Joint, b.Joint) })
		if !ok || d.looseWas[i] != r {
			slog.Warn("physics: physics.joint refused", "entity", r.Joint, "other", r.Other, "reason", r.Reason)
		}
	}
}

// hang finds the ends of joint j of entity e, with the other end as the
// last step found it in o. It returns why the joint cannot be solved, or "".
func (p *Plugin) hang(e world.Entity, j *joint, o *jointOther) string {
	if why := misfit(&j.def); why != "" {
		return why
	}
	a, b := &j.ends[0], &j.ends[1]
	a.id, b.id = j.id, j.def.Other
	if why := p.end(e, j.id, j.def.Anchor, a); why != "" {
		return why
	}
	b.i, b.arm, b.rot = -1, j.def.OtherAnchor, quat{W: 1}
	if b.id != (uuid.UUID{}) {
		// The entity the last step found, while it is still the one.
		if o.joint != j.id || o.other != b.id || p.store.ID(o.e) != b.id {
			e, ok := p.store.Lookup(b.id)
			if !ok {
				*o = jointOther{}
				return "other does not exist"
			}
			*o = jointOther{joint: j.id, other: b.id, e: e}
		}
		if why := p.end(o.e, b.id, j.def.OtherAnchor, b); why != "" {
			return "other: " + why
		}
	}
	switch {
	case a.i < 0 && b.i < 0:
		return "neither end is a simulated rigid body"
	case a.i == b.i:
		return "both ends are on the same body"
	case p.sp.d.far(a) || p.sp.d.far(b):
		return "an anchor is over 100 m from its body"
	}
	return ""
}

func (d *dynamics) far(e *jointEnd) bool {
	return e.i >= 0 && !(length(add(sub(e.at, d.bodies[e.i].pos), e.arm)) <= maxReach)
}

// end reads the side of a joint on entity e, with ID id.
func (p *Plugin) end(e world.Entity, id uuid.UUID, anchor vec3, out *jointEnd) string {
	g := p.globals.Get(e)
	if g == nil {
		return "no world.transform"
	}
	rot := normQuat(g.Rotation)
	out.pose = pose{at: g.Position, arm: rotate(rot, mul(anchor, g.Scale)), rot: rot}
	if !finite3(out.at) || !finite3(out.arm) {
		return "the transform is not finite"
	}
	out.i = -1
	for range maxDepth {
		if p.rigid.Get(e) != nil {
			if id == (uuid.UUID{}) {
				id = p.store.ID(e)
			}
			if out.i = p.sp.d.index(id); out.i >= 0 {
				out.body = p.sp.d.bodies[out.i].id
				break
			}
		}
		up, _, ok := p.parentOf(e)
		if !ok || up.IsZero() {
			break
		}
		e, id = up, uuid.UUID{}
	}
	return ""
}

// misfit returns what is wrong with the values of a joint, or "".
func misfit(j *physics.Joint) string {
	least := func(x float32) bool { return finite(x) && x >= 0 }
	_, axis := normalize(j.Axis)
	turns := j.Kind == physics.JointHinge || (j.Kind == physics.JointBall && j.Limited)
	driven := (j.Kind == physics.JointHinge || j.Kind == physics.JointSlider) && j.Motor != physics.MotorOff
	rope := j.Kind == physics.JointDistance
	limited := rope || (j.Limited && (turns || j.Kind == physics.JointSlider))
	switch {
	case j.Kind > physics.JointDistance:
		return "no such kind"
	case j.Motor > physics.MotorPosition:
		return "no such motor"
	case !finite3(j.Anchor) || !finite3(j.OtherAnchor):
		return "an anchor is not finite"
	case !finite(j.Rest.W) || !finite3(j.Rest.V):
		return "rest is not finite"
	case (turns || j.Kind == physics.JointSlider) && !(axis > 0 && finite(axis)):
		return "axis must be finite and not zero"
	case limited && !(finite(j.Min) && finite(j.Max)):
		return "min and max must be finite"
	case limited && j.Min > j.Max:
		return "min is above max"
	case limited && turns && (j.Min < -halfTurn || j.Max > halfTurn):
		return "min and max must be between -π and π"
	case rope && (j.Min < 0 || j.Max == 0):
		return "a distance joint needs a min of at least 0 and a max above 0"
	case turns && j.Kind == physics.JointBall && !(least(j.Swing) && j.Swing <= halfTurn):
		return "swing must be between 0 and π"
	case rope && !least(j.Length):
		return "length must be finite and at least 0"
	case (rope || driven) && !(least(j.Frequency) && least(j.Damping)):
		return "frequency and damping must be finite and at least 0"
	case driven && !(finite(j.Target) && least(j.MaxForce)):
		return "target must be finite, and max_force finite and at least 0"
	case !least(j.BreakForce) || !least(j.BreakTorque):
		return "break_force and break_torque must be finite and at least 0"
	}
	return ""
}

// join takes over the joints that syncJoints read: those of the last step
// go on with their impulses, and the bodies of one that is new, gone,
// changed or pulled along are woken.
func (d *dynamics) join(dt float32) {
	k := 0
	gone := func(j *joint) {
		for e := range j.ends {
			if i := d.index(j.ends[e].body); i >= 0 {
				d.bodies[i].asleep = false
			}
		}
	}
	for i := range d.next {
		j := &d.next[i]
		for k < len(d.joints) && compareUUID(d.joints[k].id, j.id) < 0 {
			gone(&d.joints[k])
			k++
		}
		if k == len(d.joints) || d.joints[k].id != j.id {
			// Bodies that are as new as the joint, from a saved world, may
			// sleep on.
			for e := range j.ends {
				j.ends[e].from = j.ends[e].pose
				if b := j.ends[e].i; b >= 0 && d.bodies[b].known {
					d.bodies[b].asleep = false
				}
			}
			continue
		}
		was := &d.joints[k]
		k++
		stir := j.def != was.def
		same := j.def.Kind == was.def.Kind
		for e := range j.ends {
			now, old := &j.ends[e], &was.ends[e]
			now.from = now.pose
			if now.body != old.body {
				same = false
			} else if now.i < 0 {
				now.follow(&old.pose, dt)
			}
			moved := now.pose != old.pose && (now.i < 0 || d.bodies[now.i].slept) // by someone else
			stir = stir || now.id != old.id || moved
		}
		if same {
			j.pull, j.turn, j.lean, j.motor, j.low, j.high = was.pull, was.turn, was.lean, was.motor, was.low, was.high
		} else {
			gone(was)
		}
		for e := range j.ends {
			if b := j.ends[e].i; b >= 0 && stir {
				d.bodies[b].asleep = false
			}
		}
	}
	for ; k < len(d.joints); k++ {
		gone(&d.joints[k])
	}
	d.joints, d.next = d.next, d.joints
}

// follow makes an end without a body move from where it was to where it is
// during the step, unless it jumped.
func (e *jointEnd) follow(was *pose, dt float32) {
	step := add(sub(e.at, was.at), sub(e.arm, was.arm))
	if *was == e.pose || !(length(step) <= maxCarry) {
		return
	}
	e.from = *was
	e.v, e.w = scale(step, 1/dt), rotationOf(was.rot, e.rot, dt)
}

// link lists, for each body, what its joints keep it from colliding with.
func (d *dynamics) link() {
	n := int32(0)
	each := func(f func(b *body, o *jointEnd)) {
		for i := range d.joints {
			j := &d.joints[i]
			for e := range j.ends {
				b := j.ends[e].i
				if b < 0 {
					continue
				}
				d.bodies[b].joined = true
				if !j.def.Collide {
					f(&d.bodies[b], &j.ends[1-e])
				}
			}
		}
	}
	each(func(b *body, _ *jointEnd) { b.links += 2 })
	for i := range d.bodies {
		b := &d.bodies[i]
		b.linkAt, n, b.links = n, n+b.links, 0
	}
	d.links = slices.Grow(d.links[:0], int(n))[:n]
	each(func(b *body, o *jointEnd) {
		d.links[b.linkAt+b.links], d.links[b.linkAt+b.links+1] = o.id, o.body
		b.links += 2
	})
}

// apart reports whether a joint keeps body b from colliding with an entity.
func (d *dynamics) apart(b *body, id uuid.UUID) bool {
	return b.links > 0 && slices.Contains(d.links[b.linkAt:b.linkAt+b.links], id)
}

// rouseJoined reports whether a joint connects a sleeping body to one that
// is awake.
func (d *dynamics) rouseJoined() bool {
	for i := range d.joints {
		a, b := d.joints[i].ends[0].i, d.joints[i].ends[1].i
		if a >= 0 && b >= 0 && d.bodies[a].asleep != d.bodies[b].asleep {
			return true
		}
	}
	return false
}

// pinUp makes the solver's part of the joints that hold an awake body, and
// the slots of their ends without one.
func (d *dynamics) pinUp(dt float32) {
	d.pins = d.pins[:0]
	still := int32(len(d.slots) - 1)
	d.knots = slices.Grow(d.knots[:0], len(d.bodies))[:len(d.bodies)]
	clear(d.knots)
	for i := range d.joints {
		for _, end := range d.joints[i].ends {
			if end.i >= 0 && d.joints[i].def.Kind != physics.JointDistance {
				d.knots[end.i]++
			}
		}
	}
	for i := range d.joints {
		j := &d.joints[i]
		if b := max(j.ends[0].i, j.ends[1].i); d.bodies[b].asleep {
			continue
		}
		d.pins = append(d.pins, pin{j: int32(i)})
		k := &d.pins[len(d.pins)-1]
		for e := range j.ends {
			end := &j.ends[e]
			switch {
			case end.i >= 0:
				k.s[e] = end.i
			case end.v == (vec3{}) && end.w == (vec3{}):
				k.s[e] = still
			default:
				k.s[e] = int32(len(d.slots))
				d.slots = append(d.slots, slot{dq: quat{W: 1}, v: end.v, w: end.w})
			}
		}
		k.prepare(d, j, dt/substeps)
	}
}

// tear breaks the joints that carried more than they withstand.
func (d *dynamics) tear(dt float32) {
	for i := range d.pins {
		k := &d.pins[i]
		j := &d.joints[k.j]
		if !finite3(j.pull) || !finite3(j.turn) || !finite3(j.lean) || !finite(j.motor+j.low+j.high) {
			j.pull, j.turn, j.lean, j.motor, j.low, j.high = vec3{}, vec3{}, vec3{}, 0, 0, 0
		}
		force, torque := length(k.force)/dt, length(k.torque)/dt
		if (j.def.BreakForce > 0 && force > j.def.BreakForce) || (j.def.BreakTorque > 0 && torque > j.def.BreakTorque) {
			d.breaks = append(d.breaks, physics.JointBreak{Joint: j.id, Other: j.def.Other, Force: force, Torque: torque})
			j.def.Broken = true
		}
	}
}

// writeJoints marks the joints that broke.
func (p *Plugin) writeJoints() {
	d := &p.sp.d
	if len(d.breaks) == 0 {
		return
	}
	for i := range d.joints {
		if d.joints[i].def.Broken {
			p.joints.Get(p.hinged[i].e).Broken = true
		}
	}
}

// RefusedJoints implements [physics.Space].
func (sp *space) RefusedJoints() []physics.RefusedJoint { return sp.d.loose }

// Breaks implements [physics.Space].
func (sp *space) Breaks() []physics.JointBreak { return sp.d.breaks }

// wrap returns the angle a, or one a whole turn from it, within half a turn
// of mid.
func wrap(a, mid float32) float32 {
	switch {
	case a-mid > math.Pi:
		return a - 2*math.Pi
	case a-mid < -math.Pi:
		return a + 2*math.Pi
	}
	return a
}
