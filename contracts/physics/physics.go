// Package physics is the contract of the kinematic collision system
// (blueprint §8): colliders, a character controller, queries and trigger
// events. It is not a dynamics engine. Nothing here falls, bounces or
// stacks; gameplay moves things, and physics stops them going through each
// other.
//
// A world's physics lives in its [Space] resource ([SpaceOf]), which the
// physics plugin installs on every world. The plugin's FixedUpdate system
// "physics.step" runs after transform propagation; it moves every
// [CharacterBody] by its velocity, then finds trigger overlaps. Gameplay
// sets velocities before it and reads the results (positions, OnFloor,
// trigger events) after it.
//
// Units are metres, seconds and radians; +Y is up (§3).
//
// Not yet: rigid bodies (reserved, see [RigidBody]), triangle-mesh
// colliders baked from level geometry, and trigger mesh
// colliders.
package physics

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core"
)

// Capability is what the physics plugin provides.
const Capability core.Capability = "physics"

// SystemStep is the FixedUpdate system that moves characters and finds
// trigger overlaps. Gameplay that sets velocities runs Before it.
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

// TriggerPhase says whether an overlap began, continues or ended.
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
// collider and a character or kinematic body.
type TriggerEvent struct {
	Trigger uuid.UUID // the trigger collider's entity
	Other   uuid.UUID // the overlapping body’s entity
	Phase   TriggerPhase
}

// Space is one world's collision state and queries. Queries see the
// colliders as of the last physics step: a collider added or moved since
// is seen after the next one. Use it on the goroutine that drives the App.
type Space interface {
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
	// Events returns the trigger events of the last physics step, sorted
	// by trigger ID then other ID. The slice is reused by the next step.
	Events() []TriggerEvent
	// Loading returns how many mesh colliders wait for their mesh asset.
	// While any does, the step does not move characters and clears their
	// Velocity, so nothing falls through a level that is still loading.
	// A deterministic run waits for 0 before its first tick.
	Loading() int
}

// SpaceOf returns a world's Space.
func SpaceOf(w *core.World) (Space, bool) { return w.Resource[Space]() }

// RigidBody is reserved for a dynamics engine (blueprint §8). Nothing
// implements it in Stage A.
type RigidBody interface {
	reserved()
}

// Crushed identifies a blocked push. Gameplay decides whether the moving
// collider reverses, stops or respawns the character.
type Crushed struct{ Character, Pusher, Obstacle uuid.UUID }
