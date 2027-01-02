// Package camera places a game's camera: behind a character, over a
// shoulder, in first person or at a fixed spot. It also has screen shake and
// blends from one camera to another.
//
// It only does arithmetic on values. The results are the same on every
// processor, so a simulation can move its camera with it. Copying a [Follow]
// or a [Shake] saves its state.
package camera

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/exact"
)

// Pose is where a camera is and where it looks: along its local -Z.
type Pose struct {
	Position mgl32.Vec3
	Rotation mgl32.Quat
}

// Transform returns the pose as a camera entity's transform.
func (p Pose) Transform() world.Transform {
	return world.Transform{Position: p.Position, Rotation: p.Rotation, Scale: mgl32.Vec3{1, 1, 1}}
}

// Look returns the pose of a camera at eye that looks at a point.
func Look(eye, at mgl32.Vec3) Pose {
	x, y, z := float64(at[0]-eye[0]), float64(at[1]-eye[1]), float64(at[2]-eye[2])
	return Pose{Position: eye, Rotation: turned(exact.Atan2(-x, -z), exact.Atan2(-y, exact.Hypot(x, z)))}
}

// Mix returns the pose between a and b, from a at 0 to b at 1. It starts and
// ends gently, so t can rise evenly.
func Mix(a, b Pose, t float32) Pose {
	t = mgl32.Clamp(t, 0, 1)
	t = float32(float32(t*t) * (3 - float32(2*t)))
	q, r := a.Rotation, b.Rotation
	if dot := float32(q.W*r.W) + float32(q.V[0]*r.V[0]) + float32(q.V[1]*r.V[1]) + float32(q.V[2]*r.V[2]); dot < 0 {
		r.W, r.V = -r.W, mgl32.Vec3{-r.V[0], -r.V[1], -r.V[2]}
	}
	return Pose{
		Position: mix(a.Position, b.Position, t),
		Rotation: unit(mgl32.Quat{W: float32(q.W*(1-t)) + float32(r.W*t), V: mix(q.V, r.V, t)}),
	}
}

// Follow is a camera that keeps a subject in view. The zero value looks out
// of the subject's position. Set Distance for a camera behind it.
type Follow struct {
	// Yaw turns the camera to the left and Pitch tilts it down, in radians.
	// At 0 it looks along -Z. Use [Follow.Turn] for the player's input.
	Yaw, Pitch float32
	// MinPitch and MaxPitch limit Pitch. Both 0 mean -1.5 and 1.5.
	MinPitch, MaxPitch float32

	// Offset is from the subject to the point that the camera turns around,
	// in world space, such as {0, 1.6, 0} for a person's eyes.
	Offset mgl32.Vec3
	// Shoulder moves the camera to its right, in metres.
	Shoulder float32
	// Distance is how far behind that point the camera is. 0 is first person.
	Distance float32

	// Lag is about how many seconds the camera trails a moving subject.
	Lag float32
	// Return is how fast the camera moves back to Distance when nothing is
	// in the way any more, in metres per second. 0 is at once.
	Return float32

	// Radius is the camera's size for collisions. 0 means 0.2. Layers are
	// those that stop it, and 0 means all: leave out the subject's own.
	Radius float32
	Layers uint32

	pivot  mgl32.Vec3
	now    float32
	placed bool
}

// Turn turns the camera to the right and up, in radians.
func (f *Follow) Turn(right, up float32) {
	f.Yaw = float32(math.Remainder(float64(f.Yaw-right), 2*math.Pi))
	f.Pitch -= up
	f.limit()
}

func (f *Follow) limit() {
	lo, hi := f.MinPitch, f.MaxPitch
	if lo == 0 && hi == 0 {
		lo, hi = -1.5, 1.5
	}
	f.Pitch = min(max(f.Pitch, lo), hi)
}

// Direction turns a stick or key direction into one on the ground, as the
// camera sees it: forward is away from the camera.
func (f *Follow) Direction(right, forward float32) mgl32.Vec3 {
	s, c := sincos(float64(f.Yaw))
	return mgl32.Vec3{float32(right*c) - float32(forward*s), 0, -float32(right*s) - float32(forward*c)}
}

// Cut makes the next [Follow.Update] go straight to the subject. Call it
// after a teleport.
func (f *Follow) Cut() { f.placed = false }

// Update moves the camera by dt seconds and returns its pose. The camera
// stops in front of the colliders of space, which can be nil.
func (f *Follow) Update(space physics.Space, subject mgl32.Vec3, dt float32) Pose {
	f.limit()
	want := add(subject, f.Offset, 1)
	if !f.placed || f.Lag <= 0 {
		f.pivot = want
	} else {
		f.pivot = mix(f.pivot, want, dt/(f.Lag+dt))
		// The subject can have gone through a door. Do not trail it through
		// the wall.
		f.pivot = f.sweep(space, want, f.pivot)
	}

	sy, cy := sincos(float64(f.Yaw))
	sp, cp := sincos(float64(f.Pitch))
	at := f.pivot
	if f.Shoulder != 0 {
		at = f.sweep(space, at, add(at, mgl32.Vec3{cy, 0, -sy}, f.Shoulder))
	}
	back := mgl32.Vec3{float32(cp * sy), sp, float32(cp * cy)}
	free := f.Distance
	if f.Distance > 0 {
		free = f.clear(space, at, back, f.Distance)
	}
	if !f.placed || f.Return <= 0 || free < f.now {
		f.now = free
	} else {
		f.now = min(free, f.now+float32(f.Return*dt))
	}
	f.placed = true
	return Pose{Position: add(at, back, f.now), Rotation: turned(float64(f.Yaw), float64(f.Pitch))}
}

// Behind is how far the camera was from its point at the last
// [Follow.Update]. A game can hide the character when that is short.
func (f *Follow) Behind() float32 { return f.now }

const gap = .02 // what is kept to a collider, so that the near plane does not cut it

// clear is how far a camera at from can go along dir, up to dist.
func (f *Follow) clear(space physics.Space, from, dir mgl32.Vec3, dist float32) float32 {
	if space == nil {
		return dist
	}
	radius, layers := f.Radius, f.Layers
	if radius <= 0 {
		radius = .2
	}
	if layers == 0 {
		layers = physics.AllLayers
	}
	if hit, ok := space.SphereCast(from, radius, dir, dist+gap, layers); ok {
		return min(max(hit.Distance-gap, 0), dist)
	}
	return dist
}

func (f *Follow) sweep(space physics.Space, from, to mgl32.Vec3) mgl32.Vec3 {
	d := mgl32.Vec3{to[0] - from[0], to[1] - from[1], to[2] - from[2]}
	l := length(d)
	if l < 1e-5 {
		return to
	}
	d = mgl32.Vec3{d[0] / l, d[1] / l, d[2] / l}
	if free := f.clear(space, from, d, l); free < l {
		return add(from, d, free)
	}
	return to
}

// turned is a yaw to the left after a tilt down.
func turned(yaw, pitch float64) mgl32.Quat {
	sy, cy := sincos(yaw / 2)
	sp, cp := sincos(pitch / 2)
	return mgl32.Quat{W: float32(cy * cp), V: mgl32.Vec3{-float32(cy * sp), float32(sy * cp), float32(sy * sp)}}
}

func sincos(a float64) (sin, cos float32) {
	s, c := exact.Sincos(a)
	return float32(s), float32(c)
}

// add returns a + b*s.
func add(a, b mgl32.Vec3, s float32) mgl32.Vec3 {
	return mgl32.Vec3{a[0] + float32(b[0]*s), a[1] + float32(b[1]*s), a[2] + float32(b[2]*s)}
}

func mix(a, b mgl32.Vec3, t float32) mgl32.Vec3 {
	return mgl32.Vec3{a[0] + float32((b[0]-a[0])*t), a[1] + float32((b[1]-a[1])*t), a[2] + float32((b[2]-a[2])*t)}
}

func length(v mgl32.Vec3) float32 {
	return float32(math.Sqrt(float64(float32(v[0]*v[0]) + float32(v[1]*v[1]) + float32(v[2]*v[2]))))
}

func unit(q mgl32.Quat) mgl32.Quat {
	l := float32(math.Sqrt(float64(float32(q.W*q.W) + float32(q.V[0]*q.V[0]) + float32(q.V[1]*q.V[1]) + float32(q.V[2]*q.V[2]))))
	if l < 1e-6 {
		return mgl32.QuatIdent()
	}
	return mgl32.Quat{W: q.W / l, V: mgl32.Vec3{q.V[0] / l, q.V[1] / l, q.V[2] / l}}
}

func cross(a, b mgl32.Vec3) mgl32.Vec3 {
	return mgl32.Vec3{
		float32(a[1]*b[2]) - float32(a[2]*b[1]),
		float32(a[2]*b[0]) - float32(a[0]*b[2]),
		float32(a[0]*b[1]) - float32(a[1]*b[0]),
	}
}

func rotate(q mgl32.Quat, v mgl32.Vec3) mgl32.Vec3 {
	c := cross(q.V, v)
	return add(add(v, c, 2*q.W), cross(q.V, c), 2)
}

// tilt turns q around its own axes by the small half angles h.
func tilt(q mgl32.Quat, h mgl32.Vec3) mgl32.Quat {
	return unit(mgl32.Quat{
		W: q.W - float32(q.V[0]*h[0]) - float32(q.V[1]*h[1]) - float32(q.V[2]*h[2]),
		V: add(add(q.V, h, q.W), cross(q.V, h), 1),
	})
}
