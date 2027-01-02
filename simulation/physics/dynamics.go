//god3:sim

package physics

import (
	"cmp"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

const (
	maxSpeed    = 1000 // m/s
	maxSpin     = 100  // rad/s
	sleepSpeed  = 0.05 // m/s, of the fastest point of a body
	sleepAfter  = 0.5  // s
	shoveForce  = 500  // N, of a character against a body
	maxCarry    = 2    // m, a kinematic collider that moved farther in a tick jumped
	standingOn  = 0.7  // the cosine from which a character stands on a body
	meetingSpan = 0.5  // the share of a body's thickness that moves untested
	stuck       = 1e-4 // m, what goes less far before it meets something was there
	jointSpan   = 2    // and how many of them ahead a body with joints sees its contacts
)

// dynamics is the rigid-body part of a [space]: the bodies, the contacts
// that last from tick to tick, and the scratch of a step.
//
//god3:world
type dynamics struct {
	gravity, gravityWas vec3

	bodies, was         []body     // by ID
	cache, old          []manifold // by body, then bodies, obstacles, statics and grounds, each by ID
	obst, obstWas       []shape    // kinematic colliders and characters after the last step, by ID
	pending             []request
	touch, touchWas     []touching
	contacts            []physics.ContactEvent
	refused, refusedWas []physics.Refused
	changed             bool    // bodies came or went since the last events
	joints              []joint // of the last step, by ID
	loose, looseWas     []physics.RefusedJoint
	breaks              []physics.JointBreak

	// Scratch.
	settled         bool     // nothing moved this step
	correctVelocity bool     // a sleeping body's input velocity was sanitized
	pushed          []wrench // per body, the forces of the step; empty if none
	stir            []span
	merged          []shape
	slots           []slot // the bodies, the obstacles, then what never moves
	solid           []shape
	solidAt         []int32 // each solid's slot
	centers         []vec3  // each obstacle slot's centre of rotation
	margins         []float32
	ends            []end
	pairs           []uint64 // body, other body
	blocked         []uint64 // body, solid
	one             []int32
	chars           []int32
	found           patches
	active          []int32 // indices in cache
	group           []int32 // union-find over bodies
	restless        []bool  // per group
	next            []joint // the joints as the components have them now
	pins            []pin
	knots           []int32     // how many joints hold each body; scratch
	links           []uuid.UUID // per body, what its joints keep it apart from
}

type span struct{ lo, hi vec3 }

func boundsOf(s *shape) span { return span{s.lo, s.hi} }

// request is an impulse, a force, a torque or a wake call waiting for the
// next step.
type request struct {
	body           uuid.UUID
	impulse, point vec3 // a force's or a torque's value is in impulse
	kind           requestKind
}

type requestKind uint8

const (
	impulseRequest requestKind = iota
	wakeRequest
	forceRequest   // at the centre of mass
	forceAtRequest // at point
	torqueRequest
)

// wrench is the force and the torque, about the centre of mass, on a body
// during one step.
type wrench struct{ force, torque vec3 }

// touching is a pair in contact, and what its event says.
type touching struct {
	body, other   uuid.UUID
	point, normal vec3
	impulse, peak float32
	awake         bool
}

// end is a body's padded bounds in the sweep over the broad axis.
type end struct {
	span
	i      int32
	asleep bool
}

// clone copies what lasts from step to step.
func (d *dynamics) clone() dynamics {
	return dynamics{
		gravity: d.gravity, gravityWas: d.gravityWas,
		bodies: slices.Clone(d.bodies), cache: slices.Clone(d.cache), obst: slices.Clone(d.obst),
		pending: slices.Clone(d.pending), touch: slices.Clone(d.touch), refused: slices.Clone(d.refused),
		joints: slices.Clone(d.joints), loose: slices.Clone(d.loose), changed: d.changed,
	}
}

// hash adds the state the components do not hold to the world's state
// hash. A world that never had a rigid body adds nothing.
func (d *dynamics) hash(h *core.StateHasher) {
	if len(d.bodies) == 0 && len(d.pending) == 0 && len(d.touch) == 0 && d.gravity == vec3(physics.DefaultGravity()) {
		return
	}
	vec := func(v vec3) {
		h.Float32(v[0])
		h.Float32(v[1])
		h.Float32(v[2])
	}
	vec(d.gravity)
	h.Uint64(uint64(len(d.bodies)))
	for i := range d.bodies {
		h.UUID(d.bodies[i].id)
		h.Float32(d.bodies[i].still)
	}
	h.Uint64(uint64(len(d.cache)))
	for i := range d.cache {
		m := &d.cache[i]
		h.UUID(m.a)
		h.UUID(m.b)
		vec(m.n)
		for k := range m.count {
			c := &m.pts[k]
			vec(c.onA)
			vec(c.onB)
			h.Float32(c.normal)
			vec(c.friction)
		}
	}
	h.Uint64(uint64(len(d.touch)))
	for i := range d.touch {
		h.UUID(d.touch[i].body)
		h.UUID(d.touch[i].other)
	}
	h.Uint64(uint64(len(d.pending)))
	for i := range d.pending {
		h.UUID(d.pending[i].body)
		vec(d.pending[i].impulse)
		vec(d.pending[i].point)
		if k := d.pending[i].kind; k >= forceRequest {
			h.Uint64(uint64(k))
		}
	}
	if len(d.joints) == 0 {
		return
	}
	h.Uint64(uint64(len(d.joints)))
	for i := range d.joints {
		j := &d.joints[i]
		h.UUID(j.id)
		vec(j.pull)
		vec(j.turn)
		vec(j.lean)
		h.Float32(j.motor)
		h.Float32(j.low)
		h.Float32(j.high)
		for e := range j.ends {
			if end := &j.ends[e]; end.i < 0 && end.id != (uuid.UUID{}) {
				vec(end.at)
				vec(end.arm)
				h.Float32(end.rot.W)
				vec(end.rot.V)
			}
		}
	}
}

// Contacts implements [physics.Space].
func (sp *space) Contacts() []physics.ContactEvent { return sp.d.contacts }

// Refused implements [physics.Space].
func (sp *space) Refused() []physics.Refused { return sp.d.refused }

// Gravity implements [physics.Space].
func (sp *space) Gravity() mgl32.Vec3 { return sp.d.gravity }

// SetGravity implements [physics.Space].
func (sp *space) SetGravity(g mgl32.Vec3) error {
	if !finite3(g) {
		return core.Codef(core.CodeInvalid, "physics: gravity %v is not finite", g)
	}
	sp.d.gravity = g
	return nil
}

// ApplyImpulse implements [physics.Space].
func (sp *space) ApplyImpulse(body uuid.UUID, impulse, point mgl32.Vec3) error {
	if !finite3(impulse) || !finite3(point) {
		return core.Codef(core.CodeInvalid, "physics: impulse %v at %v on %s is not finite", impulse, point, body)
	}
	sp.d.pending = append(sp.d.pending, request{body: body, impulse: impulse, point: point})
	return nil
}

// ApplyForce implements [physics.Space].
func (sp *space) ApplyForce(body uuid.UUID, force mgl32.Vec3) error {
	if !finite3(force) {
		return core.Codef(core.CodeInvalid, "physics: force %v on %s is not finite", force, body)
	}
	sp.d.pending = append(sp.d.pending, request{body: body, impulse: force, kind: forceRequest})
	return nil
}

// ApplyForceAt implements [physics.Space].
func (sp *space) ApplyForceAt(body uuid.UUID, force, point mgl32.Vec3) error {
	if !finite3(force) || !finite3(point) {
		return core.Codef(core.CodeInvalid, "physics: force %v at %v on %s is not finite", force, point, body)
	}
	sp.d.pending = append(sp.d.pending, request{body: body, impulse: force, point: point, kind: forceAtRequest})
	return nil
}

// ApplyTorque implements [physics.Space].
func (sp *space) ApplyTorque(body uuid.UUID, torque mgl32.Vec3) error {
	if !finite3(torque) {
		return core.Codef(core.CodeInvalid, "physics: torque %v on %s is not finite", torque, body)
	}
	sp.d.pending = append(sp.d.pending, request{body: body, impulse: torque, kind: torqueRequest})
	return nil
}

// Wake implements [physics.Space].
func (sp *space) Wake(body uuid.UUID) {
	sp.d.pending = append(sp.d.pending, request{body: body, kind: wakeRequest})
}

// hold is a step that does not simulate. It has no contact events and no
// breaks, and forgets the forces and torques waiting for it: they were for
// that step alone. Impulses and wake calls wait.
func (d *dynamics) hold() {
	d.contacts, d.breaks = d.contacts[:0], d.breaks[:0]
	d.pending = slices.DeleteFunc(d.pending, func(r request) bool { return r.kind >= forceRequest })
}

// take applies the requests of gameplay to the bodies: impulses at once,
// forces and torques into d.pushed, for the substeps.
func (d *dynamics) take() {
	d.pushed = d.pushed[:0]
	for _, r := range d.pending {
		i := d.index(r.body)
		if i < 0 {
			continue
		}
		b := &d.bodies[i]
		b.asleep = false
		if b.fixed {
			continue
		}
		switch r.kind {
		case impulseRequest:
			b.impulse(r.impulse, sub(r.point, b.com))
		case forceRequest, forceAtRequest, torqueRequest:
			if len(d.pushed) == 0 {
				d.pushed = slices.Grow(d.pushed, len(d.bodies))[:len(d.bodies)]
				clear(d.pushed)
			}
			w := &d.pushed[i]
			switch r.kind {
			case torqueRequest:
				w.torque = add(w.torque, r.impulse)
			case forceAtRequest:
				w.torque = add(w.torque, cross(sub(r.point, b.com), r.impulse))
				fallthrough
			default:
				w.force = add(w.force, r.impulse)
			}
		}
	}
	d.pending = d.pending[:0]
}

// simulate advances the rigid bodies by dt, after the characters moved.
func (sp *space) simulate(dt float32) {
	d := &sp.d
	d.settled = true
	d.contacts, d.breaks = d.contacts[:0], d.breaks[:0]
	if sp.compoundChanged {
		// Supports may have moved or disappeared without changing any
		// box bounds. Rebuild contacts, including those of sleeping piles.
		for i := range d.bodies {
			b := &d.bodies[i]
			b.asleep, b.still, b.first, b.count = false, 0, 0, 0
		}
		d.cache = d.cache[:0]
		sp.compoundChanged = false
	}
	d.take()
	if len(d.bodies) == 0 {
		d.cache, d.obst, d.joints = d.cache[:0], d.obst[:0], d.joints[:0]
		d.events()
		return
	}
	d.obstacles(sp, dt)
	d.join(dt)
	awake, woken := false, false
	for i := range d.bodies {
		b := &d.bodies[i]
		d.stirred(b)
		b.endPos, b.endRot, b.moved = b.pos, b.rot, false
		awake = awake || !b.asleep
		woken = woken || (b.slept && !b.asleep)
	}
	if !awake && !d.changed {
		return
	}
	d.settled = false
	d.link()
	d.broad(sp, dt, woken || d.rouseJoined())
	d.narrow(sp, dt/substeps)
	d.pinUp(dt)
	d.solve(dt)
	d.tear(dt)
	d.move(sp)
	d.rest(sp, dt)
	d.events()
}

// stirred wakes b if something changed beside it.
func (d *dynamics) stirred(b *body) {
	pad := vec3{ahead, ahead, ahead}
	for k := 0; k < len(d.stir) && b.asleep; k++ {
		b.asleep = !overlaps(d.stir[k].lo, d.stir[k].hi, sub(b.sh.lo, pad), add(b.sh.hi, pad))
	}
}

// obstacles lists the kinematic colliders and characters as the solver
// sees them: a collider where it was before this tick, with the velocity
// that takes it to where it is, and a character where it now is. Bodies
// near one that changed are woken.
func (d *dynamics) obstacles(sp *space, dt float32) {
	d.obst, d.obstWas = d.obstWas[:0], d.obst
	for i, k := 0, 0; i < len(sp.dyn); i++ {
		for k < len(d.bodies) && compareUUID(d.bodies[k].id, sp.dyn[i].id) < 0 {
			k++
		}
		if sp.dyn[i].layer == 0 {
			continue // nothing meets it, so it wakes nothing either
		}
		if k == len(d.bodies) || d.bodies[k].id != sp.dyn[i].id {
			d.obst = append(d.obst, sp.dyn[i])
		}
	}
	d.solid, d.solidAt, d.margins, d.centers = d.solid[:0], d.solidAt[:0], d.margins[:0], d.centers[:0]
	d.slots = slices.Grow(d.slots[:0], len(d.bodies))[:len(d.bodies)]
	clear(d.slots)
	w := 0
	for i := 0; i < len(d.obst); {
		j := runEnd(d.obst, i)
		now := d.obst[i:j]
		i = j
		for w < len(d.obstWas) && compareUUID(d.obstWas[w].id, now[0].id) < 0 {
			d.stir = append(d.stir, boundsOf(&d.obstWas[w]))
			w++
		}
		var was []shape
		if w < len(d.obstWas) && d.obstWas[w].id == now[0].id {
			e := runEnd(d.obstWas, w)
			was, w = d.obstWas[w:e], e
		}
		same := slices.Equal(now, was)
		if !same {
			d.stir = append(d.stir, hullOf(now))
			if len(was) > 0 {
				d.stir = append(d.stir, hullOf(was))
			}
		}
		s := slot{dq: quat{W: 1}}
		var center vec3
		margin := float32(0)
		from := now
		if !same && len(was) == len(now) && !now[0].char {
			if v, w, c, ok := sp.carry(now[0].id, dt); ok {
				s.v, s.w, center, from = v, w, c, was
				b := hullOf(was)
				far := length(sub(b.hi, b.lo))
				margin = float32((length(v) + float32(length(w)*far)) * dt)
			}
		}
		at := int32(len(d.slots))
		d.slots, d.centers = append(d.slots, s), append(d.centers, center)
		for k := range from {
			sh := from[k]
			if sh.char {
				// Bodies keep the skin's distance, so that a character does
				// not find one inside itself and back away from it.
				sh.radius += skin + slop
			}
			pad := vec3{margin, margin, margin}
			sh.bounds()
			sh.lo, sh.hi = sub(sh.lo, pad), add(sh.hi, pad)
			d.solid, d.solidAt, d.margins = append(d.solid, sh), append(d.solidAt, at), append(d.margins, margin)
		}
	}
	for ; w < len(d.obstWas); w++ {
		d.stir = append(d.stir, boundsOf(&d.obstWas[w]))
	}
	d.slots, d.centers = append(d.slots, slot{dq: quat{W: 1}}), append(d.centers, vec3{})
}

func runEnd(list []shape, i int) int {
	j := i + 1
	for j < len(list) && list[j].id == list[i].id {
		j++
	}
	return j
}

func hullOf(run []shape) span {
	s := boundsOf(&run[0])
	for i := 1; i < len(run); i++ {
		s.lo, s.hi = vmin(s.lo, run[i].lo), vmax(s.hi, run[i].hi)
	}
	return s
}

// carry returns the velocity of a kinematic collider that moved rigidly
// since the last step, and the centre it turned about.
func (sp *space) carry(id uuid.UUID, dt float32) (v, w, center vec3, ok bool) {
	i, found := slices.BinarySearchFunc(sp.kin, shape{id: id}, byID)
	j, before := slices.BinarySearchFunc(sp.prior, shape{id: id}, byID)
	if !found || !before {
		return v, w, center, false
	}
	now, was := &sp.kin[i], &sp.prior[j]
	if now.box != was.box || now.isMesh != was.isMesh || now.mesh != was.mesh || now.rev != was.rev || now.half != was.half ||
		!now.sameSolid(was) ||
		now.radius != was.radius || abs(length(sub(now.b, now.a))-length(sub(was.b, was.a))) > samePoint {
		return v, w, center, false
	}
	to := now.center
	center = was.center
	if now.round() {
		to, center = scale(add(now.a, now.b), 0.5), scale(add(was.a, was.b), 0.5)
	}
	step := sub(to, center)
	if length(step) > maxCarry {
		return v, w, center, false
	}
	return scale(step, 1/dt), rotationOf(was.turn, now.turn, dt), center, true
}

// broad finds the pairs of bodies, and of bodies and obstacles, whose
// bounds meet, and wakes the sleeping bodies that an awake one touches.
func (d *dynamics) broad(sp *space, dt float32, woken bool) {
	gravity := length(d.gravity)
	for i := range d.bodies {
		b := &d.bodies[i]
		speed := length(b.v) + float32(gravity*abs(b.def.GravityScale)*dt)
		if len(d.pushed) > 0 {
			speed += float32(length(d.pushed[i].force) * b.invMass * dt)
		}
		span := float32(meetingSpan)
		if b.joined {
			span = jointSpan
		}
		b.margin = clamp(float32(speed*dt), ahead, max(ahead, float32(span*b.small)))
	}
	if woken {
		d.rousePiles()
	}
	axis := d.broadAxis()
	d.ends = d.ends[:0]
	widest := float32(0)
	for i := range d.bodies {
		b := &d.bodies[i]
		pad := vec3{b.margin, b.margin, b.margin}
		e := end{span: span{sub(b.sh.lo, pad), add(b.sh.hi, pad)}, i: int32(i), asleep: b.asleep}
		widest = max(widest, e.hi[axis]-e.lo[axis])
		d.ends = append(d.ends, e)
	}
	slices.SortFunc(d.ends, func(a, b end) int {
		if c := cmp.Compare(a.lo[axis], b.lo[axis]); c != 0 {
			return c
		}
		return cmp.Compare(a.i, b.i)
	})
	for {
		d.pairs = d.pairs[:0]
		for i := range d.ends {
			a := &d.ends[i]
			for j := i + 1; j < len(d.ends); j++ {
				b := &d.ends[j]
				if b.lo[axis] > a.hi[axis] {
					break
				}
				if (a.asleep && b.asleep) || !overlaps(a.lo, a.hi, b.lo, b.hi) {
					continue
				}
				sa, sb := &d.bodies[a.i].sh, &d.bodies[b.i].sh
				if sa.layer&sb.mask != 0 && sb.layer&sa.mask != 0 && !d.apart(&d.bodies[a.i], sb.id) {
					d.pairs = append(d.pairs, uint64(min(a.i, b.i))<<32|uint64(max(a.i, b.i)))
				}
			}
		}
		slices.Sort(d.pairs)
		if !d.rouse(sp) {
			d.against(axis, widest)
			return
		}
		d.rousePiles()
		// Waking changes eligibility, never the bounds or their order.
		for i := range d.ends {
			e := &d.ends[i]
			e.asleep = d.bodies[e.i].asleep
		}
	}
}

// broadAxis returns the axis along which the bodies are most spread out.
func (d *dynamics) broadAxis() int {
	lo, hi := d.bodies[0].com, d.bodies[0].com
	for i := range d.bodies {
		lo, hi = vmin(lo, d.bodies[i].com), vmax(hi, d.bodies[i].com)
	}
	s := sub(hi, lo)
	switch max(s[0], s[1], s[2]) {
	case s[0]:
		return 0
	case s[2]:
		return 2
	}
	return 1
}

// rouse wakes the sleeping bodies that awake ones touch. It reports whether
// it woke any, for then their own pairs are missing.
func (d *dynamics) rouse(sp *space) bool {
	woke := false
	for _, p := range d.pairs {
		a, b := &d.bodies[p>>32], &d.bodies[uint32(p)]
		if a.asleep == b.asleep {
			continue
		}
		d.found.count = 0
		if !sp.compoundPair(&a.sh, &b.sh, a.margin+b.margin) {
			d.found.pair(&a.sh, &b.sh, a.margin+b.margin)
		}
		if d.found.count > 0 {
			a.asleep, b.asleep = false, false
			woke = true
		}
	}
	return woke
}

// rousePiles wakes what is connected to an awake body by the contacts it
// fell asleep with or by joints, so that a pile or a chain wakes at once.
func (d *dynamics) rousePiles() {
	d.single()
	for i := range d.bodies {
		a := &d.bodies[i]
		for k := a.first; k < a.first+a.count; k++ {
			if m := &d.cache[k]; m.paired {
				if b := d.index(m.b); b >= 0 {
					d.tie(int32(i), b)
				}
			}
		}
	}
	d.tieJoined()
	for i := range d.bodies {
		if !d.bodies[i].asleep {
			d.restless[d.root(int32(i))] = true
		}
	}
	for i := range d.bodies {
		if d.restless[d.root(int32(i))] {
			d.bodies[i].asleep = false
		}
	}
}

// single makes a group of each body.
func (d *dynamics) single() {
	d.group, d.restless = d.group[:0], d.restless[:0]
	for i := range d.bodies {
		d.group, d.restless = append(d.group, int32(i)), append(d.restless, false)
	}
}

// tie puts two bodies in one group.
func (d *dynamics) tie(i, j int32) {
	a, b := d.root(i), d.root(j)
	d.group[max(a, b)] = min(a, b)
}

func (d *dynamics) tieJoined() {
	for i := range d.joints {
		if a, b := d.joints[i].ends[0].i, d.joints[i].ends[1].i; a >= 0 && b >= 0 {
			d.tie(a, b)
		}
	}
}

// against finds the pairs of awake bodies and obstacles.
func (d *dynamics) against(axis int, widest float32) {
	d.blocked = d.blocked[:0]
	for k := range d.solid {
		s := &d.solid[k]
		from, _ := slices.BinarySearchFunc(d.ends, s.lo[axis]-widest, func(e end, x float32) int { return cmp.Compare(e.lo[axis], x) })
		for i := from; i < len(d.ends) && d.ends[i].lo[axis] <= s.hi[axis]; i++ {
			e := &d.ends[i]
			if !d.bodies[e.i].asleep && overlaps(e.lo, e.hi, s.lo, s.hi) && d.bodies[e.i].sh.mask&s.layer != 0 &&
				!d.apart(&d.bodies[e.i], s.id) {
				d.blocked = append(d.blocked, uint64(e.i)<<32|uint64(k))
			}
		}
	}
	slices.Sort(d.blocked)
}

// partner is what a manifold's body touches.
type partner struct {
	id               uuid.UUID
	slot             int32
	center           vec3
	rot              quat
	friction, bounce float32
	paired           bool
}

// narrow rebuilds the manifolds of the awake bodies and keeps those of the
// sleeping ones.
func (d *dynamics) narrow(sp *space, h float32) {
	d.cache, d.old = d.old[:0], d.cache
	d.active = d.active[:0]
	np, nb := 0, 0
	for i := range d.bodies {
		b := &d.bodies[i]
		// A sleeping body's pairs do not touch, or rouse had woken it.
		for np < len(d.pairs) && int(d.pairs[np]>>32) < i {
			np++
		}
		old := d.old[b.first : b.first+b.count]
		b.first = int32(len(d.cache))
		if b.asleep {
			d.cache = append(d.cache, old...)
			continue
		}
		if b.slept {
			b.still = 0
		}
		s := &d.slots[i]
		*s = slot{dq: quat{W: 1}}
		if !b.fixed {
			s.v, s.w, s.im = b.v, b.w, b.invMass
			// Gravity and damping stay constant throughout the substeps.
			// Torques still use the current inverse inertia on each pass.
			s.gravity = scale(d.gravity, float32(b.def.GravityScale*h))
			s.linear = 1 / (1 + float32(b.def.LinearDamping*h))
			s.angular = 1 / (1 + float32(b.def.AngularDamping*h))
			for axis := range 3 {
				var u vec3
				u[axis] = 1
				s.inv[axis] = b.turned(u)
			}
		}
		for ; np < len(d.pairs) && int(d.pairs[np]>>32) == i; np++ {
			j := uint32(d.pairs[np])
			o := &d.bodies[j]
			d.found.count = 0
			if !sp.compoundPair(&b.sh, &o.sh, b.margin+o.margin) {
				d.found.pair(&b.sh, &o.sh, b.margin+o.margin)
			}
			d.keep(b, i, old, partner{
				id: o.id, slot: int32(j), center: o.com, rot: o.rot, paired: true,
				friction: sqrt(float32(b.def.Friction * o.def.Friction)), bounce: max(b.def.Restitution, o.def.Restitution),
			})
		}
		with := partner{rot: quat{W: 1}, friction: b.def.Friction, bounce: b.def.Restitution}
		for nb < len(d.blocked) && int(d.blocked[nb]>>32) == i {
			k := uint32(d.blocked[nb])
			d.one = d.one[:0]
			for ; nb < len(d.blocked) && int(d.blocked[nb]>>32) == i && d.solidAt[uint32(d.blocked[nb])] == d.solidAt[k]; nb++ {
				d.one = append(d.one, int32(uint32(d.blocked[nb])))
			}
			d.found.count = 0
			if parts := sp.parts(&b.sh); len(parts) > 0 && (&d.solid[k]).tri {
				d.found.meshParts(&b.sh, parts, trail{d.solid, d.one}, b.margin+d.margins[k])
			} else if !sp.compoundPair(&b.sh, &d.solid[k], b.margin+d.margins[k]) {
				d.found.collide(&b.sh, trail{d.solid, d.one}, b.margin+d.margins[k])
			}
			o := with
			o.id, o.slot, o.center = d.solid[k].id, d.solidAt[k], d.centers[int(d.solidAt[k])-len(d.bodies)]
			if d.solid[k].char {
				o.friction = 0
				d.found.dropUnderfoot()
			}
			d.keep(b, i, old, o)
		}
		pad := vec3{b.margin, b.margin, b.margin}
		d.one = sp.tree.overlap(sp.statics, sub(b.sh.lo, pad), add(b.sh.hi, pad), d.one[:0])
		slices.Sort(d.one)
		for k, e := 0, 0; k < len(d.one); k = e {
			o := &sp.statics[d.one[k]]
			for e = k + 1; e < len(d.one) && sp.statics[d.one[e]].id == o.id; {
				e++
			}
			if o.layer&b.sh.mask == 0 || d.apart(b, o.id) {
				continue
			}
			d.found.count = 0
			if parts := sp.parts(&b.sh); len(parts) > 0 && (o).tri {
				d.found.meshParts(&b.sh, parts, trail{sp.statics, d.one[k:e]}, b.margin)
			} else if !sp.compoundPair(&b.sh, o, b.margin) {
				d.found.collide(&b.sh, trail{sp.statics, d.one[k:e]}, b.margin)
			}
			with.id, with.slot = o.id, int32(len(d.slots)-1)
			d.keep(b, i, old, with)
		}
		if len(sp.grounds) > 0 {
			d.tread(sp, b, i, old, with)
		}
		b.count = int32(len(d.cache)) - b.first
	}
}

// dropUnderfoot drops the contacts of a body a character stands on: the
// body may lift the character, which steps out of it, and is not pinned.
func (s *patches) dropUnderfoot() {
	k := 0
	for i := range s.count {
		if s.list[i].n[1] >= -standingOn {
			s.list[k] = s.list[i]
			k++
		}
	}
	s.count = k
}

// anchorDistance2 compares two contact anchors without copying the vectors.
func anchorDistance2(a, b *vec3) float32 {
	x, y, z := a[0]-b[0], a[1]-b[1], a[2]-b[2]
	return float32(x*x) + float32(y*y) + float32(z*z)
}

// keep turns the points found into manifolds of body i, which go on with
// the impulses of the old ones at the same places.
func (d *dynamics) keep(b *body, i int, old []manifold, with partner) {
	near := min(ahead, float32(0.25*b.small))
	for k := range d.found.count {
		t := &d.found.list[k]
		t.reduce()
		d.active = append(d.active, int32(len(d.cache)))
		d.cache = append(d.cache, manifold{
			a: b.id, b: with.id, ia: int32(i), ib: with.slot, n: t.n, count: int32(t.count),
			friction: with.friction, bounce: with.bounce, paired: with.paired,
		})
		m := &d.cache[len(d.cache)-1]
		for p := range t.count {
			c := &m.pts[p]
			c.p, c.gap = t.pts[p].p, t.pts[p].sep
			c.ra, c.rb = sub(c.p, b.com), sub(c.p, with.center)
			c.onA, c.onB = unrotate(b.rot, c.ra), unrotate(with.rot, c.rb)
			var from *contactPoint
			best := float32(near * near)
			for o := range old {
				w := &old[o]
				if w.b != m.b || dot(w.n, m.n) < 0.9 {
					continue
				}
				for q := range w.count {
					x := &w.pts[q]
					if x.taken {
						continue
					}
					if e := min(anchorDistance2(&x.onA, &c.onA), anchorDistance2(&x.onB, &c.onB)); e < best {
						best, from = e, x
					}
				}
			}
			if from != nil {
				from.taken = true
				c.normal = from.normal
				if with.friction > 0 { // without, the solver has no cone to bring it back into
					c.friction = from.friction
				}
			}
		}
	}
}

// move takes the solver's results to the bodies, and stops a fast one at
// the first thing it would have gone through.
func (d *dynamics) move(sp *space) {
	for i := range d.bodies {
		b, s := &d.bodies[i], &d.slots[i]
		if b.asleep || b.fixed {
			continue
		}
		if !finite3(s.dp) || !finite3(s.v) || !finite3(s.w) {
			b.v, b.w = vec3{}, vec3{} // hopeless input: stay, at rest
			s.dp = vec3{}
			continue
		}
		b.setVelocity(s.v, s.w)
		b.place(sp, add(b.com, s.dp), normQuat(mulQuat(s.dq, b.rot)))
	}
	d.compoundCCD(sp)
	for i := range d.bodies {
		b := &d.bodies[i]
		if b.asleep || b.fixed || !d.fast(i) || len(sp.parts(&b.sh)) > 0 {
			continue
		}
		dir, l := normalize(d.slots[i].dp)
		limit := l
		if len(sp.compounds) > 0 {
			limit *= b.fraction
		}
		h := sp.meet(b, dir, limit)
		if !h.hit {
			continue
		}
		t := h.dist / l
		for k := 0; h.hit && h.dist < stuck && k < 3; k++ {
			// Its centre is at a wall it reaches through. It goes on along
			// that, or it would hang there with the speed it gains.
			b.v = clip(b.v, h.normal)
			t = 1
			if dir, limit = normalize(clip(scale(dir, limit), h.normal)); limit == 0 {
				break
			}
			h = sp.meet(b, dir, limit)
		}
		to := b.endRot
		if float32(to.W*b.rot.W)+dot(to.V, b.rot.V) < 0 {
			to = quat{W: -to.W, V: neg(to.V)}
		}
		rot := quat{W: b.rot.W + float32((to.W-b.rot.W)*t), V: madd(b.rot.V, sub(to.V, b.rot.V), t)}
		b.place(sp, madd(b.com, dir, h.dist), normQuat(rot))
	}
}

// fast reports whether body i moved so far in this step that it could have
// gone through something before any contact was seen.
func (d *dynamics) fast(i int) bool {
	return length(d.slots[i].dp) > float32(meetingSpan*d.bodies[i].small)
}

// meet sweeps the core of a body, what is well inside it around its longest
// axis, over the way it went: the surface itself would catch on the seams
// of a floor it rolls on. Against what the core is in already,
// such as a wall that a spinning rod reaches through, only its centre is
// swept: whatever happens that stays on its side. So it is for a body with
// joints, which would come apart if one were stopped for a touch. Of a
// compound the core of each part is swept: any of them may lead.
func (sp *space) meet(b *body, dir vec3, dist float32) sweepHit {
	r := b.small - clamp(float32(0.25*b.small), 0.015, float32(0.5*b.small))
	p, q := b.sh.a, b.sh.b
	switch {
	case b.sh.cvx != nil:
		p, q = b.com, b.com
	case b.sh.parts != nil:
		if !b.joined {
			h := sweepHit{dist: dist}
			for i := range b.sh.parts.parts {
				c, r := b.sh.coreOf(i)
				if m := sp.meetCore(b, c, c, r, dir, h.dist); m.hit {
					h = m
				}
			}
			return h
		}
		_, r = b.sh.coreOf(b.sh.parts.core)
	case b.sh.box:
		h := frame(&b.sh)
		long := 0
		for i := range 3 {
			if h.h[i] > h.h[long] {
				long = i
			}
		}
		arm := scale(h.ax[long], h.h[long]-r)
		p, q = sub(h.c, arm), add(h.c, arm)
	}
	if b.joined {
		p, q = b.com, b.com
	}
	return sp.meetCore(b, p, q, r, dir, dist)
}

// coreOf returns the centre of part i of the compound s and the radius of
// what is well inside it.
func (s *shape) coreOf(i int) (vec3, float32) {
	part := s.partOf(i)
	c, t := part.center, part.thickness()
	if part.round() {
		c = scale(add(part.a, part.b), 0.5)
	}
	return c, t - clamp(float32(0.25*t), 0.015, float32(0.5*t))
}

// meetCore is meet for the core p-q of radius r.
func (sp *space) meetCore(b *body, p, q vec3, r float32, dir vec3, dist float32) sweepHit {
	lo, hi := sweptBounds(p, q, r, dir, dist)
	sp.candidates(lo, hi, b.sh.mask, b.id)
	d := &sp.d
	k := 0
	d.one, d.chars = d.one[:0], d.chars[:0]
	for _, i := range sp.cand {
		s := sp.at(i)
		if d.apart(b, s.id) || len(sp.parts(s)) > 0 {
			continue
		}
		if s.char && s.distance(p, q, b.small).dist > 1.5*skin {
			d.chars = append(d.chars, i) // has no seams, and steps back from what is inside it
			continue
		}
		if int(i) >= len(sp.statics) && !s.char {
			if o := d.find(s.id); o != nil && (s.mask&b.sh.layer == 0 || length(sub(o.endPos, o.pos)) > float32(meetingSpan*o.small)) {
				continue
			}
		}
		switch {
		case s.distance(p, q, r).dist > 1.5*skin:
			sp.cand[k] = i
			k++
		case s.distance(b.com, b.com, 0).dist > 0:
			d.one = append(d.one, i)
		}
	}
	sp.cand = sp.cand[:k]
	h := sp.advance(p, q, r, dir, dist, uuid.UUID{})
	if len(d.one) > 0 {
		sp.cand = append(sp.cand[:0], d.one...)
		if m := sp.advance(b.com, b.com, 0, dir, h.dist, uuid.UUID{}); m.hit {
			h = m
		}
	}
	if len(d.chars) > 0 {
		sp.cand = append(sp.cand[:0], d.chars...)
		if m := sp.advance(p, q, b.small, dir, h.dist, uuid.UUID{}); m.hit {
			h = m
		}
	}
	if len(sp.grounds) > 0 {
		h = sp.meetGrounds(b, p, q, r, dir, h)
	}
	return h
}

// place sets where the step leaves the body, by its centre of mass, and
// the shape that the queries see.
func (b *body) place(sp *space, com vec3, rot quat) {
	b.endPos, b.endRot, b.moved = sub(com, rotate(rot, b.off)), rot, true
	sh := &sp.dyn[b.dyn]
	if !sh.round() {
		sh.center, sh.rot = com, rot
		if b.centroid != (vec3{}) {
			sh.center = sub(com, rotate(rot, b.centroid))
		}
	} else {
		arm := rotate(rot, unrotate(b.rot, sub(b.sh.b, b.com)))
		sh.a, sh.b = sub(com, arm), add(com, arm)
	}
	sh.bounds()
	sp.grid.update(int(b.dyn), sh)
}

// rest puts to sleep the groups of touching and joined bodies that have all
// been still for long enough.
func (d *dynamics) rest(sp *space, dt float32) {
	d.single()
	for i := range d.bodies {
		b := &d.bodies[i]
		if b.asleep {
			continue
		}
		b.still += dt
		if !b.def.CanSleep || b.fixed || length(b.v)+float32(length(b.w)*b.large) > sleepSpeed {
			b.still = 0
		}
		if len(d.pushed) > 0 && d.pushed[i] != (wrench{}) {
			b.still = 0 // what gameplay pushes is not at rest
		}
		if s := &d.slots[i]; b.joined && length(s.dp)+float32(2*length(s.dq.V)*b.large) > float32(sleepSpeed*dt) {
			b.still = 0 // a joint that was apart pulls it without leaving a speed
		}
	}
	for _, k := range d.active {
		m := &d.cache[k]
		if m.paired {
			d.tie(m.ia, m.ib)
		} else if s := &d.slots[m.ib]; s.v != (vec3{}) || s.w != (vec3{}) {
			d.bodies[m.ia].still = 0 // on something that moves
		}
	}
	d.tieJoined()
	for i := range d.pins {
		k := &d.pins[i]
		j := &d.joints[k.j]
		a, b := &d.slots[k.s[0]], &d.slots[k.s[1]]
		runs := j.def.Broken || k.runs(j, a, b)
		for e := range j.ends {
			if o := &j.ends[1-e]; j.ends[e].i >= 0 && (runs || o.v != (vec3{}) || o.w != (vec3{})) {
				d.bodies[j.ends[e].i].still = 0
			}
		}
	}
	for i := range d.bodies {
		if b := &d.bodies[i]; !b.asleep && b.still < sleepAfter {
			d.restless[d.root(int32(i))] = true
		}
	}
	for i := range d.bodies {
		b := &d.bodies[i]
		if b.asleep || d.restless[d.root(int32(i))] {
			continue
		}
		// Where it was at the start of the step, so that the next step finds
		// it where it fell asleep.
		b.asleep, b.v, b.w = true, vec3{}, vec3{}
		b.endPos, b.endRot, b.moved = b.pos, b.rot, false
		sp.dyn[b.dyn] = b.sh
		sp.grid.update(int(b.dyn), &sp.dyn[b.dyn])
	}
}

func (d *dynamics) root(i int32) int32 {
	for d.group[i] != i {
		d.group[i] = d.group[d.group[i]]
		i = d.group[i]
	}
	return i
}

func (t *touching) compare(o *touching) int {
	if c := compareUUID(t.body, o.body); c != 0 {
		return c
	}
	return compareUUID(t.other, o.other)
}

// events lists the pairs in contact and turns the difference from the last
// step's into events.
func (d *dynamics) events() {
	d.changed = false
	d.touch, d.touchWas = d.touchWas[:0], d.touch
	for i := range d.bodies {
		b := &d.bodies[i]
		for k := b.first; k < b.first+b.count; k++ {
			d.feel(&d.cache[k], !b.asleep || !b.slept)
		}
	}
	slices.SortFunc(d.touch, func(a, b touching) int { return a.compare(&b) })
	for i, j := 0, 0; i < len(d.touch) || j < len(d.touchWas); {
		c := 0
		switch {
		case i == len(d.touch):
			c = 1
		case j == len(d.touchWas):
			c = -1
		default:
			c = d.touch[i].compare(&d.touchWas[j])
		}
		if c > 0 {
			d.contacts = append(d.contacts, physics.ContactEvent{Body: d.touchWas[j].body, Other: d.touchWas[j].other, Phase: physics.TriggerExit})
			j++
			continue
		}
		t := &d.touch[i]
		i++
		phase := physics.TriggerEnter
		if c == 0 {
			phase = physics.TriggerStay
			j++
		}
		if t.awake {
			d.contacts = append(d.contacts, physics.ContactEvent{
				Body: t.body, Other: t.other, Phase: phase, Point: t.point, Normal: t.normal, Impulse: t.impulse,
			})
		}
	}
}

// feel adds a manifold that touches to the pairs in contact.
func (d *dynamics) feel(m *manifold, awake bool) {
	if awake {
		m.touching = false
		for k := range m.count {
			m.touching = m.touching || m.pts[k].sum > 0 || m.pts[k].gap <= 0
		}
	}
	if !m.touching {
		return
	}
	n := len(d.touch) - 1
	if n < 0 || d.touch[n].body != m.a || d.touch[n].other != m.b {
		d.touch = append(d.touch, touching{body: m.a, other: m.b, awake: awake})
		n++
	}
	t := &d.touch[n]
	total, hardest := float32(0), float32(-1)
	at := m.pts[0].p
	for k := range m.count {
		c := &m.pts[k]
		total += c.sum
		if c.sum > hardest {
			hardest, at = c.sum, c.p
		}
	}
	if t.normal == (vec3{}) || hardest > t.peak {
		t.point, t.normal, t.peak = at, m.n, hardest
	}
	t.impulse += total
}
