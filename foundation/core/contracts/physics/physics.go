// Package physics is the contract of the collision and dynamics system
// (blueprint §8): colliders, rigid bodies, a character controller, queries,
// and trigger and contact events. There are three ways to move:
//
//   - gameplay moves a kinematic [Collider] by its transform;
//   - gameplay sets a [CharacterBody]'s velocity, gravity included, and
//     physics stops it going through things;
//   - physics moves a [RigidBody]: it falls, bounces, slides, stacks and
//     sleeps. A [Joint] connects it to another, or to anything else.
//
// A world's physics lives in its [Space] resource ([SpaceOf]), which the
// physics plugin installs on every world. The plugin's FixedUpdate system
// "physics.step" runs after transform propagation; it moves every
// [CharacterBody] by its velocity, then simulates every [RigidBody], then
// finds trigger overlaps. Gameplay sets velocities before it and reads the
// results (positions, OnFloor, events) after it.
//
// Units are metres, kilograms, seconds and radians; +Y is up (§3).
package physics

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
)

// Pontoon describes a buoyancy sample in body-local metres.
type Pontoon struct {
	Center         mgl32.Vec3
	Height, Volume float32 // full height in metres and displaced cubic metres
}

// Capability is what the physics plugin provides.
const Capability core.Capability = "physics"

// SystemStep is the FixedUpdate system that moves characters and rigid
// bodies and finds trigger overlaps. Gameplay that sets velocities runs
// Before it.
const SystemStep = "physics.step"

// AllLayers is a mask that matches every layer.
const AllLayers = ^uint32(0)

// Hit is where a query met a collider.
type Hit struct {
	// Entity is the stable ID of the collider's or character's entity.
	Entity uuid.UUID
	// Point is the contact point, Normal the surface normal there, facing
	// the query.
	Point, Normal mgl32.Vec3
	// Distance is how far the query travelled before the hit.
	Distance float32
}

// Filter selects what an overlap or all-hits query reports.
type Filter struct {
	// Mask is the layers the query sees.
	Mask uint32
	// Triggers also reports trigger colliders on those layers.
	Triggers bool
}

// TriggerPhase says whether an overlap or a contact began, continues or
// ended.
type TriggerPhase uint8

// Trigger phases.
const (
	TriggerEnter TriggerPhase = iota + 1
	TriggerStay
	TriggerExit
)

func (p TriggerPhase) String() string {
	switch p {
	case TriggerEnter:
		return "enter"
	case TriggerStay:
		return "stay"
	case TriggerExit:
		return "exit"
	}
	return "TriggerPhase(?)"
}

// TriggerEvent is one tick's state of one overlap between a trigger
// collider and a character, a kinematic collider or a rigid body.
type TriggerEvent struct {
	Trigger uuid.UUID // the trigger collider's entity
	Other   uuid.UUID // the overlapping body’s entity
	Phase   TriggerPhase
}

// ContactEvent is one tick's state of the contact between a rigid body and
// something solid. A sleeping body keeps its contacts but reports none
// until it wakes.
type ContactEvent struct {
	// Body is the rigid body. Other is what it touches; between two rigid
	// bodies, Body is the one with the lower ID.
	Body, Other uuid.UUID
	Phase       TriggerPhase
	// Point is where the pair presses hardest, Normal the surface normal
	// there, facing Body. Both are zero in a TriggerExit.
	Point, Normal mgl32.Vec3
	// Impulse is the normal impulse of the tick over the whole contact, in
	// N·s: the weight times the tick's duration for a body at rest, more
	// for an impact. 0 in a TriggerExit.
	Impulse float32
}

// Refused is a [RigidBody] the last step did not simulate. Its Collider, if
// it has one, still blocks or triggers as if the RigidBody were not there.
type Refused struct {
	Body   uuid.UUID
	Reason string
}

// RefusedJoint is a [Joint] the last step left out. Its ends move and
// collide as if it were not there.
type RefusedJoint struct {
	Joint  uuid.UUID // the joint's entity
	Other  uuid.UUID // its Other
	Reason string
}

// JointBreak is a [Joint] that broke during the last step.
type JointBreak struct {
	Joint uuid.UUID // the joint's entity
	Other uuid.UUID // its Other
	// Force, in N, and Torque, in N·m, are what broke it: the mean over the
	// tick.
	Force, Torque float32
}

// DefaultGravity is a new world's gravity.
func DefaultGravity() mgl32.Vec3 { return mgl32.Vec3{0, -9.81, 0} }

// Space is one world's collision state and queries. Queries see the
// colliders as of the last physics step: a collider added or moved since
// is seen after the next one. Use it on the goroutine that drives the App.
type Space interface {
	// Grounds is the terrain, added by gameplay rather than by components.
	Grounds
	// PlaceSphere sweeps from the hand to above a candidate floor spot,
	// then down. The hit point is the support, not the sphere centre.
	PlaceSphere(hand, spot mgl32.Vec3, radius float32, mask uint32) (Hit, bool)
	// Crushed returns pushes blocked by a second solid during the last step.
	Crushed() []Crushed
	// RayCast returns the nearest collider or character along a ray from
	// origin in direction dir (any length but zero) within maxDist, on a
	// layer in mask. Trigger colliders are not hit. A ray starting inside
	// a shape hits it at distance 0.
	RayCast(origin, dir mgl32.Vec3, maxDist float32, mask uint32) (Hit, bool)
	// SphereCast is RayCast for a sphere of the given radius.
	SphereCast(origin mgl32.Vec3, radius float32, dir mgl32.Vec3, maxDist float32, mask uint32) (Hit, bool)
	// CapsuleCast is SphereCast for a capsule: the segment a-b with the
	// given radius.
	CapsuleCast(a, b mgl32.Vec3, radius float32, dir mgl32.Vec3, maxDist float32, mask uint32) (Hit, bool)
	// BoxCast is SphereCast for a box with the given centre, rotation and
	// half extents, which keeps its rotation as it moves. A zero rotation
	// is the identity; a negative half extent is invalid.
	BoxCast(center mgl32.Vec3, rot mgl32.Quat, halfExtents mgl32.Vec3, dir mgl32.Vec3, maxDist float32, mask uint32) (Hit, bool)
	// RayCastAll appends to dst every collider and character along the
	// ray, one Hit each at its nearest point, sorted by distance then
	// entity ID, and returns the extended slice. It allocates only to
	// grow dst.
	RayCastAll(origin, dir mgl32.Vec3, maxDist float32, f Filter, dst []Hit) []Hit
	// OverlapSphere appends to dst the entity of every collider and
	// character that overlaps the sphere, sorted by ID, and returns the
	// extended slice. Touching without overlapping does not count. A
	// mesh collider is its triangles: a volume wholly inside one does
	// not overlap it.
	OverlapSphere(center mgl32.Vec3, radius float32, f Filter, dst []uuid.UUID) []uuid.UUID
	// OverlapCapsule is OverlapSphere for the segment a-b with the given
	// radius.
	OverlapCapsule(a, b mgl32.Vec3, radius float32, f Filter, dst []uuid.UUID) []uuid.UUID
	// OverlapBox is OverlapSphere for a box with the given centre,
	// rotation and half extents.
	OverlapBox(center mgl32.Vec3, rot mgl32.Quat, halfExtents mgl32.Vec3, f Filter, dst []uuid.UUID) []uuid.UUID
	// Events returns the trigger events of the last physics step, sorted
	// by trigger ID then other ID. The slice is reused by the next step.
	Events() []TriggerEvent
	// Contacts returns the rigid bodies' contact events of the last
	// physics step, sorted by Body then Other. The slice is reused by the
	// next step.
	Contacts() []ContactEvent
	// Refused returns the rigid bodies the last physics step refused to
	// simulate and why, sorted by ID. The slice is reused by the next step.
	Refused() []Refused
	// RefusedJoints returns the joints the last physics step left out and
	// why, sorted by ID. A broken joint is not among them. The slice is
	// reused by the next step.
	RefusedJoints() []RefusedJoint
	// Breaks returns the joints that broke during the last physics step,
	// sorted by ID. The slice is reused by the next step.
	Breaks() []JointBreak
	// Gravity returns the acceleration of every [RigidBody], in m/s².
	// Characters never feel it: their gameplay owns theirs.
	Gravity() mgl32.Vec3
	// SetGravity sets it, from the next physics step. It is world state:
	// checkpoints keep it, world files do not. It refuses a value that is
	// not finite.
	SetGravity(g mgl32.Vec3) error
	// ApplyImpulse adds an impulse in N·s at a world point to a rigid body
	// at the start of the next physics step, and wakes it. An impulse for
	// an entity that is not a rigid body by then is dropped. It refuses a
	// value that is not finite.
	ApplyImpulse(body uuid.UUID, impulse, point mgl32.Vec3) error
	// ApplyForce pushes a rigid body at its centre of mass with a force in
	// N for the whole of the next physics step, and wakes it. Forces and
	// torques add up until that step uses them, and then are gone: a push
	// that lasts is applied every tick. A force for an entity that is not
	// a rigid body by then is dropped, and so is one applied while the
	// step holds the bodies (see Loading). It refuses a value that is not
	// finite.
	ApplyForce(body uuid.UUID, force mgl32.Vec3) error
	// ApplyForceAt is ApplyForce at a world point, which also turns the
	// body.
	ApplyForceAt(body uuid.UUID, force, point mgl32.Vec3) error
	// ApplyTorque is ApplyForce for a torque in N·m about a world axis: it
	// turns the body without pushing it.
	ApplyTorque(body uuid.UUID, torque mgl32.Vec3) error
	// Wake wakes a rigid body, and what it touches or is joined to, at the
	// next physics step. Setting its velocity or moving it does too.
	Wake(body uuid.UUID)
	// Loading returns how many mesh colliders wait for their mesh asset.
	// While any does, the step does not move characters and clears their
	// Velocity, and holds rigid bodies where they are, so nothing falls
	// through a level that is still loading.
	// Such a step has no contact events and no joint breaks.
	// A deterministic run waits for 0 before its first tick.
	// A mesh stays loaded for 18,000 ticks after its last collider in the
	// world is gone. One that comes back later loads again: hold it in an
	// asset scope of your own to have it at once.
	Loading() int
}

// SpaceOf returns a world's Space.
func SpaceOf(w *core.World) (Space, bool) { return w.Resource[Space]() }

// Crushed identifies a blocked push. Gameplay decides whether the moving
// collider reverses, stops or respawns the character.
type Crushed struct{ Character, Pusher, Obstacle uuid.UUID }
