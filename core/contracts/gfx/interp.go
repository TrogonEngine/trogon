package gfx

import "github.com/go-gl/mathgl/mgl32"

// Pose is a rigid transform with a uniform scale: what the simulation moves
// and what rendering interpolates. Rotation is a unit quaternion.
type Pose struct {
	Position mgl32.Vec3
	Rotation mgl32.Quat
	Scale    float32
}

// IdentityPose is the pose at the origin, unrotated, at scale 1.
func IdentityPose() Pose { return Pose{Rotation: mgl32.QuatIdent(), Scale: 1} }

// Mat4 returns the pose as a model-to-world matrix: scale, then rotate,
// then translate.
func (p Pose) Mat4() mgl32.Mat4 {
	m := p.Rotation.Mat4()
	for c := range 3 {
		for r := range 3 {
			m[c*4+r] *= p.Scale
		}
	}
	m[12], m[13], m[14] = p.Position[0], p.Position[1], p.Position[2]
	return m
}

// LerpPose blends a to b by t in [0, 1]: position and scale linearly,
// rotation along the shorter arc (normalized lerp, which is exact at 0 and
// 1 and close to slerp for the small steps of one tick).
func LerpPose(a, b Pose, t float32) Pose {
	qb := b.Rotation
	if a.Rotation.Dot(qb) < 0 {
		qb = qb.Scale(-1) // take the shorter arc
	}
	q := mgl32.Quat{
		W: a.Rotation.W + (qb.W-a.Rotation.W)*t,
		V: a.Rotation.V.Add(qb.V.Sub(a.Rotation.V).Mul(t)),
	}
	if l := q.Len(); l > 0 {
		q = q.Scale(1 / l)
	}
	return Pose{
		Position: a.Position.Add(b.Position.Sub(a.Position).Mul(t)),
		Rotation: q,
		Scale:    a.Scale + (b.Scale-a.Scale)*t,
	}
}

// Interpolated is the transform state of a simulation-driven object that
// rendering interpolates (§3 "Render interpolation"): its pose at the
// previous tick and at the current one. The simulation calls Step once per
// tick; extraction calls Blend once per frame with the clock's alpha.
//
// It is plain data with no pointer, so it can live in a component.
type Interpolated struct {
	Prev, Curr Pose
	// Teleport skips the blend until the next Step: the object jumped, and
	// drawing it between its old and new places would be wrong.
	Teleport bool
}

// NewInterpolated returns the state of an object resting at p.
func NewInterpolated(p Pose) Interpolated { return Interpolated{Prev: p, Curr: p} }

// Step records the pose the current tick produced: the old current pose
// becomes the previous one. It also clears Teleport.
func (s *Interpolated) Step(next Pose) {
	s.Prev, s.Curr, s.Teleport = s.Curr, next, false
}

// Warp moves the object to p without a blend: both poses become p and
// Teleport is set until the next Step.
func (s *Interpolated) Warp(p Pose) {
	s.Prev, s.Curr, s.Teleport = p, p, true
}

// Pose returns the pose to draw at alpha in [0, 1]: Prev at 0, Curr at 1,
// and Curr whenever Teleport is set.
func (s *Interpolated) Pose(alpha float32) Pose {
	if s.Teleport || alpha >= 1 {
		return s.Curr
	}
	if alpha <= 0 {
		return s.Prev
	}
	return LerpPose(s.Prev, s.Curr, alpha)
}

// Blend returns the model matrix to draw at alpha; see [Interpolated.Pose].
func (s *Interpolated) Blend(alpha float32) mgl32.Mat4 { return s.Pose(alpha).Mat4() }
