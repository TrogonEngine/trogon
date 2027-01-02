//god3:sim

package physics

import (
	"log/slog"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/exact"
)

// body is one rigid body during a step. The space keeps the last step's
// list, so that a step sees what gameplay changed in between.
type body struct {
	id       uuid.UUID
	sh       shape             // at the start of the step
	def      physics.RigidBody // the component, its runtime fields zero
	pos, com vec3              // the entity's origin and the centre of mass
	rot      quat
	off      vec3 // com from pos, in the body's frame
	centroid vec3 // com from collider centre, in the body's frame
	v, w     vec3 // world space

	invMass               float32
	inertia, invInertia   vec3    // principal, in the body's frame turned by axes; the inverse is 0 on a locked axis
	axes                  quat    // where a hull's principal axes are in the body's frame
	skew                  bool    // axes is not the identity
	products, invProducts vec3    // symmetric xy, xz and yz entries of a registered compound
	small, large          float32 // the shape's least half thickness and greatest radius
	margin                float32 // how far around the shape contacts are looked for
	still                 float32 // seconds below the sleep speed
	asleep, slept         bool    // now, and after the last step
	fixed                 bool    // a singular or missing parent freezes it
	known                 bool    // it was there in the last step
	joined                bool    // a joint at work holds it
	first, count          int32   // its manifolds in dynamics.cache
	linkAt, links         int32   // what its joints keep it apart from, in dynamics.links
	dyn                   int32   // its shape in space.dyn

	fraction float32 // compound CCD time within the tick
	endPos   vec3    // where the step leaves the entity
	endRot   quat
	moved    bool // endPos and endRot are to be written
}

// refusal returns why the body b with collider m is not simulated, or "".
func (p *Plugin) refusal(in *colliderInput, m *seenCollider, b *physics.RigidBody) string {
	least := func(x, lo float32) bool { return finite(x) && x >= lo }
	e, c, sh := in.e, &in.c, &m.sh
	switch {
	case p.store.Has(e, physics.CharacterBodyComponentID):
		return "a character cannot be a rigid body"
	case c.Trigger:
		return "a trigger cannot be a rigid body"
	case c.Shape == physics.ShapeMesh:
		return "a mesh collider cannot be a rigid body: use a hull or a compound of the mesh"
	case sh.unbuilt():
		return "the collider's mesh makes no solid: it is missing, did not load or is flat"
	case p.locals.Get(e) == nil:
		return "no world.transform"
	case !finite3(sh.lo) || !finite3(sh.hi) || !finite3(in.g.Position):
		return "the collider or the transform is not finite"
	case sh.box && !(sh.half[0] > 0 && sh.half[1] > 0 && sh.half[2] > 0), sh.round() && !(sh.radius > 0):
		return "the shape has no volume"
	case !(finite(b.Mass) && b.Mass > 0):
		return "mass must be finite and above 0"
	case !least(b.Friction, 0):
		return "friction must be finite and at least 0"
	case !least(b.Restitution, 0) || b.Restitution > 1:
		return "restitution must be between 0 and 1"
	case !least(b.LinearDamping, 0) || !least(b.AngularDamping, 0):
		return "damping must be finite and at least 0"
	case !finite(b.GravityScale):
		return "gravity_scale must be finite"
	}
	if group := p.sp.compoundFor(sh); group != nil {
		if _, _, ok := group.mass.inverse(b.Mass, b.LockRotation); !ok || !finite(1/b.Mass) {
			return "the mass does not suit the compound's size"
		}
	} else if im, in, _ := m.massOf(b.Mass, b.LockRotation != 0); !finite(im) || !finite3(in) || !finite3(inverse(in)) || !(min(in[0], in[1], in[2]) > 0) {
		return "the mass does not suit the shape's size"
	}
	return ""
}

// bodyWithoutShape refuses the rigid bodies that the collider pass does
// not see.
func (p *Plugin) bodyWithoutShape(e world.Entity) bool {
	switch {
	case p.cols.Get(e) == nil:
		p.sp.d.refuse(p.store.ID(e), "no physics.collider")
	case p.globals.Get(e) == nil:
		p.sp.d.refuse(p.store.ID(e), "no world.transform")
	}
	return true
}

func (d *dynamics) refuse(id uuid.UUID, why string) {
	d.refused = append(d.refused, physics.Refused{Body: id, Reason: why})
}

func byRefused(a, b physics.Refused) int { return compareUUID(a.Body, b.Body) }

// massOf returns the inverse mass and the principal moments of inertia of
// a shape of uniform density, and where its principal axes are. A hull or
// compound whose rotation is locked keeps the moments about its own axes.
func massOf(sh *shape, m float32, locked bool) (float32, vec3, quat) {
	one := quat{W: 1}
	var mp *massProps
	switch {
	case sh.cvx != nil:
		mp = &sh.cvx.mass
	case sh.parts != nil:
		mp = &sh.parts.mass
	case sh.box:
		h := mul(sh.half, sh.half)
		return 1 / m, scale(vec3{h[1] + h[2], h[0] + h[2], h[0] + h[1]}, m/3), one
	}
	if mp != nil {
		if locked || !mp.skew {
			return 1 / m, scale(mp.diagonal(), m), one
		}
		return 1 / m, scale(mp.moments, m), mp.axes
	}
	r, l := sh.radius, length(sub(sh.b, sh.a))
	r2 := float32(r * r)
	// A cylinder and two half spheres, by their shares of the volume.
	mc := m * l / (l + float32(r*4)/3)
	ms := m - mc
	axial := float32(mc*r2*0.5) + float32(ms*r2*0.4)
	side := float32(mc*(float32(r2/4)+float32(l*l)/12)) +
		float32(ms*(float32(r2*0.4)+float32(l*l*0.25)+float32(l*r*0.375)))
	return 1 / m, vec3{side, axial, side}, one
}

func inverse(a vec3) vec3 { return vec3{1 / a[0], 1 / a[1], 1 / a[2]} }

// mulQuat returns the rotation b, then a.
func mulQuat(a, b quat) quat {
	return quat{
		W: float32(a.W*b.W) - dot(a.V, b.V),
		V: add(madd(scale(b.V, a.W), a.V, b.W), cross(a.V, b.V)),
	}
}

func conj(q quat) quat { return quat{W: q.W, V: neg(q.V)} }

// spin returns q turned by the angular velocity w for a time h.
func spin(q quat, w vec3, h float32) quat {
	// Expand mulQuat({0, w}, q) directly into the integration step.
	// Keep the zero products for the sign of zero and round each product
	// at the same point as the vector operations.
	x, y, z := q.V[0], q.V[1], q.V[2]
	dw := float32(0*q.W) - dot(w, q.V)
	dx := (float32(0*x) + float32(w[0]*q.W)) + (float32(w[1]*z) - float32(w[2]*y))
	dy := (float32(0*y) + float32(w[1]*q.W)) + (float32(w[2]*x) - float32(w[0]*z))
	dz := (float32(0*z) + float32(w[2]*q.W)) + (float32(w[0]*y) - float32(w[1]*x))
	q.W += float32(dw * h * 0.5)
	half := h * 0.5
	q.V[0] += float32(dx * half)
	q.V[1] += float32(dy * half)
	q.V[2] += float32(dz * half)
	return normQuat(q)
}

// syncBodies turns p.refs into space.d.bodies, adds their shapes to
// space.dyn, and wakes what gameplay disturbed since the last step. p.woken
// becomes the entities whose component must say so before writeBodies.
func (p *Plugin) syncBodies() {
	sp := p.sp
	d := &sp.d
	p.woken = p.woken[:0]
	slices.SortFunc(d.refused, byRefused)
	for _, r := range d.refused {
		if i, ok := slices.BinarySearchFunc(d.refusedWas, r, byRefused); !ok || d.refusedWas[i].Reason != r.Reason {
			slog.Warn("physics: physics.body refused", "entity", r.Body, "reason", r.Reason)
		}
	}
	d.bodies, d.was = d.was[:0], d.bodies
	d.correctVelocity = false
	d.stir = d.stir[:0]
	for i := range sp.ploughed {
		d.stir = append(d.stir, sp.ploughed[i].span)
	}
	sp.ploughed = sp.ploughed[:0]
	if len(p.refs) == 0 && len(d.was) == 0 {
		return
	}
	stirTreeReady := false
	gone := func(w *body) {
		d.stir = append(d.stir, boundsOf(&w.sh))
		d.changed = true
		// Nothing sees what happens to it until it is a body again.
		if e, ok := p.store.Lookup(w.id); ok {
			if rb := p.rigid.Get(e); rb != nil && rb.Sleeping {
				p.woken = append(p.woken, e)
			}
		}
	}
	sp.bodyOrder.sort(p.refs)
	k := 0
	for _, r := range p.refs {
		for k < len(d.was) && compareUUID(d.was[k].id, r.id) < 0 {
			gone(&d.was[k])
			k++
		}
		d.bodies = append(d.bodies, body{id: r.id})
		b := &d.bodies[len(d.bodies)-1]
		p.load(r, b)
		if k == len(d.was) || d.was[k].id != r.id {
			d.changed = true
			continue
		}
		w := &d.was[k]
		k++
		b.known, b.slept, b.still, b.first, b.count = true, w.asleep, w.still, w.first, w.count
		displaced := w.asleep && !b.sh.equal(&w.sh)
		if displaced { // what rested on it or against it
			d.stir = append(d.stir, boundsOf(&w.sh))
		}
		// One that was put to sleep stays where it is, wherever it was before.
		if displaced || b.def != w.def || d.gravity != d.gravityWas {
			b.asleep = false
		}
		if b.asleep && len(sp.stirs) > 0 {
			// An awake world never queries the changed static bounds.
			if !stirTreeReady {
				sp.stirTree.rebuild(sp.stirs)
				stirTreeReady = true
			}
			pad := vec3{ahead, ahead, ahead}
			sp.cand = sp.stirTree.overlap(sp.stirs, sub(b.sh.lo, pad), add(b.sh.hi, pad), sp.cand[:0])
			b.asleep = len(sp.cand) == 0
		}
	}
	for ; k < len(d.was); k++ {
		gone(&d.was[k])
	}
	d.gravityWas = d.gravity
	if sp.loading > 0 {
		// The step holds the bodies, and the next one no longer sees what
		// changed before it: the components keep who is to wake. In the
		// list they sleep on, so that their piles wake with them.
		for i := range d.bodies {
			b := &d.bodies[i]
			d.stirred(b)
			if e := p.refs[i].e; !b.asleep && p.rigid.Get(e).Sleeping {
				p.woken = append(p.woken, e)
				b.asleep = true
			}
			b.asleep = b.asleep || b.slept
		}
	}
	sp.mergeBodies()
}

// load reads a body from its components, and the collider and transform
// the collider pass saw.
func (p *Plugin) load(r charRef, b *body) {
	e, m := r.e, &p.sp.colliders[r.at]
	in := &p.sp.inputs[r.at]
	c, g, rb := &in.c, &in.g, p.rigid.Get(e)
	b.sh = m.sh
	b.def = *rb
	b.def.LinearVelocity, b.def.AngularVelocity, b.def.Sleeping = vec3{}, vec3{}, false
	b.pos, b.off = g.Position, mul(c.Center, g.Scale)
	if b.sh.box {
		b.rot = b.sh.rot // already normalized by fromCollider
	} else {
		b.rot = normQuat(g.Rotation)
	}
	if group := p.sp.compoundFor(&b.sh); group != nil {
		b.axes = quat{W: 1}
		b.centroid = group.mass.Center
		b.off = add(b.off, b.centroid)
		b.invMass = 1 / rb.Mass
		t := group.mass.Inertia
		b.inertia = scale(vec3{t[0], t[4], t[8]}, rb.Mass)
		b.products = scale(vec3{t[1], t[2], t[5]}, rb.Mass)
		b.invInertia, b.invProducts, _ = group.mass.inverse(rb.Mass, rb.LockRotation)
	} else {
		b.invMass, b.inertia, b.axes = m.massOf(rb.Mass, rb.LockRotation != 0)
		b.skew = b.axes != quat{W: 1}
		b.invInertia = inverse(b.inertia)
		for axis := range 3 {
			if rb.LockRotation>>axis&1 == 1 {
				b.invInertia[axis] = 0
			}
		}
	}
	if b.sh.box && b.centroid == (vec3{}) {
		b.com = b.sh.center
	} else {
		b.com = add(b.pos, rotate(b.rot, b.off))
	}
	switch {
	case b.sh.cvx != nil:
		b.off = add(b.off, b.sh.cvx.mass.shift)
		b.com = add(b.pos, rotate(b.rot, b.off))
		b.small, b.large = b.sh.cvx.inner, b.sh.cvx.outer
	case b.sh.parts != nil:
		b.off = add(b.off, b.sh.parts.mass.shift)
		b.com = add(b.pos, rotate(b.rot, b.off))
		b.small, b.large = b.sh.parts.inner, b.sh.parts.outer
	case b.sh.box:
		h := b.sh.half
		b.small, b.large = min(h[0], h[1], h[2]), length(h)
		if b.centroid != (vec3{}) {
			b.large += length(b.centroid)
		}
	default:
		b.small, b.large = b.sh.radius, b.sh.radius+float32(length(sub(b.sh.b, b.sh.a))/2)
	}
	b.setVelocity(rb.LinearVelocity, rb.AngularVelocity)
	b.asleep = rb.Sleeping && rb.CanSleep && b.v == (vec3{}) && b.w == (vec3{})
	if b.asleep && (!same3(b.v, rb.LinearVelocity) || !same3(b.w, rb.AngularVelocity)) {
		p.sp.d.correctVelocity = true
	}
	_, _, ok := p.parentOf(e)
	b.fixed = !ok
}

// setVelocity sets the velocities, within range and off the locked axes.
func (b *body) setVelocity(v, w vec3) {
	b.v, b.w = vec3{}, vec3{}
	if l := length(v); finite(l) {
		b.v = v
		if l > maxSpeed {
			b.v = scale(scale(v, 1/l), maxSpeed)
		}
	}
	if l := length(w); finite(l) {
		b.w = w
		if l > maxSpin {
			b.w = scale(scale(w, 1/l), maxSpin)
		}
	}
	if b.def.LockRotation != 0 {
		lw := unrotate(b.rot, b.w)
		for axis := range 3 {
			if b.invInertia[axis] == 0 {
				lw[axis] = 0
			}
		}
		b.w = rotate(b.rot, lw)
	}
}

// turned returns the world inverse inertia applied to a.
func (b *body) turned(a vec3) vec3 {
	f := b.frame()
	return rotate(f, tensorMul(b.invInertia, b.invProducts, unrotate(f, a)))
}

// frame is the rotation of the body's principal axes.
func (b *body) frame() quat {
	if !b.skew {
		return b.rot
	}
	return mulQuat(b.rot, b.axes)
}

// impulse applies an impulse at an offset from the centre of mass.
func (b *body) impulse(j, r vec3) {
	b.setVelocity(madd(b.v, j, b.invMass), add(b.w, b.turned(cross(r, j))))
}

// mergeBodies adds the bodies' shapes to the dynamic list, both in
// stable-ID order.
func (sp *space) mergeBodies() {
	d := &sp.d
	if len(d.bodies) == 0 {
		return
	}
	out := d.merged[:0]
	k := 0
	for i := range d.bodies {
		b := &d.bodies[i]
		for k < len(sp.dyn) && compareUUID(sp.dyn[k].id, b.id) < 0 {
			out = append(out, sp.dyn[k])
			k++
		}
		b.dyn = int32(len(out))
		out = append(out, b.sh)
	}
	out = append(out, sp.dyn[k:]...)
	sp.dyn, d.merged = out, sp.dyn
}

// parentOf returns an entity's parent and its global transform, the zero
// entity for a root, and false for a parent that is missing or singular:
// what hangs from that does not move.
func (p *Plugin) parentOf(e world.Entity) (world.Entity, *world.GlobalTransform, bool) {
	link := p.parents.Get(e)
	if link == nil {
		return world.Entity{}, nil, true
	}
	up, ok := p.store.Lookup(link.Entity)
	if !ok {
		return world.Entity{}, nil, false
	}
	g := p.globals.Get(up)
	if g == nil || !finite3(g.Scale) || g.Scale[0] == 0 || g.Scale[1] == 0 || g.Scale[2] == 0 {
		return world.Entity{}, nil, false
	}
	return up, g, true
}

// maxDepth bounds a walk up the hierarchy, which may have a cycle.
const maxDepth = 64

// underBody reports whether an ancestor of e is a simulated rigid body.
func (p *Plugin) underBody(e world.Entity) bool {
	for range maxDepth {
		up, _, ok := p.parentOf(e)
		if !ok || up.IsZero() {
			return false
		}
		if p.rigid.Get(up) != nil && p.sp.d.find(p.store.ID(up)) != nil {
			return true
		}
		e = up
	}
	return false
}

// worldOf composes e's global transform from the local ones as they are
// now, after bodies above it moved.
func (p *Plugin) worldOf(e world.Entity, depth int) world.GlobalTransform {
	l := p.locals.Get(e)
	up, _, ok := p.parentOf(e)
	if l == nil || !ok || up.IsZero() || depth == 0 {
		return *p.globals.Get(e)
	}
	return world.Compose(p.worldOf(up, depth-1), *l)
}

// writeBodies writes the step's results to the components.
func (p *Plugin) writeBodies() {
	d := &p.sp.d
	p.nested = p.nested[:0]
	for i := range d.bodies {
		b, e := &d.bodies[i], p.refs[i].e
		rb := p.rigid.Get(e)
		rb.LinearVelocity, rb.AngularVelocity, rb.Sleeping = b.v, b.w, b.asleep
		if d.settled || b.fixed {
			continue
		}
		up, parent, _ := p.parentOf(e)
		if parent != nil && p.underBody(e) {
			p.nested = append(p.nested, int32(i))
			continue
		}
		if !b.moved {
			continue
		}
		t, g := p.locals.Get(e), p.globals.Get(e)
		if up.IsZero() {
			t.Position, t.Rotation = b.endPos, b.endRot
		} else {
			// As for a character: the displacement, not the position, goes
			// back to the parent's frame.
			delta := unrotate(normQuat(parent.Rotation), sub(b.endPos, b.pos))
			for axis := range 3 {
				t.Position[axis] += delta[axis] / parent.Scale[axis]
			}
			t.Rotation = normQuat(mulQuat(conj(normQuat(parent.Rotation)), b.endRot))
		}
		g.Position, g.Rotation = b.endPos, b.endRot
	}
	if len(p.nested) == 0 {
		return
	}
	// A body under another keeps its own place in the world: its local
	// transform is found from where its parent went. Parents come first.
	slices.SortStableFunc(p.nested, func(a, b int32) int {
		da, _ := p.store.Depth(p.refs[a].e)
		db, _ := p.store.Depth(p.refs[b].e)
		return da - db
	})
	for _, i := range p.nested {
		b, e := &d.bodies[i], p.refs[i].e
		up, _, _ := p.parentOf(e)
		parent := p.worldOf(up, maxDepth)
		t, g := p.locals.Get(e), p.globals.Get(e)
		delta := unrotate(normQuat(parent.Rotation), sub(b.endPos, parent.Position))
		for axis := range 3 {
			t.Position[axis] = delta[axis] / parent.Scale[axis]
		}
		t.Rotation = normQuat(mulQuat(conj(normQuat(parent.Rotation)), b.endRot))
		g.Position, g.Rotation = b.endPos, b.endRot
	}
}

// find returns the body with the given ID, or nil.
func (d *dynamics) find(id uuid.UUID) *body {
	if i := d.index(id); i >= 0 {
		return &d.bodies[i]
	}
	return nil
}

// index is find for where the body is in the list, or -1.
func (d *dynamics) index(id uuid.UUID) int32 {
	lo, hi := 0, len(d.bodies)
	for lo < hi {
		m := (lo + hi) / 2
		switch c := compareUUID(d.bodies[m].id, id); {
		case c == 0:
			return int32(m)
		case c < 0:
			lo = m + 1
		default:
			hi = m
		}
	}
	return -1
}

// shove lets a character that walked into a rigid body push it: up to the
// character's own speed, with at most the force of a strong person, level
// or upwards, and at the height of the centre of mass so that it slides
// before it tips.
func (sp *space) shove(h sweepHit, v vec3, dt float32) {
	if len(sp.d.bodies) == 0 {
		return
	}
	b := sp.d.find(h.id)
	if b == nil || b.fixed {
		return
	}
	dir := neg(h.normal)
	dir[1] = max(dir[1], 0)
	dir, l := normalize(dir)
	if l < 1e-3 {
		return
	}
	r := sub(h.point, b.com)
	r[1] = 0
	want := dot(v, dir) - dot(add(b.v, cross(b.w, r)), dir)
	if !(want > 0) {
		return
	}
	arm := cross(r, dir)
	j := min(want/(b.invMass+dot(arm, b.turned(arm))), float32(shoveForce*dt))
	b.impulse(scale(dir, j), r)
	b.asleep = false
}

// rotationOf returns the turn from a to b as an angular velocity over dt.
func rotationOf(a, b quat, dt float32) vec3 {
	q := mulQuat(b, conj(a))
	if q.W < 0 {
		q = quat{W: -q.W, V: neg(q.V)}
	}
	axis, l := normalize(q.V)
	if l < 1e-7 {
		return vec3{}
	}
	return scale(axis, float32(2*exact.Atan2(float64(l), float64(q.W)))/dt)
}
