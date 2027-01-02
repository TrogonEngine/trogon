//god3:sim

package ragdoll

import (
	"fmt"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// runner is the two systems. What it holds is scratch, so that a tick
// allocates nothing; the store, the views and the buffer are borrowed for
// the length of one.
type runner struct {
	p *Plugin

	c       *Dolls                                                    //god3:borrowed
	store   world.Store                                               //god3:borrowed
	buf     *world.CommandBuffer                                      //god3:borrowed
	dolls   world.View[Ragdoll, *Ragdoll]                             //god3:borrowed
	links   world.View[Link, *Link]                                   //god3:borrowed
	parts   world.View[Part, *Part]                                   //god3:borrowed
	locals  world.View[world.Transform, *world.Transform]             //god3:borrowed
	globals world.View[world.GlobalTransform, *world.GlobalTransform] //god3:borrowed
	parents world.View[world.Parent, *world.Parent]                   //god3:borrowed
	chars   world.View[physics.CharacterBody, *physics.CharacterBody] //god3:borrowed
	rigid   world.View[physics.RigidBody, *physics.RigidBody]         //god3:borrowed

	at     []world.GlobalTransform // where the joints of a doll go
	bodies []pose                  // and its bodies
	pairs  [][2]int
	asked  []world.Entity
	held   bool // the bodies wait for a mesh, which is not rest

	withRoot, withPart   []core.ComponentID
	visitRoot, visitPart func(world.Entity) bool
}

func (t *runner) init(p *Plugin) {
	t.p = p
	t.withRoot = []core.ComponentID{RagdollComponentID, world.TransformComponentID}
	t.withPart = []core.ComponentID{PartComponentID}
	t.visitRoot = func(e world.Entity) bool {
		t.c.found = append(t.c.found, live{id: t.store.ID(e), e: e, doll: t.dolls.Get(e).Doll})
		return true
	}
	t.visitPart = t.orphan
}

// teleport is how far the first bone moves in a tick, in metres, when it
// jumped: what package physics takes for a jump too.
const teleport = 2

// deep is how far two bones reach into each other, in metres at scale 1, to
// pass through each other for the length of a fall.
const deep = 0.02

// gather lists the roots, in stable-ID order.
func (t *runner) gather(ctx *core.SystemCtx, c *Dolls, s world.Store) {
	was, wasStore, views := t.c, t.store, t.dolls
	t.c, t.store, t.dolls = c, s, world.Read[Ragdoll](ctx, s)
	c.found = c.found[:0]
	s.Each(t.withRoot, t.visitRoot)
	t.c, t.store, t.dolls = was, wasStore, views
	slices.SortFunc(c.found, func(a, b live) int { return a.id.Compare(b.id) })
	fresh := c.epoch != c.w.Epoch()
	if !fresh && slices.EqualFunc(c.found, c.list, func(a, b live) bool { return a.e == b.e && a.doll == b.doll }) {
		return
	}
	k := 0
	for i := range c.found {
		l := &c.found[i]
		l.spec = t.p.specs[l.doll]
		for k < len(c.list) && c.list[k].id.Compare(l.id) < 0 {
			k++
		}
		if k < len(c.list) && c.list[k].id == l.id { // go on with its slices
			l.joints, l.bodies = c.list[k].joints, c.list[k].bodies
			if fresh || c.list[k].doll != l.doll {
				l.joints, l.bodies = l.joints[:0], l.bodies[:0]
			}
		}
	}
	c.list, c.found = c.found, c.list[:0]
	clear(c.found[:cap(c.found)]) // the slices have one owner
	c.epoch, c.sweep = c.w.Epoch(), true
}

// resolve finds the joints of a root. With a buffer it queues the links that
// they need.
func (c *Dolls) resolve(buf *world.CommandBuffer, s world.Store, l *live) error {
	if l.spec == nil {
		if l.doll == 0 {
			return core.Codef(core.CodeInvalid, "it names no doll")
		}
		return core.Codef(core.CodeNotFound, "unknown doll %q", l.doll)
	}
	links := world.Read[Link](nil, s)
	if len(l.joints) > 0 {
		there := true
		for _, e := range l.joints {
			there = there && links.Get(e) != nil
		}
		if there {
			return nil
		}
	}
	l.joints = l.joints[:0]
	t := &c.p.run
	t.asked = c.p.cfg.Joints(c.w, l.id, t.asked[:0])
	if len(t.asked) != len(l.spec.joints) {
		return core.Codef(core.CodeInvalid, "Config.Joints gave %d joints; doll %q has %d", len(t.asked), l.doll, len(l.spec.joints))
	}
	ready := true
	for i, e := range t.asked {
		if !s.Has(e, world.TransformComponentID) {
			return absent{core.Codef(core.CodeNotFound, "joint %q is not there", l.spec.names[i])}
		}
		parent := l.id
		if up := l.spec.joints[i]; up >= 0 {
			parent = s.ID(t.asked[up])
		}
		if p, _ := s.Get(e, world.ParentComponentID).(*world.Parent); p == nil || p.Entity != parent {
			return core.Codef(core.CodeInvalid, "joint %q is not below the entity that the doll says", l.spec.names[i])
		}
		if links.Get(e) == nil {
			ready = false
			if buf != nil {
				buf.Add(world.RefID(s.ID(e)), LinkComponentID)
			}
		}
	}
	if !ready {
		return errLinking
	}
	l.joints = append(l.joints, t.asked...)
	return nil
}

// errLinking is nothing to log: it is over in the next tick.
const errLinking core.Error = "its joints are ready after the next tick"

// absent is about a joint that may still come.
type absent struct{ error }

func (a absent) Unwrap() error { return a.error }

// end drops what was borrowed.
func (t *runner) end() {
	t.c, t.store, t.buf = nil, nil, nil
	t.dolls, t.links = world.View[Ragdoll, *Ragdoll]{}, world.View[Link, *Link]{}
	t.parts = world.View[Part, *Part]{}
	t.locals, t.parents = world.View[world.Transform, *world.Transform]{}, world.View[world.Parent, *world.Parent]{}
	t.globals = world.View[world.GlobalTransform, *world.GlobalTransform]{}
	t.chars = world.View[physics.CharacterBody, *physics.CharacterBody]{}
	t.rigid = world.View[physics.RigidBody, *physics.RigidBody]{}
}

// pose is [SystemPose].
func (t *runner) pose(ctx *core.SystemCtx, w *core.World, s world.Store) {
	c, ok := Of(w)
	if !ok {
		return
	}
	t.gather(ctx, c, s)
	if len(c.list) == 0 {
		return
	}
	t.c, t.store = c, s
	t.dolls = world.Write[Ragdoll](ctx, s)
	t.links, t.locals = world.Write[Link](ctx, s), world.Write[world.Transform](ctx, s)
	for i := range c.list {
		l := &c.list[i]
		rd := t.dolls.Get(l.e)
		if rd.State == Up || c.resolve(nil, s, l) != nil {
			continue // SystemFollow says why
		}
		if rd.State == Rising || rd.State == Falling && rd.Length > 0 {
			if rd.Length > 1 {
				t.blend(l, rd)
			} else {
				t.handOver(l, rd)
			}
			continue
		}
		// What the animation writes meanwhile is kept for when it gets up.
		for k := range l.spec.bones {
			e := l.joints[l.spec.bones[k].joint]
			t.links.Get(e).hold(t.locals.Get(e))
		}
	}
	t.end()
}

// ease is how far a blend is after k of n ticks: it starts and ends slowly.
func ease(k, n uint32) float32 {
	if k >= n {
		return 1
	}
	x := float32(k) / float32(n)
	return float32(float32(x*x) * (3 - float32(2*x)))
}

// Share is how much of the pose of a joint is the animation's after
// [SystemPose]: all of it, 1, while the character is up, nothing while bodies
// have it, and more by the tick as it gets up. An animation that writes a
// world.global_transform after world.propagate leaves the rest to the
// world.transform of the joint. A joint without a Link has nil.
func (r *Ragdoll) Share(l *Link) float32 {
	switch {
	case r.State == Up || l == nil || l.FromTurn == quat{}:
		return 1
	case r.State == Rising || r.State == Falling && r.Length > 0:
		return ease(r.Ticks, r.Length)
	}
	return 0
}

// blend moves a doll that gets up on by a tick.
func (t *runner) blend(l *live, rd *Ragdoll) {
	was := ease(rd.Ticks, rd.Length)
	rd.Ticks = min(rd.Ticks+1, rd.Length)
	now := ease(rd.Ticks, rd.Length)
	done := rd.State == Rising && rd.Ticks == rd.Length
	for _, e := range l.joints {
		tr, link := t.locals.Get(e), t.links.Get(e)
		from, to := pose{link.FromAt, link.FromTurn}, pose{link.ToAt, link.ToTurn}
		if from.rot == (quat{}) {
			continue
		}
		// Anything but what this left there is from the animation.
		if p := poseOf(tr); p != mix(from, to, was) {
			to = p
			link.ToAt, link.ToTurn = to.at, to.rot
		}
		p := mix(from, to, now)
		tr.Position, tr.Rotation = p.at, p.rot
		if done {
			link.forget()
		}
	}
	if done {
		rd.State, rd.Ticks, rd.Length = Up, 0, 0
	}
}

// handOver ends a rise of no more than a tick without a blend: the joints
// stay as the animation, or the fall, left them. It is the tick in which an
// animation that blends by itself starts from the pose in the links. One that
// falls again in it does so from where it lay.
func (t *runner) handOver(l *live, rd *Ragdoll) {
	for _, e := range l.joints {
		if link := t.links.Get(e); rd.State == Falling {
			link.hold(t.locals.Get(e))
		} else {
			link.forget()
		}
	}
	if rd.Ticks, rd.Length = 0, 0; rd.State == Rising {
		rd.State = Up
	}
}

// hold keeps what the animation wrote to a joint for later, and gives the
// joint back the pose that it had from the bodies, if it had one.
func (l *Link) hold(tr *world.Transform) {
	from := pose{l.FromAt, l.FromTurn}
	if now := poseOf(tr); from.rot != (quat{}) && now != from {
		l.ToAt, l.ToTurn = now.at, now.rot
		tr.Position, tr.Rotation = from.at, from.rot
	}
}

func (l *Link) forget() {
	l.FromAt, l.FromTurn, l.ToAt, l.ToTurn = vec3{}, quat{}, vec3{}, quat{}
}

// follow is [SystemFollow].
func (t *runner) follow(ctx *core.SystemCtx, w *core.World, s world.Store) {
	c, ok := Of(w)
	if !ok {
		return
	}
	t.gather(ctx, c, s)
	if len(c.list) == 0 && !c.sweep {
		return
	}
	t.c, t.store, t.buf = c, s, world.Commands(ctx, w)
	t.dolls, t.links = world.Write[Ragdoll](ctx, s), world.Write[Link](ctx, s)
	t.locals, t.globals = world.Write[world.Transform](ctx, s), world.Write[world.GlobalTransform](ctx, s)
	t.parents, t.parts = world.Read[world.Parent](ctx, s), world.Read[Part](ctx, s)
	t.chars, t.rigid = world.Write[physics.CharacterBody](ctx, s), world.Write[physics.RigidBody](ctx, s)
	sp, _ := physics.SpaceOf(w)
	t.held = sp.Loading() > 0
	dt := float32(1) / float32(max(ctx.Time().TickRate, 1))
	for i := range c.list {
		l := &c.list[i]
		rd := t.dolls.Get(l.e)
		if l.doll == 0 && rd.State == Up {
			continue
		}
		if err := t.step(l, rd, dt); err != nil {
			_, later := err.(absent) // and who calls Fall before that is told
			if rd.State != Up {
				later = false
				t.release(l, rd)
			}
			if err != errLinking && !later {
				c.log(l.id, err)
			}
		}
	}
	if c.sweep {
		c.sweep = false
		s.Each(t.withPart, t.visitPart)
	}
	t.end()
}

func (c *Dolls) log(root uuid.UUID, err error) {
	k := refusal{root, err.Error()}
	if c.logged[k] {
		return
	}
	if c.logged == nil {
		c.logged = map[refusal]bool{}
	}
	c.logged[k] = true
	c.p.cfg.Log.Error("ragdoll refused", "err", c.wrap(root, err))
}

// step is the part of one doll. An error ends its fall.
func (t *runner) step(l *live, rd *Ragdoll, dt float32) error {
	if err := t.c.resolve(t.buf, t.store, l); err != nil {
		return err
	}
	root := t.globals.Get(l.e)
	if root == nil {
		return errLinking // not propagated yet
	}
	switch rd.State {
	case Up, Rising:
		for i := range l.spec.bones {
			e := l.joints[l.spec.bones[i].joint]
			if g, link := t.globals.Get(e), t.links.Get(e); g != nil {
				link.At, link.Turn = g.Position, g.Rotation
			}
		}
		return nil
	case Falling:
		return t.start(l, rd, root, dt)
	case Called:
		if rd.Length == 0 {
			t.put(l, rd, root)
			return nil
		}
	}
	if !t.c.lies(t.store, l) {
		return fmt.Errorf("a body of the fall is gone")
	}
	t.bodies = t.bodies[:0]
	for _, e := range l.bodies {
		t.bodies = append(t.bodies, poseOf(t.locals.Get(e)))
	}
	if rd.State == Down {
		if !t.held {
			t.calm(l, rd, root.Scale[0])
		}
		return t.lay(l, rd, root, nil)
	}
	if err := t.lay(l, rd, root, &pose{rd.Spot, rd.Heading}); err != nil {
		return err
	}
	for i := range l.spec.bones {
		j := l.spec.bones[i].joint
		link := t.links.Get(l.joints[j])
		link.At, link.Turn = t.at[j].Position, t.at[j].Rotation
	}
	t.wake(l, rd)
	rd.State = Rising
	return nil
}

const (
	slow = 1   // m/s, below which a doll is about to come to rest
	fast = 2.5 // and above which it is not
	// calmAfter is for how many ticks; one that begins to fall, or is at the
	// top of its flight, is slow for fewer.
	calmAfter = 15
	// sleepAfter is after how many ticks one that went nowhere sleeps,
	// whatever speed it has: limbs that lie on each other at their limits
	// may push for ever.
	sleepAfter = 60
	nowhere    = 0.04 // m, for the farthest point of a bone
	// restAngular is the angular damping of one that is calm, in 1/s: what is
	// round on a person does not roll on, and a head does not rock.
	restAngular = 12
)

// calm damps a doll that hardly moves, and lets one go that moves again. The
// links hold where the joints were when it last began to count.
func (t *runner) calm(l *live, rd *Ragdoll, size float32) {
	most, moved, asleep := float32(0), float32(0), true
	for i, e := range l.bodies {
		d := &l.spec.bones[i]
		large := float32(d.large * size)
		if b := t.rigid.Get(e); b != nil {
			asleep = asleep && b.Sleeping
			most = max(most, length(b.LinearVelocity)+float32(length(b.AngularVelocity)*large))
		}
		p, link := d.jointOf(t.bodies[i], size), t.links.Get(l.joints[d.joint])
		turned := mul(p.rot, conj(link.Turn))
		moved = max(moved, length(sub(p.at, link.At))+float32(2*length(turned.V)*large))
	}
	switch {
	case asleep:
		return
	case rd.Ticks == sleepAfter, most >= fast: // something woke it
		rd.Ticks = 0
	case most > slow:
		rd.Ticks = min(rd.Ticks, calmAfter)
	case rd.Ticks < calmAfter:
		rd.Ticks++
	case rd.Ticks == calmAfter || moved > float32(nowhere*size): // from here on
		rd.Ticks = calmAfter + 1
		for i := range l.bodies {
			p, link := l.spec.bones[i].jointOf(t.bodies[i], size), t.links.Get(l.joints[l.spec.bones[i].joint])
			link.At, link.Turn = p.at, p.rot
		}
	default:
		rd.Ticks = min(rd.Ticks+1, sleepAfter)
	}
	damping := l.spec.AngularDamping
	if rd.Ticks >= calmAfter {
		damping = max(damping, restAngular)
	}
	for _, e := range l.bodies {
		b := t.rigid.Get(e)
		if b == nil {
			continue
		}
		b.AngularDamping = damping
		if rd.Ticks == sleepAfter && b.CanSleep {
			b.LinearVelocity, b.AngularVelocity, b.Sleeping = vec3{}, vec3{}, true
		}
	}
}

// start makes the bodies of a doll where its joints are after
// world.propagate, as they are drawn, and lets it lie there for this tick:
// the bodies move from the next one on.
func (t *runner) start(l *live, rd *Ragdoll, root *world.GlobalTransform, dt float32) error {
	size, d := root.Scale[0], l.spec
	t.bodies = t.bodies[:0]
	stands := true // it has no speed
	for i := range d.bones {
		b := &d.bones[i]
		e := l.joints[b.joint]
		g, link := t.globals.Get(e), t.links.Get(e)
		if g == nil {
			return errLinking
		}
		if i == 0 {
			stands = link.Turn == quat{} || !(length(sub(g.Position, link.At)) <= teleport)
		}
		t.bodies = append(t.bodies, b.body(pose{g.Position, unit(g.Rotation)}, size))
	}
	mass := float32(float32(size*size) * size)
	for i := range d.bones {
		b, at := &d.bones[i], t.bodies[i]
		id := bodyID(l.id, b.seed)
		r := t.spawn(l.id, id, at)
		col := physics.DefaultCollider()
		col.Shape, col.Radius, col.Height, col.HalfExtents = b.shape, float32(b.radius*size), float32(b.height*size), scale(b.half, size)
		col.Layer, col.Mask = d.Layer, d.Mask
		set(t, r, physics.ColliderComponentID, &col)
		rb := physics.DefaultRigidBody()
		rb.Mass, rb.Friction, rb.LinearDamping, rb.AngularDamping = float32(b.mass*mass), d.Friction, d.LinearDamping, d.AngularDamping
		if link := t.links.Get(l.joints[b.joint]); !stands && link.Turn != (quat{}) {
			was := b.body(pose{link.At, unit(link.Turn)}, size)
			rb.LinearVelocity, rb.AngularVelocity = scale(sub(at.at, was.at), 1/dt), spinOf(was.rot, at.rot, dt)
		}
		set(t, r, physics.RigidBodyComponentID, &rb)
		if b.above < 0 {
			continue
		}
		up := t.bodies[b.above]
		j := physics.DefaultJoint()
		j.Kind, j.Other, j.Anchor = b.kind, bodyID(l.id, d.bones[b.above].seed), scale(b.anchor, size)
		j.OtherAnchor = unrotate(up.rot, sub(b.jointOf(at, size).at, up.at))
		j.Axis, j.Rest, j.Limited, j.Min, j.Max, j.Swing = b.axis, b.rest, true, b.min, b.max, b.swing
		set(t, r, physics.JointComponentID, &j)
	}
	// Bones that are in each other now or at rest would push each other away.
	// A rope that is never tight keeps them from it.
	t.pairs = d.meeting(t.bodies, size, float32(deep*size), append(t.pairs[:0], d.apart...))
	for i, p := range t.pairs {
		if i >= len(d.apart) && slices.Contains(d.apart, p) {
			continue
		}
		a, b := bodyID(l.id, d.bones[p[0]].seed), bodyID(l.id, d.bones[p[1]].seed)
		r := t.spawn(l.id, bodyID(a, b), pose{rot: identity()})
		set(t, r, world.ParentComponentID, &world.Parent{Entity: a})
		j := physics.DefaultJoint()
		j.Kind, j.Other, j.Min, j.Max = physics.JointDistance, b, 0, loose
		set(t, r, physics.JointComponentID, &j)
	}
	if rd.Impulse != (vec3{}) {
		best, least := 0, d.bones[0].distance(t.bodies[0], size, rd.Point)
		for i := range d.bones {
			if far := d.bones[i].distance(t.bodies[i], size, rd.Point); far < least {
				best, least = i, far
			}
		}
		sp, _ := physics.SpaceOf(t.c.w)
		if err := sp.ApplyImpulse(bodyID(l.id, d.bones[best].seed), rd.Impulse, rd.Point); err != nil {
			return err
		}
	}
	for _, e := range l.joints {
		// One that was getting up knows better what the animation wrote.
		if link := t.links.Get(e); link.ToTurn == (quat{}) {
			p := poseOf(t.locals.Get(e))
			link.ToAt, link.ToTurn = p.at, p.rot
		}
	}
	if err := t.lay(l, rd, root, nil); err != nil {
		return err
	}
	if ch := t.chars.Get(l.e); ch != nil {
		rd.Layer, rd.Mask = ch.Layer, ch.Mask
		ch.Layer, ch.Mask = 0, 0
	}
	l.bodies = l.bodies[:0]
	rd.State, rd.Ticks, rd.Length, rd.Impulse, rd.Point = Down, 0, 0, vec3{}, vec3{}
	return nil
}

// loose is the length of a rope that is never tight, in metres.
const loose = 1e4

// lay puts the joints where the bodies in t.bodies are. The root goes to a
// place in the world, or under the first bone, at the height of the lowest
// point of all, without turning: at its feet while it stands.
func (t *runner) lay(l *live, rd *Ragdoll, root *world.GlobalTransform, to *pose) error {
	d, size := l.spec, root.Scale[0]
	spot := pose{rot: root.Rotation}
	if to != nil {
		spot = *to
	} else {
		spot.at = d.bones[0].jointOf(t.bodies[0], size).at
		low := d.bones[0].bottom(t.bodies[0], size)
		for i := range d.bones {
			low = min(low, d.bones[i].bottom(t.bodies[i], size))
		}
		spot.at[1] = low
	}
	if !t.place(l, root, spot) {
		return fmt.Errorf("the root cannot be where the bodies are: what it is below has a scale of 0")
	}
	t.at = slices.Grow(t.at[:0], len(d.joints))[:len(d.joints)]
	for i, e := range l.joints {
		up := root
		if d.joints[i] >= 0 {
			up = &t.at[d.joints[i]]
		}
		tr, link, g := t.locals.Get(e), t.links.Get(e), t.globals.Get(e)
		if k := d.bone[i]; k >= 0 {
			p := d.bones[k].jointOf(t.bodies[k], size)
			in := under(up, p)
			if !finite3(in.at) {
				return fmt.Errorf("joint %q is below a scale of 0", d.names[i])
			}
			tr.Position, tr.Rotation = in.at, in.rot
			t.at[i] = world.GlobalTransform{Position: p.at, Rotation: p.rot, Scale: world.Compose(*up, *tr).Scale}
		} else {
			// Whoever moved it since the fall began is its animation.
			if p := poseOf(tr); to != nil && p != (pose{link.FromAt, link.FromTurn}) {
				link.ToAt, link.ToTurn = p.at, p.rot
			}
			t.at[i] = world.Compose(*up, *tr)
		}
		if g != nil {
			*g = t.at[i]
		}
		if d.bone[i] >= 0 || to != nil || rd.State == Falling {
			link.FromAt, link.FromTurn = tr.Position, tr.Rotation
		}
	}
	return nil
}

// place moves a root to a place in the world. It fails below a parent that
// is scaled to 0.
func (t *runner) place(l *live, root *world.GlobalTransform, to pose) bool {
	tr := t.locals.Get(l.e)
	in := to
	if link := t.parents.Get(l.e); link != nil {
		if e, ok := t.store.Lookup(link.Entity); ok {
			if g := t.globals.Get(e); g != nil {
				in = under(g, to)
			}
		}
	}
	if !finite3(in.at) {
		return false
	}
	tr.Position, tr.Rotation = in.at, in.rot
	root.Position, root.Rotation = to.at, to.rot
	if ch := t.chars.Get(l.e); ch != nil {
		ch.Velocity = vec3{}
	}
	return true
}

// wake gives the character its capsule back, and has the bodies removed.
func (t *runner) wake(l *live, rd *Ragdoll) {
	if ch := t.chars.Get(l.e); ch != nil && rd.Layer|rd.Mask != 0 {
		ch.Layer, ch.Mask = rd.Layer, rd.Mask
	}
	rd.Layer, rd.Mask = 0, 0
	t.c.sweep = true
	l.bodies = l.bodies[:0]
}

// release ends a fall that cannot go on.
func (t *runner) release(l *live, rd *Ragdoll) {
	t.wake(l, rd)
	rd.State, rd.Ticks, rd.Length, rd.Impulse, rd.Point = Up, 0, 0, vec3{}, vec3{}
	for _, e := range l.joints {
		t.links.Get(e).forget()
	}
}

// put stands a root somewhere, and gives the joints that the bodies moved the
// pose that the animation wrote last.
func (t *runner) put(l *live, rd *Ragdoll, root *world.GlobalTransform) {
	for _, e := range l.joints {
		link := t.links.Get(e)
		tr := t.locals.Get(e)
		if p := poseOf(tr); link.ToTurn != (quat{}) && p == (pose{link.FromAt, link.FromTurn}) {
			tr.Position, tr.Rotation = link.ToAt, link.ToTurn
		}
		link.At, link.Turn = vec3{}, quat{} // it jumped
	}
	t.place(l, root, pose{rd.Spot, rd.Heading})
	t.at = slices.Grow(t.at[:0], len(l.spec.joints))[:len(l.spec.joints)]
	for i, e := range l.joints {
		up := root
		if k := l.spec.joints[i]; k >= 0 {
			up = &t.at[k]
		}
		t.at[i] = world.Compose(*up, *t.locals.Get(e))
		if g := t.globals.Get(e); g != nil {
			*g = t.at[i]
		}
	}
	t.buf.Teleport(world.RefID(l.id))
	t.release(l, rd)
}

// orphan removes a part whose fall is over, or whose root is gone.
func (t *runner) orphan(e world.Entity) bool {
	if o, ok := t.store.Lookup(t.parts.Get(e).Root); ok {
		if rd := t.dolls.Get(o); rd != nil && (rd.State == Down || rd.State == Called) {
			return true
		}
	}
	t.buf.Destroy(world.RefID(t.store.ID(e)))
	return true
}

// spawn queues a part.
func (t *runner) spawn(root, id uuid.UUID, at pose) world.Ref {
	r := t.buf.SpawnID(id)
	set(t, r, PartComponentID, &Part{Root: root})
	set(t, r, world.TransformComponentID, &world.Transform{Position: at.at, Rotation: at.rot, Scale: vec3{1, 1, 1}})
	return r
}

// set queues a component and the fields that are not as by default.
func set[T any, PT world.Fields[T]](t *runner, r world.Ref, id core.ComponentID, c PT) {
	t.buf.Add(r, id)
	ct, _ := t.store.Types().ByID(id)
	def := ct.New()
	for i := range ct.Schema().Fields {
		f := ct.Schema().Fields[i].ID
		v, _ := c.GetField(f)
		if was, _ := ct.GetField(def, f); was != v {
			t.buf.Set(r, id, f, v)
		}
	}
}
