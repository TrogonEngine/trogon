//god3:sim

package flat

import (
	"fmt"
	"math"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// Body is a rigid body: [Space.Step] moves it by its velocity, the space's
// gravity, forces, contacts and joints. Start from [DefaultBody]. The space
// owns it: read it back with [Space.Body], change it with [Space.SetBody].
//
// Static and kinematic colliders and characters stop a body; a one-way
// collider stops one that comes from above. Against them the body's own
// Friction and Restitution count, and a character has no friction. Between
// two bodies friction is the geometric mean of theirs and restitution the
// larger. Nothing resists rolling: give a ball AngularDamping.
type Body struct {
	ID    uuid.UUID // unique in the space, and not zero
	Shape Shape
	// Position is the origin of Shape, which need not be its centre of
	// mass. Rotation stays within a half turn of 0.
	Position mgl32.Vec2
	Rotation float32
	// Velocity is that of the centre of mass. A body moves at up to
	// 10 km/s and turns by up to 3 radians a step.
	Velocity        mgl32.Vec2
	AngularVelocity float32

	// Density, in kg/m², gives the body its mass and inertia. Mass, when
	// not 0, sets the mass instead, in kg. The inertia is always that of
	// the shape filled evenly.
	Density, Mass float32
	// Friction is the Coulomb coefficient: the body holds on a slope up to
	// atan(Friction).
	Friction float32
	// Restitution is the share of an impact's speed the body bounces back
	// with, from 0 to 1. Impacts below 1 m/s do not bounce.
	Restitution float32
	// LinearDamping and AngularDamping slow the body, in 1/s.
	LinearDamping, AngularDamping float32
	// GravityScale multiplies the space's gravity.
	GravityScale  float32
	FixedRotation bool // contacts and torques do not turn it
	// CanSleep lets the body stop being simulated once it and all that it
	// touches or is joined to have been still for half a second.
	CanSleep bool
	// Layer is the layers the body is on, for queries, triggers, characters
	// and other bodies. Mask is the layers that stop it. Two bodies
	// collide when each is on the other's mask.
	Layer, Mask uint32

	// Sleeping is a result. What moves near a sleeping body wakes it, and
	// so do forces, impulses and changes.
	Sleeping bool
}

// DefaultBody is a new Body: a 1 m crate of 100 kg on layer 1, with
// moderate friction and no bounce.
func DefaultBody() Body {
	return Body{Shape: Box(mgl32.Vec2{0.5, 0.5}), Density: 100, Friction: 0.5, AngularDamping: 0.05, GravityScale: 1,
		CanSleep: true, Layer: 1, Mask: physics.AllLayers}
}

// body is a Body in a space.
type body struct {
	Body         // as gameplay sees it
	item   int32 // in Space.items
	com    vec   // the centre of mass, in the world
	angle  float64
	rot    rotation
	center vec // the centre of mass from the origin, in the body's frame
	v      vec
	w      float64
	im, ii float64 // inverse mass and inertia; ii is 0 with FixedRotation
	mass   weight

	small, reach float64 // from the centre of mass to the nearest side and the farthest point
	force        vec     // for the next step
	torque       float64

	still        float64 // seconds below the sleep speed
	next         int32   // while asleep, the item of another that sleeps with it, in a ring
	first, count int32   // its contacts: in dynamics.dormant while asleep, else in cache
	slot         int32   // its place among the awake ones, this step
	speed        float64 // the most any point of it may move this step
	margin       float64 // how far around it contacts are looked for
	stopped      bool    // it met something on its way, this step
	pressed      bool    // it is deep in something that is not a body
}

func (b *Body) check() error {
	if b.ID == (uuid.UUID{}) {
		return fmt.Errorf("flat: body at %v has no ID", b.Position)
	}
	fail := func(err error) error { return fmt.Errorf("flat: body %s: %w", b.ID, err) }
	if err := b.Shape.checkSolid(); err != nil {
		return fail(err)
	}
	if err := checkPose(b.Position, b.Rotation); err != nil {
		return fail(err)
	}
	if err := checkVelocity(b.Velocity, b.AngularVelocity); err != nil {
		return fail(err)
	}
	for _, f := range [7]struct {
		name        string
		v, low, top float32
	}{{"density", b.Density, 0, maxMass}, {"mass", b.Mass, 0, maxMass}, {"friction", b.Friction, 0, maxCoord},
		{"restitution", b.Restitution, 0, 1}, {"linear damping", b.LinearDamping, 0, maxCoord},
		{"angular damping", b.AngularDamping, 0, maxCoord}, {"gravity scale", b.GravityScale, -maxCoord, maxCoord}} {
		if !(f.v >= f.low && f.v <= f.top) {
			return fail(fmt.Errorf("%s %v is not from %v to %v", f.name, f.v, f.low, f.top))
		}
	}
	if b.Density == 0 && b.Mass == 0 {
		return fail(fmt.Errorf("it has neither a density nor a mass"))
	}
	if m := b.Shape.weigh(float64(b.Density), float64(b.Mass)).mass; !(m >= minMass && m <= maxMass) {
		return fail(fmt.Errorf("its mass %v is not from %v to %v", m, minMass, float64(maxMass)))
	}
	return nil
}

func checkVelocity(v mgl32.Vec2, w float32) error {
	if !inRange(v) {
		return fmt.Errorf("velocity %v is not finite and within %v", v, maxCoord)
	}
	if !(math.Abs(float64(w)) <= maxCoord) {
		return fmt.Errorf("angular velocity %v is not finite and within %v", w, maxCoord)
	}
	return nil
}

// define takes the Body b on, keeping the finer state of what b does not
// change.
func (d *body) define(b Body) {
	old := d.Body
	if b.FixedRotation {
		b.AngularVelocity = 0
	}
	b.Sleeping = false
	d.Body = b
	if old.Velocity != b.Velocity {
		d.v = wide(b.Velocity)
	}
	if old.AngularVelocity != b.AngularVelocity {
		d.w = float64(b.AngularVelocity)
	}
	reshaped := old.Shape != b.Shape
	if reshaped || old.Density != b.Density || old.Mass != b.Mass || old.FixedRotation != b.FixedRotation {
		d.mass = b.Shape.weigh(float64(b.Density), float64(b.Mass))
		d.im, d.ii = 1/d.mass.mass, 1/d.mass.inertia
		if b.FixedRotation {
			d.ii = 0
		}
	}
	if reshaped || old.Position != b.Position || old.Rotation != b.Rotation {
		d.angle = math.Remainder(float64(b.Rotation), 2*math.Pi)
		d.rot = spun(d.angle)
		d.center = d.mass.center
		d.com = add(wide(b.Position), d.rot.apply(d.center))
		d.Rotation = float32(d.angle)
	}
}

// place puts the body's item where the body is.
func (b *body) place(it *item) {
	it.angle = b.angle
	it.hull.place(&b.Shape, b.rot)
	it.pos = sub(b.com, b.rot.apply(b.center))
	b.Position, b.Rotation = it.pos.narrow(), float32(b.angle)
	it.Position, it.Rotation = b.Position, b.Rotation
}

// AddBody puts a body in the space. It fails, and changes nothing, when
// the body is malformed or its ID is taken.
func (s *Space) AddBody(b Body) error {
	if err := b.check(); err != nil {
		return err
	}
	if _, ok := s.byID[b.ID]; ok {
		return fmt.Errorf("flat: body %s: the ID is taken", b.ID)
	}
	d := s.dynamic()
	i := s.insert(Collider{ID: b.ID, Shape: b.Shape, Position: b.Position, Rotation: b.Rotation, Motion: Kinematic, Layer: b.Layer})
	var n body
	n.define(b)
	n.item = i
	it := &s.items[i]
	it.rank = -1 // it never waits for its turn, see mover.sweep
	n.place(it)
	it.prior, it.was = it.pos, it.angle
	n.small, n.reach = it.hull.thin(n.rot.apply(n.center))
	d.bodies = append(d.bodies, n)
	it.body = int32(len(d.bodies))
	if k := len(d.bodies); k > 1 && d.bodies[k-2].ID.Compare(b.ID) > 0 {
		d.unsorted = true
	}
	s.reinsert(i)
	s.disturb(i)
	return nil
}

// SetBody replaces a body with the same ID and wakes it. A body at a new
// position is put there, not moved there: it pushes nothing on the way.
// What b leaves as [Space.Body] returned it keeps its full precision.
func (s *Space) SetBody(b Body) error {
	d, err := s.body(b.ID, "set")
	if err != nil {
		return err
	}
	if err := b.check(); err != nil {
		return err
	}
	s.disturb(d.item)
	s.wake(d)
	d.define(b)
	it := &s.items[d.item]
	it.Shape, it.Layer = b.Shape, b.Layer
	d.place(it)
	it.prior, it.was = it.pos, it.angle
	d.small, d.reach = it.hull.thin(d.rot.apply(d.center))
	s.reinsert(d.item)
	s.disturb(d.item)
	return nil
}

// Body returns a body as the last step or change left it.
func (s *Space) Body(id uuid.UUID) (Body, bool) {
	b := s.find(id)
	if b == nil {
		return Body{}, false
	}
	return b.Body, true
}

// Bodies appends every body to dst, sorted by ID, and returns the extended
// slice. It allocates only to grow dst.
func (s *Space) Bodies(dst []Body) []Body {
	if s.dyn == nil {
		return dst
	}
	s.sortBodies()
	for i := range s.dyn.bodies {
		dst = append(dst, s.dyn.bodies[i].Body)
	}
	return dst
}

// BodyMass returns a body's mass, inertia and centre of mass.
func (s *Space) BodyMass(id uuid.UUID) (Mass, bool) {
	b := s.find(id)
	if b == nil {
		return Mass{}, false
	}
	return b.mass.narrow(), true
}

// find returns a body, or nil.
func (s *Space) find(id uuid.UUID) *body {
	if s.dyn == nil {
		return nil
	}
	if i, ok := s.byID[id]; ok && s.items[i].body > 0 {
		return &s.dyn.bodies[s.items[i].body-1]
	}
	return nil
}

func (s *Space) body(id uuid.UUID, verb string) (*body, error) {
	b := s.find(id)
	if b == nil {
		return nil, fmt.Errorf("flat: %s: no body %s", verb, id)
	}
	return b, nil
}

// SetVelocity sets the velocity of a body's centre of mass, in m/s, and
// how fast it turns, in rad/s, and wakes it.
func (s *Space) SetVelocity(id uuid.UUID, velocity mgl32.Vec2, angular float32) error {
	b, err := s.body(id, "set velocity")
	if err != nil {
		return err
	}
	if err := checkVelocity(velocity, angular); err != nil {
		return fmt.Errorf("flat: body %s: %w", id, err)
	}
	s.wake(b)
	b.v, b.w = wide(velocity), float64(angular)
	b.publish()
	return nil
}

// publish shows gameplay the body's velocity.
func (b *body) publish() {
	if b.FixedRotation {
		b.w = 0
	}
	b.limit(math.Inf(1))
	b.Velocity, b.AngularVelocity = b.v.narrow(), float32(b.w)
}

// limit keeps a body's speed to maxSpeed, and to spin when it turns.
func (b *body) limit(spin float64) {
	if l := length(b.v); l > maxSpeed {
		b.v = scale(b.v, maxSpeed/l)
	}
	b.w = clamp(b.w, -min(spin, maxCoord), min(spin, maxCoord))
}

// ApplyForce pushes a body at its centre of mass with a force in newtons
// for the whole of the next step, and wakes it. Forces add up.
func (s *Space) ApplyForce(id uuid.UUID, force mgl32.Vec2) error {
	return s.apply(id, "force", force, nil, 0, false)
}

// ApplyForceAt is ApplyForce at a point of the world, which also turns the
// body.
func (s *Space) ApplyForceAt(id uuid.UUID, force, point mgl32.Vec2) error {
	return s.apply(id, "force", force, &point, 0, false)
}

// ApplyTorque turns a body with a torque in N·m for the whole of the next
// step, and wakes it.
func (s *Space) ApplyTorque(id uuid.UUID, torque float32) error {
	return s.apply(id, "torque", mgl32.Vec2{}, nil, torque, false)
}

// ApplyImpulse changes the velocity of a body at once, by an impulse in
// N·s at its centre of mass, and wakes it.
func (s *Space) ApplyImpulse(id uuid.UUID, impulse mgl32.Vec2) error {
	return s.apply(id, "impulse", impulse, nil, 0, true)
}

// ApplyImpulseAt is ApplyImpulse at a point of the world, which also turns
// the body.
func (s *Space) ApplyImpulseAt(id uuid.UUID, impulse, point mgl32.Vec2) error {
	return s.apply(id, "impulse", impulse, &point, 0, true)
}

// ApplyAngularImpulse changes how fast a body turns at once, by an impulse
// in N·m·s, and wakes it.
func (s *Space) ApplyAngularImpulse(id uuid.UUID, impulse float32) error {
	return s.apply(id, "angular impulse", mgl32.Vec2{}, nil, impulse, true)
}

func (s *Space) apply(id uuid.UUID, what string, linear mgl32.Vec2, point *mgl32.Vec2, angular float32, now bool) error {
	b, err := s.body(id, what)
	if err != nil {
		return err
	}
	const most = maxMass
	if !(math.Abs(float64(linear[0])) <= most && math.Abs(float64(linear[1])) <= most && math.Abs(float64(angular)) <= most) {
		if what == "force" || what == "impulse" {
			return fmt.Errorf("flat: body %s: %s %v is not finite and within %v", id, what, linear, float64(most))
		}
		return fmt.Errorf("flat: body %s: %s %v is not finite and within %v", id, what, angular, float64(most))
	}
	j, l := wide(linear), float64(angular)
	if point != nil {
		if !inRange(*point) {
			return fmt.Errorf("flat: body %s: %s: point %v is not finite and within %v", id, what, *point, maxCoord)
		}
		l += cross(sub(wide(*point), b.com), j)
	}
	s.wake(b)
	if now {
		b.v, b.w = madd(b.v, j, b.im), b.w+float64(l*b.ii)
		b.publish()
	} else {
		b.force, b.torque = add(b.force, j), b.torque+l
	}
	return nil
}

// Wake wakes a body and what it sleeps with.
func (s *Space) Wake(id uuid.UUID) error {
	b, err := s.body(id, "wake")
	if err != nil {
		return err
	}
	s.wake(b)
	return nil
}

// LocalPoint returns the place of a world point in the frame of a body or
// a collider, as a [Joint] anchor wants it.
func (s *Space) LocalPoint(id uuid.UUID, point mgl32.Vec2) (mgl32.Vec2, bool) {
	i, ok := s.byID[id]
	if !ok || !inRange(point) {
		return mgl32.Vec2{}, false
	}
	it := &s.items[i]
	return spun(math.Remainder(it.angle, 2*math.Pi)).back(sub(wide(point), it.pos)).narrow(), true
}

// SetGravity sets the acceleration of every body, in m/s², and wakes them.
// A new space has none. Characters never feel it: theirs is the game's.
func (s *Space) SetGravity(g mgl32.Vec2) error {
	if !inRange(g) {
		return fmt.Errorf("flat: gravity %v is not finite and within %v", g, maxCoord)
	}
	if g == s.Gravity() {
		return nil
	}
	d := s.dynamic()
	d.gravity = wide(g)
	for i := range d.bodies {
		s.wake(&d.bodies[i])
	}
	return nil
}

// Gravity returns the acceleration of every body.
func (s *Space) Gravity() mgl32.Vec2 {
	if s.dyn == nil {
		return mgl32.Vec2{}
	}
	return s.dyn.gravity.narrow()
}

// removeBody takes a body out of the space, and its joints.
func (s *Space) removeBody(i int32) {
	d := s.dyn
	k := s.items[i].body - 1
	s.disturb(i)
	s.wake(&d.bodies[k])
	s.unjoin(i)
	last := len(d.bodies) - 1
	if int(k) != last {
		d.bodies[k] = d.bodies[last]
		s.items[d.bodies[k].item].body = k + 1
		d.unsorted = true
	}
	d.bodies = d.bodies[:last]
	s.drop(i)
}

// sortBodies puts the bodies in the order of their IDs.
func (s *Space) sortBodies() {
	d := s.dyn
	if !d.unsorted {
		return
	}
	d.unsorted = false
	slices.SortFunc(d.bodies, func(a, b body) int { return a.ID.Compare(b.ID) })
	for i := range d.bodies {
		s.items[d.bodies[i].item].body = int32(i + 1)
	}
}
