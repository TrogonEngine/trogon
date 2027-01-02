package physics

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
)

//go:generate go run github.com/trogonengine/trogon/foundation/core/tools/schemagen -lock ../../schema.lock

// Collider shapes.
const (
	ShapeBox     uint8 = iota // HalfExtents
	ShapeSphere               // Radius
	ShapeCapsule              // Radius, Height: a segment along local Y
	// ShapeMesh is the triangles of the mesh asset Mesh, scaled per axis
	// and double-sided. It may be static or kinematic. A mesh trigger
	// reports what touches its triangles: it is a surface with no inside.
	ShapeMesh
	// ShapeHull is the convex hull of the vertices of the mesh asset Mesh,
	// scaled per axis: a solid that may be a rigid body. Near-duplicate
	// vertices are welded and the hull keeps at most 32 of them.
	ShapeHull
	// ShapeCompound is the mesh asset Mesh as a few convex hulls, one per
	// group of triangles that share vertices, at most 16, the smallest
	// merged first. It may be a rigid body: a concave mesh made of convex
	// parts keeps its shape, a single concave part becomes its hull.
	ShapeCompound
)

// Collider motions.
const (
	// MotionStatic is level geometry. It may move, but the broadphase is
	// rebuilt when it does.
	MotionStatic uint8 = iota
	// MotionKinematic is moved by gameplay every tick: doors, platforms.
	// It pushes characters and rigid bodies, and carries the latter, by how
	// far it moved since the last tick; a move of more than 2 m in one tick
	// is a teleport and does not.
	MotionKinematic
)

// Collider is a shape at the entity's world.global_transform. Scale
// scales it: a box and a mesh per axis, a sphere and a capsule by the
// largest axis. An entity with a [RigidBody] too is dynamic, whatever its
// Motion.
//
//god3:component name=physics.collider id=10 version=1
type Collider struct {
	Shape uint8 `god3:"id=1,name=shape,class=authored,max=5,enum=box|sphere|capsule|mesh|hull|compound"`
	// Center offsets the shape in the entity's local space.
	Center      mgl32.Vec3 `god3:"id=2,name=center,class=authored,unit=m"`
	HalfExtents mgl32.Vec3 `god3:"id=3,name=half_extents,class=authored,min=0,unit=m"`
	Radius      float32    `god3:"id=4,name=radius,class=authored,min=0,unit=m"`
	// Height is the length of a capsule's segment, between the centres of
	// its end spheres.
	Height float32 `god3:"id=5,name=height,class=authored,min=0,unit=m"`
	Motion uint8   `god3:"id=6,name=motion,class=authored,max=1,enum=static|kinematic"`
	// Trigger makes the collider report overlaps instead of blocking.
	Trigger bool `god3:"id=7,name=trigger,class=authored"`
	// Layer is the layers the collider is on; queries and characters whose
	// mask shares a bit with it see it.
	Layer uint32 `god3:"id=8,name=layer,class=authored,flags=@layers"`
	// Mask is, for a trigger, the layers of characters, kinematic colliders
	// and rigid bodies it reports; for a rigid body, the layers that block
	// it. Two rigid bodies collide when each is on the other's mask.
	Mask uint32 `god3:"id=9,name=mask,class=authored,flags=@layers"`
	// Mesh is the GUID of the mesh asset of a ShapeMesh, ShapeHull or
	// ShapeCompound collider: usually the one its gfx.mesh_instance draws,
	// or a simpler collision mesh.
	Mesh uuid.UUID `god3:"id=10,name=mesh,class=authored,ref=asset:mesh"`
}

// DefaultCollider is a new Collider: a static 1 m box on layer 1.
func DefaultCollider() Collider {
	return Collider{Shape: ShapeBox, HalfExtents: mgl32.Vec3{0.5, 0.5, 0.5}, Radius: 0.5, Height: 1, Layer: 1, Mask: AllLayers}
}

// CharacterBody is a capsule moved by the character controller. The
// entity's origin is at the feet: the capsule's segment runs from Radius
// to Radius+Height above it. The velocity and capsule are in world units.
// Under a parent, displacement is converted to local space before writing
// world.transform. A singular parent freezes motion.
//
// Each physics step moves the body by Velocity times the tick's duration,
// sliding along what blocks it, stepping up ledges up to StepHeight, and
// snapping down to a floor within SnapLength while it walks on one. It
// then writes back Velocity without the part that went into a surface,
// and sets OnFloor and FloorNormal. Gameplay adds gravity and input to
// Velocity; physics never does.
//
//god3:component name=physics.character id=11 version=1
type CharacterBody struct {
	Radius     float32 `god3:"id=1,name=radius,class=authored,min=0.01,unit=m"`
	Height     float32 `god3:"id=2,name=height,class=authored,min=0,unit=m"`
	StepHeight float32 `god3:"id=3,name=step_height,class=authored,min=0,unit=m"`
	// MaxSlope is the steepest floor, from horizontal. Steeper surfaces
	// are walls: the body slides along them and does not climb.
	MaxSlope   float32 `god3:"id=4,name=max_slope,class=authored,min=0,max=1.57,unit=rad"`
	SnapLength float32 `god3:"id=5,name=snap_length,class=authored,min=0,unit=m"`
	// Layer is the layers the body is on (for triggers, queries and other
	// characters); Mask is the layers that block it.
	Layer uint32 `god3:"id=6,name=layer,class=authored,flags=@layers"`
	Mask  uint32 `god3:"id=7,name=mask,class=authored,flags=@layers"`

	Velocity    mgl32.Vec3 `god3:"id=8,name=velocity,class=runtime,unit=m/s"`
	OnFloor     bool       `god3:"id=9,name=on_floor,class=runtime"`
	FloorNormal mgl32.Vec3 `god3:"id=10,name=floor_normal,class=runtime"`
}

// DefaultCharacterBody is a new CharacterBody: a 1.8 m tall, 0.6 m wide
// capsule that climbs 0.35 m steps and 45 degree slopes.
func DefaultCharacterBody() CharacterBody {
	return CharacterBody{Radius: 0.3, Height: 1.2, StepHeight: 0.35, MaxSlope: 0.7853982, SnapLength: 0.2,
		Layer: 1, Mask: AllLayers}
}

// Axes of [RigidBody].LockRotation.
const (
	LockX uint8 = 1 << iota
	LockY
	LockZ
)

// RigidBody makes its entity's [Collider] a dynamic body: the physics step
// moves it by gravity, contacts, its velocity and the forces gameplay
// applies through [Space], and writes the entity's position and rotation.
// A box, sphere or capsule has uniform density. A compound uses the
// volume-weighted centre of its parts. [Space].Refused reports mesh
// colliders, triggers, characters and out-of-range values.
//
// Against a static or kinematic collider or a character the body's own
// Friction and Restitution count (a character has no friction). Between two
// bodies friction is the geometric mean of theirs and restitution the
// larger.
//
// Under a parent, motion is converted to local space before writing
// world.transform, as for a [CharacterBody]: the body rides a parent that
// gameplay moves, but not one that is itself a rigid body. A singular
// parent freezes it.
//
// The velocities and Sleeping are runtime state in world space: gameplay
// may set them before the step.
//
//god3:component name=physics.body id=13 version=1
type RigidBody struct {
	Mass float32 `god3:"id=1,name=mass,class=authored,min=0.001,unit=kg"`
	// Friction is the Coulomb coefficient: the body holds on a slope up to
	// atan(Friction).
	Friction float32 `god3:"id=2,name=friction,class=authored,min=0"`
	// Restitution is the share of an impact's speed the body bounces back
	// with. Impacts below 1 m/s do not bounce.
	Restitution    float32 `god3:"id=3,name=restitution,class=authored,min=0,max=1"`
	LinearDamping  float32 `god3:"id=4,name=linear_damping,class=authored,min=0,unit=1/s"`
	AngularDamping float32 `god3:"id=5,name=angular_damping,class=authored,min=0,unit=1/s"`
	// GravityScale multiplies the world's gravity; see [Space].Gravity.
	GravityScale float32 `god3:"id=6,name=gravity_scale,class=authored"`
	// LockRotation stops rotation about the body's own axes.
	LockRotation uint8 `god3:"id=7,name=lock_rotation,class=authored,flags=x|y|z"`
	// CanSleep lets the body stop being simulated once it and everything
	// it touches or is joined to have been still for half a second.
	CanSleep bool `god3:"id=8,name=can_sleep,class=authored"`

	LinearVelocity  mgl32.Vec3 `god3:"id=9,name=linear_velocity,class=runtime,unit=m/s"`
	AngularVelocity mgl32.Vec3 `god3:"id=10,name=angular_velocity,class=runtime,unit=rad/s"`
	Sleeping        bool       `god3:"id=11,name=sleeping,class=runtime"`
}

// DefaultRigidBody is a new RigidBody: 1 kg, moderate friction, no bounce.
func DefaultRigidBody() RigidBody {
	return RigidBody{Mass: 1, Friction: 0.5, AngularDamping: 0.05, GravityScale: 1, CanSleep: true}
}

// Joint kinds.
const (
	// JointFixed holds the two ends together, without any freedom.
	JointFixed uint8 = iota
	// JointBall holds the anchors together and lets the ends turn freely.
	// Its limits are a cone for Axis, Swing wide, and Min to Max of twist
	// about it: the shoulder of a ragdoll.
	JointBall
	// JointHinge lets the entity turn about Axis only. Its limits and motor
	// are of the angle turned from Rest.
	JointHinge
	// JointSlider lets the entity move along Axis only, without turning. Its
	// limits and motor are of the way from OtherAnchor to Anchor.
	JointSlider
	// JointDistance keeps the anchors between Min and Max apart: a rod when
	// the two are equal, a rope when Min is 0. With a Frequency a spring also
	// pulls them to Length. The ends turn freely.
	JointDistance
)

// Motors of a [Joint].
const (
	MotorOff      uint8 = iota
	MotorSpeed          // keeps the speed Target
	MotorPosition       // goes to the angle or position Target and stays there
)

// Joint connects its entity to another one, or to the world. At least one of
// the two is a simulated [RigidBody]. The other end may be one too, or a
// static or kinematic [Collider], a [CharacterBody] or anything else with a
// transform: the joint cannot move that, and follows where it goes; a move
// of more than 2 m in one tick is a teleport. An entity without a body of its
// own, below one in the hierarchy, is a place on that body.
//
// An entity has one Joint. Where a body needs several, put them on the
// entities at their other ends, or on children of the body.
//
// Anchor and Axis are in the entity's local space and OtherAnchor is in
// Other's, all as they are at rest; [Joint.Attach] finds OtherAnchor and Rest
// from where the two entities are. Scale moves the anchors as it does
// [Collider].Center, and does not turn Axis. Distances are in world units.
//
// Each kind reads only the fields its description names. A value out of range
// is refused; see [Space].RefusedJoints.
//
//god3:component name=physics.joint id=14 version=1
type Joint struct {
	Kind uint8 `god3:"id=1,name=kind,class=authored,max=4,enum=fixed|ball|hinge|slider|distance"`
	// Other is the entity at the other end; the zero UUID is the world, whose
	// local space is world space.
	Other uuid.UUID `god3:"id=2,name=other,class=authored,ref=entity"`
	// Anchor is the joint's place on the entity, at most 100 m away on a body.
	Anchor mgl32.Vec3 `god3:"id=3,name=anchor,class=authored,unit=m"`
	// OtherAnchor is its place on Other.
	OtherAnchor mgl32.Vec3 `god3:"id=4,name=other_anchor,class=authored,unit=m"`
	// Axis is what a hinge turns about, a slider moves along and a ball
	// joint's limits are measured from. Its length does not matter.
	Axis mgl32.Vec3 `god3:"id=5,name=axis,class=authored"`
	// Rest is the entity's rotation relative to Other at rest: where a fixed
	// joint and a slider hold it, and angles are 0.
	Rest mgl32.Quat `god3:"id=6,name=rest,class=authored,min=-1,max=1"`

	// Limited turns on the limits of a ball joint, a hinge or a slider. Those
	// of a distance joint are always on.
	Limited bool `god3:"id=7,name=limited,class=authored"`
	// Min and Max are the limits: radians from -π to π of a hinge's angle or
	// a ball joint's twist, right-handed about Axis, or metres.
	Min float32 `god3:"id=8,name=min,class=authored"`
	Max float32 `god3:"id=9,name=max,class=authored"`
	// Swing is how far a ball joint's Axis leans from rest, any way.
	Swing float32 `god3:"id=10,name=swing,class=authored,min=0,max=3.1416,unit=rad"`

	// Length is the rest length of a distance joint's spring.
	Length float32 `god3:"id=11,name=length,class=authored,min=0,unit=m"`
	// Frequency is how fast a distance joint's spring or a position motor
	// swings about its target, whatever the masses. At 0 there is no spring,
	// and the motor is as stiff as it can be. Above 60 Hz is as 60.
	Frequency float32 `god3:"id=12,name=frequency,class=authored,min=0,unit=Hz"`
	// Damping is the spring's damping ratio: 0 swings on, from 1 it comes to
	// rest without passing the target.
	Damping float32 `god3:"id=13,name=damping,class=authored,min=0"`

	// Motor drives a hinge or a slider.
	Motor uint8 `god3:"id=14,name=motor,class=authored,max=2,enum=off|speed|position"`
	// Target is the motor's speed (rad/s or m/s) or position (rad or m).
	Target float32 `god3:"id=15,name=target,class=authored"`
	// MaxForce is the most the motor gives: N·m on a hinge, N on a slider.
	MaxForce float32 `god3:"id=16,name=max_force,class=authored,min=0"`

	// BreakForce and BreakTorque are what the joint withstands, as the mean
	// over a tick, motor and limits included. 0 is anything.
	BreakForce  float32 `god3:"id=17,name=break_force,class=authored,min=0,unit=N"`
	BreakTorque float32 `god3:"id=18,name=break_torque,class=authored,min=0,unit=N·m"`
	// Collide lets the two ends collide with each other.
	Collide bool `god3:"id=19,name=collide,class=authored"`

	// Broken is set when the joint breaks; see [Space].Breaks. A broken joint
	// does nothing. Gameplay may set it, or clear it to mend the joint.
	Broken bool `god3:"id=20,name=broken,class=runtime"`
}

// DefaultJoint is a new Joint: fixed to the world's origin. The numbers of
// the other kinds are a hinge or slider along Y, a ball joint that leans 45
// degrees and twists as much, and a rope or rod of 1 m.
func DefaultJoint() Joint {
	return Joint{Axis: mgl32.Vec3{0, 1, 0}, Rest: mgl32.QuatIdent(), Max: 1, Swing: 0.7853982, Length: 1, Damping: 1, MaxForce: 100}
}
