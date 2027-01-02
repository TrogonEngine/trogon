// Package rigid attaches suspension, buoyancy and impact responses to the
// physics plugin's existing dynamic bodies. Distances are metres, Y is up.
package rigid

import (
	"errors"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/exact"
)

// Body snapshots a root transform and velocity before a fixed step.
// Read it again each tick. Attachment points are local metres.
type Body struct {
	ID        uuid.UUID
	Transform world.Transform
	Motion    physics.RigidBody
	Center    vec // local centre of mass
}

// Read uses the collider offset as the centre of mass. For a compound,
// add the volume centroid returned by Compound.MassProperties to Center.
func Read(store world.Store, e world.Entity) (Body, error) {
	t, ok := store.Get(e, world.TransformComponentID).(*world.Transform)
	b, has := store.Get(e, physics.RigidBodyComponentID).(*physics.RigidBody)
	if !ok || !has || t == nil || b == nil || store.Get(e, world.ParentComponentID) != nil || t.Scale != (vec{1, 1, 1}) || !(b.Mass > 0) {
		return Body{}, errors.New("rigid: expected an unscaled root with a transform and a dynamic body")
	}
	body := Body{ID: store.ID(e), Transform: *t, Motion: *b}
	if c, ok := store.Get(e, physics.ColliderComponentID).(*physics.Collider); ok && c != nil {
		body.Center = c.Center
	}
	return body, nil
}

// Point returns a local attachment's world position and velocity, accounting
// for spin around the collider's centre of mass.
func (b Body) Point(local vec) (vec, vec) {
	rot := b.Transform.Rotation
	return add(b.Transform.Position, rotate(rot, local)), add(b.Motion.LinearVelocity, cross(b.Motion.AngularVelocity, rotate(rot, sub(local, b.Center))))
}

// Pontoon shares the buoyancy sample type used by fluid solvers.
type Pontoon = physics.Pontoon

// Pose returns the body ID, world centre of mass and world orientation.
func (b Body) Pose() (uuid.UUID, vec, mgl32.Quat) {
	return b.ID, add(b.Transform.Position, rotate(b.Transform.Rotation, b.Center)), b.Transform.Rotation
}

// Float applies Archimedes lift and relative drag at submerged attachments.
// Surface can be Ocean.HeightAt. Missing samples are dry. Drag is in
// newton seconds per metre per fully submerged sample.
func (b Body) Float(space physics.Space, points []Pontoon, surface func(x, z float32) (float32, bool), current vec, density, drag float32) error {
	return b.Displace(space, points, surface, current, density, drag, nil)
}

// Displace applies Float and reports each sample's submerged volume in cubic
// metres to a fluid solver. Pass the same solver for all bodies before
// advancing the fluid once. The callback receives world-space X and Z.
func (b Body) Displace(space physics.Space, points []Pontoon, surface func(x, z float32) (float32, bool), current vec, density, drag float32, displaced func(x, z, volume float32)) error {
	if len(points) == 0 || surface == nil || !(density > 0 && drag >= 0) {
		return errors.New("rigid: invalid flotation settings")
	}
	for _, p := range points {
		if !(p.Volume > 0 && p.Height > 0) {
			return errors.New("rigid: invalid pontoon")
		}
	}
	gravity := space.Gravity()
	for _, p := range points {
		pos, v := b.Point(p.Center)
		h, ok := surface(pos[0], pos[2])
		if !ok {
			continue
		}
		fraction := max(0, min(1, .5+(h-pos[1])/p.Height))
		if fraction == 0 {
			continue
		}
		force := madd(scale(gravity, -density*p.Volume*fraction), sub(current, v), drag*fraction)
		if err := space.ApplyForceAt(b.ID, force, pos); err != nil {
			return err
		}
		if displaced != nil {
			displaced(pos[0], pos[2], float32(p.Volume*fraction))
		}
	}
	return nil
}

type Wheel struct {
	Mount                                vec
	Radius, Travel, Spring, Damper, Grip float32
	Steer, Powered                       bool
}
type Controls struct {
	Steer        float32 // front wheel angle in radians
	Drive, Brake float32 // signed drive and positive braking force per wheel
}
type WheelContact struct {
	Grounded          bool
	Point             vec
	Compression, Load float32
}

// Drive uses the current collision world. The ground mask should select
// drivable surfaces and exclude the chassis. Local forward is -Z.
// The friction circle bounds the combined lateral, engine and braking
// forces, so airborne wheels cannot propel a vehicle.
func (b Body) Drive(space physics.Space, wheels []Wheel, input Controls, mask uint32, dt float32, out []WheelContact) error {
	if err := checkWheels(wheels, dt, mask, len(out)); err != nil {
		return err
	}
	if !(input.Brake >= 0) {
		return errors.New("rigid: invalid brake force")
	}
	clear(out)
	// Relax tire slip over several ticks. Removing all point velocity in
	// one step overcorrects when the same force also changes body rotation.
	share := b.Motion.Mass / float32(len(wheels)) / (dt + .035)
	pull := b.pull(space, len(wheels))
	for i, w := range wheels {
		s := b.suspension(space, w, input.Steer, mask)
		if !s.Grounded {
			continue
		}
		drive := float32(0)
		if w.Powered {
			drive = input.Drive
		}
		drive -= min(input.Brake, max(-input.Brake, float32(dot(s.velocity, s.forward)*share)+float32(dot(pull, s.forward))))
		tire := s.friction(w.Grip, drive, share, pull)
		if err := space.ApplyForceAt(b.ID, madd(tire, s.normal, s.Load), s.Point); err != nil {
			return err
		}
		out[i] = s.WheelContact
	}
	return nil
}

func checkWheels(wheels []Wheel, dt float32, mask uint32, count int) error {
	if !(dt > 0 && dt <= .25) || len(wheels) == 0 || count < len(wheels) || mask == 0 {
		return errors.New("rigid: invalid suspension step")
	}
	for _, w := range wheels {
		if !(w.Radius > 0 && w.Travel > 0 && w.Spring > 0 && w.Damper >= 0 && w.Grip >= 0) {
			return errors.New("rigid: invalid wheel")
		}
	}
	return nil
}

type suspension struct {
	WheelContact
	velocity, normal, forward, right vec
}

func (b Body) suspension(space physics.Space, w Wheel, steer float32, mask uint32) suspension {
	rot := b.Transform.Rotation
	up := rotate(rot, vec{0, 1, 0})
	mount, _ := b.Point(w.Mount)
	hit, ok := space.RayCast(mount, scale(up, -1), w.Radius+w.Travel, mask)
	if !ok || hit.Entity == b.ID || dot(hit.Normal, up) < .15 {
		return suspension{}
	}
	com, _ := b.Point(b.Center)
	v := add(b.Motion.LinearVelocity, cross(b.Motion.AngularVelocity, sub(hit.Point, com)))
	compression := min(w.Travel, max(0, w.Travel+w.Radius-hit.Distance))
	load := max(0, float32(w.Spring*compression)-float32(w.Damper*dot(v, hit.Normal)))
	if !w.Steer {
		steer = 0
	}
	sn, cs := exact.Sincos(float64(steer))
	forward := rotate(rot, vec{-float32(sn), 0, -float32(cs)})
	right := cross(forward, hit.Normal)
	if dot(right, right) < 1e-8 {
		return suspension{}
	}
	right = normalize(right)
	forward = cross(hit.Normal, right)
	return suspension{WheelContact{true, hit.Point, compression, load}, v, hit.Normal, forward, right}
}

// pull is each wheel's share of the body's weight. A tyre that holds
// answers it as well as the slip, or a parked car would creep downhill.
func (b Body) pull(space physics.Space, wheels int) vec {
	return scale(space.Gravity(), b.Motion.Mass*b.Motion.GravityScale/float32(wheels))
}

func (s suspension) friction(grip, drive, share float32, pull vec) vec {
	tire := madd(scale(s.forward, drive), s.right, -float32(dot(s.velocity, s.right)*share)-dot(pull, s.right))
	if limit := s.Load * grip; dot(tire, tire) > limit*limit {
		tire = scale(normalize(tire), limit)
	}
	return tire
}
